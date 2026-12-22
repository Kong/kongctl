# `kongctl` Declarative Resource Reference

[stored-env]: declarative/environment-values.md#storing-typed-environment-values-in-plans

This document is a reference for `kongctl` declarative
configuration. It lists supported resource types and common field-level values.
Resource configurations are provided as YAML files and can be expressed as one
or more files passed to `kongctl` declarative commands.

The definitive schema for the version of `kongctl` you are using is generated
by the CLI itself:

```sh
kongctl explain api
kongctl explain portal.identity_providers --output yaml
kongctl scaffold api
```

Use `kongctl explain` to confirm accepted field names, required fields,
preferred YAML tags, root keys, and nested or root declaration support. Use
`kongctl scaffold` to generate starter YAML for a resource path. If this page
differs from the installed CLI, follow the CLI output.

See the [declarative configuration guide](declarative.md) for information on
the feature, commands, and options.

## Hosted Mesh control planes

The root collection is `mesh_control_planes`. Specify `ref`, `name`, and
`version` (`v2` or `v3`). Optional fields include `id` for an existing
remote plane, `description`, `labels`, create-time `features`, and
`kongctl` namespace and protection. Supported features are `MeshCreation`
and `HostnameGeneratorCreation`, each with its corresponding configuration
object and an explicit `enabled` flag. Use
`kongctl explain mesh_control_plane` for the complete schema and see
[hosted Mesh management](mesh.md#manage-hosted-control-planes) for lifecycle
behavior.

## File-level defaults (`_defaults`)

Use `_defaults.kongctl` to apply default `namespace` and `protected` metadata
to namespace-bearing resources, including AI Gateway models, in this file.
Resource-level `kongctl` values override
these defaults.

```yaml
_defaults:
  kongctl:
    namespace: platform-team
    protected: false
```

## Configuration templates (`_templates` and `_extends`)

Define reusable configuration blocks under the top-level `_templates` key and
select one from a resource or nested configuration block with `_extends`:

```yaml
_templates:
  private-portal:
    authentication_enabled: true
    default_api_visibility: private

portals:
  - _extends: private-portal
    ref: developer-portal
    name: Developer Portal
```

Templates are shared across all sources loaded by one command. Consumer
configuration blocks recursively override inherited configuration blocks;
scalars, sequences, explicit `null`, and values of a different type replace the
inherited value. Sequences never append. See
[Configuration Templates](declarative/templates.md) for
inheritance, discovery, merge, tag, and sync-scope behavior.

## YAML Tags

Use tags in field values to load content or select related resources. Read
only the relevant language reference when authoring a field:

- [File values](declarative/files.md): `!file`, `!oas`, extraction,
  and path boundaries.
- [Environment values](declarative/environment-values.md): deferred strings,
  stored typed values, and saved-plan behavior.
- [Write-only secrets](declarative/secrets.md): `!secret`, deferred sources,
  composition, and intentional rotation.
- [References and lookups](declarative/references.md): `!ref`, `_external`,
  `!lookup`, the `!external` alias, scoped parents, and supported tag nesting.

`!ref resource-ref` selects the resource's ID by default. Use
`!ref resource-ref#field` for a declared scalar field. Boolean and numeric
values retain their types in arbitrary payload values; string destinations
must be compatible.

API foreign keys, such as `portal_id`, and root-level parent selectors, such
as `api` on `api_versions`, have different field names. See
[parent selectors](declarative/configuration.md#parent-selectors-and-references)
for nested and root-level declarations and release compatibility guidance.
Run `kongctl explain <resource>.<field>` to confirm targets, selectors, and
scope requirements for your installed version.

The `string (uuid)` and `array[string(uuid)]` annotations in this reference
are API value types. Prefer references over literal UUIDs when the target is
also declared in your configuration.

## Audit Logs

Audit-log webhook destinations are organization-scoped Konnect resources.
Declarative config supports them as external references so managed portal
audit-log webhooks can point at destinations created elsewhere.

```yaml
audit-logs:
  destinations:
    - ref: string
      _external:
        id: string # destination UUID, or use selector
        selector:
          matchFields:
            name: string
```

Only `_external.id` and `_external.selector.matchFields.name` are supported.
Audit-log webhook destinations cannot declare `kongctl` metadata and are not
created, updated, or deleted by declarative apply.

## APIs

[API Specification](https://developer.konghq.com/api/konnect/api-builder/v3/#/operations/create-api)
[Example](examples/declarative/basic/api.yaml)

```yaml
apis:
  - ref: string
    name: string required (1-255 chars)
    _external: # alternative to managed API fields
      id: string # API UUID, or use selector.matchFields.name
    description: string (nullable)
    version: string (1-255 chars, nullable)
    slug: string (pattern: ^[\w-]+$, nullable)
    labels: object [string]string
      key: value
    attributes: object [string]array[string]
      key:
        - value
    versions: # https://developer.konghq.com/api/konnect/api-builder/v3/#/operations/create-api-version
      - ref: string
        version: string
        spec: !file ./specs/api.yaml # required (OpenAPI or AsyncAPI content; json or yaml)
    publications: # https://developer.konghq.com/api/konnect/api-builder/v3/#/operations/publish-api-to-portal
      - ref: string
        portal_id: string required (uuid) # prefer: !ref <portal-ref>
        auto_approve_registrations: boolean
        auth_strategy_ids: array[string(uuid)] (nullable, max 1 item) # prefer: !ref values
        visibility: One of (public | private)
    implementations: # https://developer.konghq.com/api/konnect/api-builder/v3/#/operations/create-api-implementation
      - ref: string
        type: service # optional when the service payload is present
        service:
          id: string required (uuid) # prefer: !ref <gateway-service-ref>
          control_plane_id: string required (uuid) # prefer: !ref <control-plane-ref>
      - ref: string
        type: control_plane # optional when the control_plane payload is present
        control_plane:
          # prefer: !ref <control-plane-ref>
          control_plane_id: string required (uuid)
    documents: # https://developer.konghq.com/api/konnect/api-builder/v3/#/operations/create-api-document
      - ref: string
        content: string required (markdown) # prefer: !file ./docs/page.md
        title: string
        slug: string (pattern: ^[\w-]+$)
        status: One of (published | unpublished)
        parent_document_id: string (uuid, nullable) # prefer: !ref <document-ref>
        children:
          - ref: string
            content: string required (markdown) # prefer: !file ./docs/page.md
            title: string
            slug: string (pattern: ^[\w-]+$)
            status: One of (published | unpublished)
```

API specifications must be declared on API versions with `versions[].spec` or
root-level `api_versions[].spec`; `apis[].spec_content` is not supported in
declarative configuration.

An external API can own managed versions, publications, implementations, and
documents in the same manifest. kongctl resolves the API identity and plans
only its declared children; it never creates, updates, or deletes the API.
Root-level API children can use `api: !lookup name:Shared API` as the anonymous
equivalent.

Each API implementation must define exactly one of `service` or
`control_plane`. When `type` is present, it must match the selected payload.

## Application Auth Strategies

[API Specification](https://developer.konghq.com/api/konnect/application-auth-strategies/v2/#/operations/create-app-auth-strategy)
[Example](examples/declarative/portal/auth-strategies.yaml)

```yaml
application_auth_strategies:
 - ref: string
   _external: # alternative to managed strategy fields
     id: string # strategy UUID, or use selector by name/display_name
```

External application auth strategies are identity-only declarations. They can
be referenced from `portals[].default_application_auth_strategy_id` and
`apis[].publications[].auth_strategy_ids`. For a one-off relationship, use
`!lookup`, for example:

```yaml
auth_strategy_ids:
  - !lookup name:Shared Auth
```

Managed application auth strategies use the following fields:

```yaml
application_auth_strategies:
 - ref: string
   name: string required
   display_name: string required
   strategy_type: One of (key_auth | openid_connect) required
   configs: object required
     key-auth: # if strategy_type: key_auth
       key_names: array[string] required (1-10 items)
       ttl: object
         value: integer required (minimum: 1)
         unit: One of (days | weeks | years) required
     openid-connect: # if strategy_type: openid_connect
       issuer: string (url, max 256 chars) required
       credential_claim: array[string] required (max 10 items)
       scopes: array[string] required (max 50 items)
       auth_methods: array[string] required (max 10 items)
   dcr_provider_id: string (uuid, nullable; openid_connect only) # prefer: !ref <dcr-provider-ref>
   labels: object [string]string
     key: value
```

## Kong Identity

Declare directory resources under `identity.directories` and issuers under
`identity.auth_servers`. Directory children include principals, identities,
ordinary groups/memberships, basic-auth usernames, generated API keys,
Trusted IdPs and Token Vault configuration. Auth Servers contain scopes,
claims and OAuth clients. Principal API keys also support `type: imported`
with create-only deferred `secret` sources. See the
[imported-key example](examples/declarative/identity/README.md#imported-principal-api-keys)
for creation, rotation, saved plans and dump limitations. Imported group keys
remain unsupported.

Use `kongctl explain identity` to discover accepted fields and
`kongctl scaffold identity.principals` for a principal starting point. Grouped
collections support explicit parent refs; examples use nested declarations:

```yaml
identity:
  directories:
    - ref: default-directory
      _external:
        selector:
          matchFields:
            name: default
      principals:
        - ref: support-worker
          display_name: Support worker
          type: agent
```

Principals support `user`, `agent` or an unclassified type. Type is immutable
after creation; omitting it preserves the existing type, and explicit null
cannot clear an existing classification. Their namespace/ref is persisted
remotely because display names are not unique. External principal
references require UUIDs; declared principal IDs are assertions, not adoption.
Public `metadata`, public labels and KongCTL ownership serve separate purposes.

Vault is grouped as `vault.enabled`, `vault.keys` and `vault.providers` beneath
a managed directory. Providers can contain static `shared_credentials`.
Trusted IdPs use the directory's `trusted_idps` collection. These resources
inherit directory authority; they do not store independent ownership metadata.

Auth Servers require explicit `name` and `audience`. Scopes and claims inherit
server authority; OAuth clients have independent label ownership. Generated
key/client secrets require private execution capture with
`--secret-output-dir`; dumps do not export secret material.

See [Identity resource behavior][identity-behavior] for lifecycle constraints
and [workflow examples][identity-examples] for complete manifests.

## DCR Providers

[API Specification](https://developer.konghq.com/api/konnect/application-auth-strategies/v2/#/operations/create-dcr-provider)

```yaml
dcr_providers:
 - ref: string
   name: string required
   display_name: string
   provider_type: One of (auth0 | azureAd | curity | okta | http) required
   issuer: string (url, max 256 chars) required
   dcr_config: object required
   labels: object [string]string
     key: value
```

## Catalog Services

[API Specification](https://developer.konghq.com/api/konnect/service-catalog/v1/#/operations/create-catalog-service)
[Example](examples/declarative/catalog/service.yaml)

```yaml
catalog_services:
 - ref: string
   name: string required (1-120 chars, pattern: ^[0-9a-z.-]+$)
   display_name: string required (1-120 chars)
   description: string (max 2048 chars)
   labels: object [string]string
     key: value
   custom_fields: object
     key: value
```

## Dashboards

[Custom Dashboards](https://developer.konghq.com/custom-dashboards/)
[Example](examples/declarative/analytics/dashboards/dashboard.yaml)

Dashboard names do not need to be unique in Konnect, but `kongctl` follows the
same resource matching pattern used elsewhere in declarative configuration.
When planning against live state, it considers dashboards with the matching
`KONGCTL-namespace` label and matches the desired dashboard by name. Avoid
duplicate dashboard names within a kongctl namespace.

Dashboard resources are declared under the `analytics` grouping key.

For dashboards created in the Konnect UI, first run
`kongctl adopt analytics dashboard` with the dashboard ID to apply the
namespace label, then run `kongctl dump declarative` with
`--resources=analytics.dashboards` and `--default-namespace <name>` to generate
declarative configuration. Name-based adoption fails if the name matches
multiple dashboards.

Use the dashboard definition JSON exported from Konnect as the `definition`
value. The field accepts that API-shaped object either inline or loaded from a
JSON/YAML file with `!file`; `kongctl` sends the parsed object as the dashboard
definition without translating it to another schema. `!file` is preferred for
larger dashboard definitions.

```yaml
analytics:
  dashboards:
    - ref: string
      name: string required
      definition: object required # prefer: !file ./definitions/dashboard.json
        tiles: array[object] required
        preset_filters: array[object]
      labels: object [string]string
        key: value
```

When the exported JSON includes the full API response, use `#definition` to
extract the payload expected by the dashboard API:

```yaml
analytics:
  dashboards:
    - ref: traffic-summary
      name: Traffic Summary
      definition: !file ./exports/traffic-summary.json#definition
```

## Control Planes

Managed control planes require an explicit, nonblank `name`. The local `ref`
does not supply a default name. For manifests that previously omitted `name`,
add `name` equal to the previous `ref` to preserve the existing Konnect name.
External control planes may omit `name`; with `_deck`, kongctl uses the
external name selector or looks up the resolved control plane ID in Konnect.

[API Specification](https://developer.konghq.com/api/konnect/control-planes/v2/#/operations/create-control-plane)
[Example](examples/declarative/control-plane/control-plane.yaml)

```yaml
control_planes:
 - ref: string
   name: string required
   description: string
   cluster_type: >-
     One of (CLUSTER_TYPE_CONTROL_PLANE |
     CLUSTER_TYPE_K8S_INGRESS_CONTROLLER |
     CLUSTER_TYPE_CONTROL_PLANE_GROUP |
     CLUSTER_TYPE_SERVERLESS |
     CLUSTER_TYPE_SERVERLESS_V1)
   auth_type: One of (pinned_client_certs | pki_client_certs)
   cloud_gateway: boolean
   proxy_urls: array[object]
     - host: string required
       port: integer required
       protocol: string required
   labels: object [string]string
     key: value
   _deck:
     files: array[string]
     flags: array[string]
   _external:
     selector:
       matchFields:
         name: string
     requires:
       deck: boolean
   gateway_services:
     - ref: string
       # _external only, Kong Gateway resources are managed by deck
       _external:
         selector:
           matchFields:
             name: string
   # API: create-dataplane-certificate
   data_plane_certificates:
     - ref: string
       cert: string required # prefer: !file ./certs/data-plane.pem
```

Control plane data plane certificates can also be declared as root resources.
The certificate contents identify a certificate within its control plane when
a certificate ID is not available. The `cert` field supports `!file` and
`!env`.

```yaml
control_plane_data_plane_certificates:
 - ref: string
   control_plane: string required # control plane ref
   cert: string required # prefer: !file ./certs/data-plane.pem
```

## Cloud Gateways

Declare hosted AI Gateway runtimes in the root
`cloud_gateways` collection. Use
`control_plane_id: !ref <ai-gateway-ref>#id` to associate the runtime with a
declared AI Gateway. A configuration owns the complete `dataplane_groups` list
for its control plane and geo.

Use `type: ai` and pair `kind: dedicated.v0` with a `managed` AI Gateway, or
pair `kind: serverless.v1` with a `serverless` AI Gateway. Dedicated groups
require `cloud_gateway_network_id`. Use a literal ID, `!env`, an inline
`!lookup`, or a `!ref` to a root `cloud_gateway_networks` declaration.
Set `api_access` to `public` or `private` for Dedicated. Serverless omits
both the network field and `api_access`.

The network collection accepts `_external.id` or an exact
`_external.selector.matchFields` lookup. Lookup fields include `name`,
`region`, and `cloud_gateway_provider_account_id`. Configure all the fields
needed to select a single network. Existing networks retain their own
lifecycle and ownership.

Use `kongctl plan` and `kongctl apply` to review and provision a runtime.
Apply reports the proxy hostnames when the deployment is ready. Reapply an
unchanged manifest to check for drift. To deprovision the runtime and keep
its AI Gateway, apply `dataplane_groups: []`.

Use `kongctl get cloud-gateways` to list the current deployments visible to
your profile and `kongctl get cloud-gateway <configuration-id> -o json` to
inspect one configuration, including group state and proxy hostnames.
`kongctl list cloud-gateways` also lists the deployments.

See the [hosted AI Gateway examples](examples/declarative/ai-gateway/hosted/)
for complete Dedicated and Serverless manifests.

## Access policies

Use the root collection `policies.acls` for organization-wide access control
lists in the Konnect Policies API. The `policies` field under an AI Gateway
manages a separate set of gateway policies.

AI Gateway 2.4 evaluates organization ACLs when its
`access_policy_engine.enabled` setting is `true`. The default is `false`.
Applying `policies.acls` leaves that setting unchanged.

A `definition` includes `display_name`, `effect`, and `resources`. Its optional
`anchor` limits the subject to one Identity group or principal, or to all
subjects of one type. A `raw` ACL includes `display_name` and `cedar_policy`.
Use inline Cedar or load a file with `!file`.

Each ACL requires a stable `ref`. Kongctl stores ownership, the namespace,
the ref, and protection in `managed_by`. Use `labels` for your own metadata.
To rename an ACL, keep the ref and namespace and change `display_name`.
Remove `kongctl.protected` in a separate apply before you edit or delete a
protected ACL.

Konnect replaces the entire ACL on update. Before writing, kongctl reads
the ACL again. If its writable fields changed since planning, generate a
new plan and review the diff before applying it.

In sync mode, omit `policies.acls` to leave ACLs alone. An explicit
`policies: {acls: []}` removes managed ACLs in the selected namespace.
Review `kongctl diff --mode sync` before you use an empty list.

See the [access policy examples](examples/declarative/policies/) for
directory references, resource selectors, read commands, and cleanup.

## AI Gateways

This section covers the root AI Gateway resource backed by the Konnect
`/v1/ai-gateways` API, AI Gateway Model Providers, AI Gateway Models, AI
Gateway Auth Strategies, AI Gateway MCP Servers, AI Gateway Agents, AI
Gateway Consumers, AI Gateway Consumer Credentials, AI Gateway Consumer Groups,
AI Gateway Config Stores, AI Gateway Config Store Secrets, AI Gateway Vaults,
AI Gateway Datastores,
AI Gateway Data Plane Certificates, runtime Certificates, CA Certificates, and
SNIs. Use
`kongctl explain ai_gateway --output yaml`,
`kongctl explain ai_gateway.settings --output yaml`,
`kongctl explain ai_gateway_model_provider --output yaml`,
`kongctl explain ai_gateway_auth_strategy --output yaml`,
`kongctl explain ai_gateway.agents --output yaml`,
`kongctl explain ai_gateway.consumers --output yaml`,
`kongctl explain ai_gateway.consumers.credentials --output yaml`,
`kongctl explain ai_gateway.consumer_groups --output yaml`,
`kongctl explain ai_gateway.models --output yaml`,
`kongctl explain ai_gateway.mcp_servers --output yaml`,
`kongctl explain ai_gateway.config_stores --output yaml`,
`kongctl explain ai_gateway.config_stores.secrets --output yaml`,
`kongctl explain ai_gateway.vaults --output yaml`,
`kongctl explain ai_gateway.datastores --output yaml`, and
`kongctl explain ai_gateway.data_plane_certificates --output yaml`,
`kongctl explain ai_gateway.certificates --output yaml`,
`kongctl explain ai_gateway.ca_certificates --output yaml`, and
`kongctl explain ai_gateway.snis --output yaml` as the authoritative schemas.

The `ref` value is a local declarative identifier used by kongctl for
references and planning. Use `name` as the stable Konnect API name for the AI
Gateway. Managed AI Gateways match only by `name` within their namespace;
neither `ref`, UUID refs, nor `display_name` provide a fallback match. Changing
`name` declares a different gateway. In sync mode, the previous gateway is
eligible for deletion if it is no longer declared in the selected scope.
Managed AI Gateways require an explicit `name`; kongctl does not derive it
from `ref`. Use `display_name` for the human-readable name shown in Konnect.
AI Gateway Model Providers, Auth Strategies, Policies, Agents, Consumers,
Consumer Credentials, Consumer Groups, Models, MCP Servers, Config Stores,
and Vaults use their required `name` field as the stable Konnect child name.
Each of these named resources requires a nonempty `name`, even when `ref`
is present. This applies to all model, MCP server, and vault variants.
These resources match only by `name` within their parent gateway, except
Consumer Credentials, which match within their parent consumer. UUID refs
and cached IDs do not override the declared name or retain a differently
named resource during sync. Config Store names are immutable after creation.
AI Gateway Data Plane Certificates use their required `title` field as the
stable Konnect child name and match only by title within their gateway.
UUID refs and cached IDs do not override the declared title. A changed title
declares a different certificate and sync can delete the previous one.
Models, providers, auth strategies, policies, custom policy definitions,
agents, MCP servers, vaults, consumers, consumer groups, CA certificates, and
SNIs accept independent `kongctl` namespace/protection metadata stored in
`managed_by`. Other child entries retain their existing inherited scope.

A gateway has one optional `settings` block. It inherits the gateway's
namespace and protection. Omit `ref`, `name`, and `kongctl` inside this block.
The access policy engine, budget status, and observability require a minimum
runtime of `2.4`.
Both `apply` and `sync` leave omitted groups alone. Each supplied group
replaces that entire group. To reset a group to its server defaults, use
`null`. To remove settings labels, use `labels: {}`. See the
[settings example](examples/declarative/ai-gateway/settings/) for reads,
resets, and exports.

When upgrading configurations that relied on UUID refs or display-name
matching, explicitly set each gateway and name-bearing child's `name` to its
existing API name before applying or syncing. A local `ref` can remain
unchanged. Review the plan for unexpected CREATE or DELETE actions before
executing it.

Changing a name declares a different resource, rather than renaming the
existing one. Sync can delete the previous resource when its name is no
longer declared in scope. Update references in dependent resources, including
model providers, auth strategies, policies, MCP server sources, config stores,
and consumer groups. Newly named config stores need secret value sources for
their declared secrets; newly named credentials need their required creation
fields. Existing secret values and credentials are not copied automatically.
The legacy `name = ref` defaults for these children have been removed. For
each existing declaration without a name, add `name` with the actual Konnect
API name. If the resource was originally created using the old fallback,
that name will normally equal the original `ref`; keep the local `ref` and
its dependent references unchanged. Explicit names supplied by configuration
templates remain supported. Dumps and scaffolded manifests include names.

Changing a consumer `name` declares a new consumer, not a rename. In sync mode,
deleting the old consumer also removes its credentials; existing API keys for
that consumer stop authenticating. Credentials for the new consumer must be
configured explicitly. To change only its visible label while retaining its
identity and credentials, update `display_name` and keep `name` unchanged.

For AI Gateway Policies, `display_name` must be explicitly provided in both
nested and root-level declarations; kongctl does not infer it from `name` or
`ref`.

For AI Gateway Models, `targets[].provider` must match an AI Gateway
Model Provider `name` under the parent gateway. The model provider can already
exist or be declared in the same gateway configuration.

For AI Gateway Agents, Consumers, Consumer Groups, Models, and MCP Servers,
`policies` entries reference AI Gateway Policies under the same parent gateway.
Existing Konnect policy names or IDs can be supplied as strings. Declarative
references should use `!ref <policy-ref>` so the relationship is explicit and
same-plan policy creates are ordered and resolved.

For AI Gateway Agents, Models, and MCP Servers, authentication is configured
through AI Gateway Auth Strategies. Reference providers from
`access.auth_strategies` with `!ref <auth-strategy-ref>` so same-plan
provider creates are ordered and resolved. MCP Server `access` also supports
OAuth access-token claim selection and protected-resource metadata. The
`conversion-only` MCP Server type does not support `access`.

For AI Gateway Auth Strategies, Policies, Agents, Consumers, Consumer
Groups, MCP Servers, Config Stores, Vaults, Data Plane Certificates, runtime
Certificates, CA Certificates, and SNIs,
root-level declarations must include `ai_gateway`, while nested declarations
inherit the parent gateway. AI Gateway Consumer Credentials are children of AI
Gateway Consumers; root-level
declarations must include `ai_gateway_consumer`, while nested declarations
inherit the parent consumer. Omit `auth_strategies`, `policies`, `agents`,
`consumers`, `credentials`, `consumer_groups`, `mcp_servers`, `vaults`, or
`data_plane_certificates`, `certificates`, `ca_certificates`, or `snis` to
leave existing child resources unmanaged during sync. Config Store Secrets are
children of Config Stores; root-level
declarations must include `ai_gateway_config_store`, while nested declarations
inherit the parent store. Omit `secrets` to leave existing secrets unmanaged.
Use `auth_strategies: []`, `policies: []`, `agents: []`,
`consumers: []`, `credentials: []`, `consumer_groups: []`, `mcp_servers: []`,
`config_stores: []`, `secrets: []`, `vaults: []`, or
`data_plane_certificates: []`, `certificates: []`, `ca_certificates: []`, or
`snis: []` under a specific parent to sync-delete that child type. Root-level
`ai_gateway_auth_strategies: []`,
`ai_gateway_policies: []`, `ai_gateway_agents: []`,
`ai_gateway_consumers: []`, `ai_gateway_consumer_credentials: []`,
`ai_gateway_consumer_groups: []`, `ai_gateway_mcp_servers: []`,
`ai_gateway_config_stores: []`, `ai_gateway_config_store_secrets: []`,
`ai_gateway_vaults: []`, and
`ai_gateway_data_plane_certificates: []`, `ai_gateway_certificates: []`,
`ai_gateway_ca_certificates: []`, and `ai_gateway_snis: []` are rejected
because they do not identify a parent resource.


For independently owned families, empty nested sync collections remove only
that source namespace's unprotected owned children. Credentials follow their
consumer's ownership. Group membership remains a group-owned full set, including
foreign consumers; omission preserves and `[]` clears membership. Runtime
certificate federation is deferred pending a metadata-only PATCH API. See
[remaining child ownership and API limits](ai-gateway-remaining-child-ownership.md).

```yaml
ai_gateways:
 - ref: string
   name: string required
   display_name: string required
   description: string
   min_runtime_version: string
   proxy_urls: array[object]
     - host: string required
       port: integer required
       protocol: string required
   labels: object [string]string
     key: value
   kongctl:
     namespace: string
     protected: boolean
   settings:
     access_policy_engine:
       enabled: boolean
     budget_status:
       exposed: boolean
     observability:
       access_logs:
         enabled: boolean
       payload_capture:
         enabled: boolean
         sampling_rule: string
     labels: object [string]string
   model_providers:
     - ref: string
       name: string required
       type: string required
       display_name: string required
       config: object required
       labels: object [string]string
         key: value
         key: value
   auth_strategies:
     - ref: string
       name: string required
       type: key-auth # or openid-connect
       display_name: string required
       config: object required
       labels: object [string]string
         key: value
         key: value
   policies:
     - ref: string
       name: string required
       type: string required
       display_name: string required
       enabled: boolean
       global: boolean
       config: object required
       labels: object [string]string
         key: value
         key: value
   agents:
    - ref: string
      name: string required
      type: a2a # or http
      display_name: string required
      enabled: boolean
      config:
        url: string required
        route: object
        max_request_body_size: integer
        logging: object
      policies:
       - !ref policy-ref
      acls: object
      labels: object [string]string
        key: value
        key: value
   consumers:
    - ref: string
      name: string required
      type: api-key # or oauth
      display_name: string required
      custom_id: string
      policies:
       - !ref policy-ref
      labels: object [string]string
        key: value
        key: value
      credentials:
       - ref: string
         name: string required
         type: api-key
         display_name: string required
         ttl: integer
         labels: object [string]string
           key: value
           key: value
   consumer_groups:
    - ref: string
      name: string required
      display_name: string required
      policies:
       - !ref policy-ref
      labels: object [string]string
        key: value
        key: value
   models:
    - ref: string
      type: model # or api
      name: string required
      display_name: string required
      enabled: boolean
      config:
        route: object required
        listed: boolean # type model only, 2.4+, defaults to true
        model: object required
      formats:
       - type: string required
      targets:
       - name: string required
         provider: string required # provider name in parent AI Gateway
         config:
           type: string required
      policies:
       - !ref policy-ref
      capabilities: array[string]
      labels: object [string]string
        key: value
      access:
        acl_attribute_type: consumer # or oauth_access_token
        access_token_claim_field: string # required for oauth_access_token
        acls: object
        default_tool_acls: object
        auth_strategies:
         - !ref auth-strategy-ref
        metadata: object
   mcp_servers:
    - ref: string
      type: conversion-only # or conversion-listener, listener,
                            # passthrough-listener, upstream-server
      name: string required
      display_name: string required
      enabled: boolean
      config:
        url: string required
      tools:
       - name: string required
         description: string required
         method: string required
         path: string
      policies:
       - !ref policy-ref
      labels: object [string]string
        key: value
      acls: object
   vaults:
    - ref: string
      type: env # or konnect, aws, gcp, azure, conjur, hcv
      name: string required
      description: string
      config: object required
      labels: object [string]string
        key: value
        key: value
   data_plane_certificates:
    - ref: string
      title: string required
      description: string
      cert: string required # prefer !file or !env for PEM data
```

AI Gateway Model Providers can also be declared as root resources. Root-level
model provider declarations must identify the parent AI Gateway with
`ai_gateway`. Basic authentication uses `config.auth.headers`, an array of
`name` and `value` objects. Header `value` fields and other provider credentials
are write-only in Konnect. Declare them with `!secret`; creates send them once,
while updates require `--write-secret` or `--write-secrets` during plan
generation.

```yaml
ai_gateway_model_providers:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   name: string required
   type: string required
   display_name: string required
   config: object required
   labels: object [string]string
     key: value
     key: value
```

AI Gateway Auth Strategies can also be declared as root resources.
Root-level auth strategy declarations must identify the parent AI Gateway
with `ai_gateway`. OpenID Connect `config.client_secret` values are write-only
in Konnect and are skipped during diff calculation because the API does not
return the stored secret. The `config` object documents the supported shorthand
fields but also accepts additional Kong Gateway plugin configuration fields for
advanced use cases. Additional fields are passed through to Konnect, which
validates their names and values. Access-control fields include
`consumer_groups_claim` and `consumer_groups_optional`; upstream claim mapping
can use `upstream_headers_claims` and `upstream_headers_names`. Because the API
updates auth strategies with PUT, kongctl merges fields returned by Konnect
that are omitted from the declarative config into the update body. This keeps
an unrelated update from removing existing access-control configuration.

For OpenID Connect, omitting `config.upstream_access_token_header` on creation
uses the API default, `authorization:bearer`. On updates, omission preserves
a null or string returned by Konnect. Set `upstream_access_token_header: null`
explicitly to clear it.

```yaml
ai_gateway_auth_strategies:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   name: string required
   type: key-auth # or openid-connect
   display_name: string required
   config: object required
   labels: object [string]string
     key: value
     key: value
```

AI Gateway Policies can also be declared as root resources. Root-level policy
declarations must identify the parent AI Gateway with `ai_gateway`.

```yaml
ai_gateway_policies:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   name: string required
   type: string required
   display_name: string required
   enabled: boolean
   global: boolean
   config: object required
   labels: object [string]string
     key: value
     key: value
```

AI Gateway Agents can also be declared as root resources. Include `ai_gateway`
to point at the parent gateway `ref`. Both agent types support independent
namespace/protection and deferred upstream/proxy credentials. See
[agent ownership and migration](ai-gateway-agent-ownership.md).

```yaml
ai_gateway_agents:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   name: string required
   type: a2a # or http
   display_name: string required
   enabled: boolean
   config:
     url: string required
     route: object
     max_request_body_size: integer
     logging: object
   policies:
    - !ref policy-ref
   access:
     acls: object
     auth_strategies:
      - !ref auth-strategy-ref
   labels: object [string]string
     key: value
     key: value
```

AI Gateway Consumers can also be declared as root resources. Include
`ai_gateway` to point at the parent gateway `ref`.

```yaml
ai_gateway_consumers:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   name: string required
   type: api-key # or oauth
   display_name: string required
   custom_id: string
   policies:
    - !ref policy-ref
   labels: object [string]string
     key: value
     key: value
```

AI Gateway Consumer Credentials can also be declared as root resources. Include
`ai_gateway_consumer` to point at the parent consumer `ref`. Credential
`api_key` values are write-only and create-only. Omit `api_key` so Konnect
generates it, or use `!secret` to provide it when creating the credential.
Selecting `api_key` on an existing credential is an error.

```yaml
ai_gateway_consumer_credentials:
 - ref: string
   ai_gateway_consumer: string required # AI Gateway Consumer ref
   name: string required
   type: api-key
   display_name: string required
   api_key: string # optional; requires !secret and is create-only
   ttl: integer
   labels: object [string]string
     key: value
     key: value
```

AI Gateway Consumer Groups can also be declared as root resources. Include
`ai_gateway` to point at the parent gateway `ref`.

```yaml
ai_gateway_consumer_groups:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   name: string required
   display_name: string required
   policies:
    - !ref policy-ref
   labels: object [string]string
     key: value
     key: value
```

For AI Gateway 2.4 or later, set `config.listed: false` on a model to hide
it from model discovery. The gateway can still serve requests to the model.

AI Gateway Models can also be declared as root resources. Include
`ai_gateway` to point at the parent gateway `ref`.

Models have independent namespace and protection through `kongctl`, including
when nested. File defaults apply to models; gateway metadata does not. Ownership
is persisted in reserved lowercase `managed_by` keys. Existing unowned models
require explicit adoption before updates or deletion. See
[AI Gateway model ownership](ai-gateway-model-ownership.md) for sync scope,
migration, and metadata preservation.

```yaml
ai_gateway_models:
 - ref: string
   kongctl:
     namespace: team-a
     protected: false
   ai_gateway: string required # AI Gateway ref
   type: model # or api
   name: string required
   display_name: string required
   enabled: boolean
   config:
     route:
       model: # selector fields are optional
         body_param: model
         values:
           - string
         # header_param: X-Model
         # values:
         #  - string
         # path_param: model
         # values:
         #  - string
     listed: boolean # type model only, 2.4+, defaults to true
     model:
       name_header: boolean
   formats:
    - type: string required
   targets:
    - name: string required
      provider: string required # provider name in parent AI Gateway
      config:
        type: string required
   policies:
    - !ref policy-ref
   capabilities: array[string]
   labels: object [string]string
     key: value
   access:
     acls: object
     auth_strategies:
       - !ref auth-strategy-ref
```

AI Gateway MCP Servers can also be declared as root resources. Include
`ai_gateway` to point at the parent gateway `ref`.

MCP Servers support AWS IAM (SigV4) upstream authentication through
`config.upstream.auth` with `type: aws`. This requires gateway runtime 2.4 or
later for `conversion-only`, `conversion-listener`, and `upstream-server`.
`passthrough-listener` also supports it on earlier runtimes. A `listener`
aggregates sources and does not accept `config.upstream`.

kongctl checks the configuration structure and lets Konnect enforce runtime
support. It does not infer the running gateway version from the declared
`min_runtime_version`. If Konnect rejects the configuration, the execution
error includes its explanation and field-level validation reasons.

For example, add this to an upstream-bearing MCP Server's `config`:

```yaml
upstream:
  auth:
    type: aws
    region: us-east-1
    access_key_id: '{vault://aws/access-key-id}'
    secret_access_key: !secret {source: !env MCP_AWS_SECRET_ACCESS_KEY}
    session_token: !secret {source: !env MCP_AWS_SESSION_TOKEN}
```

AWS credential fields are optional. `secret_access_key` and `session_token`,
when supplied, require deferred
`!secret` declarations or supported public vault references. For
`upstream-server`, also explicitly declare `config.tools_cache_ttl_seconds`.

```yaml
ai_gateway_mcp_servers:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   type: conversion-only # or conversion-listener, listener,
                         # passthrough-listener, upstream-server
   name: string required
   display_name: string required
   enabled: boolean
   config:
     url: string required
   tools:
    - name: string required
      description: string required
      method: string required
      path: string
   policies:
    - !ref policy-ref
   labels: object [string]string
     key: value
   access:
     acl_attribute_type: consumer # or oauth_access_token
     access_token_claim_field: string # required for oauth_access_token
     acls: object
     default_tool_acls: object
     auth_strategies:
      - !ref auth-strategy-ref
     metadata:
       discovery_endpoint: string
       endpoint: string
       authorization_servers: array[string]
       resource: string
       scopes_supported: array[string]
```

AI Gateway Config Stores can also be declared as root resources. Include
`ai_gateway` to point at the parent gateway `ref`.

```yaml
ai_gateway_config_stores:
 - ref: support-store
   ai_gateway: support-gateway
   name: support-store
   display_name: Support-Store
   secrets:
    - ref: support-openai-header
      key: openai-auth-header
      value: !secret {source: !env OPENAI_AUTH_HEADER}
```

Secrets can also be declared at the root. The `value` field is write-only and
must use `!secret` with a deferred source. A declaration or dump may omit
`value` to represent an existing secret without requesting a write. Creating a
missing secret without `value` is rejected. Use `--write-secret
support-openai-header#value` or `--write-secrets` to rotate an existing value.

```yaml
ai_gateway_config_store_secrets:
 - ref: support-openai-header
   ai_gateway_config_store: support-store
   key: openai-auth-header
   value: !secret {source: !env OPENAI_AUTH_HEADER}
```

Use `kongctl get ai-gateway config-stores --gateway-id <id>` (or
`--gateway-name <name>`) to list Config Stores. Add a Config Store ID or name
as the final argument to retrieve one store. Text, JSON, and YAML output are
supported. Use `kongctl get ai-gateway config-stores <store> secrets
--gateway-id <id>` to list safe secret metadata, and append a secret key to
retrieve one secret. The `list` verb supports the same secret-list form.
Secret values are never returned or displayed.

Konnect Vaults can reference a Config Store declared in the same configuration.
The reference is resolved to the Config Store API ID and orders its creation
before the Vault:

```yaml
ai_gateway_vaults:
 - ref: support-vault
   ai_gateway: support-gateway
   type: konnect
   name: support-vault
   config:
     config_store_id: !ref support-store#id
```

AI Gateway Vaults can also be declared as root resources. Include `ai_gateway`
to point at the parent gateway `ref`.

```yaml
ai_gateway_vaults:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   type: env # or konnect, aws, gcp, azure, conjur, hcv
   name: string required
   description: string
   config: object required
   labels: object [string]string
     key: value
     key: value
```

Vault config fields follow the SDK request types for all seven variants.
Use `kongctl explain ai_gateway_vault --output text --extended` to inspect
their fields and `kongctl scaffold ai_gateway_vault` for examples of each
branch. The same configuration works with declarative `diff`, `apply`, and
`sync`.

- `konnect`: requires `config_store_id`; supports Config Store references.
- `env`: supports optional `prefix` and `base64_decode`.
- `aws`: supports `region`, `assume_role_arn`, `endpoint_url`,
  `role_session_name`, and `sts_endpoint_url`.
- `gcp`: requires `project_id`.
- `azure`: requires `vault_uri` and `location`; also supports
  `credentials_prefix`, `client_id`, `tenant_id`, and config `type`.
- `conjur`: requires `account`, `endpoint_url`, and `login`; supports
  write-only `api_key`.
- `hcv`: requires `host`, `port`, and `auth_method`, with additional fields
  depending on the authentication method. Supported methods are `token`,
  `cert`, `jwt`, `approle`, `kubernetes`, `gcp_iam`, `gcp_gce`, `aws_ec2`,
  `aws_iam`, and `azure`.

As of September 15, 2026, the live API rejects the documented HashiCorp
AppRole `role_id` and `secret_id_file` fields, requesting different field
names absent from the SDK/specification. kongctl accepts the documented
fields; live AppRole creation remains blocked by that API discrepancy.

AWS, GCP, Azure, Conjur, and HashiCorp also support `base64_decode`,
`neg_ttl`, `resurrect_ttl`, and `ttl`. TTL values are seconds; the API range
is 0 through 4294967295. For a nonzero `ttl`, use at least 60 seconds.
The SDK supplies documented literal defaults, including AWS
`role_session_name: KongVault` and Azure config `type: secrets`. Specify
these fields to override their defaults where the API permits it.

For example, an AWS vault using role assumption:

```yaml
ai_gateway_vaults:
  - ref: aws-secrets
    ai_gateway: support-gateway
    type: aws
    name: aws-secrets
    config:
      region: us-east-1
      assume_role_arn: arn:aws:iam::123456789012:role/example-role
      role_session_name: kongctl-vault
      ttl: 300
```

An Azure vault must include its location:

```yaml
ai_gateway_vaults:
  - ref: azure-secrets
    ai_gateway: support-gateway
    type: azure
    name: azure-secrets
    config:
      vault_uri: https://example.vault.azure.net
      location: eastus
      type: secrets
```

HashiCorp config is selected by `auth_method`. For token authentication:

```yaml
ai_gateway_vaults:
  - ref: hashicorp-secrets
    ai_gateway: support-gateway
    type: hcv
    name: hashicorp-secrets
    config:
      host: vault.example.net
      port: 8200
      auth_method: token
      token: !secret {source: !env HASHICORP_TOKEN}
```

Use deferred `!secret` sources for vault credentials: Conjur `api_key`,
HashiCorp `token`, certificate `key`, `client_secret`, `secret_access_key`,
and `secret_id`. Public vault references remain supported. Secret values
are omitted from saved plans, diagnostics, and dumps; supply their sources
when applying a dumped configuration that needs credentials.

Unknown config fields and fields belonging to a different vault or
HashiCorp authentication branch are rejected before SDK decoding. This
also applies to Conjur and HashiCorp configs, whose schemas previously
allowed unrecognized keys. API value constraints remain authoritative;
see the [vault API specification][ai-vault-api].

[ai-vault-api]: https://developer.konghq.com/api/konnect/ai-gateway/v1/#/operations/create-ai-gateway-vault

AI Gateway Data Plane Certificates can also be declared as root resources.
Include `ai_gateway` to point at the parent gateway `ref`. There is no update
endpoint for this resource; changing `cert` or `description` for the same
`title` replaces the certificate with a delete followed by a create.

```yaml
ai_gateway_data_plane_certificates:
 - ref: string
   ai_gateway: string required # AI Gateway ref
   title: string required
   description: string
   cert: string required # prefer !file or !env for PEM data
```

Runtime certificates, CA certificates, and SNIs match only by their explicit
`name` within their gateway. UUID refs and cached IDs do not override that
name or retain a differently named resource during sync. Keep the existing
API name when upgrading manifests; changing it declares a different resource.
When changing a certificate name, update referencing SNIs. Sync rejects
deletion of a certificate still referenced by an unchanged SNI; planned SNI
deletion or reassignment must complete before certificate deletion.

Runtime certificates terminate or originate TLS traffic and are distinct from
data plane client certificates. Private keys are write-only. Supply them with
`!secret`; `source` accepts deferred `!env` and `!file` values. A dump preserves
public certificate data and omits `key` and `key_alt`. Creating a certificate
requires `key`. Updating one requires selecting its configured key with
`--write-secret <ref>#key` or `--write-secrets`, because the API update payload
requires the complete certificate/key pair.

```yaml
ai_gateway_certificates:
 - ref: runtime-cert
   ai_gateway: support-gateway
   name: runtime-cert
   cert: !file ./certs/runtime.pem
   key: !secret {source: !file ./certs/runtime-key.pem}
   cert_alt: !file ./certs/runtime-alt.pem
   key_alt: !secret {source: !env RUNTIME_ALT_PRIVATE_KEY}

ai_gateway_ca_certificates:
 - ref: partner-ca
   ai_gateway: support-gateway
   name: partner-ca
   cert: !file ./certs/partner-ca.pem

ai_gateway_snis:
 - ref: support-sni
   ai_gateway: support-gateway
   name: support-sni
   display_name: Support TLS hostname
   hostname: support.example.com
   certificate: !ref runtime-cert#name
```

The SNI `certificate` relationship resolves to the certificate API `name` and
orders same-plan operations safely. Gateway-scoped SNI reads are the canonical
CLI surface: use `kongctl get ai-gateway snis --gateway-id <id>`. The equivalent
commands for runtime certificates and CA certificates are `certificates` and
`ca-certificates`; all support list/get by ID or name and text, JSON, and YAML
output. Certificate-scoped SNI routes are not exposed because they represent
the same SNI resources through a second API path.

## Event Gateways

[API Specification](https://developer.konghq.com/api/konnect/event-gateway/v1/#/operations/create-event-gateway)
[Example](examples/declarative/event-gateway/event-gateway.yaml)

This section is an overview of the Event Gateway resources supported by
`kongctl`. Use `kongctl explain event_gateway --output yaml` as the
authoritative schema for nested Event Gateway resources and fields, and use
`kongctl scaffold event_gateway` to generate starter YAML.

```yaml
event_gateways:
 - ref: string
   name: string required (1-255 chars)
   description: string (max 512 chars)
   min_runtime_version: string (pattern: ^\d+\.\d+$)
   labels: object [string]string
     key: value
   backend_clusters: # https://developer.konghq.com/api/konnect/event-gateway/v1/#/operations/create-event-gateway-backend-cluster
     - ref: string
       name: string required (1-255 chars)
       description: string (max 512 chars)
       authentication: object required
         # anonymous, sasl_plain, sasl_scram, or sasl_aws_iam
         type: string required
         username: string # required for sasl_plain/sasl_scram
         password: string # required for sasl_plain/sasl_scram
         algorithm: One of (sha256 | sha512) # required for sasl_scram
       insecure_allow_anonymous_virtual_cluster_auth: boolean
       bootstrap_servers: array[string] required (address:port)
       tls: object required
         enabled: boolean required
         insecure_skip_verify: boolean
         ca_bundle: string
         tls_versions: array[One of (tls12 | tls13)]
       metadata_update_interval_seconds: integer (1-43200)
       labels: object [string]string
         key: value
   virtual_clusters: # https://developer.konghq.com/api/konnect/event-gateway/v1/#/operations/create-event-gateway-virtual-cluster
     - ref: string
       name: string required (1-255 chars)
       description: string (max 512 chars)
       destination: object required
         id: string (uuid) # oneOf; declarative: prefer !ref <backend-cluster-ref>
         name: string # oneOf
       authentication: array[object] required (min 1 item)
         - type: One of (anonymous | sasl_plain | sasl_scram | oauth_bearer) required
           mediation: string # required for sasl_plain/oauth_bearer
           principals: array[object] # for sasl_plain terminate mode
           algorithm: One of (sha256 | sha512) # for sasl_scram
           claims_mapping: object # for oauth_bearer
           jwks: object # for oauth_bearer
           validate: object # for oauth_bearer
       namespace:
         mode: One of (hide_prefix | enforce_prefix) required
         prefix: string required
         additional:
           topics: array[object]
           consumer_groups: array[object]
       acl_mode: One of (enforce_on_gateway | passthrough) required
       dns_label: string required (1-63 chars, RFC1035 label)
       labels: object [string]string
         key: value
   listeners: # https://developer.konghq.com/api/konnect/event-gateway/v1/#/operations/create-event-gateway-listener
     - ref: string
       name: string required (1-255 chars)
       description: string (max 512 chars)
       addresses: array[string] required (min 1 item)
       ports: array[integer|string] required (min 1 item)
       labels: object [string]string
         key: value
       policies: # https://developer.konghq.com/api/konnect/event-gateway/v1/#/operations/create-event-gateway-listener-policy
         - ref: string
           type: One of (tls_server | forward_to_virtual_cluster) required
           name: string
           description: string
           enabled: boolean
           labels: object [string]string
             key: value
           config: object required
             certificates: # if type=tls_server
               - certificate: string required
                 key: string required
             versions: # if type=tls_server
               min: One of (TLSv1.2 | TLSv1.3)
               max: One of (TLSv1.2 | TLSv1.3)
             allow_plaintext: boolean # if type=tls_server
             type: One of (sni | port_mapping) # if type=forward_to_virtual_cluster
             sni_suffix: string # if config.type=sni
             advertised_port: integer # if config.type=sni
             broker_host_format:
               type: One of (per_cluster_suffix | shared_suffix) # if config.type=sni
             destination:
               id: string (uuid) # if config.type=port_mapping; oneOf; declarative: prefer !ref <virtual-cluster-ref>
               name: string # if config.type=port_mapping; oneOf
             advertised_host: string # if config.type=port_mapping
             bootstrap_port: One of (none | at_start) # if config.type=port_mapping
             min_broker_id: integer # if config.type=port_mapping
```

Additional nested Event Gateway resources include `schema_registries`,
`static_keys`, `tls_trust_bundles`, `data_plane_certificates`,
`cluster_policies`, `produce_policies`, and `consume_policies`.

Cluster policies support `acls` and `request_rule_validator`. Produce policies
support `modify_headers`, `schema_validation`, `encrypt`, `encrypt_fields`,
`mask_fields`, and `transcode`. Consume policies support `modify_headers`,
`schema_validation`, `decrypt`, `skip_record`, `decrypt_fields`, `mask_fields`,
and `transcode`.
Field-level encryption policy types require Event Gateway runtime `1.2` or
newer.

`encrypt_fields` policies must be children of a produce `schema_validation`
policy. `decrypt_fields` policies must be children of a consume
`schema_validation` policy. Use the API field name `parent_policy_id` with a
declarative `!ref` so the planner can order the schema validation parent before
the field-level policy and inject the resolved ID during apply.

```yaml
produce_policies:
  - ref: produce-schema-validation
    name: produce-schema-validation
    type: schema_validation
    config:
      type: json
  - ref: produce-encrypt-fields
    name: produce-encrypt-fields
    type: encrypt_fields
    parent_policy_id: !ref produce-schema-validation#id
    config:
      failure_mode: reject
      encrypt_fields:
        - paths: record.value.content.customer.ssn
          encryption_key:
            type: static
            key:
              id: !ref default-static-key#id

consume_policies:
  - ref: consume-schema-validation
    name: consume-schema-validation
    type: schema_validation
    config:
      type: json
  - ref: consume-decrypt-fields
    name: consume-decrypt-fields
    type: decrypt_fields
    parent_policy_id: !ref consume-schema-validation#id
    config:
      failure_mode: error
      key_sources:
        - type: static
      decrypt_fields:
        paths: record.value.content.customer.ssn
```

### Event Gateway 1.3

Set `min_runtime_version: "1.3"` on the Event Gateway control plane to use
Request Rule Validator, Mask Fields, Transcode, or AWS IAM backend
authentication. See the
[1.3 example](examples/declarative/event-gateway/event-gateway-1.3.yaml).

- `request_rule_validator` is a cluster policy. Its `config.requests` groups
  Kafka request types with CEL `rules`, each specifying a `rule`,
  `description`, and `action` (`reject` or `passthrough`).
- `mask_fields` and `transcode` must reference a `schema_validation` parent
  in the same produce or consume policy collection using `parent_policy_id`.
  Mask selectors pair `paths` with a `replace`, `keep_chars`, or `email`
  strategy. Produce transcoding supports Avro output; consume transcoding
  supports JSON or Avro. Avro output requires `schema_source`, either an
  inline schema or a schema registry reference. Use `!ref registry#id` for
  `config.schema_source.schema_registry.id`.
- Field selectors accept CEL expressions, including schema registry tags:
  `paths: 'record.value.schema.metadata.tags["PII"]'`. This works in
  `encrypt_fields`, `decrypt_fields`, and `mask_fields`. Register the schema
  and its tags in the external schema registry; the schema-validation parent
  provides the metadata when processing records.
- Backend `authentication.type: sasl_aws_iam` accepts a nested `sasl_aws_iam`
  object with `type: default_provider_chain` or `type: assume_role`. The role
  variant requires `arn` and optionally accepts `session_name`. Credentials
  are resolved on the data plane using the AWS provider chain. Enable backend
  TLS and configure compatible virtual-cluster client authentication.

These policies support plan/apply/sync, configuration and metadata updates,
and declarative dump. Changing a policy's type or a record policy's parent
requires recreation; configure the full desired policy when planning changes.
The CLI manages configuration; processing Kafka records requires a connected
Event Gateway data plane.

## Organization

[API Specification](https://developer.konghq.com/api/konnect/identity/v3/#/)
[Example](examples/declarative/organization/teams.yaml)

```yaml
organization:
 teams:
   # https://developer.konghq.com/api/konnect/identity/v3/#/operations/create-team
   - ref: string
     name: string required
     description: string (max 250 chars)
     labels: object [string]string
       key: value
     roles:
       - ref: string
         role_name: string
         # Prefer: !ref <api-ref> when entity_type_name=APIs.
         entity_id: string (uuid)
         entity_type_name: string
         entity_region: One of (us | eu | au | me | in | sg | *)
```

Organization team roles can also be declared as root resources.

```yaml
organization_team_roles:
  - ref: string
    # Declarative organization team ref, not team name or UUID.
    team: string required
    role_name: string
    # Prefer: !ref <api-ref> when entity_type_name=APIs.
    entity_id: string (uuid)
    entity_type_name: string
    entity_region: One of (us | eu | au | me | in | sg | *)
```

Use the exact catalog role name for the entity type. For example,
`entity_type_name: AI Gateways` uses `role_name: AI Gateways Admin` or
`role_name: AI Gateways Viewer`, rather than `Admin` or `Viewer`. Inspect the
available roles with:

```sh
kongctl api get /v3/roles --base-url https://global.api.konghq.com
```

Role names are checked by Konnect during execution. A failed apply can leave
successfully created resources, such as the team, in place.

## Portals

[API Specification](https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal)
[Example](examples/declarative/portal/portal.yaml)

```yaml
portals:
 - ref: string
   name: string required (1-255 chars)
   display_name: string (1-255 chars)
   description: string (max 512 chars, nullable)
   authentication_enabled: boolean (default: true)
   rbac_enabled: boolean (default: false)
   default_api_visibility: One of (public | private)
   default_page_visibility: One of (public | private)
   default_application_auth_strategy_id: string (uuid, nullable) # prefer: !ref <app-auth-strategy-ref>
   ai:
     enabled: boolean
     features:
       ai_search:
         enabled: boolean
   auto_approve_developers: boolean (default: false)
   auto_approve_applications: boolean (default: false)
   labels: object [string]string
     key: value
   customization: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/replace-portal-customization
     ref: string
     theme:
       name: string # mesa, grove, pebble, or ocean
       border_radius: One of (soft | sharp | round)
       mode: One of (light | dark | system)
       colors:
         primary: string (hex color, e.g. #0055A4)
     layout: string
     css: string (nullable)
     menu:
       main: array[PortalMenuItem]
       footer_sections: array[PortalFooterMenuSection]
       footer_bottom: array[PortalMenuItem]
     spec_renderer:
       try_it_ui: boolean
       try_it_insomnia: boolean
       infinite_scroll: boolean
       show_schemas: boolean
       hide_internal: boolean
       hide_deprecated: boolean
       allow_custom_server_urls: boolean
       try_it_ui_audience: One of (all | authenticated | registered)
     robots: string (nullable)
   navigations:
     - ref: string
       name: string # required, unique within the portal
       show_on_path_prefixes: array[string] # required, nonempty, unique
       groups: # required; use [] to clear all groups
         - header: string # optional
           links: # required; use [] for no links
             - text: string # required
               href: string # required
               visibility: One of (public | private) # required
               external: boolean # optional, default false
               expanded: boolean # optional, default false
               children: array[NavigationLink] # up to three levels total
   auth_settings: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/update-portal-authentication-settings
     ref: string
     # OIDC and SAML provider-specific fields are no longer supported here.
     # Move provider config to identity_providers or portal_identity_providers.
     basic_auth_enabled: boolean
     konnect_mapping_enabled: boolean
     idp_mapping_enabled: boolean
   ip_allow_list: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-ip-allow-list
     ref: string
     allowed_ips: array[string] required # IP addresses or CIDR blocks
   integrations: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/upsert-portal-integrations
     ref: string
     google_tag_manager:
       enabled: boolean required
       type: tracking
       config_data:
         id: string required (pattern: ^GTM-[A-Za-z0-9]+$)
         l: string (nullable)
         preview: string (nullable)
         cookies_win: boolean (nullable)
         debug: boolean (nullable)
         npa: boolean (nullable)
         data_layer: string (nullable)
         env_name: string (nullable)
         auth_referrer_policy: string (nullable)
     google_analytics_4:
       enabled: boolean required
       type: analytics
       config_data:
         id: string required (pattern: ^G-[A-Za-z0-9-]+$)
         l: string (nullable)
   identity_providers: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-identity-provider
     - ref: string
       # Use this child for portal OIDC and SAML provider configuration.
       # At the root of a config, use portal_identity_providers.
       type: One of (oidc | saml) required
       enabled: boolean
       config: object required
         issuer_url: string # OIDC
         client_id: string # OIDC
         client_secret: string # OIDC
         scopes: array[string] # OIDC
         backchannel_logout: # OIDC; update only
           enabled: boolean
         claim_mappings: # OIDC
           name: string
           email: string
           groups: string
         idp_metadata_url: string # SAML
         idp_metadata_xml: string # SAML
   custom_domain: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-custom-domain
     ref: string
     hostname: string required
     enabled: boolean required
     ssl: object required
       domain_verification_method: One of (http | custom_certificate) required
       custom_certificate: string # when domain_verification_method=custom_certificate
       custom_private_key: string # when domain_verification_method=custom_certificate
       skip_ca_check: boolean
   pages: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-page
     - ref: string
       slug: string required (max 512 chars)
       content: string required (markdown) # prefer: !file ./docs/page.md
       title: string (max 512 chars)
       visibility: One of (public | private)
       status: One of (published | unpublished)
       description: string (max 160 chars)
       parent_page_id: string (uuid, nullable) # prefer: !ref <page-ref>
       children:
         - ref: string
           slug: string required (max 512 chars)
           content: string required (markdown) # prefer: !file ./docs/page.md
           title: string (max 512 chars)
           visibility: One of (public | private)
           status: One of (published | unpublished)
           description: string (max 160 chars)
           parent_page_id: string (uuid, nullable) # prefer: !ref <page-ref>
   snippets: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-snippet
     - ref: string
       name: string required (max 512 chars)
       content: string required (markdown) # prefer: !file ./docs/snippet.md
       title: string (max 512 chars)
       visibility: One of (public | private)
       status: One of (published | unpublished)
       description: string (max 160 chars)
   teams: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-team
     - ref: string
       name: string required
       description: string (max 250 chars)
       roles: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/assign-role-to-portal-teams
         - ref: string
           role_name: string
           entity_id: string (uuid)
           entity_type_name: string
           entity_region: One of (us | eu | au | me | in | sg | *)
   email_config: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/create-portal-email-config
     ref: string
     domain_name: string (nullable)
     from_name: string (nullable)
     from_email: string (email, nullable)
     reply_to_email: string (email, nullable)
   audit_log_webhook: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/update-portal-audit-log-webhook
     ref: string
     enabled: boolean
     audit_log_destination_id: string (uuid) # prefer: !ref
   email_templates: # https://developer.konghq.com/api/konnect/portal-management/v3/#/operations/update-portal-custom-email-template
     <template_name>:
       ref: string
       name: string
       enabled: boolean
       content:
         subject: string (max 1024 chars, nullable)
         title: string (max 1024 chars, nullable)
         body: string (max 4096 chars, nullable)
         button_label: string (max 128 chars, nullable)
   assets:
     logo: string # data URL image (png/jpeg/gif/ico/svg)
     favicon: string # data URL image (png/jpeg/gif/ico/svg)
```

Portal identity providers and integrations can also be declared as root
resources.

**Compatibility:** In affected releases, including v1.21.0, use plain parent
refs such as `portal: docs-portal` for root-level portal children. Children
using tagged parent selectors such as `portal: !ref docs-portal#id` can be
silently omitted from plans. Sync can schedule declared live children for
deletion.
This also affects root-level API children using `api: !ref ...`.
Use plain refs or nested children until you use a release containing the
fix for [issue #2633](https://github.com/Kong/kongctl/issues/2633).
API relationship fields such as `portal_id` should continue to use `!ref`.

OIDC `config.backchannel_logout.enabled` supports explicit `true` and `false` on
updates. Omission leaves the remote setting unchanged. Konnect does not accept
this field on create: first apply the provider without it, then add it and
apply again. Plans reject this field for new providers. Dumps retain the field
for updates to existing providers; remove it before provisioning a new one.

```yaml
portal_identity_providers:
 - ref: string
   portal: string required # parent ref; for example, docs-portal
   type: One of (oidc | saml) required
   enabled: boolean
   config: object required
     issuer_url: string # OIDC
     client_id: string # OIDC
     client_secret: string # OIDC
     scopes: array[string] # OIDC
     backchannel_logout: # OIDC; update only
       enabled: boolean
     claim_mappings: # OIDC
       name: string
       email: string
       groups: string
     idp_metadata_url: string # SAML
     idp_metadata_xml: string # SAML

portal_integrations:
 - ref: string
   portal: string required # parent ref; for example, docs-portal
   google_tag_manager:
     enabled: boolean required
     type: tracking
     config_data:
       id: string required (pattern: ^GTM-[A-Za-z0-9]+$)
       l: string (nullable)
       preview: string (nullable)
       cookies_win: boolean (nullable)
       debug: boolean (nullable)
       npa: boolean (nullable)
       data_layer: string (nullable)
       env_name: string (nullable)
       auth_referrer_policy: string (nullable)
   google_analytics_4:
     enabled: boolean required
     type: analytics
     config_data:
       id: string required (pattern: ^G-[A-Za-z0-9-]+$)
       l: string (nullable)
```

Portal IP allow lists can also be declared as root resources.

```yaml
portal_ip_allow_lists:
  - ref: string
    portal: string required # parent ref; for example, docs-portal
    allowed_ips: array[string] required # IP addresses or CIDR blocks
```

In sync mode, omitted `ip_allow_list` configuration is ignored. Include the
`ip_allow_list` block when the portal IP allow list is owned by the config.

Portal audit-log webhooks can also be declared as root resources.

```yaml
portal_audit_log_webhooks:
  - ref: string
    portal: string required # parent ref; for example, docs-portal
    enabled: boolean
    audit_log_destination_id: string (uuid) # prefer: !ref
```

In sync mode, omitted `audit_log_webhook` configuration is ignored. Include the
`audit_log_webhook` block when the portal webhook is owned by the config.

```yaml
portals:
  - ref: docs-portal
    name: Docs Portal
    audit_log_webhook:
      ref: docs-portal-audit-log-webhook
      enabled: true
      audit_log_destination_id: !ref foo

audit-logs:
  destinations:
    - ref: foo
      _external:
        selector:
          matchFields:
            name: foo
```

[identity-behavior]: declarative/resource-behavior.md#kong-identity
[identity-examples]: examples/declarative/identity/README.md

### Portal navigation lifecycle

Declare sidebar navigations under `portals[].navigations` or at the root as
`portal_navigations` with a `portal` reference. Navigations match by `name`
within their parent portal. Required API fields (`name`,
`show_on_path_prefixes`, and `groups`) must be supplied explicitly.
Updates replace the full navigation using the SDK's PUT operation.
`apply` preserves undeclared navigations; `sync` removes undeclared
navigations only when their collection is in scope. Use `navigations: []`
to clear a portal's navigation collection during sync. Omit the collection
to leave it unmanaged. `dump` includes navigation groups and nested links.

Portal `ai` configuration supports `enabled` and
`features.ai_search.enabled`. Both booleans must be explicitly supplied when
`ai` is declared. Omit `ai` to leave AI settings unmanaged. AI search cannot
be enabled when the top-level AI toggle is false.

`ai.features.mcp_server` is rejected, including empty and null blocks.
Portal MCP depends on Connected Apps configuration and is not managed by
this declarative interface. Plans and dumps omit the MCP block. Creation
uses the API's disabled MCP defaults; updates preserve the Portal's current
MCP settings after a fresh detail read. Disabling top-level AI is rejected
when it would reset enabled MCP settings, or when current MCP settings
cannot be verified. This guard is checked both during planning and execution.
