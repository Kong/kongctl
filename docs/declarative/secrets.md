# Write-only secrets and rotation

[Declarative configuration](../declarative.md)

Read this page when creating or rotating write-only values, composing `!secret`
sources, or moving plans that depend on secret files.

For a complete create, rotation, saved-plan, composition, and aggregate-write
walkthrough, see the
[Secrets example](../examples/declarative/secrets/README.md).

Some Konnect APIs accept secret values on create or update but do not return
them from `get` or `list` responses. Common examples include:

- Portal identity provider `config.client_secret`
- DCR provider secrets such as `dcr_token`, `api_key`, and
  `initial_client_secret`
- AI Gateway Model Provider authentication values such as
  `config.auth.headers[].value`, `client_secret`, `secret_access_key`, and
  `service_account_json`
- AI Gateway Auth Strategy OpenID Connect `config.client_secret`,
  `config.http_proxy_authorization`, and `config.https_proxy_authorization`
- AI Gateway Vault authentication credentials
- AI Gateway runtime certificate `key` and `key_alt`
- Portal custom domain `ssl.custom_private_key`
- Event Gateway backend cluster `authentication.password`
- Event Gateway schema registry authentication `password`
- AI Gateway Consumer Credential `api_key`
- Kong Identity Credential Provider `client_secret` and static shared `secret`

Secret material in write-only fields must use `!secret`. Literal values and
eager `!file` values are rejected because they could enter a saved plan:

```yaml
client_secret: !secret
  source: !env PORTAL_OIDC_CLIENT_SECRET
```

Deferred files are also supported inside `!secret`. The file is validated when
the manifest is loaded and read again immediately before execution, without
placing its contents in a saved plan:

```yaml
key: !secret
  source: !file ./certs/runtime-key.pem
```

Saved plans store deferred secret-file paths relative to the plan file. Keep the
referenced files in the plan directory or one of its subdirectories, and move
the plan and those files together when executing on another host. Apply resolves
the path within the plan directory and rejects absolute paths, parent traversal,
and symlinks that escape that boundary. When a plan is written to standard
output, the current working directory is the boundary.

Recognized Konnect vault references can be written literally because they
identify secret material without containing it. They remain visible in plans,
and Konnect resolves them when applying the configuration:

```yaml
value: "{vault://support-secrets/openai-auth-header}"
```

`!secret` can also compose public decorations with one or more deferred sources.
Parts are concatenated exactly as written:

```yaml
value: !secret
  parts:
    - "Bearer "
    - !env AI_PROVIDER_TOKEN
```

Do not put secret material in literal parts. Literal parts, source kinds, and
environment variable names are stored as metadata in saved plans. Resolved
values are not. Planning does not require the secret environment variables;
execution requires every source to exist and resolve to a non-empty string. All
sources are checked before the first API mutation.

Bare `!env` remains accepted on reviewed secret fields for one deprecation
cycle. It has the same deferred behavior as `!secret {source: !env ...}` and
produces a warning. New configuration should use the explicit wrapper.

Declaring a source and authorizing a write are separate operations. Creates send
each configured secret once. Existing resources write a secret only when
selected during plan generation:

```sh
# One field
kongctl plan --mode apply -f config.yaml \
  --write-secret workforce-idp#config.client_secret \
  --output-file rotation.json

# Every configured secret on one resource
kongctl plan --mode apply -f config.yaml \
  --write-secret workforce-idp \
  --output-file rotation.json

# Every eligible configured secret
kongctl plan --mode apply -f config.yaml --write-secrets \
  --output-file rotation.json
```

`--write-secrets` is best-effort across the complete configuration. It writes
every eligible configured secret and reports skipped create-only or otherwise
ineligible fields as warnings on standard error. The warnings are also kept in
saved plan metadata for later review. If the flag finds no writable secrets, the
command succeeds with a warning. An exact `--write-secret` selector remains
strict and fails if its requested field cannot be written.

The current Konnect API permits at most one AI Gateway Model Provider
authentication header. The selector still uses `config.auth.headers[].value`
because it follows the array-shaped OpenAPI field without coupling configuration
to index `0`.

Konnect omits write-only AI Gateway Model Provider credentials from reads,
including public vault references. If kongctl cannot compare a configured
reference and no write is planned for it, the plan reports a warning. To send
the reference without changing another provider field, select it explicitly:

```sh
kongctl plan --mode apply -f config.yaml \
  --write-secret 'my-provider#config.auth.headers[].value' \
  --output-file rotation.json
```

`--write-secrets` also selects these references. A saved plan stores the
public reference expression so execution can send it to Konnect for resolution.

Selectors use `[resource-type:]resource-ref[#field]`. `plan`, `diff`, and direct
configuration-based `apply` and `sync` accept them. A saved plan already
contains its secret-write intents, so write-selection flags cannot be combined
with `--plan`. Delete mode does not accept secret selection.

The planner omits deferred secret values from updates unless you select them.
For selected fields, it records a write intent and merges it into an ordinary
update or creates a secret-only update. Human output reports `write requested`
without showing a value.

AI Gateway Consumer Credential `api_key` is create-only. Omit it to let Konnect
generate a key, or supply it with `!secret` on a new credential. Selecting it on
an existing credential fails. Rotate it by declaring a new credential and
deliberately retiring the old one; kongctl never silently recreates it.

Generated Kong Identity API keys and initial OAuth client secrets are captured
at execution with `--secret-output-dir`, not supplied as declarative material.
Plans and dumps contain public configuration only. Generated API keys can be
rotated by declaring replacement keys and retiring the old declarations.
Client-secret rotation and OAuth enrollment are outside this declarative
workflow; see the [Identity examples][identity-keys].

[identity-keys]: ../examples/declarative/identity/README.md
