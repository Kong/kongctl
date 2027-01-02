"""Native reruns retain only compatible terminal results and verify the union."""
import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import e2e_resume as resume


class ResumeTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.current = self.root / "current"
        self.previous = self.root / "previous"
        self.current.mkdir()
        self.previous.mkdir()
        self.routing = self.root / "routing.json"
        self.routing.write_text('{"live": ["a/scenario.yaml", "b/scenario.yaml", "c/scenario.yaml"]}')
        self.env = {key: key for key in resume.CONTEXT_ENV}
        self.env.update(GITHUB_RUN_ID="99", GITHUB_RUN_ATTEMPT="2", KONGCTL_E2E_MATRIX_ORG="org")
        self.paths = [name + "/scenario.yaml" for name in "abc"]
        (self.current / "assigned-scenarios.txt").write_text("shard_index=0\nshard_total=2\n\n" +
                                                            "\n".join(self.paths) + "\n")
        (self.current / "scenario-allocation.json").write_text('{"allocation_id": "weighted:123"}')

    def prior(self, attempt=1, groups=None, exit_code=1):
        root = self.previous / f"e2e-artifacts-99-{attempt}-org" / "capture"
        root.mkdir(parents=True)
        for name in ("assigned-scenarios.txt", "scenario-allocation.json"):
            (root / name).write_bytes((self.current / name).read_bytes())
        resume.write(root / "resume-context.json", resume.context(self.current, self.routing, self.env))
        groups = groups or {"passed": [self.paths[0]], "failed": [self.paths[1]]}
        text = f"run_attempt={attempt}\norg_name=org\nexit_code={exit_code}\n"
        text += "".join(f"{key}_count={len(groups.get(key, []))}\n" for key in resume.CATEGORIES)
        text += f"observed_count={sum(map(len, groups.values()))}\n"
        text += "".join(f"\n[{key}]\n" + "".join(p + "\n" for p in groups.get(key, []))
                        for key in resume.CATEGORIES)
        (root / "scenario-results.txt").write_text(text)
        return root

    def prepare(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            resume.prepare(self.current, self.previous, self.routing, self.env)
        self.last_output = output.getvalue()
        return json.loads((self.current / "retained-results.json").read_text())

    def test_optional_endpoint_overrides_allow_initial_and_native_attempts(self):
        for key in ("KONGCTL_E2E_KONNECT_BASE_URL", "KONGCTL_E2E_KONNECT_BASE_AUTH_URL"):
            self.env.pop(key)
        self.env["KONGCTL_E2E_KONNECT_ENV"] = "tech"
        self.env["GITHUB_RUN_ATTEMPT"] = "1"
        self.assertEqual({}, self.prepare())
        self.assertTrue((self.current / "resume-context.json").exists())
        self.prior()
        self.env["GITHUB_RUN_ATTEMPT"] = "2"
        self.assertEqual([self.paths[0]], list(self.prepare()))

    def test_unusable_current_identity_assignment_or_routing_falls_back(self):
        self.prior()
        for key in (*resume.REQUIRED_CONTEXT_ENV, "GITHUB_RUN_ATTEMPT"):
            with self.subTest(key=key):
                saved = self.env.pop(key)
                self.assertEqual({}, self.prepare())
                self.assertIn("[current shard identity and allocation]", self.last_output)
                self.env[key] = saved
        self.env["GITHUB_RUN_ATTEMPT"] = "not-numeric"
        self.assertEqual({}, self.prepare())
        self.env["GITHUB_RUN_ATTEMPT"] = "2"
        for path in (self.routing, self.current / "assigned-scenarios.txt"):
            saved = path.read_bytes()
            path.unlink()
            self.assertEqual({}, self.prepare())
            self.assertIn("FileNotFoundError", self.last_output)
            path.write_bytes(saved)

    def test_fallback_diagnostics_identify_artifact_and_validation(self):
        prior = self.prior()
        context = json.loads((prior / "resume-context.json").read_text())
        context["routing"] = "different"
        resume.write(prior / "resume-context.json", context)
        self.assertEqual({}, self.prepare())
        self.assertIn(str(prior), self.last_output)
        self.assertIn("prior context mismatch: routing", self.last_output)
        with patch.object(resume, "read_prior_attempt", side_effect=RuntimeError("unexpected bug")):
            with self.assertRaisesRegex(RuntimeError, "unexpected bug"):
                self.prepare()

    def test_early_failfast_keeps_pass_and_runs_failure_and_unstarted(self):
        self.prior()
        self.assertEqual({self.paths[0]: {"category": "passed", "source_attempt": 1}}, self.prepare())
        files = [self.root / key for key in resume.CATEGORIES]
        for key, path in zip(resume.CATEGORIES, files):
            path.write_text("\n".join(self.paths[1:]) + "\n" if key == "passed" else "")
        resume.merge(self.current, files, 0)
        self.assertEqual(self.paths, files[0].read_text().splitlines())

    def test_single_download_without_artifact_name_retains_terminal_results(self):
        prior = self.prior(groups={"passed": self.paths[:1], "skipped": self.paths[1:2]})
        # download-artifact v8 extracts a sole pattern match directly into its
        # destination, without the artifact-name directory used for many matches.
        flattened = self.previous / "capture"
        prior.rename(flattened)
        prior.parent.rmdir()
        self.assertEqual({
            self.paths[0]: {"category": "passed", "source_attempt": 1},
            self.paths[1]: {"category": "skipped", "source_attempt": 1},
        }, self.prepare())

    def test_flattened_cancelled_attempt_uses_stored_attempt_identity(self):
        prior = self.prior()
        stored = json.loads((prior / "resume-context.json").read_text())
        stored["run_attempt"] = 1
        resume.write(prior / "resume-context.json", stored)
        (prior / "scenario-results.txt").unlink()
        (prior / "run.log").write_text(
            "    --- PASS: Test_Scenarios/scenarios/a/scenario.yaml (2.00s)\n")
        flattened = self.previous / "capture"
        prior.rename(flattened)
        prior.parent.rmdir()
        self.assertEqual({self.paths[0]: {"category": "passed", "source_attempt": 1}}, self.prepare())
        # Legacy interrupted evidence without either attempt source stays unsafe.
        stored.pop("run_attempt")
        resume.write(flattened / "resume-context.json", stored)
        self.assertEqual({}, self.prepare())

    def test_stored_attempt_must_agree_with_artifact_and_results(self):
        prior = self.prior()
        stored = json.loads((prior / "resume-context.json").read_text())
        for value in (True, "1", 0, 2, 3):
            with self.subTest(attempt=value):
                stored["run_attempt"] = value
                resume.write(prior / "resume-context.json", stored)
                self.assertEqual({}, self.prepare())

    def test_prepare_records_current_attempt_without_changing_compatibility(self):
        self.prepare()
        stored = json.loads((self.current / "resume-context.json").read_text())
        self.assertEqual(2, stored["run_attempt"])

    def test_interrupted_attempt_retains_only_terminal_paths(self):
        self.prior(groups={"passed": [self.paths[0]]}, exit_code=137)
        self.assertEqual([self.paths[0]], list(self.prepare()))

    def test_cancelled_step_can_use_raw_terminal_events(self):
        prior = self.prior()
        (prior / "scenario-results.txt").unlink()
        (prior / "run.log").write_text(
            "    --- PASS: Test_Scenarios/scenarios/a/scenario.yaml (2.00s)\n"
            "    --- PASS: Test_Scenarios/scenarios/b/scenario.yaml/attempt-1 (1.00s)\n"
            "=== RUN Test_Scenarios/scenarios/c/scenario.yaml\n")
        self.assertEqual([self.paths[0]], list(self.prepare()))

    def test_skips_and_beta_policy_are_preserved(self):
        self.prior(groups={"skipped": [self.paths[0]], "beta_failed": [self.paths[1]]})
        retained = self.prepare()
        self.assertEqual("skipped", retained[self.paths[0]]["category"])
        self.assertEqual("beta_failed", retained[self.paths[1]]["category"])
        self.env["KONGCTL_E2E_BETA_MODE"] = "fail"
        self.assertEqual({}, self.prepare())

    def test_multiple_attempts_merge_numerically_and_new_failure_supersedes_pass(self):
        self.env["GITHUB_RUN_ATTEMPT"] = "11"
        self.prior(1)
        self.prior(2, {"passed": self.paths[:2]})
        self.prior(10, {"failed": [self.paths[1]], "passed": [self.paths[2]]})
        retained = self.prepare()
        self.assertEqual({self.paths[0], self.paths[2]}, set(retained))
        self.assertEqual(10, retained[self.paths[2]]["source_attempt"])

    def test_original_source_attempt_survives_effective_result_reuse(self):
        self.env["GITHUB_RUN_ATTEMPT"] = "3"
        self.prior(1)
        prior = self.prior(2, {"passed": self.paths[:2]})
        resume.write(prior / "retained-results.json", {
            self.paths[0]: {"category": "passed", "source_attempt": 1}})
        retained = self.prepare()
        self.assertEqual(1, retained[self.paths[0]]["source_attempt"])
        self.assertEqual(2, retained[self.paths[1]]["source_attempt"])
        resume.write(prior / "retained-results.json", [])
        self.assertEqual({}, self.prepare())

    def test_missing_artifacts_use_full_assignment(self):
        self.assertEqual({}, self.prepare())
        prior = self.prior()
        (prior / "scenario-results.txt").unlink()
        self.assertEqual({}, self.prepare())

    def test_incompatible_identity_routing_allocation_assignment_fallback(self):
        prior = self.prior()
        original = (prior / "resume-context.json").read_text()
        for key in resume.CONTEXT_ENV:
            with self.subTest(key=key):
                record = json.loads(original)
                record["environment"][key] = "different"
                resume.write(prior / "resume-context.json", record)
                self.assertEqual({}, self.prepare())
        for key in ("files", "routing", "excluded", "schema_version"):
            with self.subTest(key=key):
                record = json.loads(original)
                record[key] = "different"
                resume.write(prior / "resume-context.json", record)
                self.assertEqual({}, self.prepare())

    def test_artifact_identity_and_real_assignment_must_match(self):
        prior = self.prior()
        result = prior / "scenario-results.txt"
        original = result.read_text()
        for before, after in [("run_attempt=1", "run_attempt=2"), ("org_name=org", "org_name=other")]:
            result.write_text(original.replace(before, after))
            self.assertEqual({}, self.prepare())
        result.write_text(original)
        (prior / "assigned-scenarios.txt").write_text("different assignment")
        self.assertEqual({}, self.prepare())

    def test_interrupted_beta_pass_wrapper_stays_advisory(self):
        prior = self.prior()
        (prior / "scenario-results.txt").unlink()
        (prior / "run.log").write_text("    --- PASS: Test_Scenarios/scenarios/a/scenario.yaml (1.00s)\n")
        beta = prior / "beta-failures" / "a"
        beta.mkdir(parents=True)
        resume.write(beta / "failure.json", {"scenario": self.paths[0], "maturity": "beta",
                                             "mode": "warn", "error": "original failure"})
        self.assertEqual("beta_failed", self.prepare()[self.paths[0]]["category"])

    def test_missing_identity_and_bad_counts_cannot_be_reused(self):
        prior = self.prior()
        results = prior / "scenario-results.txt"
        results.write_text(results.read_text().replace("passed_count=1", "passed_count=2"))
        self.assertEqual({}, self.prepare())
        (prior / "resume-context.json").unlink()
        self.assertEqual({}, self.prepare())

    def test_success_requires_exact_union_and_no_duplicates(self):
        self.prior()
        self.prepare()
        files = [self.root / key for key in resume.CATEGORIES]
        for path in files:
            path.write_text("")
        with self.assertRaisesRegex(ValueError, "coverage"):
            resume.merge(self.current, files, 0)
        files[0].write_text(self.paths[0] + "\n")
        with self.assertRaisesRegex(ValueError, "overlap"):
            resume.merge(self.current, files, 1)

    def test_cli_accepts_category_files_after_options(self):
        self.prepare()
        files = [self.root / key for key in resume.CATEGORIES]
        for path in files:
            path.write_text("")
        result = subprocess.run([sys.executable, str(Path(resume.__file__)), "merge", "--root",
                                 str(self.current), "--exit-code", "1", *map(str, files)],
                                capture_output=True, text=True)
        self.assertEqual(0, result.returncode, result.stderr)


if __name__ == "__main__":
    unittest.main()
