#!/usr/bin/env python3
"""Explicit record/replay of unchanged Konnect E2E scenarios.

No production code depends on this module. The HTTP engine is resource-independent;
PR eligibility is an explicit reviewed subset in test/e2e/replay-scenarios.json.
"""

from __future__ import annotations

import argparse
import hashlib
import http.client
import http.server
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
import time
from urllib.parse import parse_qsl, unquote, urlsplit


ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(Path(__file__).resolve().parent))
from e2e_replay_users import (EMAIL, USER_SCENARIOS, SYNTHETIC_EMAIL, UserIdentities,
                              check_user_profiles, recording_inputs, recording_org, replay_inputs)
# CI installs the pinned parser here before entering network isolation. Local
# users can install the same requirements in their active Python environment.
sys.path.insert(0, str(ROOT / ".e2e-artifacts/replay-python"))
SCENARIO = "control-plane/get"
RESET_SCENARIOS = {"dump/organization-teams", "dump/portal-owned"}
SCENARIOS = (
    "control-plane/apply", "control-plane/delete-groups", "control-plane/get",
    "control-plane/groups", "control-plane/plan/apply-workflow",
    "control-plane/sync", "control-plane/sync-groups", "event-gateway/consume-policy", "portal/api_docs_with_children",
    "portal/customization", "portal/email-templates", "portal/ip-allow-list", "portal/pages", "portal/sync",
    "portal/teams", "portal/visibility",
    *USER_SCENARIOS, "dump/portal-owned",
)
HOSTS = {"us.api.konghq.com": "regional", "global.api.konghq.com": "global"}
DUMMY_PAT = "replay-dummy"
LIMIT = 8 * 1024 * 1024
# Below the CLI request deadline; a missing dependency must still fail replay.
DEPENDENCY_WAIT_SECONDS = 5.0
RECORDING_POST_INTERVAL_SECONDS = 1.0
UUID = re.compile(r"\b[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}\b")
SENSITIVE_KEY = re.compile(r"password|secret|token|authorization|cookie|private.?key", re.I)
SENSITIVE_VALUE = re.compile(r"kpat_|spat_|Bearer\s|-----BEGIN|[\w.+-]+@[\w.-]+\.[a-z]{2,}", re.I)
KONG_HOST = re.compile(r"\b(?:[a-z0-9-]+\.)*konghq\.com\b", re.I)
GENERATED_HOST = re.compile(r"\b(?:[a-z0-9-]+\.)+([a-z0-9-]+)\.(cp|tp)\.konghq\.com\b", re.I)
CONTENT_TYPES = {None, "application/json", "application/problem+json"}


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False)


def parse_json(data):
    def reject_constant(_):
        raise ValueError("non-finite JSON number")

    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError("duplicate JSON key")
            result[key] = value
        return result

    return json.loads(data, object_pairs_hook=unique, parse_constant=reject_constant)


def scenario_digest(directory):
    """Hash names and bytes, including additions/deletions; never follow symlinks."""
    digest = hashlib.sha256()
    for path in sorted(directory.rglob("*")):
        relative = path.relative_to(directory)
        if relative.parts[0] == "replay":
            continue
        if path.is_symlink():
            raise ValueError("symlinked scenario inputs are not replay-supported")
        if path.is_file():
            name, data = relative.as_posix().encode(), path.read_bytes()
            digest.update(len(name).to_bytes(8, "big") + name)
            digest.update(len(data).to_bytes(8, "big") + data)
    return "sha256:" + digest.hexdigest()


def load_cassette(path):
    """Expand optional hash-addressed chunks before normal cassette validation."""
    cassette = parse_json(path.read_bytes())
    if not isinstance(cassette, dict) or "interaction_chunks" not in cassette:
        return cassette
    chunks = cassette.pop("interaction_chunks")
    if (cassette.get("schema_version") != 2 or "interactions" in cassette
            or not isinstance(chunks, list) or not 0 < len(chunks) <= 100):
        raise ValueError("invalid cassette interaction chunks")
    directory = path.parent / "interactions"
    if directory.is_symlink():
        raise ValueError("symlinked cassette chunks are unsupported")
    interactions = []
    for digest in chunks:
        if not isinstance(digest, str) or not re.fullmatch(r"[a-f0-9]{64}", digest):
            raise ValueError("invalid cassette chunk digest")
        chunk = directory / (digest + ".json")
        if chunk.is_symlink() or chunk.stat().st_size > 400000:
            raise ValueError("symlinked or oversized cassette chunk")
        data = chunk.read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError("cassette chunk digest mismatch")
        items = parse_json(data)
        if not isinstance(items, list) or not items:
            raise ValueError("cassette chunk requires a nonempty interaction list")
        interactions.extend(items)
        if len(interactions) > 10000:
            raise ValueError("too many cassette interactions")
    return {**cassette, "interactions": interactions}


def pack_cassette(cassette, directory):
    """Lossless storage only; never change requests, responses, or their order."""
    if cassette["schema_version"] != 2:
        raise ValueError("packing requires a v2 cassette")
    chunks, items = [], []
    def encoded(values):
        return (json.dumps(values, indent=2, ensure_ascii=True, allow_nan=False) + "\n").encode()
    for item in cassette["interactions"]:
        if len(encoded([item])) > 400000:
            raise ValueError("single interaction exceeds the repository storage limit")
        if items and len(encoded([*items, item])) > 400000:
            chunks.append(encoded(items))
            items = []
        items.append(item)
    if items:
        chunks.append(encoded(items))
    if not chunks or len(chunks) > 100:
        raise ValueError("unsupported cassette chunk count")
    # A new directory avoids partial replacement or stale leftover chunks.
    directory.mkdir(parents=True, exist_ok=False)
    (directory / "interactions").mkdir()
    hashes = []
    for data in chunks:
        digest = hashlib.sha256(data).hexdigest()
        (directory / "interactions" / (digest + ".json")).write_bytes(data)
        hashes.append(digest)
    manifest = {key: value for key, value in cassette.items() if key != "interactions"}
    write_json(directory / "cassette.json", {**manifest, "interaction_chunks": hashes})
    if load_cassette(directory / "cassette.json") != cassette:
        raise ValueError("packed cassette failed lossless round-trip verification")


def parse_scenario(definition):
    """Parse scenario structure without ambiguous keys, aliases or custom tags."""
    import yaml

    class OverlayLoader(yaml.SafeLoader):
        pass

    def unique_mapping(loader, node):
        result = {}
        for key_node, value_node in node.value:
            key = loader.construct_object(key_node)
            if not isinstance(key, str) or key in result:
                raise ValueError("replay scenarios require unique string mapping keys")
            result[key] = loader.construct_object(value_node)
        return result

    OverlayLoader.add_constructor("tag:yaml.org,2002:map", unique_mapping)
    try:
        if any(isinstance(token, (yaml.tokens.AnchorToken, yaml.tokens.AliasToken))
               for token in yaml.scan(definition)):
            raise ValueError("replay scenarios cannot use YAML anchors or aliases")
        scenario = yaml.load(definition, Loader=OverlayLoader)
    except (yaml.YAMLError, TypeError):
        raise ValueError("invalid replay scenario YAML") from None
    if not isinstance(scenario, dict) or not isinstance(scenario.get("steps"), list):
        raise ValueError("replay requires scenario steps")
    return scenario


def check_scenario_controls(scenario, user_env=(), replay_resets=False, *, system_account_create=False):
    """Assertion field values are data, not executable scenario controls."""
    fields, initial_reset = [], None
    for step_index, step in enumerate(scenario["steps"]):
        if not isinstance(step, dict) or not isinstance(step.get("commands", []), list):
            raise ValueError("invalid replay scenario step")
        for command_index, command in enumerate(step.get("commands", [])):
            if not isinstance(command, dict):
                raise ValueError("invalid replay scenario command")
            if step_index == command_index == 0:
                initial_reset = command
            assertions = command.get("assertions", [])
            if not isinstance(assertions, list):
                raise ValueError("invalid replay scenario assertions")
            for assertion in assertions:
                if isinstance(assertion, dict) and isinstance(assertion.get("expect"), dict):
                    value = assertion["expect"].get("fields")
                    if isinstance(value, dict):
                        fields.append(value)
    unsupported = {"exec", "create", "delete", "resetOrgRegions", "requiredEnvVars", "assignedEnvironment",
                   "inputOverlayOpsFiles", "stdinFile", "workdir"}

    def visit(value):
        if isinstance(value, dict):
            if any(value is field for field in fields):
                return
            allowed = set()
            if user_env and value is scenario.get("test"):
                if (value.get("assignedEnvironment") not in (None, "kongctl-acceptance")
                        or value.get("requiredEnvVars") != list(user_env)):
                    raise ValueError("organization user replay requires the reviewed inputs and an optional acceptance pin")
                allowed.update({"assignedEnvironment", "requiredEnvVars"})
            if system_account_create and "create" in value:
                creation = value["create"]
                if (set(value) != {"name", "create"} or not isinstance(creation, dict)
                        or set(creation) != {"resource", "payload"}
                        or creation["resource"] != "system-account"
                        or creation["payload"] != {"inline": {
                            "name": "{{ .vars.systemAccountName }}",
                            "description": "System account for organization teams dump E2E coverage"}}):
                    raise ValueError("replay supports only the reviewed system-account creation")
                allowed.add("create")
            if (unsupported - allowed) & value.keys():
                raise ValueError("scenario gained an unsupported command, environment dependency or organization pin")
            if "env" in value and (value is not scenario or value["env"] != {"KONGCTL_LOG_LEVEL": "info"}):
                raise ValueError("replay does not support environment overrides")
            if "resetOrg" in value and ((value is not initial_reset and not replay_resets) or value["resetOrg"] is not True
                                       or set(value) - {"name", "resetOrg"}):
                raise ValueError("replay supports only a standalone initial reset; mid-scenario resets are unsupported")
            for child in value.values():
                visit(child)
        elif isinstance(value, list):
            for child in value:
                visit(child)

    visit(scenario)


def check_inline_overlays(directory, scenario):
    """Validate literal edits; the unchanged Go harness still applies them."""
    allowed = [step for step in scenario["steps"] if isinstance(step, dict) and "inputOverlayOps" in step]

    def check_placement(value):
        if isinstance(value, dict):
            if "inputOverlayOps" in value and not any(value is step for step in allowed):
                raise ValueError("inline overlays are supported only directly on scenario steps")
            for child in value.values():
                check_placement(child)
        elif isinstance(value, list):
            for child in value:
                check_placement(child)

    check_placement(scenario)
    selector = r"[a-z][a-z0-9_]*\[\?ref=='[a-zA-Z0-9_-]+'\]"
    for step in allowed:
        operations = step["inputOverlayOps"]
        if not isinstance(operations, list) or not 0 < len(operations) <= 64:
            raise ValueError("inline overlays require 1–64 operations per step")
        for operation in operations:
            if not isinstance(operation, dict) or set(operation) != {"file", "match", "set"}:
                raise ValueError("inline overlays support only file, match, and set")
            filename, match, fields = operation["file"], operation["match"], operation["set"]
            if not isinstance(filename, str) or not re.fullmatch(r"[a-zA-Z0-9_-]+\.yaml", filename):
                raise ValueError("inline overlay target must be a literal testdata-root YAML file")
            target = directory / "testdata" / filename
            if (not target.is_file() or target.is_symlink()
                    or not target.resolve().is_relative_to((directory / "testdata").resolve())):
                raise ValueError("inline overlay target must exist inside scenario testdata")
            expression = selector + r"(?:\." + selector + r")*\s*\|\s*\[0\]"
            if not isinstance(match, str) or not re.fullmatch(expression, match):
                raise ValueError("inline overlays require literal ref selectors ending in | [0]")
            if not isinstance(fields, dict) or not fields:
                raise ValueError("inline overlay set requires nonempty scalar fields")
            for key, value in fields.items():
                if not isinstance(key, str) or not re.fullmatch(r"[a-z][a-z0-9_]*", key):
                    raise ValueError("inline overlay set requires plain field names")
                if not (type(value) is bool or isinstance(value, str) and re.fullmatch(r"[a-zA-Z0-9 _.-]*", value)):
                    raise ValueError("inline overlay values must be literal booleans or plain strings")
            check_safe(fields)


def user_scenario(directory):
    # Verifier code may live outside the scenario data checkout. Identify the
    # bounded scenario path without binding it to this executable's ROOT.
    return next((name for name in USER_SCENARIOS
                 if directory.as_posix().endswith("/test/e2e/scenarios/" + name)), None)


def check_eligibility(directory):
    # A deliberately conservative boundary for the reviewed local-input scenarios.
    # New external dependencies, custom commands or org pins require explicit
    # implementation review, not merely a refreshed fingerprint.
    definition = (directory / "scenario.yaml").read_text(encoding="utf-8")
    scenario = parse_scenario(definition)
    name = user_scenario(directory)
    user_env = USER_SCENARIOS.get(name, ())
    replay_resets = any(directory.as_posix().endswith("/test/e2e/scenarios/" + name)
                        for name in RESET_SCENARIOS)
    check_scenario_controls(scenario, user_env, replay_resets,
                            system_account_create=name == "dump/organization-teams")
    if user_env and not scenario.get("test"):
        raise ValueError("organization user replay requires its input declarations")
    if "inputOverlayOps" in definition:
        check_inline_overlays(directory, scenario)
    no_inputs = ("baseInputsPath" not in scenario and scenario["steps"]
                 and all(step.get("skipInputs") is True for step in scenario["steps"]))
    if not no_inputs and not re.search(r"(?m)^baseInputsPath: testdata\s*$", definition):
        raise ValueError("prototype requires scenario-local testdata inputs")
    for match in re.finditer(r"(?m)^\s*stdoutFile:\s*(.+)$", definition):
        if not re.fullmatch(r'"\{\{ \.workdir \}\}/[a-zA-Z0-9_-]+\.(json|yaml)"', match[1]):
            raise ValueError("replay requires workdir-local stdout files")
    for match in re.finditer(r"(?m)^( +)inputOverlayDirs:\n((?:\1  - [^\n]+\n)+)", definition):
        for line in match[2].splitlines():
            relative = line.strip().removeprefix("- ")
            if not re.fullmatch(r"overlays/[a-zA-Z0-9_-]+", relative) or not (directory / relative).is_dir():
                raise ValueError("replay requires scenario-local overlay directories")
    if len(re.findall(r"(?m)^\s*inputOverlayDirs:", definition)) != len(list(re.finditer(
        r"(?m)^( +)inputOverlayDirs:\n((?:\1  - [^\n]+\n)+)", definition
    ))):
        raise ValueError("unsupported overlay declaration")
    for path in directory.rglob("*"):
        if path.relative_to(directory).parts[0] == "replay":
            continue
        if path.is_symlink():
            raise ValueError("symlinked scenario inputs are not replay-supported")
        if not path.is_file():
            continue
        # Documents and binary assets are fingerprinted opaque payloads, not
        # executable YAML. Their prose may describe tags without using them.
        if path.suffix.lower() not in (".yaml", ".yml", ".json"):
            continue
        content = path.read_text(encoding="utf-8")
        if user_env:
            # Only exact email lookup fields, never arbitrary environment tags.
            content = re.sub(r"(?m)^(\s*email: )!env (\w+)\s*$",
                             lambda m: m[1] + "replay-user@example.invalid" if m[2] in user_env else m[0], content)
        if any(marker in content for marker in ("../", "repo_dir", "!env", "!include", "!<", "%TAG")):
            raise ValueError("scenario gained an external input; replay dependency review is required")
        # Only plain scalar local !file references are supported. Overlays are
        # copied onto testdata, so references resolve in that merged tree.
        references = list(re.finditer(r"!file[ \t]+([a-zA-Z0-9_./-]+)(?:#[a-zA-Z0-9_.-]+)?[ \t]*(?:\n|$)", content))
        if content.count("!file") != len(references):
            raise ValueError("replay requires plain scenario-local !file references")
        for reference in references:
            relative = Path(reference[1])
            if relative.is_absolute() or ".." in relative.parts:
                raise ValueError("replay requires scenario-local !file references")
            parts = path.relative_to(directory).parts
            source = path.parent
            roots = [directory / "testdata"]
            if parts[0] == "overlays":
                source = directory / "testdata" / Path(*parts[2:-1])
                roots.append(directory / "overlays" / parts[1])
            targets = [source / relative]
            if parts[0] == "overlays":
                targets.insert(0, path.parent / relative)
            if not any(target.is_file() and any(target.resolve().is_relative_to(root.resolve()) for root in roots)
                       for target in targets):
                raise ValueError("replay !file target must exist within scenario testdata or its own overlay")
        if path.name == "scenario.yaml" and any(marker in content for marker in ("https://", "http://")):
            raise ValueError("scenario gained an external command input")


def fixture_strings(directory):
    """Known public document/spec bytes, not arbitrary response substrings.

    These files are fingerprinted with the scenario. Preserve exact payloads
    containing example credentials/emails; never exempt a modified payload.
    """
    strings, specs = set(), set()
    paths = sorted([*(directory / "testdata").rglob("*"), *(directory / "overlays").rglob("*")])
    for path in paths:
        if not path.is_file() or path.suffix not in (".md", ".yaml", ".json"):
            continue
        content = path.read_text(encoding="utf-8")
        strings.add(content)
        if re.search(r'(?m)^openapi:|^swagger:', content):
            import yaml
            class FixtureLoader(yaml.SafeLoader):
                pass
            # sigs.k8s.io/yaml leaves timestamp scalars as strings for JSON.
            # PyYAML otherwise creates datetime objects before serialization.
            FixtureLoader.add_constructor("tag:yaml.org,2002:timestamp", FixtureLoader.construct_scalar)
            try:
                spec = yaml.load(content, Loader=FixtureLoader)
                specs.add(canonical(spec))
            except (yaml.YAMLError, TypeError, ValueError):
                raise ValueError("public OpenAPI fixture must be valid JSON-compatible YAML") from None
        elif path.suffix == ".json":
            spec = parse_json(content)
            if isinstance(spec, dict) and ("openapi" in spec or "swagger" in spec):
                specs.add(canonical(spec))
    return PublicFixtures(strings, specs, user_scenario(directory) is not None)


class PublicFixtures:
    """Exact whole strings or whole OpenAPI objects; never individual fields."""

    def __init__(self, strings, specs, user_scenario=False):
        self.strings, self.specs = strings, specs
        self.user_scenario = user_scenario

    def __contains__(self, value):
        if self.user_scenario and SYNTHETIC_EMAIL.fullmatch(value):
            return True
        if value in self.strings:
            return True
        if self.specs and value.lstrip().startswith("{"):
            try:
                return canonical(parse_json(value)) in self.specs
            except ValueError:
                pass
        return False


def check_safe(value, fixtures=frozenset(), location="exchange"):
    """Fail closed on sensitive fields; never persist arbitrary HTTP headers."""
    if isinstance(value, dict):
        for key, item in value.items():
            if SENSITIVE_KEY.search(key):
                raise ValueError(f"sensitive field at {location}: cassette requires explicit sanitizer review")
            # Only known structural names enter diagnostics, never arbitrary
            # upstream keys, values, hashes or raw HTTP payloads.
            field = key if key in {"request", "response", "body", "content", "spec", "description", "data"} else "field"
            check_safe(item, fixtures, location + "." + field)
    elif isinstance(value, list):
        for item in value:
            check_safe(item, fixtures, location + "[]")
    elif isinstance(value, str):
        if value in fixtures:
            return
        if SENSITIVE_VALUE.search(value):
            raise ValueError(f"sensitive value at {location}: refusing to publish cassette")
        for match in KONG_HOST.finditer(value):
            host = match.group().lower()
            if host not in HOSTS and not re.fullmatch(r"replay\.[a-z0-9-]+\.(cp|tp)\.konghq\.com", host):
                raise ValueError("unsanitized Kong hostname: refusing to publish cassette")


class Sanitizer:
    """Recording-only normalization. Replay requests are NOT wildcard-normalized."""

    def __init__(self, fixtures=frozenset()):
        self.ids = {}
        self.fixtures = fixtures

    def normalize(self, value):
        if isinstance(value, dict):
            return {key: self.normalize(item) for key, item in value.items()}
        if isinstance(value, list):
            return [self.normalize(item) for item in value]
        if isinstance(value, str):
            if value in self.fixtures:
                return value
            def replace(match):
                key = match.group().lower()
                if key not in self.ids:
                    self.ids[key] = f"00000000-0000-4000-8000-{len(self.ids) + 1:012d}"
                return self.ids[key]
            value = UUID.sub(replace, value)
            return GENERATED_HOST.sub(lambda match: f"replay.{match[1].lower()}.{match[2].lower()}.konghq.com", value)
        return value


def request_key(endpoint, method, target, data):
    url = urlsplit(target)
    if url.scheme or url.netloc or url.fragment or not target.startswith("/"):
        raise ValueError("only origin-form requests are supported")
    # Inspect decoded paths without changing exact request matching. Repeated
    # encoding must not hide identities from recording or cassette validation.
    decoded_path = url.path
    while True:
        if EMAIL.search(decoded_path):
            raise ValueError("email address in request path: refusing cassette")
        decoded = unquote(decoded_path)
        if decoded == decoded_path:
            break
        decoded_path = decoded
    body = parse_json(data) if data else None
    if data and body is None:
        raise ValueError("explicit JSON null request bodies are unsupported")
    return {"endpoint": endpoint, "method": method, "path": url.path,
            "query": [list(pair) for pair in sorted(parse_qsl(url.query, keep_blank_values=True))], "body": body}


def validate_cassette(cassette, directory, scenario=SCENARIO, *, allow_stale=False):
    check_eligibility(directory)
    fixtures = fixture_strings(directory)
    fields = {"schema_version", "scenario", "inputs_sha256", "source", "interactions"}
    if isinstance(cassette, dict) and cassette.get("schema_version") == 2 and "parallel_phases" in cassette:
        fields.add("parallel_phases")
    if not isinstance(cassette, dict) or set(cassette) != fields:
        raise ValueError("invalid cassette fields")
    if type(cassette["schema_version"]) is not int or cassette["schema_version"] not in (1, 2) or cassette["scenario"] != scenario:
        raise ValueError("unsupported cassette schema or scenario")
    if not allow_stale and cassette["inputs_sha256"] != scenario_digest(directory):
        raise ValueError(f"stale cassette: {scenario}; re-record and review, or remove replay eligibility")
    source = cassette["source"]
    if not isinstance(source, dict) or not isinstance(source.get("commit"), str) or not re.fullmatch(r"[0-9a-f]{40}", source["commit"]):
        raise ValueError("cassette must identify its recorded commit")
    if set(source) != {"kind", "commit", "run_url"}:
        raise ValueError("invalid provenance fields")
    if source.get("kind") != "recorded":
        raise ValueError("cassette must be a live recording, not a bootstrap fixture")
    if not isinstance(source.get("run_url"), str) or not re.fullmatch(r"https://github.com/[Kk]ong/kongctl/actions/runs/[0-9]+", source["run_url"]):
        raise ValueError("cassette must identify its successful live source run")
    interactions = cassette["interactions"]
    if not isinstance(interactions, list) or not 0 < len(interactions) <= 10000:
        raise ValueError("cassette requires a bounded, nonempty interaction list")
    for number, item in enumerate(interactions, 1):
        if not isinstance(item, dict) or set(item) != {"request", "response"}:
            raise ValueError("invalid interaction fields")
        request, response = item["request"], item["response"]
        if not isinstance(request, dict) or set(request) != {"endpoint", "method", "path", "query", "body"}:
            raise ValueError("invalid request fields")
        if request["endpoint"] not in HOSTS.values() or request["method"] not in ("GET", "POST", "PUT", "PATCH", "DELETE"):
            raise ValueError("unsupported endpoint or HTTP method")
        if not isinstance(request["path"], str) or not request["path"].startswith("/"):
            raise ValueError("invalid request path")
        if not isinstance(request["query"], list) or any(
            not isinstance(pair, list) or len(pair) != 2 or any(not isinstance(x, str) for x in pair)
            for pair in request["query"]
        ):
            raise ValueError("invalid request query")
        normalized = request_key(request["endpoint"], request["method"], request["path"],
                                 canonical(request["body"]).encode() if request["body"] is not None else b"")
        if normalized["path"] != request["path"] or "?" in request["path"] or "#" in request["path"]:
            raise ValueError("invalid request path")
        normalized["query"] = sorted(request["query"])
        if canonical(normalized) != canonical(request):
            raise ValueError("request is not in canonical matching form")
        response_fields = {"status", "body"} | ({"content_type"} if cassette["schema_version"] == 2 else set())
        if not isinstance(response, dict) or set(response) != response_fields or type(response["status"]) is not int:
            raise ValueError("invalid response fields")
        if cassette["schema_version"] == 2:
            content_type = response["content_type"]
            if content_type is not None and not isinstance(content_type, str):
                raise ValueError("invalid response content type")
            if content_type not in CONTENT_TYPES or (response["body"] is not None and content_type is None):
                raise ValueError("unsupported response content type")
        if not 200 <= response["status"] < 500 or response["status"] == 429 or 300 <= response["status"] < 400:
            diagnostic = {"interaction": number, "method": request["method"],
                          "path": request["path"], "status": response["status"]}
            check_safe(diagnostic, fixtures)
            raise ValueError("redirects and transient failures are not supported in cassettes; "
                             "sanitized exchange: " + canonical(diagnostic))
        check_safe(item, fixtures)
        if scenario in USER_SCENARIOS:
            check_user_profiles(item)
        canonical(item)
    parallel_phases(cassette)


def membership_create_id(item):
    """Distinct user additions commute even though this API returns no body."""
    request, response = item["request"], item["response"]
    body = request["body"]
    target = re.fullmatch(r"/v3/teams/([^/]+)/users", request["path"])
    if (request["endpoint"] == "global" and request["method"] == "POST" and not request["query"]
            and target and UUID.fullmatch(target[1])
            and isinstance(body, dict) and set(body) == {"id"} and isinstance(body["id"], str)
            and UUID.fullmatch(body["id"]) and response["status"] == 201 and response["body"] is None):
        return body["id"]
    return None


def independent_portal_lookups(interactions, indices):
    """Avoid cycles between child updates and their indistinguishable ID lookups.

    Only the reviewed portal-list selector may cross customization/auth-settings
    PATCHes. All recorded lookup responses in this phase must agree, except the
    target portal's updated_at timestamp, with evidence before and after the
    update. Responses themselves are never modified or matched as wildcards.
    """
    expected = {"endpoint": "regional", "method": "GET", "path": "/v3/portals",
                "query": [["page[number]", "1"], ["page[size]", "100"]], "body": None}
    lookups = [i for i in indices if interactions[i]["request"] == expected]
    independent = set()
    if len(lookups) < 2:
        return independent
    for i in indices:
        request, response = interactions[i]["request"], interactions[i]["response"]
        target = re.fullmatch(r"/v3/portals/([^/]+)/(customization|authentication-settings)", request["path"])
        if (request["endpoint"] != "regional" or request["method"] != "PATCH" or request["query"]
                or not isinstance(request["body"], dict)
                or response["status"] != 200 or not target or not UUID.fullmatch(target[1])
                or not lookups[0] < i < lookups[-1]):
            continue
        projections = []
        for index in lookups:
            read = interactions[index]["response"]
            body = read["body"]
            if (read["status"] != 200 or not isinstance(body, dict) or not isinstance(body.get("data"), list)
                    or any(not isinstance(portal, dict) for portal in body["data"])):
                break
            portals = [portal for portal in body["data"] if portal.get("id") == target[1]]
            if len(portals) != 1:
                break
            portal = portals[0]
            if "updated_at" in portal and (not isinstance(portal["updated_at"], str) or not re.fullmatch(
                r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z", portal["updated_at"]
            )):
                break
            data = [{**item, "updated_at": "<recorded-timestamp>"}
                    if item is portal and "updated_at" in item else item for item in body["data"]]
            projections.append(canonical({**read, "body": {**body, "data": data}}))
        else:
            if len(set(projections)) == 1:
                independent.update((min(i, read), max(i, read)) for read in lookups)
    return independent


def parallel_phases(cassette):
    """Compile reviewed, bounded phases with mandatory causal dependencies.

    A phase is not a bag of responses: identical requests retain their stream
    order, new IDs cannot be observed before creation, and ancestor reads
    cannot cross updates/deletes except verified portal ID lookups. Additional
    dependencies can only constrain.
    """
    phases = cassette.get("parallel_phases", [])
    if not isinstance(phases, list):
        raise ValueError("parallel phases must be a list")
    interactions, compiled, previous_end = cassette["interactions"], {}, 0
    for phase in phases:
        if not isinstance(phase, dict) or set(phase) != {"start", "end", "after"}:
            raise ValueError("invalid parallel phase fields")
        start, end, after = phase["start"], phase["end"], phase["after"]
        if (type(start) is not int or type(end) is not int or not previous_end < start < end <= len(interactions)
                or end - start >= 64 or not isinstance(after, dict)):
            raise ValueError("parallel phases must be ordered, disjoint ranges of 2–64 exchanges")
        indices = range(start - 1, end)
        portal_lookups = independent_portal_lookups(interactions, indices)
        read_only = all(interactions[i]["request"]["method"] == "GET"
                        and interactions[i]["request"]["body"] is None for i in indices)
        dependencies = {i: set() for i in indices}
        owners = {}
        for i in indices:
            item = interactions[i]
            body = item["response"]["body"]
            if (item["request"]["method"] == "POST" and item["response"]["status"] == 201
                    and isinstance(body, dict) and isinstance(body.get("id"), str)):
                identifier = body["id"]
                if UUID.fullmatch(identifier):
                    if identifier in owners:
                        raise ValueError("parallel phase contains ambiguous created IDs")
                    owners[identifier] = i
        for i in indices:
            item, request = interactions[i], interactions[i]["request"]
            for identifier in UUID.findall(canonical(item)):
                owner = owners.get(identifier)
                if owner is not None and owner != i:
                    if owner > i:
                        raise ValueError("parallel phase observes an ID before its recorded creation")
                    dependencies[i].add(owner)
            for j in range(start - 1, i):
                earlier = interactions[j]["request"]
                if earlier["endpoint"] != request["endpoint"]:
                    continue
                same_target = earlier["path"] == request["path"]
                # Different filtered collections may be read in either order,
                # but only when the entire reviewed phase has no writes.
                independent_queries = read_only and earlier["query"] != request["query"]
                earlier_body, current_body = interactions[j]["response"]["body"], item["response"]["body"]
                independent_creates = (earlier["method"] == request["method"] == "POST"
                                       and interactions[j]["response"]["status"] == item["response"]["status"] == 201
                                       and isinstance(earlier_body, dict) and isinstance(current_body, dict)
                                       and isinstance(earlier_body.get("id"), str) and isinstance(current_body.get("id"), str)
                                       and owners.get(earlier_body["id"]) == j and owners.get(current_body["id"]) == i
                                       and canonical(earlier) != canonical(request))
                earlier_member, current_member = membership_create_id(interactions[j]), membership_create_id(item)
                independent_memberships = (earlier_member is not None and current_member is not None
                                           and earlier_member != current_member)
                ancestor = (earlier["path"].startswith(request["path"].rstrip("/") + "/")
                            or request["path"].startswith(earlier["path"].rstrip("/") + "/"))
                changes_observation = ("GET" in {earlier["method"], request["method"]}
                                       and bool({earlier["method"], request["method"]} & {"PUT", "PATCH", "DELETE"}))
                if ((same_target and not independent_creates and not independent_queries and not independent_memberships)
                        or (ancestor and changes_observation and (j, i) not in portal_lookups)):
                    dependencies[i].add(j)
        for index, parents in after.items():
            if not isinstance(index, str) or not index.isdecimal() or str(int(index)) != index:
                raise ValueError("parallel dependency index must be a canonical decimal string")
            i = int(index) - 1
            if (i not in dependencies or not isinstance(parents, list)
                    or any(type(p) is not int or not start <= p < i + 1 for p in parents)
                    or len(parents) != len(set(parents))):
                raise ValueError("parallel dependencies must refer to earlier exchanges in the phase")
            dependencies[i].update(p - 1 for p in parents)
        for i in indices:
            compiled[i] = dependencies
        previous_end = end
    return compiled


class Replay:
    def __init__(self, cassette=None, token=None, fixtures=frozenset(), user_inputs=None):
        self.interactions = cassette["interactions"] if cassette else []
        self.token = token
        self.last_recording_post = None
        self.position = 0
        self.completed = set()
        self.phases = parallel_phases(cassette) if cassette else {}
        self.errors = []
        self.lock = threading.Lock()
        self.changed = threading.Condition(self.lock)
        self.pending = set()
        self.closed = False
        self.fixtures = fixtures
        self.sanitizer = Sanitizer(fixtures)
        self.user_identities = UserIdentities(user_inputs) if user_inputs is not None else None

    def fail(self, message):
        with self.changed:
            self.errors.append(message)
            self.changed.notify_all()

    def close(self):
        with self.changed:
            self.closed = True
            if self.pending:
                self.errors.append("replay stopped with pending interactions "
                                   + str(sorted(i + 1 for i in self.pending)))
            self.changed.notify_all()

    def _replay(self, request):
        """Called under changed: reserve an exact match in the current phase only."""
        if self.closed or self.errors:
            raise ValueError("replay stopped or previously failed")
        if self.position >= len(self.interactions):
            raise ValueError("unexpected extra request")
        phase = self.phases.get(self.position)
        candidates = phase if phase else [self.position]
        matches = [i for i in candidates if i not in self.completed and i not in self.pending
                   and canonical(request) == canonical(self.interactions[i]["request"])]
        ready = [i for i in matches if not phase or phase[i] <= self.completed]
        if not matches or len(ready) > 1:
            raise ValueError(f"request mismatch at interaction {self.position + 1} (method/path/query/body)")
        # Identical requests retain their recorded stream order. Reserve the
        # earliest match so another waiter cannot consume this exchange, or
        # drift into a later phase while the condition lock is released.
        index = ready[0] if ready else min(matches)
        self.pending.add(index)
        deadline = time.monotonic() + DEPENDENCY_WAIT_SECONDS
        try:
            while phase and not phase[index] <= self.completed:
                if self.closed or self.errors:
                    raise ValueError("replay stopped or previously failed")
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    missing = sorted(i + 1 for i in phase[index] - self.completed)
                    raise ValueError(f"dependency wait timed out for interaction {index + 1}; "
                                     f"waiting for interactions {missing}")
                # Other HTTP handlers must be able to satisfy the dependency.
                self.changed.wait(remaining)
            if self.closed or self.errors:
                raise ValueError("replay stopped or previously failed")
            self.completed.add(index)
            self.position += 1
            return self.interactions[index]["response"]
        finally:
            self.pending.remove(index)
            self.changed.notify_all()

    def exchange(self, host, method, target, data):
        # Recording remains serialized. Replay may release the lock only to
        # wait for a dependency inside an explicitly reviewed parallel phase.
        with self.changed:
            request = request_key(HOSTS[host], method, target, data)
            if self.token is None:
                return self._replay(request)

            if method == "POST":
                # Recording bursts must not exhaust the shared live write quota.
                now = time.monotonic()
                if self.last_recording_post is not None:
                    delay = RECORDING_POST_INTERVAL_SECONDS - (now - self.last_recording_post)
                    if delay > 0:
                        time.sleep(delay)
                self.last_recording_post = time.monotonic()

            # HTTPSConnection never uses proxy environment variables. The host
            # is from the fixed CONNECT allowlist, not from a cassette or URL.
            connection = http.client.HTTPSConnection(host, timeout=60)
            try:
                connection.request(method, target, body=data or None, headers={
                    "Authorization": "Bearer " + self.token,
                    "Accept": "application/json", "Content-Type": "application/json",
                })
                raw = connection.getresponse()
                content = raw.read(LIMIT + 1)
                if len(content) > LIMIT:
                    raise ValueError("response exceeds recording limit")
                content_type = raw.getheader("Content-Type")
                if content_type is not None:
                    content_type = content_type.split(";", 1)[0].strip().lower()
                if content_type not in CONTENT_TYPES or (content and content_type is None):
                    raise ValueError("unsupported upstream response content type")
                response = {"status": raw.status, "body": parse_json(content) if content else None,
                            "content_type": content_type}
                if content and response["body"] is None:
                    raise ValueError("explicit JSON null responses are unsupported")
            finally:
                connection.close()
            item = {"request": request, "response": response}
            if self.token in canonical(item):
                raise ValueError("credential echoed in response; refusing recording")
            if self.user_identities is not None:
                item = self.user_identities.normalize(item)
                check_user_profiles(item)
            item = self.sanitizer.normalize(item)
            if self.token in canonical(item):
                raise ValueError("credential echoed in response; refusing recording")
            check_safe(item, self.fixtures)
            self.interactions.append(item)
            self.position += 1
            # Live CLI sees the real IDs, so its subsequent requests remain
            # valid upstream. Only the candidate cassette contains replacements.
            return response

    def verify(self):
        with self.lock:
            if self.errors:
                raise ValueError("; ".join(self.errors[:5]) + f"; consumed {self.position}/{len(self.interactions)} exchanges")
            if self.position != len(self.interactions):
                raise ValueError(f"{len(self.interactions) - self.position} required interactions unused")


class QuietHandler(http.server.BaseHTTPRequestHandler):
    # Headers and body are separate writes; avoid loopback delayed-ACK waits.
    disable_nagle_algorithm = True

    def log_message(self, *_):
        pass  # Never put request bodies, paths or credentials in server logs.

    def log_error(self, *_):
        # BaseHTTPRequestHandler otherwise swallows partial-request timeouts.
        self.server.engine.fail("HTTP protocol error")

    def send_error(self, code, message=None, explain=None):
        self.server.engine.fail("HTTP protocol rejected a request")
        try:
            super().send_error(code, "replay request rejected", "See replay diagnostics")
        except OSError:
            self.close_connection = True


class ProxyHandler(QuietHandler):
    def do_CONNECT(self):
        host = self.path.removesuffix(":443")
        if self.path != host + ":443" or host not in HOSTS:
            self.server.engine.fail("blocked CONNECT destination")
            self.send_error(403)
            return
        self.send_response(200)
        self.end_headers()
        self.close_connection = True
        try:
            self.connection.settimeout(90)
            connection = self.server.tls.wrap_socket(self.connection, server_side=True)
        except (ConnectionResetError, ssl.SSLEOFError):
            # Go may cancel surplus pooled dials before sending any HTTP
            # request. Required/extra exchanges are checked at the HTTP layer.
            return
        except (OSError, ValueError) as error:
            self.server.engine.fail(f"TLS tunnel failed ({type(error).__name__})")
            return
        try:
            with connection:
                InnerHandler(connection, self.client_address, self.server, tunnel_host=host)
        except (OSError, ValueError) as error:
            self.server.engine.fail(f"TLS tunnel failed ({type(error).__name__})")

    def do_GET(self):
        self.server.engine.fail("only HTTPS CONNECT is supported")
        self.send_error(403)


class InnerHandler(QuietHandler):
    protocol_version = "HTTP/1.1"

    def __init__(self, *args, tunnel_host):
        self.tunnel_host = tunnel_host
        super().__init__(*args)

    def handle_one_request(self):
        # Closing a pooled connection between requests is not an API failure.
        # Once any HTTP byte arrives, all parsing/IO errors remain fatal.
        try:
            if not self.rfile.peek(1):
                self.close_connection = True
                return
        except (ConnectionResetError, ssl.SSLEOFError):
            self.close_connection = True
            return
        super().handle_one_request()

    def exchange(self):
        try:
            if self.headers.get("Host") not in {self.tunnel_host, self.tunnel_host + ":443"}:
                raise ValueError("Host does not match CONNECT destination")
            if self.headers.get("Transfer-Encoding"):
                raise ValueError("chunked requests are unsupported")
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 <= length <= LIMIT:
                raise ValueError("request exceeds recording limit")
            data = self.rfile.read(length)
            response = self.server.engine.exchange(self.tunnel_host, self.command, self.path, data)
            body = canonical(response["body"]).encode() if response["body"] is not None else b""
            self.send_response(response["status"])
            content_type = response.get("content_type", "application/json")
            if content_type is not None:
                self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except Exception as error:
            # Never stringify upstream HTTP/TLS errors (may contain live data).
            message = (str(error) if isinstance(error, ValueError) and not isinstance(error, json.JSONDecodeError)
                       else f"proxy exchange failed ({type(error).__name__})")
            self.server.engine.fail(message)
            self.close_connection = True
            self.send_error(400, "replay exchange failed")

    do_GET = exchange
    do_POST = exchange
    do_PUT = exchange
    do_PATCH = exchange
    do_DELETE = exchange
    do_HEAD = exchange
    do_OPTIONS = exchange


class Server:
    def __init__(self, engine, directory):
        certificate, key = directory / "ca.pem", directory / "key.pem"
        subprocess.run([
            "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-subj", "/CN=kongctl-replay", "-addext", "subjectAltName=" + ",".join("DNS:" + h for h in HOSTS),
            "-keyout", str(key), "-out", str(certificate),
        ], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.minimum_version = ssl.TLSVersion.TLSv1_2
        tls.load_cert_chain(certificate, key)
        self.httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), ProxyHandler)
        self.httpd.engine, self.httpd.tls = engine, tls
        self.url = f"http://127.0.0.1:{self.httpd.server_port}"
        self.certificate = certificate
        self.thread = threading.Thread(target=self.httpd.serve_forever, daemon=True)

    def __enter__(self):
        self.thread.start()
        return self

    def __exit__(self, *_):
        self.httpd.engine.close()
        self.httpd.shutdown()
        self.httpd.server_close()
        self.thread.join()


def clean_environment(directory, binary, scenario=SCENARIO):
    # Do not inherit profiles, credentials, proxy bypasses, filters, skip flags,
    # shard configuration, debug capture switches or user CLI settings.
    env = {key: os.environ[key] for key in ("PATH", "TMPDIR", "SYSTEMROOT") if key in os.environ}
    env.update({
        "DO_NOT_TRACK": "1", "XDG_CONFIG_HOME": str(directory / "config"),
        "KONGCTL_E2E_BIN": str(binary), "KONGCTL_E2E_ARTIFACTS_DIR": str(directory / "artifacts"),
        "KONGCTL_E2E_SCENARIO": scenario, "KONGCTL_E2E_KONNECT_ENV": "com",
        "KONGCTL_E2E_KONNECT_BASE_URL": "https://us.api.konghq.com",
        "KONGCTL_E2E_KONNECT_BASE_AUTH_URL": "https://global.api.konghq.com",
        "KONGCTL_E2E_KONNECT_PAT": DUMMY_PAT, "KONGCTL_E2E_RESET": "0",
        "KONGCTL_E2E_CONSOLE_LOG_LEVEL": "warn", "KONGCTL_E2E_BETA_MODE": "fail",
    })
    env.update(replay_inputs(scenario))
    if scenario in RESET_SCENARIOS:
        # Its round trip intentionally resets between dump and reconstruction.
        # Record/replay these HTTP calls rather than silently skipping the reset.
        env["KONGCTL_E2E_RESET"] = "1"
        # These reviewed reset exchanges predate Identity reset and the dump
        # scenarios do not exercise Identity. Preserve their exact recorded
        # resource scope; all existing reset requests still replay strictly.
        env["KONGCTL_E2E_RESET_IDENTITY"] = "0"
    return env


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, allow_nan=False) + "\n", encoding="utf-8")


def failure_summary(engine, output, directory):
    """Only local command names and already-sanitized exchanges leave CI."""
    names = set(re.findall(r"(?m)^\s*- name: ([a-zA-Z0-9_-]+)\s*$",
                           (directory / "scenario.yaml").read_text()))
    commands = [{"name": name, "exit": int(code)}
                for name, code in re.findall(r"command ([a-zA-Z0-9_-]+) failed \(exit=(\d+)\)", output)
                if name in names]
    errors = []
    for item in engine.interactions:
        if item["response"]["status"] < 400:
            continue
        response = item["response"]
        if len(canonical(response)) > 2048:
            response = {"status": response["status"], "body_omitted": True}
        errors.append({"method": item["request"]["method"], "path": item["request"]["path"],
                       "response": response})
    summary = {"commands": commands[:5], "http_errors": errors[-5:], "interactions": engine.position,
               "last_exchanges": [{"method": item["request"]["method"], "path": item["request"]["path"],
                                   "status": item["response"]["status"]} for item in engine.interactions[-5:]]}
    check_safe(summary, engine.fixtures)
    return canonical(summary)


def validate_recorded_candidate(candidate, directory, scenario, engine, output):
    try:
        validate_cassette(candidate, directory, scenario)
    except ValueError as error:
        raise ValueError("candidate not published: " + str(error) + "; sanitized diagnostics: "
                         + failure_summary(engine, output, directory)) from None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("check", "replay", "record", "pack"))
    parser.add_argument("--scenario", choices=SCENARIOS, default=SCENARIO)
    parser.add_argument("--root", type=Path, default=ROOT,
                        help="scenario data checkout; never used to load executable code")
    parser.add_argument("--cassette", type=Path)
    parser.add_argument("--parallel-phases", type=Path, help="reviewed phase annotation bound to an exact candidate hash")
    parser.add_argument("--binary", type=Path, default=ROOT / "kongctl")
    parser.add_argument("--test-binary", type=Path, default=ROOT / "e2e.test")
    parser.add_argument("--reset-binary", type=Path, default=ROOT / "reset-org.test")
    parser.add_argument("--output-dir", type=Path, default=ROOT / ".e2e-artifacts/replay")
    parser.add_argument("--require-isolated", action="store_true", help="require a Linux loopback-only network namespace")
    args = parser.parse_args()
    args.root = args.root.resolve()
    if args.mode == "record" and args.root != ROOT:
        raise ValueError("recording must use the trusted workflow checkout")
    directory = args.root / "test/e2e/scenarios" / args.scenario
    args.cassette = args.cassette or directory / "replay/cassette.json"
    if args.require_isolated and (sys.platform != "linux" or {name for _, name in socket.if_nameindex()} != {"lo"}):
        raise ValueError("replay requires a network namespace containing only loopback")
    if args.mode == "record" and args.require_isolated:
        raise ValueError("recording requires live networking, not replay isolation")
    cassette = None
    if args.mode != "record":
        data = args.cassette.read_bytes()
        cassette = load_cassette(args.cassette)
        if args.parallel_phases:
            annotation = parse_json(args.parallel_phases.read_bytes())
            if (set(annotation) != {"cassette_sha256", "parallel_phases"}
                    or annotation["cassette_sha256"] != hashlib.sha256(data).hexdigest()
                    or "parallel_phases" in cassette or cassette.get("schema_version") != 2):
                raise ValueError("parallel annotation does not match an unannotated v2 candidate")
            cassette["parallel_phases"] = annotation["parallel_phases"]
        validate_cassette(cassette, directory, args.scenario)
        if args.mode == "pack":
            pack_cassette(cassette, args.output_dir)
            print(f"Losslessly packed cassette: {args.output_dir}")
            return
        if args.mode == "check":
            print(f"Cassette inputs and schema valid: {args.scenario}")
            return
    token = None
    if args.mode == "record":
        if args.parallel_phases:
            raise ValueError("recording cannot apply ordering assumptions from a different recording")
        check_eligibility(directory)
        # Recording is deliberately CI-only: manual trusted workflow + the
        # existing acceptance-3 environment and exact live shard lock.
        if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("GITHUB_EVENT_NAME") != "workflow_dispatch":
            raise ValueError("record only through the manual E2E replay workflow (organization lock required)")
        if os.environ.get("KONGCTL_E2E_MATRIX_ORG") != recording_org(args.scenario):
            raise ValueError("recording requires the scenario-selected locked environment")
        token = os.environ.get("KONGCTL_E2E_KONNECT_PAT")
        if not token:
            raise ValueError("recording PAT is missing")
    for binary in (args.binary, args.test_binary, *([args.reset_binary] if token else [])):
        if not binary.is_file():
            raise ValueError(f"missing executable: {binary}; run make build-e2e-replay")
    args.output_dir.mkdir(parents=True, exist_ok=True)
    inputs = recording_inputs(args.scenario, os.environ) if token else replay_inputs(args.scenario)
    engine = Replay(cassette, token, fixture_strings(directory), inputs if args.scenario in USER_SCENARIOS else None)
    with tempfile.TemporaryDirectory(prefix="kongctl-replay-") as temporary:
        private = Path(temporary)
        env = clean_environment(private, args.binary.resolve(), args.scenario)
        env.update(inputs)
        reset_env = {**env, "KONGCTL_E2E_KONNECT_PAT": token or DUMMY_PAT,
                     "KONGCTL_E2E_RESET": "1", "KONGCTL_E2E_RESET_IDENTITY": "1"}
        started = time.monotonic()
        try:
            if token:
                subprocess.run([str(args.reset_binary.resolve()), "--stage", "before-replay-record"],
                               env=reset_env, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=600)
            with Server(engine, private) as server:
                env.update({"HTTPS_PROXY": server.url, "HTTP_PROXY": server.url, "NO_PROXY": "",
                            "SSL_CERT_FILE": str(server.certificate), "SSL_CERT_DIR": str(private / "empty-certs")})
                scenario_started = time.monotonic()
                result = subprocess.run([str(args.test_binary.resolve()), "-test.run", "^Test_Scenarios$", "-test.v",
                                         "-test.count=1", "-test.timeout=10m"], cwd=args.root, env=env,
                                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=660)
                scenario_elapsed = time.monotonic() - scenario_started
            engine.verify()
            # A skipped test must never become a passing replay/recording.
            output = result.stdout.decode(errors="replace")
            if result.returncode or f"--- PASS: Test_Scenarios/test/e2e/scenarios/{args.scenario}/scenario.yaml" not in output:
                raise ValueError("scenario did not pass; candidate not published; sanitized diagnostics: "
                                 + failure_summary(engine, output, directory))
        finally:
            if token:
                subprocess.run([str(args.reset_binary.resolve()), "--stage", "after-replay-record"],
                               env=reset_env, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=600)
        elapsed = time.monotonic() - started
    if token:
        candidate = {"schema_version": 2, "scenario": args.scenario, "inputs_sha256": scenario_digest(directory),
                     "source": {"kind": "recorded", "commit": os.environ.get("GITHUB_SHA", ""),
                                "run_url": "https://github.com/Kong/kongctl/actions/runs/" + os.environ.get("GITHUB_RUN_ID", "")},
                     "interactions": engine.interactions}
        validate_recorded_candidate(candidate, directory, args.scenario, engine, output)
        # Never overwrite the reviewed cassette, even when recording succeeded.
        write_json(args.output_dir / "candidate-cassette.json", candidate)
    summary = {"mode": args.mode, "scenario": args.scenario, "interactions": engine.position,
               "elapsed_seconds": round(elapsed, 3), "status": "pass",
               "scenario_seconds": round(scenario_elapsed, 3),
               "network_isolated": args.require_isolated,
               "source_kind": "recorded" if token else cassette["source"]["kind"]}
    write_json(args.output_dir / "summary.json", summary)
    if args.parallel_phases:
        write_json(args.output_dir / "validated-cassette.json", cassette)
    print(json.dumps(summary))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        print(f"E2E replay failed: {error}", file=sys.stderr)
        sys.exit(1)
