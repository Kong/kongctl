# Breaking bug fix: preserve AI Gateway OIDC upstream token header settings

Fixes [kongctl issue #2765](https://github.com/Kong/kongctl/issues/2765).

For AI Gateway OpenID Connect auth strategies, kongctl no longer injects
`upstream_access_token_header: authorization:bearer` when the manifest omits
the field or explicitly sets it to null. Other OIDC fields retain their
existing SDK types, serialization, and defaults.

Production API validation on December 4, 2026 confirmed that Konnect now applies
`authorization:bearer` when a create request omits the field. Explicit null is
accepted on both create and update and remains null on subsequent reads.
Omission on creation therefore does not leave the header unconfigured. With
`hide_credentials: true`, explicitly declare null to allow the KOKO-4858
credential-hiding behavior:

```yaml
config:
  upstream_access_token_header: null
```

Upstreams that rely on forwarding can explicitly declare the header:

```yaml
config:
  upstream_access_token_header: authorization:bearer
```

Updating an existing strategy still preserves its stored header when the
manifest omits the field. To clear it, explicitly declare null and apply once;
removing the key from an existing manifest does not clear it. This migration
also applies to strategies created by older clients that injected the default.

A direct API PUT with the field omitted replaces a stored null or custom header
with the default. Declarative updates preserve the observed value by merging
it into the PUT body. The client must continue sending explicit null unchanged;
restoring the SDK serializer default would break clearing again.

Review manifests produced by older `kongctl dump` or saved `get` output before
applying them after upgrading. Those clients could report
`authorization:bearer` even when Konnect stored no header or null. The updated
client reports the actual state, so applying an old manifest containing that
explicit string can now plan a change and enable forwarding. Re-dump with the
updated client, or remove an unintentionally injected field to preserve the
observed setting. Use null if the intent is to clear any stored header.

Because undeclared config fields are excluded from comparison, environments
with different stored header values can both show zero planned changes when
the manifest omits the field. Declare a string or null to manage it explicitly.
