import sys
from pathlib import Path
import unittest

import yaml

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from workflow_security import ACTION, STEP, check_runners, harden


class WorkflowSecurityTests(unittest.TestCase):
    def test_multiple_jobs_and_reusable_caller(self):
        source = """# Keep this comment.
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: echo build
  mac:
    runs-on: macos-26
    steps:
      - run: echo mac
  caller:
    uses: ./.github/workflows/build.yaml
"""
        updated = harden(source)
        self.assertTrue(updated.startswith("# Keep this comment.\n"))
        jobs = yaml.safe_load(updated)["jobs"]
        for name in ("build", "mac"):
            self.assertEqual(jobs[name]["steps"][0], STEP)
            self.assertEqual(len(jobs[name]["steps"]), 2)
        self.assertNotIn("steps", jobs["caller"])
        self.assertEqual(harden(updated), updated)

    def test_repositions_updates_and_deduplicates(self):
        source = """jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      # Keep the setup comment.
      - run: echo setup
      - uses: step-security/harden-runner@old
        with:
          egress-policy: block
      # Keep the build comment.
      - run: |
          echo 'steps:'
          echo 'step-security/harden-runner@in-script'
      - uses: step-security/harden-runner@v2
"""
        updated = harden(source)
        steps = yaml.safe_load(updated)["jobs"]["build"]["steps"]
        self.assertEqual(steps[0], STEP)
        self.assertEqual(len(steps), 3)
        self.assertEqual(steps[1]["run"], "echo setup")
        self.assertIn("echo 'steps:'", steps[2]["run"])
        self.assertIn("# Keep the setup comment.", updated)
        self.assertIn("# Keep the build comment.", updated)
        self.assertEqual(harden(updated), updated)

    def test_rejects_conditional_or_allowed_to_fail_monitoring(self):
        for extra in ("if: false", "continue-on-error: true"):
            source = f"""jobs:
  build:
    steps:
      - uses: {ACTION}
        {extra}
        with:
          egress-policy: audit
      - run: echo build
"""
            updated = harden(source)
            self.assertEqual(yaml.safe_load(updated)["jobs"]["build"]["steps"][0], STEP)

    def test_rejects_unsupported_runners_including_matrices_and_containers(self):
        for config in (
            "runs-on: ubuntu-slim",
            "runs-on: ${{ matrix.os }}\n    strategy:\n      matrix:\n        os: [ubuntu-slim, ubuntu-latest]",
            "runs-on: ubuntu-latest\n    container: ubuntu:24.04",
        ):
            source = f"jobs:\n  build:\n    {config}\n    steps:\n      - run: echo build\n"
            self.assertTrue(check_runners(source))
        self.assertFalse(check_runners("jobs:\n  mac:\n    runs-on: macos-26\n    steps: []\n"))


if __name__ == "__main__":
    unittest.main()
