#!/usr/bin/env python3
"""Check or insert the repository's first-step runner monitoring policy."""

import argparse
from pathlib import Path
import re
import sys

import yaml


ROOT = Path(__file__).resolve().parents[1]
ACTION = "step-security/harden-runner@1d88384fd173af6ecb012dfd0264a306b711241a"
VERSION = "v2.22.4"
STEP = {"name": "Harden Runner", "uses": ACTION, "with": {"egress-policy": "audit"}}
SUPPORTED_RUNNERS = {
    "ubuntu-latest", "ubuntu-22.04", "ubuntu-24.04", "ubuntu-26.04",
    "macos-latest", "macos-14", "macos-15", "macos-15-intel", "macos-26",
    "windows-latest", "windows-2022", "windows-2025",
}


def fields(node):
    if not isinstance(node, yaml.MappingNode):
        raise ValueError("expected a YAML mapping")
    return {key.value: value for key, value in node.value}


def step_block(indent):
    block = yaml.safe_dump([STEP], sort_keys=False).replace(
        f"uses: {ACTION}\n", f"uses: {ACTION} # {VERSION}\n"
    )
    return "".join(indent + line for line in block.splitlines(keepends=True))


def harden(source):
    """Edit job steps by YAML source positions, preserving unrelated formatting."""
    root = yaml.compose(source, Loader=yaml.SafeLoader)
    jobs = fields(root).get("jobs")
    if jobs is None:
        return source
    edits = []
    lines = source.splitlines(keepends=True)
    offsets = [0]
    for line in lines:
        offsets.append(offsets[-1] + len(line))
    for job in fields(jobs).values():
        steps = fields(job).get("steps")
        if steps is None:
            continue  # Reusable-workflow callers execute steps in the called job.
        if not isinstance(steps, yaml.SequenceNode) or not steps.value or steps.flow_style:
            raise ValueError("job steps must be a nonempty block sequence")
        first = steps.start_mark.line
        indent = " " * steps.start_mark.column
        block = step_block(indent)
        existing = []
        for index, step in enumerate(steps.value):
            uses = fields(step).get("uses")
            if uses is not None and uses.value.startswith("step-security/harden-runner@"):
                inputs = fields(step).get("with")
                if inputs is not None:
                    policy = fields(inputs).get("egress-policy")
                    if policy is not None and policy.value == "block":
                        raise ValueError(
                            "refusing to replace a block policy with audit; review the policy change first"
                        )
                existing.append(index)
        if existing == [0] and yaml.safe_load(yaml.serialize(steps.value[0])) == STEP:
            continue
        for index in existing:
            start = steps.value[index].start_mark.line
            # Mapping end marks include comments belonging to the next step.
            last = steps.value[index]
            while isinstance(last, (yaml.MappingNode, yaml.SequenceNode)) and last.value:
                last = last.value[-1][1] if isinstance(last, yaml.MappingNode) else last.value[-1]
            end = last.end_mark.index
            # Block scalars already end at the following line's start.
            if last.end_mark.column != 0:
                newline = source.find("\n", end)
                end = len(source) if newline == -1 else newline + 1
            edits.append((offsets[start], end, ""))
        edits.append((offsets[first], offsets[first], block))
    for start, end, replacement in sorted(edits, reverse=True):
        source = source[:start] + replacement + source[end:]
    return source


def check_runners(source):
    """Reject configurations where installing the action would not monitor jobs."""
    data = yaml.safe_load(source)
    if not isinstance(data, dict):
        raise ValueError("expected a workflow mapping")
    jobs = data.get("jobs", {})
    if not isinstance(jobs, dict):
        raise ValueError("jobs must be a mapping")
    errors = []
    for name, job in jobs.items():
        if not isinstance(job, dict):
            raise ValueError(f"{name}: job must be a mapping")
        if "steps" not in job:
            continue
        if "container" in job:
            errors.append(f"{name}: job containers cannot be monitored")
        runners = job.get("runs-on")
        match = re.fullmatch(r"\$\{\{\s*matrix\.([a-zA-Z_][a-zA-Z_0-9]*)\s*\}\}", str(runners))
        if match:
            strategy = job.get("strategy", {})
            if not isinstance(strategy, dict):
                raise ValueError(f"{name}: strategy must be a mapping")
            matrix = strategy.get("matrix", {})
            if not isinstance(matrix, dict):
                errors.append(f"{name}: runner matrix must be statically defined")
                continue
            axis = match[1]
            runners = matrix.get(axis, [])
            if not isinstance(runners, list) or not isinstance(matrix.get("include", []), list):
                errors.append(f"{name}: runner matrix must contain literal lists")
                continue
            runners = runners + [item[axis] for item in matrix.get("include", [])
                                 if isinstance(item, dict) and axis in item]
        runners = runners if isinstance(runners, list) else [runners]
        if not runners or any(not isinstance(label, str) or label not in SUPPORTED_RUNNERS for label in runners):
            errors.append(f"{name}: unverified runner selection {runners!r}; use supported hosted VM labels")
    return errors


def split_frontmatter(original):
    opening = re.match(r"\A---[ \t]*\r?\n", original)
    if opening is None:
        raise ValueError("Markdown workflow must begin with a --- delimiter line")
    closing = re.search(r"^---[ \t]*(?:\r?\n|$)", original[opening.end():], re.MULTILINE)
    if closing is None:
        raise ValueError("Markdown workflow has no closing --- delimiter line")
    end = opening.end() + closing.start()
    return original[:opening.end()], original[opening.end():end], original[end:]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="insert/update hardening steps")
    scope = parser.add_mutually_exclusive_group()
    scope.add_argument("--sources-only", action="store_true", help="process only Markdown sources")
    scope.add_argument("--generated-only", action="store_true", help="process only compiled workflows")
    args = parser.parse_args()
    failed = False
    for path in sorted((ROOT / ".github/workflows").iterdir()):
        if path.suffix not in (".yml", ".yaml", ".md"):
            continue
        if args.sources_only and path.suffix != ".md":
            continue
        if args.generated_only and not (path.name.endswith(".lock.yml") or path.name == "agentics-maintenance.yml"):
            continue
        try:
            original = path.read_text()
            prefix, source, suffix = "", original, ""
            if path.suffix == ".md":
                prefix, source, suffix = split_frontmatter(original)
            updated = harden(source)
            errors = check_runners(updated)
            if not errors and updated != source:
                if args.write:
                    path.write_text(prefix + updated + suffix)
                    print(f"Hardened {path.relative_to(ROOT)}")
                else:
                    errors.append("missing, misplaced, duplicate, or outdated Harden Runner step")
        except (OSError, ValueError, yaml.YAMLError) as error:
            errors = [str(error)]
        for error in errors:
            print(f"{path.relative_to(ROOT)}: {error}", file=sys.stderr)
            failed = True
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
