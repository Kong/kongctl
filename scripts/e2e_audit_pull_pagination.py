#!/usr/bin/env python3
"""Verify an audit-log CLI pull against its successful HTTP response trace."""

import json
from pathlib import Path
import re
import shlex
import sys
from urllib.parse import unquote, urlsplit


def next_cursor(meta):
    value = meta.get("next")
    if value is None:
        value = meta.get("page", {}).get("next")
    if value is None:
        return ""
    assert isinstance(value, str), "Pagination cursor must be a string"
    value = value.strip()
    parsed = urlsplit(value)
    if parsed.scheme or value.startswith("/"):
        # URI percent-decoding preserves literal plus; form decoding would not.
        values = [unquote(pair.partition("=")[2]) for pair in parsed.query.split("&")
                  if unquote(pair.partition("=")[0]) == "page[after]"]
        assert len(values) == 1 and values[0], "Next-page link lacks one cursor"
        return values[0]
    return value


def verify(log_text, envelope, limit=5):
    pages = []
    for line in log_text.splitlines():
        if "log_type=http_response" not in line or "route=/v3/audit-logs" not in line:
            continue
        fields = dict(token.split("=", 1) for token in shlex.split(line) if "=" in token)
        if fields.get("route") != "/v3/audit-logs" or fields.get("method") != "GET":
            continue
        if not 200 <= int(fields["status_code"]) < 300:
            continue
        assert "response_body" in fields, "Successful response lacks a complete body trace"
        query = fields["query_params"]
        assert query.startswith("map[") and query.endswith("]"), "Unexpected query trace format"
        query = query[4:-1]
        keys = list(re.finditer(r"(?:^| )((?:filter|page)(?:\[[^\]]+\])+):", query))
        values = {match[1]: query[match.end():keys[i + 1].start() if i + 1 < len(keys) else len(query)].strip()
                  for i, match in enumerate(keys)}
        pages.append((values, json.loads(fields["response_body"])))
    assert pages, "No successful audit-log responses recorded"

    records = []
    cursor = ""
    window = None
    for index, (query, body) in enumerate(pages):
        assert len(records) < limit, "CLI requested another page after reaching its limit"
        assert query.get("page[size]") == "1", "Page size changed"
        assert query.get("filter[type]") == "authorization", "Event filter changed"
        bounds = tuple(query.get(f"filter[ts][{edge}]") for edge in ("gte", "lte"))
        assert all(bounds), "Time filter missing"
        if window is None:
            window = bounds
        assert bounds == window, "Time window changed between pages"
        if index:
            assert cursor, "CLI continued after the server ended pagination"
            assert query.get("page[after]") == cursor, "Next cursor was not consumed exactly"
        else:
            assert "page[after]" not in query, "Initial page unexpectedly has a cursor"
        data = body["data"]
        assert isinstance(data, list) and len(data) <= 1, "Unexpected page structure or size"
        assert all(isinstance(row, dict) and row.get("type") == "authorization" for row in data), \
            "Unexpected event structure or type"
        records.extend(data)
        cursor = next_cursor(body["meta"])

    assert len(records) == limit or not cursor, "CLI stopped with an unconsumed next page"
    assert envelope["data"] == records, "CLI output differs from fetched records or order"
    assert envelope["metadata"]["count"] == len(records), "Output count differs from trace"
    truncated = len(records) == limit and bool(cursor)
    assert envelope["metadata"]["truncated"] == truncated, "Incorrect truncation metadata"
    return {"pagination_verified": True, "pages": len(pages), "records": len(records)}


def main():
    workdir = Path(sys.argv[1])
    envelope_path = workdir / "audit-pull.json"
    logs = list(workdir.glob("audit-pull-*.log"))
    assert logs, "Missing audit-log HTTP trace"
    # Each retried CLI process writes a separate PID log. Use the last attempt.
    log_path = max(logs, key=lambda path: (path.stat().st_mtime_ns, path.name))
    assert log_path.stat().st_mtime_ns <= envelope_path.stat().st_mtime_ns, \
        "HTTP trace is newer than the successful command output"
    result = verify(log_path.read_text(), json.loads(envelope_path.read_text()))
    print(json.dumps(result))


if __name__ == "__main__":
    main()
