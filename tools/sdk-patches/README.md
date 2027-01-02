# SDK patches owned by kongctl

This directory is the source of truth for kongctl's SDK compatibility patches.
Keep changes here on kongctl's normal development branches and merge them into
`main`. SDK patch branches contain a generated snapshot, not an independent
copy to maintain. No patches run during ordinary kongctl builds.

`manifest.json` lists the OpenAPI overlays, post-generation replacements, and
regression tests. The overlays remove automatic defaults from optional
request fields. The targeted `identity_realms` replacement changes `omitempty`
to `omitzero`, preserving explicit empty arrays while still omitting unset
arrays. It is a generated-code patch, not a Speakeasy OpenAPI extension. Newer SDKs
use flexible auth configs that preserve these arrays in additional properties;
the legacy config-file patch is skipped when that file is absent. The wire
regression tests run against both config shapes.

Auth-server PATCH preserves explicit empty `trusted_origins` arrays with
`omitzero`, while nil arrays remain omitted. The patch skips SDK versions
without auth-server management and checks actual wire presence when available.
The same rule preserves explicit empty claim `include_in_scopes` arrays in
PATCH requests. Both patches are optional on SDKs without those APIs.

OAuth client PATCH has the same nil-versus-empty requirement for grant types,
response types, redirect URIs and allowed scopes. Actual SDK wire tests cover
empty, omitted and populated fields. These patches skip SDKs without
auth-server clients.

SDK v0.90.0 gave `UpdateClient.token_endpoint_auth_method` its own
`UpdateTokenEndpointAuthMethod` schema, without the `client_secret_post`
default the shared `TokenEndpointAuthMethod` schema still carries elsewhere.
Upstream now omits the field natively instead of injecting a default, so the
request patch that used to strip that default was dropped as obsolete.
Writers still explicitly preserve the fresh current method; this remains
valid against the corrected API.

Directory, principal, principal-group, principal-identity, principal API-key,
basic-auth, password, group, group key, group membership, Trusted IdP,
associated-principal, Vault key, Vault provider, provider credential,
principal Vault credential, credential-provider template and Konnect
Policies ACL lists use bracketed `page[size]` and `page[after]` query names.
The shared API parameter omits
`style: deepObject`, so generated form/explode encoding sends flat keys that
the deployed API ignores (Q22). Targeted request-tag replacements correct
these operations without changing unrelated SDK resources. Policies uses
`PoliciesAcls.ListIdentityAcls` in the public SDK from v0.96.0. Gateway
consumer ACLs use the separate `ACLs` client.
A wire regression verifies the bracketed names and cursor encoding. It skips
operations absent from older SDKs. Remove the replacements when upstream
generation preserves the documented cursor shape.

SDK 0.83 includes a dedicated writable nullable expiration schema for the six
Identity credential requests. No preview-spec correction is needed for that
schema separation. Generated time pointers still cannot distinguish omitted
expiration from explicit null, so the targeted Go model corrections below
remain necessary. SDK 0.83 also splits the key-creation variants into separate
model files; the replacements follow those files and preserve their generated
constant discriminators.

For the five optional request fields, targeted replacements use the SDK's
existing `optionalnullable.OptionalNullable[time.Time]` type. The zero value
omits expiration, `optionalnullable.From(&expiration)` supplies a timestamp,
and `optionalnullable.From[time.Time](nil)` sends explicit null. The required
password replacement field stays `*time.Time` with no `omitempty`; nil sends
the required null property. This does not enable nullable wrappers globally
or change existing public SDK fields. Generated examples are updated within
their affected operation sections. Wire regressions cover all three states
for principal/group generated/imported keys and password create/update/replace.
Remove these replacements only when upstream generation preserves those
states. Backend metadata and expiration omission behavior (Q28/Q35) is separate.

Portal customization patches preserve omitted theme names and Try It UI
audiences. Explicit audience values remain supported; an unset audience must
not become `all` in a PATCH request.

Portal AI settings patches preserve omitted MCP write enablement. Updating
one feature must not reset unrelated optional settings. Required top-level
and feature enablement retain their API defaults. Upstream removed the
Portal Agent feature (`display_name`/`audience`) from this schema in SDK
v0.88.0; kongctl never referenced those fields, so the overlay actions
targeting the now-deleted `PortalAgentDisplayNameNullable` and
`PortalAgentAudienceNullable` schemas were dropped.

Portal and organization team patches preserve omitted membership management.
A PATCH changing a team's name must not reset `konnect_managed` to `false`.
Explicit `false` and `true` remain supported.

AI Gateway update patches preserve omitted `runtime_auto_upgrade`. Updating
ownership labels or other gateway fields must not enable runtime auto-upgrade.
Explicit `false` and `true` remain supported. The overlay only changes the
update request; creation and response defaults remain unchanged. Actual SDK
wire tests exercise omitted and explicit values through struct construction
and JSON decoding. Adoption also explicitly preserves observed runtime values.

AI Gateway pgvector model patches preserve omitted connection settings,
including SSL fields. A referenced datastore supplies these settings; inline
SDK defaults must not turn omitted fields into explicit model overrides.
Explicit values, including values equal to API defaults, remain supported.
The planner separately accounts for datastore-expanded response fields and
inline API defaults.

AI Gateway model requests preserve omitted `config.listed` for gateways
that predate the field. The API supplies the default of `true` when supported.
The SDK sends explicit `false` and `true`, and the planner treats `true` as
equivalent to omission for comparison.

The public AI Gateway model response union accepts the `intelligent` balancer
algorithm and preserves its full JSON object for structured output. SDK
generation stops when the generated decoder has a native `intelligent` case.
Remove the intelligent balancer patch entries from `manifest.json` and run
`TestAIGatewayListModelsWithIntelligentRouting` against the native SDK to check
that the model page and balancer configuration survive in JSON and YAML.

AI Gateway Settings PATCH requests use `optionalnullable.OptionalNullable`
for `access_policy_engine`, `budget_status` and `observability`. Omission
preserves the stored record. An explicit null clears it. An object replaces
the entire record, including any nested fields. The SDK getters retain
their pointer types. Check the field's `IsSet` and `IsNull` methods when
the distinction matters. The PATCH request uses `omitzero` on `labels` to
send an explicit empty map when clearing labels. The server rejects null
for labels. The GET response and PUT request are unchanged.
Remove these replacements when upstream passes the Settings wire test.

AI Gateway OpenID Connect auth strategies patch only
`upstream_access_token_header` in the generated request and response config
structs. That field uses `optionalnullable.OptionalNullable[string]` with
`omitempty` and no serializer default. Omission stays omitted, explicit null
stays null, and explicit strings (including `authorization:bearer`) are kept.
Its getter still returns `*string`; inspect the field's `IsSet`/`IsNull` methods
when presence matters. Go constructors assigning this field use
`optionalnullable.From` instead of a bare pointer.

SDK v0.88.0 split the generated request and response OIDC config structs into
separate files (`aigatewayauthstrategyopenidconnect.go`,
`aigatewayauthstrategyopenidconnectresponse.go`) with renamed types
(`AIGatewayAuthStrategyOpenIDConnectConfig`,
`AIGatewayAuthStrategyOpenIDConnectResponseConfig`, replacing
`AIGWOpenIDConnectGeneratedConfig`/`AIGWOpenIDConnectGeneratedConfigOutput`).
The patch now targets each file independently with its own import and field
replacement rather than one shared file with a `count: 2` field replacement;
all replacements require exactly one match by default.

All other OIDC fields retain their generated types, getters, JSON tags, and
SDK defaults. Nested models and unknown-field handling remain unchanged. The
patch does not change the global SDK serializer. Existing `post_generation`
entries replace each file's import, field declaration, getter, and
documentation type cell. Missing, extra, or partially patched matches fail
before any files are written.

Wire regressions compare all non-header output against fixtures recorded with
the unmodified v0.84.0 OIDC models. They cover minimal configs, existing access
control/principal/header mappings, nested Redis/JIT/token-exchange settings,
and explicit values through create, update, and response serialization. Each
case also checks omitted/null/default/custom header values. The baseline
fixture intentionally includes existing SDK defaults and empty-array omission;
only `upstream_access_token_header` is excluded from the baseline comparison.

Review changed generated text before updating the literal replacements when
upgrading the SDK. Remove this correction when upstream preserves this field's
presence without inventing a default.

Typed construction tests use `kongctl_sdk_patched` because Speakeasy compiles
an intermediate unpatched SDK before the post-generation hook runs.
`make generate.sdk` runs them automatically through `make test.kongctl-patches`
immediately after the patch hook. Normal wire tests also run without the tag.

The internal-only `CreatePortal.create_default_content` field also stays
omitted when unset. Its tag replacement skips public SDKs where the field is
absent, but fails on unexpected tags or types when the field is present.
The same rule preserves omitted internal `spec_format` query parameters on
API-version create, update, and fetch requests. Explicit JSON/YAML selections
remain supported.

Kong Identity operations (directories, principals, groups, credentials,
Trusted IdPs, Token Vault keys/providers/credentials) no longer need an SDK
patch for regional routing. Through v0.87.0, upstream generation copied a
hardcoded `us.api.konghq.com` operation-level server into these 81
operations, overriding `--base-url`/`--region` (kongctl#2790,
Kong/platform-api#4006). The v0.88.0 OAS update removes those operation
servers upstream, so generated code now resolves the base URL from SDK
configuration like other operations. `identity_regional_routing_test.go.txt`
is a plain wire regression, not a patch: it exercises every method on the
nine affected API groups against US/EU/AU/custom base URLs, with and without
a per-operation override, and asserts the request host matches. No overlay
backs it. If a future upstream regression reintroduces hardcoded identity
servers, this test fails and a targeted overlay removing `servers` for the
affected tags (as previously prototyped) should be reinstated.

Key-auth PATCH (`PartialAppAuthStrategyConfigKeyAuth`, introduced in SDK
v0.90.0) preserves omitted `allow_key_import`. Updating only `key_names` or
`ttl` must not reset an existing strategy's import setting to `false`.
Explicit `true` and `false` remain supported. The overlay only changes the
partial-update schema; the create schema keeps its `false` default.

`konggroupmember.go`'s generated discriminator (SDK v0.90.0) requires the new
`entity_type` field and rejects legacy group-membership responses that only
send the deprecated `type`. A targeted replacement falls back to `type` when
`entity_type` is absent, so both response shapes keep decoding. The selected
variant's own generated `UnmarshalJSON`
(`kongprincipalentitygroupmember.go`/`konggroupentitygroupmember.go`) also
hardcodes `entity_type` and `kind` as required fields; a second targeted
replacement drops both from that list, keeping only `id` required, since
legacy responses have neither. Remove these replacements once upstream
guarantees `entity_type`/`kind` are always present, or once this repo no
longer needs to read data from before their rollout.

## Prepare and generate a patched SDK

Use a separate, clean SDK checkout based on the release being upgraded. Install
Python 3.9+, mise, and the SDK generation prerequisites. Commit this bundle in
kongctl first so the SDK records an exact source revision.

From kongctl:

```sh
python3 tools/sdk-patches/apply.py prepare /absolute/path/to/sdk-konnect-go
```

The command copies the bundle into the SDK's `kongctl-patches/` directory,
records its kongctl commit and file hashes, registers the overlays in the
Speakeasy workflow, installs regression tests, and adds a post-generation hook
to the SDK Makefile. Existing upstream overlays and fixes remain in place.

From the prepared SDK checkout:

```sh
mise trust
mise install
CGO_ENABLED=0 GOFLAGS=-buildvcs=false mise exec -- make generate.sdk
CGO_ENABLED=0 go test . ./models/... ./internal/... ./pkg/...
CGO_ENABLED=0 go test -tags=kongctl_sdk_patched .
make test.unit
```

Generation applies the overlays before generating Go code, then runs the
targeted replacements after upstream post-generation fixes. Replacements fail
if the expected field changes; they also accept an already patched field.
The Speakeasy version is pinned in the manifest. Generation must use that
version rather than whichever executable happens to be on the shell's PATH.

In a linked SDK worktree, Speakeasy may require fetching the baseline generation
snapshot recorded in the release's workflow lockfile before generation.

For a public AI Gateway prerelease preview, pin a Platform API revision and
set `info.x-latest-public-runtime-version` in the local AI Gateway spec to the
target runtime. Run Platform API's public `tools/gen_go_sdk.sh`, then apply
this patch bundle in an `sdk-konnect-go` checkout. Push the result to a preview
branch and require its pseudo-version directly in kongctl.

Commit the snapshot, workflow changes, generated SDK code, and regression tests
to `patch/v<VERSION>/targeted-patch-defaults`, then push the SDK branch. Update
kongctl's `go.mod` requirement to that commit's Go pseudo-version, refresh
`go.sum` and vendoring, and run kongctl's local gates and relevant live scenarios
before pushing kongctl. The SDK branch is consumed by commit; it is not released.
Require the public patched version directly rather than selecting it only with
`replace`: downstream Go extension modules do not inherit replacement directives.
Run `go mod tidy` in `docs/examples/extensions/go` and `make test-extension-go`
to verify the example inherits the patched SDK and builds with committed metadata.

Run the patch-tool checks with:

```sh
python3 -m unittest discover -s tools/sdk-patches -p '*_test.py'
```

Live scenarios can create or delete Konnect resources. Use the configured test
profile and scope cleanup to the scenario's resources.

Development Identity APIs accept `managed_by` when importing principal/group
keys, and support explicit null for key names on PATCH. Targeted model patches
use `optionalnullable.OptionalNullable[string]` for update names on both the
principal and (since SDK v0.90.0, which split group key updates into their own
`UpdateGroupKeyBody` schema) group key update bodies. Wire tests verify
imported metadata, null-key removal, and omitted/null/scalar names. The client
retains its existing ownership convention; API mutability alone does not
authorize adoption or ownership transfer.

SDK v0.90.0 added a `managed_by` ownership field natively across most
Create/Update identity, portal, and cloud-gateway request and response
bodies (an additive, zero-value-omits field kongctl does not yet set). The
imported-key `managed_by` request patch this previously required on
`CreatePrincipalKeyBodyImported` was dropped as obsolete now that upstream
generates the identical field itself.
