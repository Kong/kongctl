# OIDC config presence live coverage

This live scenario verifies the production API contract established for
[#2893](https://github.com/Kong/kongctl/issues/2893). It runs in the normal E2E
suite; no opt-in environment variable is required.

Run it explicitly with the usual E2E credentials configured:

```sh
make test-e2e-scenarios \
  SCENARIO=ai-gateway/auth-strategy-config-presence
```

The scenario checks:

- Omission on create returns the API default, `authorization:bearer`.
- Explicit null and custom strings are retained on create and subsequent reads.
- An unrelated declarative update preserves an omitted custom header.
- Explicit null clears the custom header and repeated apply/sync converges.
- Omitting the cleared header in a later declarative update preserves null.
- Other access-control, claim-mapping, and principal settings survive updates.

Raw `kongctl api` POST/PUT probes on December 4, 2026 established that omission
selects the default even when a PUT replaces a null or custom string. Explicit
null stays null. Declarative updates preserve omitted settings by merging the
observed config into the PUT body. These checks exercise control-plane state;
they do not send traffic through a data plane or prove credential forwarding.
