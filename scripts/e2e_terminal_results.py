#!/usr/bin/env python3
"""Shared terminal-result parsing for live CI capture and interrupted reruns."""
import argparse
import json
from pathlib import Path
import re

TERMINAL = re.compile(r"\s*--- (PASS|FAIL|SKIP): Test_Scenarios/(.+/scenario\.yaml) \(.*\)")


def terminal_events(run_log):
    for line in run_log.read_text().splitlines():
        match = TERMINAL.fullmatch(line)
        if match:
            scenario = match[2].removeprefix("test/e2e/scenarios/").removeprefix("scenarios/")
            yield match[1], scenario


def beta_failure_scenarios(root):
    for path in sorted((root / "beta-failures").rglob("failure.json")):
        record = json.loads(path.read_text())
        if (not isinstance(record, dict) or record.get("maturity") != "beta" or record.get("mode") != "warn" or
                not isinstance(record.get("scenario"), str) or not record["scenario"] or
                not isinstance(record.get("error"), str) or not record["error"]):
            raise ValueError(f"invalid beta failure evidence: {path}")
        yield record["scenario"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    events = sub.add_parser("go-results")
    events.add_argument("run_log", type=Path)
    events.add_argument("status", choices=("PASS", "FAIL", "SKIP"))
    beta = sub.add_parser("beta-failures")
    beta.add_argument("root", type=Path)
    args = parser.parse_args()
    if args.command == "go-results":
        scenarios = (scenario for status, scenario in terminal_events(args.run_log) if status == args.status)
    else:
        scenarios = beta_failure_scenarios(args.root)
    for scenario in sorted(set(scenarios)):
        print(scenario)


if __name__ == "__main__":
    main()
