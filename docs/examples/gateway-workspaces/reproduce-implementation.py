#!/usr/bin/env python3
"""Reproduce workspace service associations with direct HTTP, without kongctl/SDK/decK."""

import argparse
import datetime
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.request
import urllib.parse
import uuid


class NoRedirects(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", default="https://us.api.konghq.com")
    parser.add_argument("--output", type=Path, default=Path("workspace-api-transcript.json"))
    parser.add_argument("--retry-delay", type=int, default=10)
    parser.add_argument("--cleanup", action="store_true", help="Delete only the resources this run creates")
    args = parser.parse_args()
    token = os.environ.get("KONNECT_TOKEN") or os.environ.get("KONGCTL_E2E_KONNECT_PAT")
    if not token:
        parser.error("Set KONNECT_TOKEN (or KONGCTL_E2E_KONNECT_PAT) in the environment")
    if not args.base_url.startswith("https://"):
        parser.error("--base-url must use HTTPS")

    base = args.base_url.rstrip("/")
    opener = urllib.request.build_opener(NoRedirects())
    transcript = {
        "started_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "base_url": base,
        "requests": [],
        "resources": {},
    }
    resources = transcript["resources"]

    def persist():
        args.output.write_text(json.dumps(transcript, indent=2) + "\n")

    def request(label, method, path, body=None, expected=None):
        headers = {"Accept": "application/json", "Authorization": "Bearer " + token}
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
        try:
            response = opener.open(req, timeout=60)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            raw = response.read().decode()
            try:
                result = json.loads(raw) if raw else None
            except json.JSONDecodeError:
                result = raw
            entry = {
                "label": label,
                "request": {
                    "method": method,
                    "url": base + path,
                    "headers": {**headers, "Authorization": "Bearer [REDACTED]"},
                    "body": body,
                },
                "response": {
                    "status": response.status,
                    "headers": {
                        k: v for k, v in response.headers.items()
                        if k.lower() in {"content-type", "date", "x-request-id", "x-kong-request-id"}
                    },
                    "body": result,
                },
            }
        transcript["requests"].append(entry)
        persist()
        print(json.dumps(entry, indent=2), flush=True)
        if expected is not None and entry["response"]["status"] != expected:
            raise RuntimeError(f"{label}: expected HTTP {expected}; inspect {args.output}")
        return entry["response"]["status"], result

    suffix = uuid.uuid4().hex[:10]
    try:
        _, cp = request("Create isolated hybrid control plane", "POST", "/v2/control-planes", {
            "name": "workspace-http-repro-" + suffix,
            "cluster_type": "CLUSTER_TYPE_CONTROL_PLANE",
        }, expected=201)
        resources["control_plane_id"] = cp["id"]
        core = f"/v2/control-planes/{cp['id']}/core-entities"
        request("Inventory before any named workspace exists", "GET", core + "/workspaces", expected=200)
        _, default = request("Create default/payments", "POST", core + "/default/services", {
            "name": "payments", "host": "default.example.com", "protocol": "https", "port": 443,
        }, expected=201)
        resources["default_service_id"] = default["id"]
        request("Create finance workspace", "POST", core + "/workspaces", {"name": "finance"}, expected=201)
        request("Inventory after finance exists", "GET", core + "/workspaces", expected=200)
        _, finance = request("Create finance/payments", "POST", core + "/finance/services", {
            "name": "payments", "host": "finance.example.com", "protocol": "https", "port": 443,
        }, expected=201)
        resources["finance_service_id"] = finance["id"]
        assert default["id"] != finance["id"], "The two services must have distinct UUIDs"
        for workspace, service in [("default", default), ("finance", finance)]:
            _, readback = request(f"Verify {workspace}/payments by UUID", "GET",
                                  core + f"/{workspace}/services/{service['id']}", expected=200)
            assert readback["id"] == service["id"]
            assert readback["host"] == workspace + ".example.com"
            _, collection = request(f"Verify {workspace} collection contains that UUID", "GET",
                                    core + f"/{workspace}/services", expected=200)
            assert any(item["id"] == service["id"] for item in collection["data"])

        # Separate APIs rule out restrictions caused by linking both services to one API.
        resources["api_ids"] = []
        for workspace, service in [("default", default), ("finance", finance)]:
            _, api = request(f"Create {workspace} comparison API", "POST", "/v3/apis", {
                "name": f"workspace-http-repro-{workspace}-{suffix}",
            }, expected=201)
            resources["api_ids"].append(api["id"])
            implementation_path = f"/v3/apis/{api['id']}/implementations"
            payload = {"service": {"control_plane_id": cp["id"], "id": service["id"]}}
            request(f"Read {workspace} service immediately before association", "GET",
                    core + f"/{workspace}/services/{service['id']}", expected=200)
            status, association = request(f"Associate {workspace} service with its API", "POST", implementation_path, payload,
                                          expected=201 if workspace == "default" else None)
            transcript[workspace + "_association_status"] = status
            if status == 201:
                request(f"Read back {workspace} API Implementation", "GET",
                        implementation_path + "/" + association["id"], expected=200)
            query = urllib.parse.urlencode({"filter[api_id][eq]": api["id"]})
            request(f"List {workspace} API implementations", "GET",
                    "/v3/api-implementations?" + query, expected=200)
            if workspace == "finance" and status != 201:
                print(f"Waiting {args.retry_delay}s before one direct HTTP retry", flush=True)
                time.sleep(args.retry_delay)
                request("Reverify finance service before retry", "GET",
                        core + f"/finance/services/{service['id']}", expected=200)
                retry_status, _ = request("Retry finance association", "POST", implementation_path, payload)
                transcript["finance_retry_status"] = retry_status
        persist()
    finally:
        if args.cleanup:
            for api_id in resources.get("api_ids", []):
                request("Cleanup comparison API", "DELETE", f"/v3/apis/{api_id}")
            if "control_plane_id" in resources:
                request("Cleanup control plane and its workspace entities", "DELETE",
                        "/v2/control-planes/" + resources["control_plane_id"])
        persist()
        print("Redacted transcript:", args.output, flush=True)
        print("Resources:", json.dumps(resources, indent=2), flush=True)


if __name__ == "__main__":
    main()
