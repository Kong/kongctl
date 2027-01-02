# AI Cost Management examples

Run the commands from this directory. Replace the example email address
before applying.

[budget-and-alerts.yaml](budget-and-alerts.yaml) declares a monthly USD limit
budget, an alert at 80%, an email channel, and a paused monthly CSV export
schedule. The rule uses `!ref finance-email#id` to reference the channel.

```sh
kongctl plan --mode apply -f budget-and-alerts.yaml
kongctl apply -f budget-and-alerts.yaml
kongctl get ai cost-management budget
kongctl get ai cost-management export-schedules
```

To remove the resources, run `kongctl delete -f budget-and-alerts.yaml`.

## Per-person budget with notification actions

[budget-with-notification-actions.yaml](budget-with-notification-actions.yaml)
defines a monthly USD limit for each person. One action emails the person at
50%, 80%, and 100%. The other action alerts the finance channel and the direct
team manager at 80% and 100%. Setting `levels: 0` selects the direct manager.

Use an organization with alert recipients enabled. Replace the example email
address, then plan and apply the manifest.

```sh
kongctl plan --mode apply -f budget-with-notification-actions.yaml
kongctl apply -f budget-with-notification-actions.yaml
```

To remove the resources, run
`kongctl delete -f budget-with-notification-actions.yaml`.

## Standalone rule for an existing budget

[standalone-notification-actions.yaml](standalone-notification-actions.yaml)
uses the same actions with a budget and channel that already exist. Set
`AI_COST_BUDGET_ID` to the UUID of a per-person limit budget with
`scope.each: subject`. Set `AI_COST_CHANNEL_ID` to the UUID of a notification
channel in the same organization. Use a budget with no rule, or one whose
rule kongctl already manages in the manifest's namespace.

```sh
kongctl plan --mode apply -f standalone-notification-actions.yaml
kongctl apply -f standalone-notification-actions.yaml
```

To remove the rule, run `kongctl delete -f standalone-notification-actions.yaml`.
The external budget and channel stay in place.

See the [AI Cost Management guide](../../../../ai-cost-management.md) for details
on ownership, sync, and Slack webhook secrets.
