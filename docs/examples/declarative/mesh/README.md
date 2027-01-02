# Kong Mesh examples

Use the hosted control plane manifest with the standard kongctl declarative
commands. Use `kongctl apply mesh` to load the native Mesh and timeout policy
into a selected control plane. See the [Mesh guide](../../../mesh.md) for
the full command and configuration reference.

| File | Purpose |
| --- | --- |
| [hosted-control-plane.yaml](hosted-control-plane.yaml) | Provision a Konnect-hosted global control plane |
| [mesh.yaml](mesh.yaml) | Create `kongctl-example-mesh` with a user label |
| [timeout-policy.yaml](timeout-policy.yaml) | Apply mesh-wide timeouts |

## Select a control plane

Use a Kong Mesh 3-compatible control plane. For a Konnect-hosted target, your
active kongctl profile needs a login or PAT with access to that control plane.
From the repository root, enter the example directory.

```shell
cd docs/examples/declarative/mesh
```

To provision a new hosted plane, review and apply the hosted manifest.

```shell
kongctl diff --mode apply -f hosted-control-plane.yaml
kongctl apply -f hosted-control-plane.yaml
```

List the hosted planes and select the one you want to configure:

```shell
kongctl get mesh control-planes
export MESH_CP_ID="<source-control-plane-id>"
kongctl get mesh resource-types --control-plane-id "$MESH_CP_ID"
```

Replace the placeholder with an ID from the list. Resource discovery should
include `Mesh` and `MeshTimeout`. The commands below use an explicit ID so
they consistently address the selected hosted target.

For a self-managed target, replace the ID selector with
`--control-plane-url https://mesh.example.com:5681`. Configure its token and
TLS options as described in the Mesh guide.

## Apply and read resources

Apply the Mesh before its policy:

```shell
kongctl apply mesh -f mesh.yaml -f timeout-policy.yaml \
  --control-plane-id "$MESH_CP_ID"
```

The result reports both resources as `created` on the first run and `updated`
when reapplied. The policy sets an outbound connection timeout of five
seconds and an idle timeout of one hour for the example mesh.

Apply writes directly without a plan, diff, or confirmation prompt. It creates
or replaces resources and does not delete resources omitted from the input.

Read the Mesh and policy, and list dataplanes in that mesh:

```shell
kongctl get mesh meshes kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID" -o yaml
kongctl get mesh meshtimeouts kongctl-example-timeouts \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID" -o yaml
kongctl get mesh dataplanes --mesh kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID" -o json
```

The policy read returns its configured timeouts. The control plane may
normalize `1h` to `1h0m0s`. Dataplane lists use an `items` / `total` envelope;
the list is empty until dataplanes connect to this mesh through a zone.

## Dump and migrate configuration

Dump a migration stream containing policies, then apply it to a different
control plane:

```shell
(umask 077; kongctl dump mesh --export-profile federation-with-policies \
  --control-plane-id "$MESH_CP_ID" > mesh-export.yaml)
export MESH_DESTINATION_CP_ID="<destination-control-plane-id>"
kongctl apply mesh -f mesh-export.yaml \
  --control-plane-id "$MESH_DESTINATION_CP_ID"
```

Use an isolated source and destination for this walkthrough: dump covers
the entire source control plane, including every mesh, rather than only
`kongctl-example-mesh`. The migration profile includes policies and removes
control-plane-owned labels; the user label on the example Mesh remains.
The stream can contain secrets, so the example creates a private output file.

The default `federation` profile omits policies. The `all` and `no-dataplanes`
profiles produce inventories that can include read-only resources and cannot
necessarily be reapplied unchanged.

Read the migrated policy from the destination:

```shell
kongctl get mesh meshtimeouts kongctl-example-timeouts \
  --mesh kongctl-example-mesh \
  --control-plane-id "$MESH_DESTINATION_CP_ID" -o yaml
```

## Inspect computed state

Inspect mesh and dataplane overviews, then find the dataplanes the policy
matches:

```shell
kongctl inspect mesh meshes --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh dataplanes --mesh kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh meshtimeout kongctl-example-timeouts \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
```

Policy matching and dataplane overviews are empty until dataplanes connect.
These manifests configure resources; they do not deploy a zone or workloads.

With a connected dataplane, replace `<dataplane-name>` below with its name:

```shell
kongctl inspect mesh dataplane "<dataplane-name>" \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
kongctl inspect mesh dataplane "<dataplane-name>" --type stats \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
```

The first command shows matched policies per inbound and outbound port.
The second returns raw proxy statistics and requires the control plane to
reach the proxy. These commands depend on a running zone and dataplane and
are not exercised by applying the two example manifests alone.

## Issue tokens

Request tokens with a one-hour lifetime:

```shell
(umask 077; kongctl create mesh zone-token --zone example-zone \
  --valid-for 1h --control-plane-id "$MESH_CP_ID" > zone-token)
(umask 077; kongctl create mesh dataplane-token --name example-backend \
  --mesh kongctl-example-mesh --valid-for 1h \
  --control-plane-id "$MESH_CP_ID" > dataplane-token)
```

Each file contains the bare token, without JSON wrapping or a trailing
newline. Issuing a token does not create or connect a zone or dataplane.
The local `.gitignore` covers the token and export filenames used here.

## Clean up

Delete the policy before the Mesh on the source:

```shell
kongctl delete mesh meshtimeouts kongctl-example-timeouts \
  --mesh kongctl-example-mesh --control-plane-id "$MESH_CP_ID"
kongctl delete mesh meshes kongctl-example-mesh \
  --control-plane-id "$MESH_CP_ID"
```

If you migrated the examples, repeat those commands using
`--control-plane-id "$MESH_DESTINATION_CP_ID"`. They remove the named example
resources. If you provisioned a plane for the walkthrough, follow the
[hosted control plane cleanup steps](../../../mesh.md#manage-hosted-control-planes).
Remove the generated local export and token files when you finish.
