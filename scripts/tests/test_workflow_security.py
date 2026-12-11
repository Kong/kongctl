import sys
from contextlib import redirect_stderr, redirect_stdout
from hashlib import sha256
from io import StringIO
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import yaml

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import workflow_security
from workflow_security import ACTION, STEP, VERSION, check_runners, harden, split_frontmatter, step_block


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
          egress-policy: audit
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
            "runs-on: [self-hosted]",
            "runs-on: ${{ needs.config.outputs.runner }}",
            "runs-on: ${{ matrix.os }}\n    strategy:\n      matrix: ${{ fromJSON(inputs.matrix) }}",
            "runs-on: ${{ matrix.os }}\n    strategy:\n      matrix:\n        include: [{os: self-hosted}]",
            "runs-on: ${{ matrix.os }}\n    strategy:\n      matrix:\n        arch: [x64]",
        ):
            source = f"jobs:\n  build:\n    {config}\n    steps:\n      - run: echo build\n"
            self.assertTrue(check_runners(source))
        self.assertFalse(check_runners("jobs:\n  mac:\n    runs-on: macos-26\n    steps: []\n"))

    def test_static_runner_matrix_lists_and_include(self):
        for matrix in (
            "os: [ubuntu-latest, macos-15]",
            "include: [{os: macos-15}, {os: macos-15-intel}]",
            "os: [ubuntu-latest]\n        include: [{os: macos-26}]",
        ):
            source = f"""jobs:
  build:
    runs-on: ${{{{ matrix.os }}}}
    strategy:
      matrix:
        {matrix}
    steps:
      - run: echo build
"""
            self.assertFalse(check_runners(source))

    def test_block_scalar_removal_preserves_following_step(self):
        for style in ("|", ">", "|-", ">-", "|+", ">+"):
            for separator in ("", "\n", "      # Preserve the following step.\n"):
                with self.subTest(style=style, separator=separator):
                    source = f"""jobs:
  build:
    steps:
      - uses: step-security/harden-runner@old
        with:
          allowed-endpoints: {style}
            a.com:443
{separator}      - run: echo keepme
"""
                    updated = harden(source)
                    self.assertEqual(yaml.safe_load(updated)["jobs"]["build"]["steps"],
                                     [STEP, {"run": "echo keepme"}])
                    if separator.strip():
                        self.assertIn(separator, updated)
                    self.assertEqual(harden(updated), updated)

    def test_step_rendering_uses_policy_definition(self):
        block = step_block("      ")
        self.assertEqual(yaml.safe_load(block), [STEP])
        self.assertIn(f"uses: {ACTION} # {VERSION}\n", block)

    def test_refuses_to_downgrade_block_policy(self):
        source = f"""jobs:
  build:
    steps:
      - uses: {ACTION}
        with:
          egress-policy: block
          allowed-endpoints: |
            a.com:443
      - run: echo keepme
"""
        with self.assertRaisesRegex(ValueError, "refusing to replace a block policy"):
            harden(source)

    def test_frontmatter_uses_delimiter_lines(self):
        original = '---\nname: "build---test"\njobs: {}\n---\n# Prompt\n'
        prefix, source, suffix = split_frontmatter(original)
        self.assertEqual(yaml.safe_load(source)["name"], "build---test")
        self.assertEqual(prefix + source + suffix, original)
        for malformed in ("# README\n", "---\nname: build\n"):
            with self.assertRaises(ValueError):
                split_frontmatter(malformed)

    def test_malformed_files_report_errors_and_continue_without_writing(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            workflows = root / ".github/workflows"
            workflows.mkdir(parents=True)
            malformed = {
                "a-readme.md": "# README\n",
                "b-empty.yml": "",
                "c-list.yml": "- item\n",
                "d-jobs.yml": "jobs: [item]\n",
                "e-syntax.yml": "jobs: [\n",
            }
            for name, source in malformed.items():
                (workflows / name).write_text(source)
            valid = workflows / "z-valid.yml"
            valid.write_text("jobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo keepme\n")
            stderr = StringIO()
            with patch.object(workflow_security, "ROOT", root), patch.object(sys, "argv", ["check", "--write"]):
                with redirect_stderr(stderr), redirect_stdout(StringIO()):
                    self.assertEqual(workflow_security.main(), 1)
            self.assertNotIn("Traceback", stderr.getvalue())
            for name, source in malformed.items():
                self.assertIn(name, stderr.getvalue())
                self.assertEqual((workflows / name).read_text(), source)
            self.assertEqual(yaml.safe_load(valid.read_text())["jobs"]["build"]["steps"][0], STEP)

    def test_main_scheduler_retains_contents_write_for_durable_state(self):
        path = workflow_security.ROOT / ".github/workflows/e2e-main-debounce.yaml"
        workflow = yaml.safe_load(path.read_text())
        permissions = workflow["jobs"]["dispatch"]["permissions"]
        self.assertEqual(
            permissions.get("contents"),
            "write",
            "scripts/e2e-main.cjs persists state to automation/e2e-main-state",
        )

    def test_compile_hardens_sources_before_hashing_and_generated_jobs_afterwards(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            workflows = root / ".github/workflows"
            workflows.mkdir(parents=True)
            (root / "scripts").mkdir()
            shutil.copy(Path(workflow_security.__file__), root / "scripts/workflow_security.py")
            source = workflows / "build.md"
            source.write_text(
                "---\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n"
                "      - run: echo keepme\n---\nPrompt\n"
            )
            compiler = root / "compiler.py"
            compiler.write_text('''from pathlib import Path
from hashlib import sha256
source = Path(".github/workflows/build.md")
Path(".github/workflows/build.lock.yml").write_text(
    "# source-hash: " + sha256(source.read_bytes()).hexdigest() + "\\n" +
    "jobs:\\n  generated:\\n    runs-on: ubuntu-latest\\n    steps:\\n      - run: echo generated\\n")
''')
            command = ["make", "-f", str(workflow_security.ROOT / "Makefile"), "compile-gh-aw",
                       f"GH_AW={sys.executable} {compiler}"]
            for _ in range(2):
                result = subprocess.run(command, cwd=root, text=True, capture_output=True)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                lock = (workflows / "build.lock.yml").read_text()
                self.assertIn(f"# source-hash: {sha256(source.read_bytes()).hexdigest()}\n", lock)
                frontmatter = yaml.safe_load(split_frontmatter(source.read_text())[1])
                self.assertEqual(frontmatter["jobs"]["build"]["steps"][0], STEP)
                self.assertEqual(yaml.safe_load(lock)["jobs"]["generated"]["steps"][0], STEP)


if __name__ == "__main__":
    unittest.main()
