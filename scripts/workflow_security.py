#!/usr/bin/env python3
"""Check or insert the repository's first-step runner monitoring policy."""

import argparse
from pathlib import Path
import sys

import yaml


ROOT = Path(__file__).resolve().parents[1]
ACTION = "step-security/harden-runner@1d88384fd173af6ecb012dfd0264a306b711241a"
STEP = {"name": "Harden Runner", "uses": ACTION, "with": {"egress-policy": "audit"}}


def fields(node):
    return {key.value: value for key, value in node.value}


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
    for _, job in jobs.value:
        steps = fields(job).get("steps")
        if steps is None:
            continue  # Reusable-workflow callers execute steps in the called job.
        if not isinstance(steps, yaml.SequenceNode) or not steps.value or steps.flow_style:
            raise ValueError("job steps must be a nonempty block sequence")
        first = steps.start_mark.line
        indent = " " * steps.start_mark.column
        block = (
            f"{indent}- name: Harden Runner\n"
            f"{indent}  uses: {ACTION} # v2.22.4\n"
            f"{indent}  with:\n"
            f"{indent}    egress-policy: audit\n"
        )
        existing = []
        for index, step in enumerate(steps.value):
            uses = fields(step).get("uses")
            if uses is not None and uses.value.startswith("step-security/harden-runner@"):
                existing.append(index)
        if existing == [0] and yaml.safe_load(yaml.serialize(steps.value[0])) == STEP:
            continue
        for index in existing:
            start = steps.value[index].start_mark.line
            # Mapping end marks include comments belonging to the next step.
            last = steps.value[index]
            while isinstance(last, (yaml.MappingNode, yaml.SequenceNode)) and last.value:
                last = last.value[-1][1] if isinstance(last, yaml.MappingNode) else last.value[-1]
            end = source.find("\n", last.end_mark.index)
            end = len(source) if end == -1 else end + 1
            edits.append((offsets[start], end, ""))
        edits.append((offsets[first], offsets[first], block))
    for start, end, replacement in sorted(edits, reverse=True):
        source = source[:start] + replacement + source[end:]
    return source


def check_runners(source):
    """Reject configurations where installing the action would not monitor jobs."""
    data = yaml.safe_load(source)
    errors = []
    for name, job in (data.get("jobs") or {}).items():
        if "steps" not in job:
            continue
        if "container" in job:
            errors.append(f"{name}: job containers cannot be monitored")
        # Includes matrix choices, not only literal runs-on labels.
        if "ubuntu-slim" in str(job.get("runs-on")) + str(job.get("strategy", {})):
            errors.append(f"{name}: ubuntu-slim cannot be monitored; use ubuntu-latest")
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="insert/update hardening steps")
    args = parser.parse_args()
    failed = False
    for path in sorted((ROOT / ".github/workflows").iterdir()):
        if path.suffix not in (".yml", ".yaml", ".md"):
            continue
        original = path.read_text()
        prefix, source, suffix = "", original, ""
        if path.suffix == ".md":
            _, source, suffix = original.split("---", 2)
            prefix, suffix = "---", "---" + suffix
        try:
            updated = harden(source)
            errors = check_runners(source)
        except (ValueError, yaml.YAMLError) as error:
            errors = [str(error)]
            updated = source
        if updated != source:
            if args.write:
                path.write_text(prefix + updated + suffix)
                print(f"Hardened {path.relative_to(ROOT)}")
            else:
                errors.append("missing, misplaced, duplicate, or outdated Harden Runner step")
        for error in errors:
            print(f"{path.relative_to(ROOT)}: {error}", file=sys.stderr)
            failed = True
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
