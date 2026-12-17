# AI Gateway settings

Each AI Gateway has one `settings` object. Put it under the gateway in
[gateway.yaml](gateway.yaml). Only the gateway needs a `ref`. Its namespace
and protection also apply to settings.

The example enables organization ACL evaluation and access logs. It keeps
budget status and gateway-wide payload capture off. Review the plan in a
test organization before you apply it. The access policy engine, budget
status, and observability require a minimum runtime of `2.4`.

```sh
kongctl plan --mode apply -f gateway.yaml
kongctl apply -f gateway.yaml
```

## Read stored values and defaults

The default view is `stored`. Use `effective` to include server defaults.
Select the gateway by API name, display name, or ID.

```sh
kongctl get ai-gateway settings --gateway-name support -o text
kongctl get aigw settings --gateway-name support --view effective -o yaml
kongctl get aigw settings --gateway-id "$GATEWAY_ID" --view effective \
  -o json --jq '.access_policy_engine.enabled'
```

The last command shows whether this gateway evaluates organization ACLs.
Creating [an ACL](../../policies/) leaves the gateway setting unchanged.

## Change one group

Omit `settings` to leave all settings alone. Both `apply` and `sync`
preserve omitted groups. Each group you supply replaces the whole stored
group. For example, include both `access_logs` and `payload_capture` under
`observability` if you want to keep both.

| Group | What it controls |
| --- | --- |
| `access_policy_engine.enabled` | Evaluate organization ACLs. |
| `budget_status.exposed` | Let callers read their spend and budgets. |
| `observability.access_logs.enabled` | Log access to the gateway. |
| `observability.payload_capture.enabled` | Capture request payloads. |
| `labels` | Set labels on the settings document. |

All four switches default to `false`. When gateway-wide payload capture is
on, `observability.payload_capture.sampling_rule` can limit capture with a
CEL expression such as `consumer.username == 'support-bot'`. Omitting the
rule captures every request. Individual model, agent, and MCP server
logging settings can also enable capture.

To remove the stored budget override, replace the `settings` block in the
example with this block. The other groups stay as they are.

```yaml
settings:
  budget_status: null
```

The same reset works for `access_policy_engine` and `observability`. An
explicit `false` stores a value. A `null` group restores the server default.
Use `labels: {}` to remove all settings labels.

## Export and clean up

The export includes only stored settings and omits management metadata.
Add `--skip-defaults` to omit stored fields equal to server defaults.
The remaining empty group, such as `budget_status: {}`, preserves that
group when you reload it.

```sh
kongctl dump declarative --resources=ai_gateways --filter-name=support \
  --include-child-resources
```

To remove the example gateway and its settings, run
`kongctl delete -f gateway.yaml`.
