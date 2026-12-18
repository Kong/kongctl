import importlib.util
import json
from pathlib import Path
import tempfile
import unittest


ROOT = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("sdk_patches", ROOT / "apply.py")
patches = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(patches)


class PatchTests(unittest.TestCase):
    def setUp(self):
        self.manifest = json.loads((ROOT / "manifest.json").read_text())

    def patch_for(self, filename):
        return next(patch for patch in self.manifest["post_generation"] if patch["file"] == filename)

    def test_preserves_upstream_overlays_and_is_idempotent(self):
        workflow = (
            "speakeasyVersion: latest\nsources:\n    konnect:\n"
            "        overlays:\n            - location: ./upstream.yaml\n"
            "            - location: ./.speakeasy/overlays/update-portal-patch-defaults.yaml\n"
            "        registry:\n            location: example\n"
        )
        result = patches.configure_workflow(workflow, self.manifest)
        self.assertIn("location: ./upstream.yaml", result)
        self.assertNotIn("./.speakeasy/overlays/", result)
        for name in self.manifest["overlays"]:
            self.assertEqual(result.count("./kongctl-patches/overlays/" + name), 1)
        self.assertEqual(patches.configure_workflow(result, self.manifest), result)

    def test_preserves_multiline_speakeasy_overlay_entries(self):
        workflow = (
            "speakeasyVersion: latest\nsources:\n    konnect:\n"
            "        overlays:\n            -\n                location: ./upstream.yaml\n"
            "            -\n                location: ./kongctl-patches/overlays/update-portal-patch-defaults.yaml\n"
            "        registry:\n                location: registry\n"
        )
        result = patches.configure_workflow(workflow, self.manifest)
        self.assertIn("            -\n                location: ./upstream.yaml\n", result)
        for name in self.manifest["overlays"]:
            self.assertEqual(result.count("./kongctl-patches/overlays/" + name), 1)
        self.assertIn("        registry:\n                location: registry\n", result)
        self.assertEqual(patches.configure_workflow(result, self.manifest), result)

    def test_installs_overlays_in_upstream_workflow(self):
        result = patches.configure_workflow(
            "speakeasyVersion: latest\nsources:\n    konnect:\n        registry:\n"
            "targets:\n    go:\n        codeSamples:\n            registry:\n                location: samples\n",
            self.manifest,
        )
        self.assertIn("        overlays:\n", result)
        self.assertIn("            registry:\n                location: samples\n", result)

    def test_rejects_tag_drift_and_duplicate_fields(self):
        patch = self.patch_for("models/components/aigatewayauthstrategykeyauthresponse.go")
        with self.assertRaises(ValueError):
            patches.replace_tag("IdentityRealms has changed", patch)
        with self.assertRaises(ValueError):
            patches.replace_tag(patch["before"] * 2, patch)
        self.assertEqual(patches.replace_tag(patch["before"], patch), patch["after"])
        self.assertEqual(patches.replace_tag(patch["after"], patch), patch["after"])

    def test_additive_patch_is_repeatable_but_rejects_duplicates(self):
        patch = {"file": "model.go", "before": "field", "after": "field\nadditional"}
        self.assertEqual(patches.replace_tag("field", patch), "field\nadditional")
        self.assertEqual(patches.replace_tag("field\nadditional", patch), "field\nadditional")
        with self.assertRaises(ValueError):
            patches.replace_tag("field\nadditional\nfield", patch)

    def test_intelligent_balancer_patch_requires_removal_when_sdk_supports_it(self):
        filename = "models/components/aigatewaymodelbalancerconfigoutput.go"
        entries = [patch for patch in self.manifest["post_generation"] if patch["file"] == filename]
        decoder_patch = next(patch for patch in entries if "upstream_pattern" in patch)
        unpatched = "\n".join(patch["before"] for patch in entries)
        native_case = '\tcase "intelligent":\n\t\treturn decodeIntelligent(data)\n'
        with tempfile.TemporaryDirectory() as directory:
            sdk = Path(directory)
            target = sdk / filename
            target.parent.mkdir(parents=True)
            manifest = {"post_generation": entries}
            target.write_text(unpatched)
            patches.post_generate(sdk, manifest)
            patched = target.read_text()
            self.assertIn(decoder_patch["after"], patched)
            patches.post_generate(sdk, manifest)
            self.assertEqual(target.read_text(), patched)

            for source in (unpatched, patched):
                with self.subTest(already_patched=source == patched):
                    native = source.replace(decoder_patch["before"], decoder_patch["before"] + native_case)
                    target.write_text(native)
                    with self.assertRaisesRegex(ValueError, "native SDK support detected; remove the compatibility patch"):
                        patches.post_generate(sdk, manifest)
                    self.assertEqual(target.read_text(), native)

    def test_replacement_checks_an_explicit_match_count(self):
        patch = {"file": "model.go", "before": "field", "after": "patched", "count": 2}
        self.assertEqual(patches.replace_tag("field\nfield\nother", patch), "patched\npatched\nother")
        self.assertEqual(patches.replace_tag("patched\npatched\nother", patch), "patched\npatched\nother")
        for source in ["field", "field\nfield\nfield", "field\npatched"]:
            with self.assertRaises(ValueError):
                patches.replace_tag(source, patch)

    def test_optional_internal_field_preserves_absence_but_rejects_drift(self):
        patch = self.patch_for("models/components/createportal.go")
        public = 'type CreatePortal struct {\nName string `json:"name"`\n}\n'
        self.assertEqual(patches.replace_tag(public, patch), public)
        self.assertEqual(patches.replace_tag(patch["before"], patch), patch["after"])
        self.assertEqual(patches.replace_tag(patch["after"], patch), patch["after"])
        with self.assertRaises(ValueError):
            patches.replace_tag('CreateDefaultContent bool `json:"create_default_content"`', patch)
        with self.assertRaises(ValueError):
            patches.replace_tag(patch["before"] * 2, patch)

    def test_legacy_config_file_is_optional_but_present_files_are_checked(self):
        patch = self.patch_for("models/components/aigatewayauthstrategykeyauthresponse.go")
        with tempfile.TemporaryDirectory() as directory:
            sdk = Path(directory)
            patches.post_generate(sdk, {"post_generation": [patch]})
            required = dict(patch, optional_file=False)
            with self.assertRaises(FileNotFoundError):
                patches.post_generate(sdk, {"post_generation": [required]})
            target = sdk / patch["file"]
            target.parent.mkdir(parents=True)
            target.write_text("changed schema")
            with self.assertRaises(ValueError):
                patches.post_generate(sdk, {"post_generation": [patch]})
            target.write_text(patch["before"])
            patches.post_generate(sdk, {"post_generation": [patch]})
            self.assertEqual(target.read_text(), patch["after"])

    def test_generation_runs_typed_tests_only_after_post_generation_patch(self):
        original = "generate.sdk.speakeasy: speakeasy\ngenerate.sdk:\n\t$(MAKE) _generate.omitempty\n\tgo mod tidy\n"
        result = patches.configure_makefile(original, self.manifest)
        self.assertLess(result.index(patches.POST_GENERATE), result.index("\t$(MAKE) test.kongctl-patches"))
        self.assertLess(result.index("\t$(MAKE) test.kongctl-patches"), result.index("\tgo mod tidy"))
        self.assertIn("go test -count=1 -tags=kongctl_sdk_patched . ./models/components", result)
        previous = result.replace(" . ./models/components", " .")
        self.assertEqual(patches.configure_makefile(previous, self.manifest), result)
        self.assertEqual(patches.configure_makefile(result, self.manifest), result)

    def test_multiple_replacements_in_one_file_accumulate_and_fail_atomically(self):
        with tempfile.TemporaryDirectory() as directory:
            sdk = Path(directory)
            target = sdk / "request.go"
            target.write_text("first second")
            manifest = {"post_generation": [
                {"file": "request.go", "before": "first", "after": "FIRST"},
                {"file": "request.go", "before": "second", "after": "SECOND"},
            ]}
            patches.post_generate(sdk, manifest)
            self.assertEqual(target.read_text(), "FIRST SECOND")
            patches.post_generate(sdk, manifest)
            self.assertEqual(target.read_text(), "FIRST SECOND")
            target.write_text("first drift")
            with self.assertRaises(ValueError):
                patches.post_generate(sdk, manifest)
            self.assertEqual(target.read_text(), "first drift")

    def test_documentation_replacements_are_scoped_and_idempotent(self):
        for declaration in ["import (", "import("]:
            example = declaration + '\n\t"context"\n)\nExpiresAt: timestamp,\n'
            source = "## First\n" + example + "## Second\n" + example
            patch = {
                "file": "README.md", "section": "Second",
                "before": "ExpiresAt: timestamp,", "after": "ExpiresAt: nullable(timestamp),",
                "imports": ["example/nullable"],
            }
            result = patches.replace_doc_section(source, patch)
            self.assertEqual(result.split("## Second")[0], source.split("## Second")[0])
            self.assertEqual(result.count('"example/nullable"'), 1)
            self.assertIn("ExpiresAt: nullable(timestamp),", result)
            self.assertEqual(patches.replace_doc_section(result, patch), result)

    def test_documentation_drift_does_not_partially_write_models(self):
        with tempfile.TemporaryDirectory() as directory:
            sdk = Path(directory)
            model, document = sdk / "request.go", sdk / "README.md"
            model.write_text("before")
            document.write_text("## Changed\nexample\n")
            manifest = {
                "post_generation": [{"file": "request.go", "before": "before", "after": "after"}],
                "post_generation_doc_sections": [{
                    "file": "README.md", "section": "Expected", "before": "example",
                    "after": "updated", "imports": [], "optional_file": True,
                }],
            }
            with self.assertRaises(ValueError):
                patches.post_generate(sdk, manifest)
            self.assertEqual(model.read_text(), "before")
            self.assertEqual(document.read_text(), "## Changed\nexample\n")
            document.unlink()
            patches.post_generate(sdk, manifest)
            self.assertEqual(model.read_text(), "after")


if __name__ == "__main__":
    unittest.main()
