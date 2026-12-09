# Gateway workspaces

A workspace selects Gateway entities within a Konnect control plane. Existing
commands and manifests continue to use `default` when workspace is omitted.
Workspace selection is explicit in flags and manifests; there is no
profile-wide workspace setting.

For a complete declarative workflow, see the
[workspace example](examples/declarative/workspaces/README.md).

## Discover and read

```sh
kongctl get gateway control-plane workspaces --control-plane-name production
kongctl get gateway control-plane service payments \
  --control-plane-name production --workspace finance
kongctl get gateway control-plane routes \
  --control-plane-name production --workspace finance
kongctl get gateway control-plane consumers \
  --control-plane-name production --workspace finance
kongctl get gateway control-plane plugins \
  --control-plane-name production --workspace finance
```

Use `--control-plane-id` instead of `--control-plane-name` when appropriate.
Service and route names, consumer usernames, and entity UUIDs are all scoped
to the selected workspace. Omitting the entity argument lists its collection.
JSON and YAML entity output retain the API response shape. Workspace discovery
includes the implicit `default` workspace when the API returns no explicit
workspaces; its ID is absent until the backend materializes it.

In `kongctl view`, entering a control plane loads and caches its workspace
inventory for that control-plane list. If only `default` exists, browsing
remains unchanged. Otherwise, open `workspaces` and select a workspace before
browsing its entities. The workspace remains in the navigation trail when
opening service routes/plugins, route plugins, consumer plugins, group
consumers/plugins, and upstream targets. If discovery fails, the control-plane
detail remains accessible. Its `workspaces` field reports the error, and entity
browsing is explicitly labeled
`default`; the failed discovery is not presented as a complete inventory.

## Declarative service references

```yaml
gateway_services:
  - ref: finance-payments
    control_plane: production
    workspace: finance
    _external:
      selector:
        matchFields:
          name: payments
```

The same field is available on `gateway_services` nested under a control
plane. Different workspaces can contain services with the same name; each
declaration searches its own workspace. `_external.id` bypasses name lookup.

API Implementation declarations keep their existing service references.
Workspace qualifies service discovery; the implementation API payload still
contains only the service UUID and control-plane ID.

Live verification on December 6, 2026 found that Konnect rejected a
named-workspace service association with HTTP 400 and
`This control plane service does not exist`, despite successful scoped service
discovery. The corresponding default-workspace association succeeded in the
same control plane. Workspace-aware discovery does not resolve that backend
limitation.

## decK

Select decK's workspace using its existing `--workspace` flag or `_workspace`
state-file field. kongctl does not infer service lookup scope from decK files
or flags. State the workspace on each service declaration, including services
resolved after decK deploys them. A reference can intentionally target an
existing service outside the workspace receiving the deployment.

One `_deck` block still runs one workspace deployment per control plane. There
is no new syntax for deploying multiple workspaces in one operation. decK
continues to own Gateway entity configuration.

## Dump service references

```sh
kongctl dump declarative --resources control_planes \
  --filter-name production --include-child-resources --workspace finance
```

This exports control-plane configuration and external service references from
`finance`, preserving their workspace for subsequent use. Other workspaces
are excluded. Omission selects `default`; it does not select every workspace.
If service discovery fails for any selected control plane, the entire dump
fails before writing YAML, including resources already collected from other
control planes. The error identifies the control plane and workspace. This
applies to permission failures and API errors, including when workspace is
omitted and `default` is selected.

This intentionally replaces the previous warning-and-partial-export behavior
for Gateway service discovery. A successful dump must include the requested
service references; inaccessible scope must not look empty. To export an
accessible subset, select those control planes using `--filter-name` or
`--filter-id`. Omitting `--include-child-resources` skips service discovery.
Other child-resource collectors retain their existing warning behavior.

This is not a full Gateway configuration export. Use `deck gateway dump` for
the services' configuration, routes, plugins, and other Gateway entities.
kongctl does not invoke decK for this dump.

## Availability and permissions

Konnect documents workspaces for hybrid and Dedicated Cloud control planes,
with restrictions for serverless, KIC, and control-plane-group members.
AI Gateway 2.x does not support workspaces. Workspace discovery and entity
reads require the corresponding permissions. Selecting an inaccessible
workspace returns an error without falling back to `default`.

Control-plane data-plane certificates, CA certificates, and custom-plugin
schemas retain their control-plane scope. Workspace lifecycle management and
all-workspace reads/dumps are outside this feature's initial scope.

See [Konnect workspace documentation][workspaces] and
[decK workspace documentation][deck].

[workspaces]: https://developer.konghq.com/gateway/entities/workspace/
[deck]: https://developer.konghq.com/deck/gateway/workspaces/
