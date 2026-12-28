#!/usr/bin/env python3
"""Select and run complete scenarios for a maintainer's targeted E2E dispatch."""

import argparse
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess

from e2e_terminal_results import terminal_events

ROOT = PurePosixPath('test/e2e/scenarios')
SELECTOR = re.compile(r'[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*')
REPO_SCENARIO_PATH = re.compile(r'test/e2e/scenarios/[\w./-]+')
SCENARIOS_PER_JOB = 5
SCENARIO_TIMEOUT_MINUTES = 55


def git(root, *args):
    return subprocess.check_output(['git', '-C', str(root), *args]).decode()


def inventory(root, revision):
    scenarios = set()
    for entry in git(root, 'ls-tree', '-r', '-z', revision, '--', str(ROOT)).split('\0'):
        if not entry:
            continue
        metadata, path = entry.split('\t', 1)
        path = PurePosixPath(path)
        if path.name == 'scenario.yaml' and metadata.startswith(('100644 ', '100755 ')):
            scenarios.add(str(path.parent.relative_to(ROOT)))
    return scenarios


def owner(path, scenarios):
    if not path.is_relative_to(ROOT):
        return None
    return next((str(parent) for parent in path.relative_to(ROOT).parents
                 if str(parent) in scenarios), None)


def shared_references(root, revision, scenarios):
    try:
        matches = git(root, 'grep', '-I', '-z', '-F', str(ROOT) + '/', revision, '--',
                      f':(glob){ROOT}/**/scenario.yaml', f':(glob){ROOT}/scenario.yaml')
    except subprocess.CalledProcessError as error:
        if error.returncode == 1:  # No references.
            return set()
        raise
    shared = set()
    for record in matches.splitlines():
        source, line = record.split('\0', 1)
        scenario = owner(PurePosixPath(source.split(':', 1)[1]), scenarios)
        if scenario is None or line.lstrip().startswith('#'):
            continue
        for reference in REPO_SCENARIO_PATH.findall(line):
            path = PurePosixPath(reference.rstrip('.'))
            target = path / 'scenario.yaml' if str(path.relative_to(ROOT)) in scenarios else path
            if owner(target, scenarios) != scenario:
                shared.add(path)
    return shared


def select(root, base, head, selectors='', *, head_ref='HEAD'):
    if git(root, 'rev-parse', head_ref).strip() != head:
        raise ValueError(f'Stale PR checkout: expected {head}. Dispatch again for the current head.')
    try:
        merge_base = git(root, 'merge-base', '--all', base, head).splitlines()
    except subprocess.CalledProcessError as error:
        raise ValueError('Cannot determine the PR merge base. Use the normal E2E workflow.') from error
    if len(merge_base) != 1:
        raise ValueError('The PR has no single merge base. Use the normal E2E workflow.')
    before, after = inventory(root, merge_base[0]), inventory(root, head)
    shared = shared_references(root, merge_base[0], before) | shared_references(root, head, after)
    # Disabling rename detection gives us both paths, including moves across
    # scenario boundaries. Raw, NUL-separated entries also expose file types.
    changes = git(root, 'diff', '--raw', '-z', '--no-renames', '--ignore-submodules=none',
                  merge_base[0], head).split('\0')
    affected = set()
    for metadata, filename in zip(changes[:-1:2], changes[1:-1:2], strict=True):
        old_mode, new_mode, *_ = metadata.removeprefix(':').split()
        path = PurePosixPath(filename)
        if any(path.is_relative_to(reference) for reference in shared):
            raise ValueError(f'Targeted E2E found a shared scenario input at {filename!r}. Use the normal E2E workflow.')
        for mode, scenarios in ((old_mode, before), (new_mode, after)):
            if mode == '000000':
                continue
            scenario = owner(path, scenarios)
            if scenario is None or mode not in ('100644', '100755'):
                raise ValueError(f'Targeted E2E cannot safely map {filename!r}. Use the normal E2E workflow.')
            affected.add(scenario)
    affected &= after
    requested = set(part.strip() for part in selectors.split(',')) if selectors else affected
    for scenario in sorted(requested):
        if not SELECTOR.fullmatch(scenario) or scenario not in after:
            raise ValueError(f'Unknown scenario selector: {scenario!r}.')
        if scenario not in affected:
            raise ValueError(f'Scenario {scenario!r} is unrelated to the PR diff.')
    if not requested:
        raise ValueError('The PR diff leaves no runnable scenarios. Use the normal E2E workflow.')
    return sorted(requested)


def assign(root, revision, scenarios, orgs):
    import yaml

    if not isinstance(orgs, list) or not orgs:
        raise ValueError('No E2E organizations configured for the target environment.')
    names = [org['org_name'] for org in orgs]
    if len(names) != len(set(names)) or any(not SELECTOR.fullmatch(name) or '/' in name for name in names):
        raise ValueError('E2E organization names must be unique and contain only letters, digits, hyphens or underscores.')
    groups = {}
    for scenario in scenarios:
        definition = yaml.safe_load(git(root, 'show', f'{revision}:{ROOT / scenario / "scenario.yaml"}'))
        settings = definition.get('test') or {}
        if settings.get('enabled') is False:
            raise ValueError(f'Scenario {scenario!r} is disabled in its definition.')
        org = (settings.get('assignedEnvironment') or '').strip() or names[0]
        if org not in names:
            raise ValueError(f'Scenario {scenario!r} needs E2E organization {org!r}, which is unavailable.')
        groups.setdefault(org, []).append(scenario)
    # Allow a full 55-minute test per scenario plus runner and artifact time.
    # Five scenarios keep each job below the six-hour hosted runner limit.
    batches = []
    for org, selected in groups.items():
        for start in range(0, len(selected), SCENARIOS_PER_JOB):
            batch = selected[start:start + SCENARIOS_PER_JOB]
            batches.append({'org': org, 'batch': start // SCENARIOS_PER_JOB + 1,
                            'timeout_minutes': 5 + (SCENARIO_TIMEOUT_MINUTES + 5) * len(batch),
                            'scenarios': batch})
    return batches


def run(scenarios, binary, artifacts, timeout):
    failed = False
    with (artifacts / 'results.md').open('w') as summary:
        summary.write('| Scenario | Result |\n| --- | --- |\n')
        for index, scenario in enumerate(scenarios, start=1):
            directory = artifacts / f"{index:03d}-{scenario.replace('/', '-')}"
            directory.mkdir(parents=True)
            log = directory / 'run.log'
            # The harness filter also accepts descendants. Match every part
            # of the Go subtest name through scenario.yaml to run only this one.
            subtest = ROOT / scenario / 'scenario.yaml'
            pattern = '^Test_Scenarios$/' + '/'.join(f'^{re.escape(part)}$' for part in subtest.parts)
            print(f'Running {scenario}', flush=True)
            with log.open('w') as output:
                process = subprocess.run([binary, '-test.v', '-test.run', pattern,
                                          '-test.count=1', '-test.timeout', timeout],
                                         env={**os.environ, 'KONGCTL_E2E_SCENARIO': scenario,
                                              'KONGCTL_E2E_ARTIFACTS_DIR': str(directory)},
                                         stdout=output, stderr=subprocess.STDOUT, check=False)
            events = list(terminal_events(log))
            status, path = events[0] if len(events) == 1 else ('', '')
            if path != f'{scenario}/scenario.yaml' or not status:
                result = 'Missing or unexpected result'
            elif status == 'SKIP' and process.returncode == 0:
                result = 'Skipped'
            elif status != 'PASS' or process.returncode != 0:
                result = 'Failed'
            else:
                result = 'Passed'
            print(f'{scenario}: {result}', flush=True)
            summary.write(f'| `{scenario}` | {result} |\n')
            summary.flush()
            failed |= result != 'Passed'
    return int(failed)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='command', required=True)
    plan = commands.add_parser('plan')
    plan.add_argument('--root', type=Path, required=True)
    plan.add_argument('--base', required=True)
    plan.add_argument('--head', required=True)
    execute = commands.add_parser('run')
    execute.add_argument('--artifacts', type=Path, required=True)
    execute.add_argument('--binary', required=True)
    execute.add_argument('--timeout', default=f'{SCENARIO_TIMEOUT_MINUTES}m')
    args = parser.parse_args()
    if args.command == 'plan':
        selected = select(args.root, args.base, args.head, os.environ['SCENARIO_SELECTORS'], head_ref='FETCH_HEAD')
        groups = assign(args.root, args.head, selected, json.loads(os.environ['E2E_ORGS']))
        print(json.dumps({'include': groups}, separators=(',', ':')))
        return 0
    args.artifacts.mkdir(parents=True, exist_ok=True)
    return run(json.loads(os.environ['SELECTED_SCENARIOS']), args.binary, args.artifacts, args.timeout)


if __name__ == '__main__':
    try:
        raise SystemExit(main())
    except (ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error)) from None
