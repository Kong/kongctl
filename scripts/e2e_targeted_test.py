from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from e2e_targeted import ROOT, assign, run, select


class SelectionTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.repo = Path(directory.name)
        self.git('init', '-q')
        self.git('config', 'user.email', 'test@example.com')
        self.git('config', 'user.name', 'E2E test')
        self.fixture('portal/edit/scenario.yaml')
        self.fixture('portal/edit/input.yaml')
        self.fixture('portal/edit/nested/scenario.yaml')
        self.fixture('portal/applications/scenario.yaml')
        self.fixture('org/users/plan/apply-workflow/scenario.yaml')
        self.base = self.commit()

    def git(self, *args):
        return subprocess.check_output(['git', '-C', str(self.repo), *args], text=True).strip()

    def commit(self):
        self.git('add', '-A')
        self.git('commit', '-qm', 'Test change')
        return self.git('rev-parse', 'HEAD')

    def fixture(self, path, value='steps: []\n'):
        file = self.repo / ROOT / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(value)

    def test_single_scenario_from_fixture(self):
        self.fixture('portal/edit/input.yaml', 'changed')
        self.assertEqual(select(self.repo, self.base, self.commit()), ['portal/edit'])

    def test_multiple_nested_scenarios_and_explicit_subset(self):
        self.fixture('portal/edit/nested/new fixture.yaml')
        self.fixture('portal/applications/scenario.yaml', 'changed')
        head = self.commit()
        self.assertEqual(select(self.repo, self.base, head), ['portal/applications', 'portal/edit/nested'])
        self.assertEqual(select(self.repo, self.base, head, 'portal/edit/nested, portal/edit/nested'),
                         ['portal/edit/nested'])

    def test_new_scenario(self):
        self.fixture('org/users/plan/new-workflow/scenario.yaml')
        self.fixture('org/users/plan/new-workflow/input.yaml')
        self.assertEqual(select(self.repo, self.base, self.commit()), ['org/users/plan/new-workflow'])

    def test_mixed_shared_changes_are_ineligible_even_with_explicit_selection(self):
        self.fixture('portal/edit/input.yaml', 'changed')
        self.fixture('portal/shared/input.yaml')
        (self.repo / 'main.go').touch()
        head = self.commit()
        with self.assertRaisesRegex(ValueError, 'main.go.*normal E2E'):
            select(self.repo, self.base, head, 'portal/edit')

    def test_rename_across_shared_boundary_is_ineligible(self):
        self.git('mv', str(ROOT / 'portal/edit/input.yaml'), 'shared.yaml')
        with self.assertRaisesRegex(ValueError, 'shared.yaml.*normal E2E'):
            select(self.repo, self.base, self.commit())

    def test_renamed_and_deleted_scenarios(self):
        self.git('mv', str(ROOT / 'portal/applications'), str(ROOT / 'portal/signup'))
        self.git('rm', '-r', str(ROOT / 'org/users/plan/apply-workflow'))
        head = self.commit()
        self.assertEqual(select(self.repo, self.base, head), ['portal/signup'])
        with self.assertRaisesRegex(ValueError, 'Unknown.*portal/applications'):
            select(self.repo, self.base, head, 'portal/applications')

    def test_removing_only_scenarios_is_ineligible(self):
        self.git('rm', '-r', str(ROOT / 'portal/edit'))
        with self.assertRaisesRegex(ValueError, 'no runnable scenarios'):
            select(self.repo, self.base, self.commit())

    def test_deleted_fixture_selects_its_surviving_owner(self):
        self.git('rm', str(ROOT / 'portal/edit/input.yaml'))
        self.assertEqual(select(self.repo, self.base, self.commit()), ['portal/edit'])

    def test_invalid_selectors(self):
        self.fixture('portal/edit/input.yaml', 'changed')
        head = self.commit()
        for invalid, message in [('portal/nope', 'Unknown'), ('../portal/edit', 'Unknown'),
                                 ('portal/edit,', 'Unknown'), ('portal/applications', 'unrelated')]:
            with self.subTest(invalid=invalid), self.assertRaisesRegex(ValueError, message):
                select(self.repo, self.base, head, invalid)

    def test_stale_checkout(self):
        self.fixture('portal/edit/input.yaml', 'changed')
        head = self.commit()
        self.fixture('portal/applications/scenario.yaml', 'changed')
        self.commit()
        with self.assertRaisesRegex(ValueError, 'Stale PR checkout'):
            select(self.repo, self.base, head)

    def test_diff_uses_merge_base_and_excludes_changes_on_base_only(self):
        self.fixture('portal/edit/input.yaml', 'changed')
        head = self.commit()
        self.git('checkout', '--detach', self.base)
        (self.repo / 'main.go').touch()
        new_base = self.commit()
        self.git('checkout', '--detach', head)
        self.assertEqual(select(self.repo, new_base, head), ['portal/edit'])

    def test_organization_assignment(self):
        self.fixture('portal/edit/scenario.yaml', 'test:\n  assignedEnvironment: pinned\n')
        scenarios = ['portal/edit', 'portal/applications']
        orgs = [{'org_name': 'first'}, {'org_name': 'pinned'}]
        self.assertEqual(assign(self.repo, scenarios, orgs),
                         [{'org': 'pinned', 'scenarios': ['portal/edit']},
                          {'org': 'first', 'scenarios': ['portal/applications']}])
        with self.assertRaisesRegex(ValueError, 'needs E2E organization'):
            assign(self.repo, scenarios, orgs[:1])


class ExecutionTests(unittest.TestCase):
    def test_attempts_each_selection_once_and_checks_terminal_results(self):
        with tempfile.TemporaryDirectory() as directory:
            artifacts = Path(directory)
            attempted = []

            def execute(args, env, stdout, **kwargs):
                scenario = env['KONGCTL_E2E_SCENARIO']
                self.assertIn('-test.count=1', args)
                self.assertEqual(args[3], rf'^Test_Scenarios$/^test$/^e2e$/^scenarios$/^{scenario}$/^scenario\.yaml$')
                attempted.append(scenario)
                if scenario != 'missing':
                    status = {'failed': 'FAIL', 'skipped': 'SKIP', 'passed': 'PASS'}[scenario]
                    stdout.write(f'    --- {status}: Test_Scenarios/{ROOT}/{scenario}/scenario.yaml (0.00s)\n')
                return subprocess.CompletedProcess(args, int(scenario == 'failed'))

            with patch('e2e_targeted.subprocess.run', side_effect=execute):
                selected = ['failed', 'skipped', 'missing', 'passed']
                self.assertEqual(run(selected, 'e2e.test', artifacts, '1m'), 1)
                self.assertEqual(attempted, selected)
                self.assertEqual((artifacts / 'results.md').read_text().splitlines()[2:], [
                    '| `failed` | Failed |',
                    '| `skipped` | Skipped |',
                    '| `missing` | Missing or unexpected result |',
                    '| `passed` | Passed |',
                ])


if __name__ == '__main__':
    unittest.main()
