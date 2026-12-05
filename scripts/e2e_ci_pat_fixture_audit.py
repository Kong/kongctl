"""Read-only audit of one fixture created by our failed CI scenario."""
import datetime
import json
import os
import urllib.error
import urllib.request
import uuid

EXPECTED = {
    "id": "67c53018-a6ed-4a63-9b1a-97dbfb26e004",
    "name": "e2e-pat",
    "expires_at": "2026-12-06T00:10:33Z",
}
# Provenance: e2e-artifacts-47388405965-2-kongctl-acceptance,
# 001-create-pat/commands/000-create-pat-json/stdout.txt, artifact 15902769243.


def get(path):
    request = urllib.request.Request(
        "https://global.api.konghq.com" + path,
        headers={"Authorization": "Bearer " + os.environ["KONGCTL_E2E_KONNECT_PAT"]},
        method="GET",
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        return error.code, None


def main():
    status, user = get("/v3/users/me")
    assert status == 200 and str(uuid.UUID(user["id"])) == user["id"], "Cannot verify CI token owner"
    path = "/v3/users/" + user["id"] + "/access-tokens/" + EXPECTED["id"]
    status, token = get(path)
    if status == 404:
        print(json.dumps({"fixture_present": False, "id": EXPECTED["id"], "writes": 0}))
        return
    assert status == 200, "Cannot read the recorded fixture"
    assert token["id"] == EXPECTED["id"] and token["name"] == EXPECTED["name"], "Fixture identity mismatch"
    parse = datetime.datetime.fromisoformat
    # The creation artifact uses token.formatTime's RFC3339 second precision.
    actual_expiry = parse(token["expires_at"]).astimezone(datetime.timezone.utc).replace(microsecond=0)
    assert actual_expiry == parse(EXPECTED["expires_at"]), "Fixture expiration mismatch"
    print(json.dumps({"fixture_present": True, "owner_id": user["id"], **EXPECTED,
                      "actual_expires_at": token["expires_at"], "writes": 0}))


if __name__ == "__main__":
    main()
