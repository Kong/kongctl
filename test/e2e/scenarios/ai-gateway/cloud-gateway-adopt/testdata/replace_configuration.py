"""Simulate a raw PUT that preserves the runtime but clears ownership."""

import json
import os
from pathlib import Path
import sys
import urllib.error
import urllib.request


configuration = json.loads(Path(sys.argv[1]).read_text())
environment = os.environ.get("KONGCTL_E2E_KONNECT_ENV", "").strip().lower()
if environment in ("", "com", "production", "prod"):
    default_base = "https://global.api.konghq.com"
elif environment == "tech":
    default_base = "https://global.api.konghq.tech"
else:
    raise SystemExit(f"Unsupported Konnect environment: {environment!r}")

base = os.environ.get("KONGCTL_E2E_KONNECT_BASE_AUTH_URL", "").strip() or default_base
groups = [{"provider": group["provider"], "region": group["region"]}
          for group in configuration["dataplane_group_config"]]
if configuration["kind"] != "serverless.v1" or configuration["type"] != "ai" or not groups:
    raise SystemExit("Expected an active Serverless AI Gateway configuration")

payload = {key: configuration[key] for key in ("control_plane_id", "control_plane_geo", "kind", "type")}
payload["dataplane_groups"] = groups
request = urllib.request.Request(
    base.rstrip("/") + "/v2/cloud-gateways/configurations",
    method="PUT",
    headers={
        "Authorization": "Bearer " + os.environ["KONGCTL_E2E_KONNECT_PAT"],
        "Content-Type": "application/json",
    },
    data=json.dumps(payload).encode(),
)
try:
    with urllib.request.urlopen(request, timeout=30) as response:
        updated = json.load(response)
except urllib.error.HTTPError as error:
    raise SystemExit(f"Raw Cloud Gateway PUT returned HTTP {error.code}") from None
except urllib.error.URLError:
    raise SystemExit("Raw Cloud Gateway PUT failed to reach Konnect") from None

if updated["id"] != configuration["id"] or updated["entity_version"] <= configuration["entity_version"]:
    raise SystemExit("Raw PUT did not advance the same configuration")
if updated.get("managed_by"):
    raise SystemExit("Raw PUT unexpectedly kept managed_by")
