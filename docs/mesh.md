# Kong Mesh

Native Mesh commands require a Kong Mesh 3.0 or later control plane. The
control plane's discovery API supplies resource types, aliases, scope, and
write permissions. Use a Konnect declarative manifest to manage the hosted
global control plane and native Mesh documents to configure resources inside
it.

The [Mesh examples](examples/declarative/mesh/README.md) cover hosted
control plane provisioning and include native Mesh and MeshTimeout documents.

## Manage hosted control planes

Use `kongctl explain mesh_control_plane` and
`kongctl scaffold mesh_control_plane` for manifest fields. The
`mesh_control_planes` collection supports plan, diff, apply, sync, and
declarative delete. Use `get mesh control-planes [id-or-name]` for hosted
details. A name must identify a single plane in the selected region.

Use `version: v3` for a control plane that will run the native Mesh examples.
Declare `v2` explicitly when managing a plane that the management API reports
as v2. The native list's API line and the exact running software version are
separate values. kongctl rejects a change to an existing plane's provisioning
version or create-time features. To migrate, provision a separately named
plane, migrate native configuration and zones, then retire the old plane.

An optional `id` pins an existing plane, including for a rename.
A reference to a plane managed elsewhere can use `_external.id` or the unique
`_external.selector.matchFields.name`. A manifest `ref` identifies the
declaration locally.

Adopt an existing plane before applying a manifest to it. Use
`--dry-run` to review the adoption and `--overwrite-namespace` when you
intend to transfer its existing ownership.

```shell
kongctl adopt mesh-control-plane <id-or-name> --namespace mesh-demo --dry-run
kongctl adopt mesh-control-plane <id-or-name> --namespace mesh-demo
kongctl dump declarative --resources mesh_control_planes --filter-id <id>
```

The export includes hosted management fields, namespace, and protection.
Use `dump mesh` separately to export native policies and configuration.
Omit `labels` to leave user labels as they are. Use `labels: {}` to remove
them. Kongctl reserves label keys for ownership and protection. These count
toward the 10-label limit.

Use `sync` to prune owned planes in scope. Omit the collection to preserve
it. Declare `mesh_control_planes: []` with the intended namespace to prune
its planes. If one sync would create and prune Mesh planes in the same
namespace, apply the creations first and then review the pruning plan.

```shell
kongctl plan --mode delete -f hosted-control-plane.yaml \
  --output-file delete.json
kongctl diff --plan delete.json
kongctl delete --plan delete.json
```

Deleting a hosted control plane also deletes its native Mesh configuration.
Clear protection and remove any zone registrations before deletion. A plan
contains the observed ID and timestamp so that changed ownership, protection,
or metadata can stop a stale write.

## Quickstart

This walkthrough creates a Mesh and a timeout policy inside an existing
control plane. A Konnect Mesh control plane hosts Mesh resources; applying a
`type: Mesh` document creates a mesh within it, not another control plane.

### 1. Set up a control plane

Use a Kong Mesh 3.0 or later control plane and a kongctl build with Mesh
commands. Your Konnect account needs access to Service Mesh and permission
to read and configure the selected control plane.

For a new hosted control plane, apply the [hosted control plane
example](examples/declarative/mesh/hosted-control-plane.yaml) with the
Konnect profile and region you will use for the rest of the walkthrough.

```shell
kongctl login
kongctl diff --mode apply \
  -f docs/examples/declarative/mesh/hosted-control-plane.yaml
kongctl apply -f docs/examples/declarative/mesh/hosted-control-plane.yaml
```

See Kong's [control plane setup guide][mesh-setup] to connect a zone.
List control planes with their full IDs:

```shell
kongctl get mesh control-planes --text-id-format full
export MESH_CP_ID="<your-control-plane-id>"
kongctl get mesh resource-types --control-plane-id "$MESH_CP_ID"
```

Replace the placeholder with the ID of your new or existing control plane.
Use the same Konnect profile and region throughout the walkthrough.
Discovery should list `Mesh` and `MeshTimeout`. A name can also be used
through `--control-plane-name kongctl-quickstart` if it uniquely identifies
the target.

### 2. Apply mesh configuration

From the repository root, apply the two supplied native Mesh documents:

```shell
kongctl apply mesh -f docs/examples/declarative/mesh/mesh.yaml \
  -f docs/examples/declarative/mesh/timeout-policy.yaml \
  --control-plane-id "$MESH_CP_ID"
```

This creates `kongctl-example-mesh`, then applies
`kongctl-example-timeouts` to that mesh. The policy sets an outbound
connection timeout of five seconds and an idle timeout of one hour.
The first run reports `created`; running it again reports `updated`.
Writes happen directly, without a declarative plan or diff.

To change configuration, edit the timeout values in the policy document
and apply that file again:

```shell
kongctl apply mesh -f docs/examples/declarative/mesh/timeout-policy.yaml \
  --control-plane-id "$MESH_CP_ID"
```

### 3. Read the stored configuration

```shell
kongctl get mesh meshes kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID" -o yaml
kongctl get mesh meshtimeouts kongctl-example-timeouts \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID" -o yaml
kongctl get mesh dataplanes --mesh kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID" -o json
```

The first two commands return the stored resources, including any defaults
the server adds. The server may normalize durations such as `1h` to
`1h0m0s`. The dataplane list contains `items` and `total`; it is empty until
workloads connect through a zone.

### 4. Inspect computed state

```shell
kongctl inspect mesh meshes --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh zones --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh dataplanes --mesh kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh meshtimeout kongctl-example-timeouts \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
```

These commands show overviews and the dataplanes matched by the policy,
whereas `get` returns stored resource configuration. Applying the example
documents does not deploy a zone or workloads, so empty dataplane and
policy-match results are expected in a fresh control plane.

For a mesh with connected workloads, obtain a dataplane name from the
listing above and inspect it:

```shell
export MESH_DP_NAME="<connected-dataplane-name>"
kongctl inspect mesh dataplane "$MESH_DP_NAME" \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh dataplane "$MESH_DP_NAME" --type stats \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
```

The default inspection shows policies matched per inbound and outbound
port; `--type stats` returns raw proxy statistics. These require the target
to expose dataplane inspection and reach the proxy. If the hosted global
control plane does not expose those endpoints, address the connected zone
control plane with `--control-plane-url` instead of `--control-plane-id`,
using its authentication and TLS options described below. Follow the
[zone setup guide][mesh-setup] to connect workloads, placing them in
`kongctl-example-mesh` to inspect this example policy.

### 5. Clean up the example resources

Delete the policy before its Mesh:

```shell
kongctl delete mesh meshtimeouts kongctl-example-timeouts \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
kongctl delete mesh meshes kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID"
```

If you provisioned a control plane solely for this walkthrough, remove it
through Konnect after removing any connected workloads and zone deployments.
For export, migration, and token examples, continue with the sections below
or the [Mesh examples walkthrough](examples/declarative/mesh/README.md).

[mesh-setup]: https://developer.konghq.com/mesh/configure-mesh-global-control-plane-on-kubernetes-with-konnect-ui/

## Select a control plane

For a Konnect-hosted control plane, use the active profile's login or PAT:

```shell
kongctl get mesh control-planes
kongctl get mesh resource-types --control-plane-name production
kongctl get mesh meshes --control-plane-id <id>
```

For a self-managed control plane, use `--control-plane-url`. It supports an
optional `--control-plane-token`, `--ca-cert-file`, and paired
`--client-cert-file` / `--client-key-file`. Konnect credentials are used only
for hosted targets. Remote resource-file downloads use their own TLS trust
and receive no control-plane credentials or client certificate.

Provide only one ID, name, or URL selector flag. An explicit selector overrides
configured selectors. With no selector flag, configured values are consulted
in this order: URL, ID, name. Ambiguous hosted names produce an error listing
the matching IDs.

Shared options support configuration and environment variables. For example:

```yaml
default:
  konnect:
    mesh:
      control-plane:
        name: production
      mesh: default
      export-profile: federation-with-policies
      inspect:
        type: policies
      token:
        valid-for: 1h
        scope: [cp]
```

`KONGCTL_DEFAULT_KONNECT_MESH_MESH=production` sets the mesh for the `default`
profile. Environment variables use the active profile's name, with dots and
hyphens in configuration paths replaced by underscores.

## Read and write resources

```shell
kongctl get mesh resource-types
kongctl get mesh dataplanes --mesh production
kongctl get mesh meshtimeouts --all-meshes -o json
kongctl get mesh meshtimeouts slow --mesh production -o yaml
kongctl apply mesh -f policy.yaml
kongctl delete mesh meshtimeouts slow --mesh production
```

Types can be addressed by their discovered URL path, type name, or short name.
Mesh scoped resources default to the `default` mesh. `--all-meshes` applies
to resource listings and dataplane overviews. Resource lists include all pages
and use an `items` / `total` envelope in JSON and YAML. Named resource reads
return the resource itself. Control-plane and resource-type lists return arrays.

`apply mesh` sends resources directly, creating or replacing each resource
by type and name. It does not generate a plan or diff, require confirmation,
or delete resources omitted from the input. Input can be files, directories,
URLs, or stdin (`-f -`), including multi-document YAML. Documents are applied
in input order. A failed write is reported alongside successful writes;
remaining documents are attempted and the command exits unsuccessfully.
Server warnings go to stderr and are included in structured result output.

## Export resources

```shell
kongctl dump mesh --export-profile federation-with-policies > mesh.yaml
kongctl apply mesh -f mesh.yaml --control-plane-id <destination-id>
```

The export always covers the whole control plane and every mesh. Its output
is a YAML stream; `-o` is unsupported. `--profile` continues to select kongctl
configuration and authentication, while `--export-profile` selects content.

| Export profile | Content and intended use |
| --- | --- |
| `federation` (default) | Migration resources without policies |
| `federation-with-policies` | Migration resources and policies |
| `all` | All discovered types, including read-only resources |
| `no-dataplanes` | All types except dataplanes and dataplane insights |

Migration profiles remove control-plane-owned labels except `kuma.io/mesh`.
The destination supplies its own labels. Resources are ordered with meshes
first and user-token signing keys last. Control-plane TLS CA secrets are
excluded. Exports may contain other secrets and need credential-appropriate
storage. `all` and `no-dataplanes` retain source labels and can contain
read-only resources; they cannot necessarily be reapplied unchanged.

## Inspect computed state

```shell
kongctl inspect mesh dataplanes --mesh production
kongctl inspect mesh meshes
kongctl inspect mesh zones
kongctl inspect mesh meshtimeout slow --mesh production
kongctl inspect mesh dataplane backend --mesh production
kongctl inspect mesh dataplane backend --type stats --mesh production
```

Policy inspection lists matching dataplanes. Dataplane policy inspection
shows matched policies per inbound and outbound port. Overview and policy
collections include every page and support text, JSON, and YAML output.

The dataplane `--type` values are `policies` (default), `xds`, `stats`,
`clusters`, and `config`. Proxy admin responses are returned verbatim,
independent of the requested output format, and depend on proxy connectivity
and the selected control plane's ability to reach the proxy.

## Issue tokens

```shell
kongctl create mesh zone-token --zone zone1 --valid-for 1h > zone-token
kongctl create mesh dataplane-token --name backend --valid-for 1h > dp-token
```

A positive lifetime is required, supplied by flag, environment, or profile.
Zone tokens default to the `cp` scope. Dataplane tokens can bind to a name,
workload, tags, or proxy type. Token subjects are invocation-only inputs.
Tokens are written as bare text without a trailing newline, including when
`-o json` or `-o yaml` is selected. Trace logs redact tokens and secret bodies.

The direct forms above work for hosted and self-managed targets. Explicit
`get konnect mesh`, `inspect konnect mesh`, and `create konnect mesh` forms
are also supported.
Native resource apply and delete use the direct form. Hosted control plane
management uses the Konnect declarative workflow described above.
