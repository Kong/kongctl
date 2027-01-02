# Federated AI Gateway auth strategies

Key-auth and OpenID Connect strategies support independent namespace
ownership alongside models and providers. Gateway ownership and public
labels no longer authorize strategy updates. Existing unowned strategies
require explicit adoption; sync preserves foreign and unowned strategies.

Declare `kongctl.namespace` and `kongctl.protected` on a root or nested
strategy, or set the source `_defaults.kongctl`. Defaults apply per source;
strategies do not inherit the gateway's namespace or protection.

```yaml
_defaults:
  kongctl: {namespace: security-team}
ai_gateway_auth_strategies:
  - ref: shared-key-auth
    ai_gateway: !lookup {name: shared-ai-gateway}
    name: shared-key-auth
    display_name: Shared key authentication
    type: key-auth
    config:
      key_names: [apikey]
```

Ownership uses `managed_by.kongctl-namespace` and
`managed_by.kongctl-protected`. Writes also stamp `tool: kongctl` and the
executing binary's `version`. Kongctl generates the complete map and replaces
outside entries. Direct `managed_by` input is rejected. Omitted public labels
are preserved from a fresh read; an empty label map clears them. Provenance
alone does not establish ownership.

For adoption or transfer, review the current owner, protection, dependencies,
and complete payload. Explicitly update the reserved namespace/protection
through the API, preserving credentials. Defaults and references never adopt or
transfer a strategy. Verify the credential preservation contract before
constructing a PUT from redacted GET data.

Apply never prunes. Sync an explicitly empty nested collection to delete the
last strategy in the source's namespace:

```yaml
_defaults:
  kongctl: {namespace: security-team}
ai_gateways:
  - ref: shared
    _external:
      selector:
        matchFields: {name: shared-ai-gateway}
    auth_strategies: []
```

Omission leaves the collection untouched. Scoping strategies never broadens
root gateway pruning. Names are unique per actual gateway, including when
multiple declarations use different gateway aliases. Names and types remain
immutable.

A retained model, agent, or MCP server referencing the strategy prevents
direct deletion, even when that user is foreign or unowned. Combined final
plans order detachments/deletions before target deletion and creation before
new attachments across namespaces and aliases. Gateway owners retain cascade
delete authority with warnings, subject to the gateway's own protection.

Protected strategies require a separate metadata-only unprotection update. It
cannot also change public configuration, namespace, or secrets. Saved plans,
direct adapter calls, replacements, and secret-only writes recheck
ownership/protection and creation collisions immediately before writing. The API
still has a non-atomic check/write race.

OIDC `client_secret` arrays and `http_proxy_authorization` /
`https_proxy_authorization` use deferred `!secret` sources. Unselected scalar
arrays omit the entire field; selecting a client-secret array selects all
its entries. Mixed selection fails. Proxy authorization values omit
individually. Ownership updates never resolve or silently rotate credentials,
and plans/logs do not contain resolved values.

Live validation verified POST, GET, LIST, metadata-map replacement, and CLI
protection/unprotection for both strategy types. OIDC validation compared two
client-secret entries and both proxy authorization values in fresh runtimes,
with empty local caches synchronized to Konnect's expected config version,
before and after protection and unprotection PUTs. All four synthetic values
remained identical. This is backend credential-preservation evidence; it does
not claim a successful OAuth exchange with an identity service.

Dumps translate ownership to `kongctl`, remove generated metadata, and preserve
public labels. Protection metadata without an ownership namespace produces a
warning, without adopting the strategy. Write-only credentials are not
reconstructed from responses.

See [the shared contract](ai-gateway-child-ownership.md) and
[runnable manifests](examples/declarative/ai-gateway/federated/auth-strategies).

## AI Gateway 2.4 principal cache and actors

Key-auth and OIDC accept `config.principals_cache.pepper` as a deferred
`!secret` source. Literal values are rejected. Plans contain the source
expression, and execution resolves it immediately before writing. Creates
write configured secrets; updates require `--write-secrets` or a selector
such as `--write-secret strategy#config.principals_cache.pepper` to rotate
pepper. Ordinary updates omit it. Dumps omit pepper even if a response
contains a value, and read/detail views redact it.

The ceiling SDK's key-auth cache also accepts a nested Redis connection:

```yaml
ai_gateway_auth_strategies:
  - ref: strategy
    ai_gateway: !lookup {name: shared-ai-gateway}
    name: strategy
    display_name: Shared principal cache
    type: key-auth
    config:
      key_names: [apikey]
      principals_cache:
        pepper: !secret {source: !env PRINCIPALS_CACHE_PEPPER}
        redis:
          host: cache.example.com
          port: 6380
          ssl: true
```

This Redis connection is part of `principals_cache`; it is not a separate
datastore resource. The OIDC cache has only `pepper` in the ceiling SDK.
OIDC actor resolution is configured under `config.principals.actors`:

```yaml
principals:
  enabled: true
  actors:
    enabled: true
    principal_by: custom_id
    sources:
      - type: claim
        claim: [actor, sub]
      - type: act_chain
        max_depth: 3
```

Source order is preserved. Actor resolution requires `principals.enabled`.
Use `kongctl explain ai_gateway_auth_strategy --output yaml` to inspect the
complete config and scaffold.

The four canonical auth-strategy types (key-auth and OIDC, requests and
responses) define the feature scope. The legacy identity-provider types carry
type-level `Deprecated:` markers, and all five identity-provider API
operations are deprecated in favor of auth-strategy operations. These legacy
types are outside the feature scope. Kongctl uses the canonical auth-strategy
declaration and endpoints. Separate compatibility tests compare all eight SDK
shapes, including OIDC actors and the explicit pepper secret policy, without
introducing legacy identity-provider resources.

`DatastoreRedisCloudAuthenticationOutput` belongs to standalone Redis CE/EE
datastore responses, not this principal-cache connection. Its spec schema
predates these additions (platform-api commit `5784b902d`, datastore API
endpoints), and existing datastore projection and cloud-credential secret
registration already cover it. No additional datastore resource or field
is introduced by the principal-cache work.
