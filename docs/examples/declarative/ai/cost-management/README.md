# AI Cost Management example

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

[attribution-policy.yaml](attribution-policy.yaml) declares the attribution
plugin on an existing AI Gateway named `Example AI Gateway`. Replace the name
with one of your gateways before applying.

```sh
kongctl apply -f attribution-policy.yaml
kongctl get ai cost-management attribution-policies
```

See the [AI Cost Management guide](../../../../ai-cost-management.md) for details
on ownership, sync, and Slack webhook secrets.
