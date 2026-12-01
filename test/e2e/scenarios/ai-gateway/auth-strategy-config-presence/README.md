# OIDC config presence live coverage

This scenario is temporarily opt-in while the server contract in
[#2893](https://github.com/Kong/kongctl/issues/2893) is unresolved. Default CI
runs report it as skipped so the known mismatch does not block unrelated work.
Its assertions remain strict, and opted-in failures remain blocking.

Run it explicitly with the usual E2E credentials configured:

```sh
KONGCTL_E2E_RUN_OIDC_CONFIG_PRESENCE=1 \
  make test-e2e-scenarios \
  SCENARIO=ai-gateway/auth-strategy-config-presence
```

Remove the `enabledByEnvVar` gate and temporary `info` once the server contract
is resolved and the scenario passes against the verified behavior.
