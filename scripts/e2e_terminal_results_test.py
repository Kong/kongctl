"""Exercise the shared decoder through both CI shell and interrupted-rerun APIs."""
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

from e2e_resume import interrupted_results
from e2e_terminal_results import terminal_events

ROOT = Path(__file__).resolve().parents[1]


class TerminalResultsTests(unittest.TestCase):
    def test_live_and_interrupted_results_share_decoding(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            log = root / "run.log"
            log.write_text("\n".join([
                "--- PASS: Test_Scenarios/test/e2e/scenarios/a/scenario.yaml (1.00s)",
                "--- PASS: Test_Scenarios/scenarios/b/scenario.yaml (2.00s)",
                "--- FAIL: Test_Scenarios/scenarios/c/scenario.yaml (3.00s)",
                "--- SKIP: Test_Scenarios/d/scenario.yaml (0.00s)",
                "--- FAIL: Test_Scenarios/scenarios/a/scenario.yaml/attempt-1 (0.50s)",
                "--- PASS: Test_Scenarios/scenarios/a/scenario.yaml/attempt-2 (0.50s)",
                "=== RUN Test_Scenarios/scenarios/unstarted/scenario.yaml",
            ]))
            failure = root / "beta-failures/b/failure.json"
            failure.parent.mkdir(parents=True)
            failure.write_text(json.dumps({"scenario": "b/scenario.yaml", "maturity": "beta",
                                           "mode": "warn", "error": "advisory"}))
            groups = interrupted_results(root, {f"{p}/scenario.yaml" for p in "abcd"})
            script = r'''
source "$1"
e2e_extract_go_results "$2/run.log" PASS "$2/passed.raw"
e2e_extract_go_results "$2/run.log" FAIL "$2/failed"
e2e_extract_go_results "$2/run.log" SKIP "$2/skipped"
e2e_extract_beta_failures "$2" "$2/beta_failed"
e2e_subtract_results "$2/passed.raw" "$2/beta_failed" "$2/passed"
'''
            completed = subprocess.run(["bash", "-e", "-c", script, "bash",
                                        str(ROOT / "test/e2e/harness/ci/results.sh"), str(root)],
                                       capture_output=True, text=True)
            self.assertEqual(0, completed.returncode, completed.stderr)
            for category, paths in groups.items():
                self.assertEqual(sorted(paths), (root / category).read_text().splitlines())
            self.assertEqual(4, len(list(terminal_events(log))))
            for field in ("scenario", "error"):
                failure.write_text(json.dumps({"scenario": "b/scenario.yaml", "maturity": "beta",
                                               "mode": "warn", "error": "advisory", field: 123}))
                with self.assertRaisesRegex(ValueError, "invalid beta failure evidence"):
                    interrupted_results(root, {f"{p}/scenario.yaml" for p in "abcd"})
                completed = subprocess.run(["bash", "-e", "-c",
                                            'source "$1"; e2e_extract_beta_failures "$2" "$2/out"', "bash",
                                            str(ROOT / "test/e2e/harness/ci/results.sh"), str(root)],
                                           capture_output=True, text=True)
                self.assertNotEqual(0, completed.returncode)


if __name__ == "__main__":
    unittest.main()
