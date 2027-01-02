#!/usr/bin/env python3
"""Reuse terminal scenario evidence only within an identical routed shard."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path

from e2e_terminal_results import terminal_events, beta_failure_scenarios

CATEGORIES = ("passed", "failed", "skipped", "beta_failed")
# Include policy and feature gates so an authorized skip cannot hide newly enabled work.
REQUIRED_CONTEXT_ENV = (
    "GITHUB_RUN_ID", "KONGCTL_E2E_CHECKOUT_SHA", "KONGCTL_E2E_KONNECT_ENV",
    "KONGCTL_E2E_MATRIX_ORG", "KONGCTL_E2E_SHARD_INDEX", "KONGCTL_E2E_SHARD_TOTAL",
)
CONTEXT_ENV = REQUIRED_CONTEXT_ENV + (
    "KONGCTL_E2E_KONNECT_BASE_URL", "KONGCTL_E2E_KONNECT_BASE_AUTH_URL",
    "KONGCTL_E2E_BETA_MODE", "KONGCTL_E2E_ORGS_JSON", "KONGCTL_E2E_SCENARIO_RETRY",
    "KONGCTL_E2E_RUN_PORTAL_APPLICATIONS", "KONGCTL_E2E_RUN_PORTAL_IDENTITY_PROVIDERS",
)


def write(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def context(root, routing, environ):
    if any(not environ.get(key) for key in REQUIRED_CONTEXT_ENV):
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
    for status, path in terminal_events(root / "run.log"):
        if path not in assigned or any(path in paths for paths in groups.values()):
            raise ValueError("ambiguous interrupted terminal results")
        groups[categories[status]].append(path)
    for scenario in beta_failure_scenarios(root):
        if scenario in groups["passed"]:
            groups["passed"].remove(scenario)
            groups["beta_failed"].append(scenario)
    return groups


def read_prior_attempt(prior, current, routing, environ, assigned, attempt):
    """Validate one artifact's identity, terminal results, and provenance."""
    stored = json.loads((prior / "resume-context.json").read_text())
    actual = context(prior, routing, environ)
    for component, expected in current.items():
        if not isinstance(stored, dict) or stored.get(component) != expected:
            raise ValueError(f"prior context mismatch: {component}")
        if actual[component] != expected:
            raise ValueError(f"prior artifact content mismatch: {component}")
    headers = None
    if (prior / "scenario-results.txt").exists():
        headers, groups = results(prior / "scenario-results.txt", assigned)
    else:
        groups = interrupted_results(prior, assigned)
    artifact = next((part for part in prior.parts if part.startswith("e2e-artifacts-")), None)
    # A sole download-artifact v8 pattern match omits the artifact-name directory.
    # Persist attempt identity for interrupted steps; completed legacy captures
    # can use their validated result headers after the full context checks above.
    number = stored.get("run_attempt")
    if artifact is not None:
        number = int(artifact.removeprefix(f"e2e-artifacts-{environ['GITHUB_RUN_ID']}-")
                     .removesuffix(f"-{environ['KONGCTL_E2E_MATRIX_ORG']}"))
    elif number is None and headers is not None:
        number = int(headers["run_attempt"])
    if type(number) is not int or not 0 < number < attempt:
        raise ValueError("incompatible prior attempt identity")
    if "run_attempt" in stored and (type(stored["run_attempt"]) is not int or stored["run_attempt"] != number):
        raise ValueError("stored attempt identity mismatch")
    if headers is not None and (int(headers["run_attempt"]) != number or
                                headers["org_name"] != environ["KONGCTL_E2E_MATRIX_ORG"]):
        raise ValueError("result identity mismatch")
    expected_name = (f"e2e-artifacts-{environ['GITHUB_RUN_ID']}-{number}-"
                     f"{environ['KONGCTL_E2E_MATRIX_ORG']}")
    if artifact is not None and artifact != expected_name:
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
    return number, groups, provenance


def prepare(root, previous, routing, environ):
    retained, assigned = {}, None
    stage = "current shard identity and allocation"
    try:
        current = context(root, routing, environ)
        assigned = assignment(root)
        attempt = int(environ["GITHUB_RUN_ATTEMPT"])
        if attempt < 1:
            raise ValueError("invalid workflow attempt")
        write(root / "resume-context.json", {**current, "run_attempt": attempt})
        records = []
        for path in previous.rglob("resume-context.json"):
            stage = f"prior artifact {path.parent}"
            records.append(read_prior_attempt(path.parent, current, routing, environ, assigned, attempt))
        stage = "cross-attempt coverage and provenance"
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
        for path in previous.rglob("assigned-scenarios.txt"):
            if not (path.parent / "resume-context.json").exists():
                raise ValueError(f"prior artifact lacks identity evidence: {path.parent}")
    except (OSError, ValueError, KeyError, TypeError, StopIteration) as error:
        print(f"Full-shard fallback [{stage}]: {type(error).__name__}: {error}")
        retained = {}
    write(root / "retained-results.json", retained)
    count = len(assigned) if assigned is not None else "unknown"
    print(f"Retained {len(retained)} of {count} assigned scenarios")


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
