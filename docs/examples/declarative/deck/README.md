# Deck Integration Example

This example demonstrates the control-plane scoped `_deck` integration. kongctl runs deck once
per control plane that declares `_deck`, then resolves external gateway services by selector name.

## Files

- `control-plane.yaml` – creates a control plane, declares `_deck`, and defines an external
  gateway service selector (including example `_deck.flags`).
- `gateway-services.yaml` – decK state file for the gateway service. Uses `_info.select_tags`
  to scope sync operations.
- `api.yaml` – defines an API implementation that references the gateway service created by decK.

## Usage

Prerequisites:
- `deck` is installed and on your PATH.
- You have Konnect credentials configured (for example `KONGCTL_DEFAULT_KONNECT_PAT` or `kongctl login`).

Preview the plan:

```bash
kongctl plan --mode apply -f control-plane.yaml -f api.yaml
```

Apply the configuration:

```bash
kongctl apply -f control-plane.yaml -f api.yaml
```

Run in sync mode to reconcile the scoped resources in the namespace (use with caution):

```bash
kongctl sync -f control-plane.yaml -f api.yaml
```

Verify the configured plugin instances after applying:

```bash
kongctl get gw cp plugins --control-plane-name example-cp
kongctl get gw cp plugins --control-plane-name example-cp -o json
```

The text table includes each plugin's ID, name, enabled state, and scope.
Scopes show `global` or the attached service, route, consumer, or consumer
group IDs. Multiple instances of the same plugin remain separate rows.
Use `--text-id-format full` to display full UUIDs in text output, or use
JSON/YAML output to retain the complete API fields, including plugin config.
For example, filter rate-limiting instances with:

```bash
kongctl get gw cp plugins --control-plane-name example-cp -o json \
  --jq '[.[] | select(.name == "rate-limiting")]'
```

## Notes

- `gateway-services.yaml` must remain in the same directory as `control-plane.yaml`, or update the
  `_deck.files` path accordingly. Paths are resolved relative to the config file.
- The `_info.select_tags` section is required to prevent deck `sync` from deleting resources that
  are managed by other decK files.
- If your control plane already exists, you can mark it as external by adding an `_external` block
  and selector to `control-plane.yaml`.
