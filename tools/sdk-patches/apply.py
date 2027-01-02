#!/usr/bin/env python3
"""Install kongctl's SDK patch bundle and apply its post-generation fixes."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys


BUNDLE = Path(__file__).resolve().parent
SNAPSHOT = "kongctl-patches"
POST_GENERATE = f"\tpython3 {SNAPSHOT}/apply.py post-generate .\n"


def configure_workflow(text, manifest):
    """Preserve upstream overlays while replacing this bundle's entries."""
    names = set(manifest["overlays"])
    section = re.search(r"^        overlays:\n(?:(?: {12,}.*|[ \t]*)\n)*", text, re.M)
    entries = []
    if section:
        blocks = re.findall(r"^            -[^\n]*\n(?: {13,}.*\n)*", section.group(), re.M)
        for block in blocks:
            match = re.search(r"^\s*(?:-\s+)?location:\s*(.+?)\s*$", block, re.M)
            if not match:
                raise ValueError("expected a location in each SDK overlay entry")
            location = match.group(1).strip("\"'")
            if location.startswith(f"./{SNAPSHOT}/overlays/"):
                continue
            if location.startswith("./.speakeasy/overlays/") and Path(location).name in names:
                continue
            entries.append(block)
    entries.extend(f"            - location: ./{SNAPSHOT}/overlays/{name}\n" for name in manifest["overlays"])
    replacement = "        overlays:\n" + "".join(entries)
    if section:
        text = text[:section.start()] + replacement + text[section.end():]
    else:
        text, count = re.subn(r"^        registry:\n", replacement + "        registry:\n", text, flags=re.M)
        if count != 1:
            raise ValueError("expected one Konnect registry block in workflow.yaml")
    text, count = re.subn(r"^speakeasyVersion: .*", "speakeasyVersion: " + manifest["speakeasy_version"], text, flags=re.M)
    if count != 1:
        raise ValueError("expected one Speakeasy version in workflow.yaml")
    return text


def replace_tag(text, patch):
    before, after = patch["before"], patch["after"]
    count = patch.get("count", 1)
    optional_field = patch.get("optional_field")
    if optional_field and not re.search(r"^\s*" + re.escape(optional_field) + r"\s", text, re.M):
        return text
    upstream_pattern = patch.get("upstream_pattern")
    # Ignore our own replacement when checking for native support on a rerun.
    if upstream_pattern and re.search(upstream_pattern, text.replace(after, ""), re.M):
        raise ValueError(
            f"{patch['file']}: native SDK support detected; remove the compatibility patch "
            "and run the CLI regression test against the native SDK"
        )
    if text.count(before) == count and after not in text:
        return text.replace(before, after, count)
    if text.count(after) == count and before not in text.replace(after, ""):
        return text
    raise ValueError(f"{patch['file']}: expected exactly {count} original or patched occurrences; SDK schema may have changed")


def post_generate(sdk, manifest):
    replacements = {}
    for patch in manifest["post_generation"]:
        path = sdk / patch["file"]
        if patch.get("optional_file") and not path.exists():
            continue
        text = replacements[path] if path in replacements else path.read_text()
        replacements[path] = replace_tag(text, patch)
    for patch in manifest.get("post_generation_doc_sections", []):
        path = sdk / patch["file"]
        if patch.get("optional_file") and not path.exists():
            continue
        text = replacements[path] if path in replacements else path.read_text()
        replacements[path] = replace_doc_section(text, patch)
    for path, text in replacements.items():
        path.write_text(text)


def replace_doc_section(text, patch):
    pattern = r"^## " + re.escape(patch["section"]) + r"\n.*?(?=^## |\Z)"
    matches = list(re.finditer(pattern, text, re.M | re.S))
    if len(matches) != 1:
        raise ValueError(f"{patch['file']}: expected one documentation section {patch['section']}")
    section = matches[0]
    updated = replace_tag(section.group(), patch)
    imports = list(re.finditer(r"^import[ \t]*\(\n.*?^\)", updated, re.M | re.S))
    if len(imports) != 1:
        raise ValueError(f"{patch['file']}: expected one Go example import block in {patch['section']}")
    block = imports[0]
    new_imports = block.group()
    for name in patch["imports"]:
        if f'"{name}"' not in new_imports:
            new_imports = re.sub(r"^import[ \t]*\(\n", f'import (\n\t"{name}"\n', new_imports, count=1)
    updated = updated[:block.start()] + new_imports + updated[block.end():]
    return text[:section.start()] + updated + text[section.end():]


def configure_makefile(text, manifest):
    anchor = "\t$(MAKE) _generate.omitempty\n"
    if text.count(anchor) != 1:
        raise ValueError("expected one upstream post-generation hook in SDK Makefile")
    if POST_GENERATE not in text:
        text = text.replace(anchor, anchor + POST_GENERATE, 1)
    generation = r"^generate\.sdk\.speakeasy: speakeasy(?: validate\.kongctl-overlays)?$"
    text, count = re.subn(generation, "generate.sdk.speakeasy: speakeasy validate.kongctl-overlays", text, flags=re.M)
    if count != 1:
        raise ValueError("expected one Speakeasy generation target in SDK Makefile")
    if ".PHONY: validate.kongctl-overlays\n" not in text:
        text += (
            "\n.PHONY: validate.kongctl-overlays\nvalidate.kongctl-overlays:\n"
            "\t@for overlay in $(sort $(wildcard kongctl-patches/overlays/*.yaml)); do \\\n"
            "\t\tspeakeasy overlay validate --overlay $$overlay; \\\n"
            "\t\tspeakeasy overlay apply --strict --schema $(OPENAPI_FILE) --overlay $$overlay --out /dev/null; \\\n"
            "\tdone\n"
        )
    else:
        text = text.replace("$(wildcard .speakeasy/overlays/*.yaml)", "$(wildcard kongctl-patches/overlays/*.yaml)")
    if manifest.get("tests"):
        text = text.replace(
            "go test -count=1 -tags=kongctl_sdk_patched .\n",
            "go test -count=1 -tags=kongctl_sdk_patched . ./models/components\n",
        )
        test_hook = "\t$(MAKE) test.kongctl-patches\n"
        if test_hook not in text:
            text = text.replace(POST_GENERATE, POST_GENERATE + test_hook, 1)
        if ".PHONY: test.kongctl-patches\n" not in text:
            text += (
                "\n.PHONY: test.kongctl-patches\ntest.kongctl-patches:\n"
                "\tCGO_ENABLED=0 go test -count=1 -tags=kongctl_sdk_patched . ./models/components\n"
            )
    return text


def prepare(sdk, manifest):
    if sdk == BUNDLE or BUNDLE.is_relative_to(sdk):
        raise ValueError("prepare must run from the kongctl source bundle, targeting a separate SDK checkout")
    revision = subprocess.check_output(["git", "-C", str(BUNDLE), "rev-parse", "HEAD"], text=True).strip()
    status = subprocess.check_output(["git", "-C", str(BUNDLE), "status", "--porcelain", "--", "."], text=True)
    if status:
        raise ValueError("commit the SDK patch bundle in kongctl before preparing an SDK snapshot")
    workflow = sdk / ".speakeasy/workflow.yaml"
    workflow_text = configure_workflow(workflow.read_text(), manifest)
    makefile = sdk / "Makefile"
    make_text = configure_makefile(makefile.read_text(), manifest)
    mise = sdk / ".mise/config.toml"
    mise_text, count = re.subn(r'^version = "[^"]+"$', f'version = "{manifest["speakeasy_version"]}"', mise.read_text(), flags=re.M)
    if count != 1:
        raise ValueError("expected one pinned Speakeasy tool in .mise/config.toml")

    files = ["apply.py", "manifest.json", "README.md"]
    files += ["overlays/" + name for name in manifest["overlays"]]
    files += list(manifest["tests"])
    hashes = {}
    for name in files:
        source, target = BUNDLE / name, sdk / SNAPSHOT / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, target)
        hashes[name] = hashlib.sha256(source.read_bytes()).hexdigest()
    provenance = {"repository": "Kong/kongctl", "commit": revision, "path": "tools/sdk-patches", "sha256": hashes}
    (sdk / SNAPSHOT / "provenance.json").write_text(json.dumps(provenance, indent=2) + "\n")
    for source, target in manifest["tests"].items():
        shutil.copyfile(BUNDLE / source, sdk / target)
    # Remove the previous kongctl-owned copies after installing the snapshot.
    for name in manifest["overlays"]:
        (sdk / ".speakeasy/overlays" / name).unlink(missing_ok=True)
    workflow.write_text(workflow_text)
    makefile.write_text(make_text)
    mise.write_text(mise_text)
    print(f"Prepared SDK patch snapshot from Kong/kongctl@{revision}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["prepare", "post-generate"])
    parser.add_argument("sdk", type=Path, help="SDK checkout directory")
    args = parser.parse_args()
    manifest = json.loads((BUNDLE / "manifest.json").read_text())
    try:
        if args.command == "prepare":
            prepare(args.sdk.resolve(), manifest)
        else:
            post_generate(args.sdk.resolve(), manifest)
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        print(f"SDK patch failed: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
