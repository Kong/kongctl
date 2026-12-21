# AI Cost Management

Use `kongctl get ai cost-management` to inspect budgets, alert channels,
export schedules, usage events, and spend. The explicit Konnect form also works.

```sh
kongctl get ai cost-management budget
kongctl get ai cost-management budget <budget-id>
kongctl get ai cost-management budget balance --budget-id <budget-id>
kongctl get ai cost-management budget notification-rule --budget-id <budget-id>
kongctl get ai cost-management budget notification-rule firing \
  --budget-id <budget-id>
kongctl get ai cost-management notifications channels
kongctl get ai cost-management notifications events
kongctl get ai cost-management forecast
```

## Retrieve usage events

The command streams events as each page arrives, latest first. By default,
it stops after 100 events or 10 pages, whichever comes first. If the page
cap stops a run while more pages are available, the command writes a notice
to stderr.

Use `--limit` to set the total event count and remove the default page cap.
Use `--page-size` to control the number of events requested per page.

```sh
kongctl get ai cost-management usage-events --limit 10 -o json
```

Use `--limit 0` to retrieve the full history. JSON Lines writes one complete
event per line and works well for large exports.

```sh
kongctl get ai cost-management usage-events --limit 0 -o jsonl \
  > usage-events.jsonl
```

Check the exit status before using an export. If a later page fails, JSON
Lines keeps the events already written readable. JSON and YAML output can
be incomplete.

With `-o jsonl`, the built-in `--jq` filter runs on each event as it arrives.
With `-o json` or `-o yaml`, `--jq` receives the full result array before it
produces output. Use JSON Lines and an event-level filter for large exports
to avoid holding the full history in memory. The event limit counts events
before the filter runs.

```sh
kongctl get ai cost-management usage-events -o json --jq 'map(.id)'
kongctl get ai cost-management usage-events --limit 0 -o jsonl --jq '.id'
```

## Follow usage events

```sh
kongctl tail ai cost-management usage-events -o text
kongctl tail ai cost-management usage-events -n 0 -o jsonl --jq '{time, id}'
```

The command prints the 10 most recent events oldest first, then polls for
new events until you press Ctrl+C. Use `-n` to change the startup count or
`-n 0` to show only events discovered after the initial scan. Use
`--poll-interval` to change the default 10-second wait between scans.

Tail accepts text and JSON Lines. Use `-o text` or `-o jsonl` to override
a profile that uses JSON or YAML. The tail page size must be 1–100. If
`konnect.page-size` is outside that range, set `--page-size` for this command.

Text output shows the invocation time, model, and reported cost. JSON Lines
supports per-event `--jq` filters. Each poll looks for up to one page of
overlap with the previous scan and checks at most 10 pages. It suppresses
events already seen in the previous scan. If a poll hits the
page cap without finding an event from the previous scan, the command
reports a possible gap on stderr. The API orders by invocation time, so an
event reported late can fall outside the pages the command scans.

## Manage resources

Manage budgets, notification channels, notification rules, and export schedules
under `ai.cost_management` in a declarative manifest. See the
[runnable examples](examples/declarative/ai/cost-management/README.md).

```yaml
_defaults:
  kongctl:
    namespace: finance
ai:
  cost_management:
    budgets:
      - ref: monthly-ai
        name: Monthly AI spend
        effect: limit
        scope: {filters: []}
        limit: {value: "5000", currency: USD}
        window:
          type: fixed
          interval: P1M
          anchored_at: "2026-11-01T00:00:00+00:00[UTC]"
        notification_rule:
          thresholds: [{percent: 80}]
          channels:
            - id: !ref finance-email#id
    notification_channels:
      - ref: finance-email
        name: Finance alerts
        type: email
        email:
          recipients: [finance@example.com]
    export_schedules:
      - ref: monthly-usage
        name: Monthly AI usage
        cadence: monthly
        dataset: usage_events
        format: csv
        compression: gzip
```

Budget, channel, and schedule identity is the declared `ref` within its
namespace and resource type. Changing a name retains the resource ID.
Changing a ref creates a different resource. Use `_external: {id: "..."}` to
reference an existing budget or channel by UUID.

A limit budget can have one notification rule. To manage the rule from a
separate namespace, declare the budget as external and use
`ai.cost_management.notification_rules` with a `budget` reference. For example:

```yaml
_defaults:
  kongctl:
    namespace: operations
ai:
  cost_management:
    budgets:
      - ref: shared-budget
        _external: {id: "<budget UUID>"}
    notification_rules:
      - budget: shared-budget
        thresholds: [{percent: 90}]
```

Use `actions` when different thresholds must alert different channels or
people. You can use it in a nested or standalone rule. Each action has its own
thresholds, optional channels, and optional dynamic recipients.

```yaml
notification_rule:
  actions:
    - thresholds: [{percent: 50}, {percent: 80}, {percent: 100}]
      recipients: {subject: true}
    - thresholds: [{percent: 80}, {percent: 100}]
      channels: [{id: !ref cost-alerts#id}]
      recipients: {team_manager: {levels: 0}}
```

This example uses a budget with `scope: {each: subject, filters: []}`.
Konnect must enable alert recipients for the organization before you use
multiple actions or dynamic recipients. `subject` emails the person the
budget applies to. `team_manager.levels: 0` emails the direct team manager.
Use levels 1 through 10 to include managers farther up the hierarchy.

For one action with channels only, you can still use top-level `thresholds`
and `channels`. Choose one form for each rule. The optional rule-level
`message` applies to all actions.

Omitting a rule preserves it. To remove it, use `kongctl delete -f` with a
manifest selecting the rule. A budget with a rule requires explicit deletion
of the rule. Detach a channel from its rules before deleting the channel.
Deleting a notification rule also removes its firing and delivery history.

Sync scopes budget, channel, and schedule pruning by collection and namespace.
An explicit empty collection scopes that collection to the file's default
namespace. An omitted collection leaves it alone. Changing the budget effect,
channel type, or schedule cadence or time zone requires explicit replacement.
Omitting the schedule status or time zone preserves its current value. Omitted
labels and schedule filters reset to an empty map. Omitted budget priority and
limit posture reset to `100` and `advisory`, respectively.

On a Slack channel, use `slack.webhook_url: !secret {source: !env SLACK_WEBHOOK}`.
Creating the channel requires this source. To rotate a webhook on an existing
channel, use `--write-secret '<channel-ref>#slack.webhook_url'`. An ordinary
update preserves the stored webhook. Dumps exclude the webhook.

Dump managed resources by specifying one or more collection paths.

```sh
kongctl dump declarative --resources ai.cost_management.budgets
```
Add `--include-child-resources` to include budget notification rules.

Manage attribution plugin installations through Konnect or `kongctl api`.

## Adopt existing budgets and channels

Budgets and notification channels created in the Konnect UI or API can be
brought under declarative management without recreating them:

```sh
kongctl adopt ai cost-management notification-channel "Finance alerts" \
  --namespace finance --ref finance-email
kongctl adopt ai cost-management budget "Monthly AI spend" \
  --namespace finance --ref monthly
```

Adopting a limit budget also adopts its notification rule, which keeps the
rule's firing and delivery history. Add `--declarative-output FILE` to write
the adopted resources as configuration. See
[AI Cost Management adoption](declarative/adoption.md#ai-cost-management)
for the guarantees and limitations.
