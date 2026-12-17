# Access policies

An access control list (ACL) belongs to the Konnect organization. An ACL
can match requests across AI Gateways. Removing a gateway leaves its
organization ACLs in place.

These examples use synthetic resource names and separate namespaces. Use a
test organization with the Policies API enabled. Run the commands from this
directory. Start with one file.

## Check whether a gateway evaluates ACLs

To check the effective value on AI Gateway 2.4, run this command with
your gateway name.

```sh
kongctl get aigw settings --gateway-name support --view effective \
  -o json --jq '.access_policy_engine.enabled'
```

The gateway evaluates organization ACLs when the result is `true`. The
default is `false`. Applying these files leaves gateway settings unchanged.
See [AI Gateway settings](../ai-gateway/settings/) to enable evaluation.

## Choose who the rule applies to

- [Group members](group-model.yaml) uses the existing `default` directory,
  creates a group, and uses `!ref` for the group and directory IDs.
- [All agents](agent-tools.yaml) supplies only `anchor.type`. It needs no
  directory or principal ID.
- [The entire organization](organization.yaml) omits `anchor`.
- [Raw Cedar](raw.yaml) loads [a Cedar policy](restrict-model.cedar) with
  `!file`. The policy text defines both the scope and the effect.

An anchor identifies the subject of a definition. To select one subject,
set `type` to `group`, `user`, `agent`, `project`, or `principal`. Supply
`id` and `directory_id` together. Each accepts a UUID or `!ref name#id`.
A group ID matches its members. With only `type: group`, the rule applies
to groups that use their own API keys.

## Review a change

```sh
kongctl scaffold policies.acls
kongctl explain policies.acls --extended -o text
kongctl diff --mode apply -f group-model.yaml
```

Expect a group and an ACL. The group must exist before kongctl can fill
in `anchor.id`. The existing directory stays outside kongctl ownership.

## Apply and inspect the result

```sh
kongctl apply -f group-model.yaml
kongctl get policies acls --label owner=reviewers -o text --text-layout wide
kongctl list policies acls --anchor-type group --effect deny -o json
kongctl diff --mode apply -f group-model.yaml
```

The last command should report no changes. Use a UUID from the list for
`kongctl get policies acl <uuid> -o yaml`. The response includes the Cedar
that Konnect generated. Use `--display-name` to list all exact matches.
Different ACLs can share a display name.

## Select resources

Each definition has an `effect` of `allow` or `deny` and selects 1–64
resources of one type.

- For `Model`, `model_id` is the client-facing alias, or the model name
  when there is no alias. Use `"*"` to match every model. An optional
  `provider` narrows the match. You can use `!ref my-model#name` and
  `!ref my-provider#name` when those names match the request.
- For `McpServer`, `name` is the server tag or the route name if there
  is no tag. Omit `tools` to select the entire server. **Tool selection
  uses the tool name across servers.** Check for matching names on other
  servers before applying a rule.

## Update, export, and remove

Keep `ref` and `kongctl.namespace` stable when you change `display_name`.
Konnect replaces the full ACL. If another edit changes the ACL after you
save an update plan, kongctl stops before replacing it. Generate a new plan
and review the diff. Removing an anchor from a definition expands its scope
to the whole organization.

```sh
kongctl dump declarative --resources policies.acls
kongctl delete -f group-model.yaml
```

The dump includes kongctl-managed ACLs. It writes the resolved UUIDs,
preserves raw Cedar, and omits Cedar generated from definitions.
Deletion removes the ACL before its group and keeps the directory.
