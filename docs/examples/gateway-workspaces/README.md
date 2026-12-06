# Reproduce workspace API Implementation behavior

For a minimal, copyable sequence of `kongctl api` requests and responses, see
[the engineering reproduction](api-reproduction.md).

This example uses Python's standard HTTP client directly. It does not invoke
kongctl, the Konnect SDK, or decK. Run from the repository root with a PAT in
`KONNECT_TOKEN` (or the existing `KONGCTL_E2E_KONNECT_PAT` test environment):

```sh
python3 docs/examples/gateway-workspaces/reproduce-implementation.py \
  --base-url https://us.api.konghq.com \
  --output workspace-api-transcript.json
```

The script creates an isolated hybrid control plane, `finance` workspace,
same-named `payments` services in default and finance, and a separate API for
each service. It verifies the distinct service UUIDs using scoped GETs and
collection reads, then attempts an API Implementation association for each.

Each request and response is printed and recorded in the transcript, including
the exact URL, method, request body, response status/body, and selected response
headers. Authorization is redacted. A failed finance association is retried
after ten seconds, immediately preceded by another service GET. Override the
interval with `--retry-delay 60` to test a longer propagation delay.

Resources remain available for inspection. Add `--cleanup` to delete only the
APIs and control plane created by that invocation, including after failure.

Observed on the US `.com` API on December 6, 2026:

| Operation | Response |
| --- | --- |
| Create both services in their respective workspace paths | 201 |
| Read both services by UUID and list their workspace collections | 200 |
| Associate default service with its API | 201 |
| Read the default API Implementation back | 200 |
| Read finance service immediately before its association | 200 |
| Associate finance service with its separate API | 400 |
| Verify finance service again, then retry association | 200, then 400 |

The association error was `This control plane service does not exist`, with
`invalid_parameters[].field` equal to `control_plane_id` and rule
`missing_reference`. This demonstrates the observed backend discrepancy with
correct, independently verified service UUIDs; it does not establish which
backend component causes it.

The implementation list API is `GET /v3/api-implementations`, filtered by
`filter[api_id][eq]`. Individual implementations are fetched through
`GET /v3/apis/{apiId}/implementations/{implementationId}`.
