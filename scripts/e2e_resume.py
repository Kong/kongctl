#!/usr/bin/env python3
"""Reuse terminal scenario evidence only within an identical routed shard."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
from pathlib import Path

CATEGORIES = ("passed", "failed", "skipped", "beta_failed")
# Include policy and feature gates so an authorized skip cannot hide newly enabled work.
CONTEXT_ENV = (
    "GITHUB_RUN_ID", "KONGCTL_E2E_CHECKOUT_SHA", "KONGCTL_E2E_KONNECT_ENV",
    "KONGCTL_E2E_MATRIX_ORG", "KONGCTL_E2E_SHARD_INDEX", "KONGCTL_E2E_SHARD_TOTAL",
    "KONGCTL_E2E_KONNECT_BASE_URL", "KONGCTL_E2E_KONNECT_BASE_AUTH_URL",
    "KONGCTL_E2E_BETA_MODE", "KONGCTL_E2E_ORGS_JSON", "KONGCTL_E2E_SCENARIO_RETRY",
    "KONGCTL_E2E_RUN_PORTAL_APPLICATIONS", "KONGCTL_E2E_RUN_PORTAL_IDENTITY_PROVIDERS",
)


def write(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def context(root, routing, environ):
    if any(not environ.get(key) for key in CONTEXT_ENV[:7]):
        raise ValueError("missing workflow identity")
    return {"schema_version": 1, "environment": {key: environ.get(key, "") for key in CONTEXT_ENV},
            "files": {name: digest(root / name) for name in
                      ("assigned-scenarios.txt", "scenario-allocation.json")},
            "excluded": digest(root / "excluded-scenarios.txt")
            if (root / "excluded-scenarios.txt").exists() else None,
            "routing": digest(routing)}


def assignment(root):
    lines = (root / "assigned-scenarios.txt").read_text().splitlines()[3:]
    paths = [line for line in lines if line]
    if len(paths) != len(set(paths)):
        raise ValueError("duplicate assignment")
    return set(paths)


def results(path, assigned):
    headers, groups, section = {}, {key: [] for key in CATEGORIES}, None
    for line in path.read_text().splitlines():
        if not line:
            continue
        if line.startswith("["):
            section = line[1:-1]
            if section not in groups:
                raise ValueError("unknown result category")
        elif section is None:
            key, value = line.split("=", 1)
            if key in headers:
                raise ValueError("duplicate result header")
            headers[key] = value
        else:
            groups[section].append(line)
    seen = set()
    for key, paths in groups.items():
        if int(headers[key + "_count"]) != len(paths):
            raise ValueError("result count mismatch")
        for scenario in paths:
            if scenario not in assigned or scenario in seen:
                raise ValueError("result outside assignment or in multiple categories")
            seen.add(scenario)
    if int(headers["observed_count"]) != len(seen):
        raise ValueError("observed count mismatch")
    if int(headers["exit_code"]) == 0 and seen != assigned:
        raise ValueError("successful shard has incomplete coverage")
    return headers, groups


def interrupted_results(root, assigned):
    # A cancelled step may never write scenario-results.txt. Only completed
    # top-level scenario subtests are terminal; attempt/step events are ignored.
    groups = {key: [] for key in CATEGORIES}
    categories = {"PASS": "passed", "FAIL": "failed", "SKIP": "skipped"}
    for line in (root / "run.log").read_text().splitlines():
        match = re.fullmatch(r"\s*--- (PASS|FAIL|SKIP): Test_Scenarios/(.+/scenario\.yaml) \(.*\)", line)
        if match:
            path = match[2].removeprefix("test/e2e/scenarios/").removeprefix("scenarios/")
            if path not in assigned or any(path in paths for paths in groups.values()):
                raise ValueError("ambiguous interrupted terminal results")
            groups[categories[match[1]]].append(path)
    for path in (root / "beta-failures").rglob("failure.json"):
        record = json.loads(path.read_text())
        scenario = record["scenario"]
        if record["maturity"] != "beta" or record["mode"] != "warn" or not record["error"]:
            raise ValueError("invalid beta evidence")
        if scenario in groups["passed"]:
            groups["passed"].remove(scenario)
            groups["beta_failed"].append(scenario)
    return groups


def prepare(root, previous, routing, environ):
    current = context(root, routing, environ)
    write(root / "resume-context.json", current)
    assigned, retained = assignment(root), {}
    attempt = int(environ["GITHUB_RUN_ATTEMPT"])
    try:
        records = []
        for path in previous.rglob("resume-context.json"):
            prior = path.parent
            if json.loads(path.read_text()) != current or context(prior, routing, environ) != current:
                raise ValueError("incompatible prior shard context")
            artifact = next(part for part in prior.parts if part.startswith("e2e-artifacts-"))
            number = int(artifact.removeprefix(f"e2e-artifacts-{environ['GITHUB_RUN_ID']}-")
                         .removesuffix(f"-{environ['KONGCTL_E2E_MATRIX_ORG']}"))
            if (prior / "scenario-results.txt").exists():
                headers, groups = results(prior / "scenario-results.txt", assigned)
                if int(headers["run_attempt"]) != number or headers["org_name"] != environ["KONGCTL_E2E_MATRIX_ORG"]:
                    raise ValueError("result identity mismatch")
            else:
                groups = interrupted_results(prior, assigned)
            expected_name = (f"e2e-artifacts-{environ['GITHUB_RUN_ID']}-{number}-"
                             f"{environ['KONGCTL_E2E_MATRIX_ORG']}")
            if not 0 < number < attempt or expected_name not in prior.parts:
                raise ValueError("incompatible prior attempt identity")
            provenance = {}
            if (prior / "retained-results.json").exists():
                provenance = json.loads((prior / "retained-results.json").read_text())
                if not isinstance(provenance, dict):
                    raise ValueError("invalid retained provenance map")
                for scenario, record in provenance.items():
                    if (not isinstance(record, dict) or type(record.get("source_attempt")) is not int or
                            record["category"] not in ("passed", "skipped", "beta_failed") or
                            scenario not in assigned or not 0 < record["source_attempt"] < number):
                        raise ValueError("invalid retained provenance")
                    # An interrupted step has no effective result file yet.
                    if (prior / "scenario-results.txt").exists() and scenario not in groups[record["category"]]:
                        raise ValueError("retained provenance disagrees with effective results")
            records.append((number, groups, provenance))
        if len({number for number, _, _ in records}) != len(records):
            raise ValueError("ambiguous prior attempt")
        # Newer terminal failures supersede older successes. Absent paths may
        # retain verified successes when an intervening attempt was interrupted.
        for number, groups, provenance in sorted(records):
            for category, paths in groups.items():
                for scenario in paths:
                    retained.pop(scenario, None)
                    if category != "failed":
                        retained[scenario] = provenance.get(scenario, {"category": category, "source_attempt": number})
        # Artifacts without identity evidence are deliberately unusable.
        if any(not (p.parent / "resume-context.json").exists()
               for p in previous.rglob("assigned-scenarios.txt")):
            raise ValueError("prior artifact lacks identity evidence")
    except (OSError, ValueError, KeyError, TypeError, StopIteration) as error:
        print(f"Full-shard fallback: {error}")
        retained = {}
    write(root / "retained-results.json", retained)
    print(f"Retained {len(retained)} of {len(assigned)} assigned scenarios")


def merge(root, files, exit_code):
    retained = json.loads((root / "retained-results.json").read_text())
    seen = set()
    merged = []
    for category, path in zip(CATEGORIES, files, strict=True):
        executed = path.read_text().splitlines()
        if len(executed) != len(set(executed)) or any(p in retained or p in seen for p in executed):
            raise ValueError("executed and retained results overlap")
        seen.update(executed)
        values = executed + [p for p, record in retained.items() if record["category"] == category]
        merged.append((path, values))
    observed = seen | set(retained)
    assigned = assignment(root)
    if not observed <= assigned or (exit_code == 0 and observed != assigned):
        raise ValueError("effective scenario coverage does not match original assignment")
    for path, values in merged:
        path.write_text("".join(p + "\n" for p in sorted(values)))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("prepare", "merge"))
    parser.add_argument("--root", type=Path, required=True)
    parser.add_argument("--previous", type=Path)
    parser.add_argument("--routing", type=Path)
    parser.add_argument("--exit-code", type=int, default=0)
    parser.add_argument("files", nargs="*", type=Path)
    args = parser.parse_args()
    if args.command == "prepare":
        prepare(args.root, args.previous, args.routing, os.environ)
    else:
        merge(args.root, args.files, args.exit_code)


if __name__ == "__main__":
    main()
