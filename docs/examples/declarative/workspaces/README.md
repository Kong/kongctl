# Gateway workspace example

Deploy same-named Gateway Services into two workspaces and select each service
independently through declarative `gateway_services` references.

## Prerequisites

- Konnect credentials configured in kongctl.
- decK installed on your `PATH`.
- Permission to create a hybrid control plane, workspaces, Gateway Services,
  and an API in your organization.

Run these commands from this directory. Apply the manifests separately: each
control-plane `_deck` block deploys one workspace. Deploy both workspaces
before planning the service references, which look up existing entities.

## Deploy the default workspace

```sh
kongctl plan --mode apply -f default.yaml
kongctl apply -f default.yaml
```

This creates the `workspaces-example` control plane. decK deploys its
`payments` service into `default`.

## Deploy the finance workspace

```sh
kongctl plan --mode apply -f finance.yaml
kongctl apply -f finance.yaml
```

This finds the existing control plane through `_external`. decK creates the
`finance` workspace if needed and deploys another `payments` service there.

## Resolve service references

```sh
kongctl plan --mode apply -f references.yaml
kongctl apply -f references.yaml
```

This resolves both service references from their respective workspaces, then
creates an API Implementation linked to `default-payments`. The declarations
in `references.yaml` distinguish the same-named services:

```yaml
gateway_services:
  - ref: default-payments
    control_plane: workspace-cp
    workspace: default
    _external:
      selector:
        matchFields:
          name: payments
  - ref: finance-payments
    control_plane: workspace-cp
    workspace: finance
    _external:
      selector:
        matchFields:
          name: payments
```

Omitting `workspace` is equivalent to `workspace: default`. The control-plane
reference and service name are the same here; the workspace distinguishes the
two service UUIDs.

decK's `--workspace` flag and `_workspace` state-file field select the
deployment destination. The `gateway_services.workspace` field independently
selects the lookup scope. kongctl does not infer one from the other.

## Inspect the result

```sh
kongctl get gateway control-plane workspaces \
  --control-plane-name workspaces-example
kongctl get gateway control-plane service payments \
  --control-plane-name workspaces-example --workspace default
kongctl get gateway control-plane service payments \
  --control-plane-name workspaces-example --workspace finance
```

The services have different UUIDs and hosts: `default.example.com` and
`finance.example.com`.

To export just the finance service references:

```sh
kongctl dump declarative --resources control_planes \
  --filter-name workspaces-example --include-child-resources \
  --workspace finance
```

## API Implementations

`references.yaml` shows the existing `!ref` syntax for an API Implementation.
Workspace selection affects service discovery; the association request sends
the resolved service UUID and control-plane ID.

The runnable API example uses `default`. See the
[workspace guide](../../../gateway-workspaces.md#declarative-service-references)
for the current Konnect limitation on named-workspace API associations.

## Files

- `default.yaml`: control plane and default-workspace deployment.
- `finance.yaml`: external control plane and finance-workspace deployment.
- `references.yaml`: both service references and the default-workspace API.
- `deck/default.yaml` and `deck/finance.yaml`: workspace-scoped decK state.
