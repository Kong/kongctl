# OpenAPI extraction with `!oas`

This scenario exercises the CLI against Konnect using a dedicated gateway
and conversion-only MCP server. It covers scalar extraction plus parameters,
request bodies, and responses with local, relative YAML, and relative JSON
references. The runnable [documentation example][example] uses the same source
layout.

The scenario saves and applies a create plan, reads back expanded tool fields,
and verifies a no-change plan. It then changes only an external schema file,
saves and applies the resulting update, verifies the changed constraints on
the API response, and checks convergence again. Missing-reference and cycle
cases must fail during loading. Cleanup deletes only the scenario's gateway
and its child; it does not reset the organization.

```sh
KONGCTL_E2E_RESET=0 KONGCTL_E2E_SCENARIO_RETRY=off \
  KONGCTL_E2E_ARTIFACTS_DIR=.e2e-artifacts/oas-extraction \
  make test-e2e-scenarios SCENARIO=yaml-tags/oas
```

Set `KONGCTL_E2E_KONNECT_PAT` and the normal E2E environment settings before
running. This is a new live scenario. Existing replay-enabled scenarios and
the replay policy list are unchanged.

[example]: ../../../../../docs/examples/declarative/oas/README.md
