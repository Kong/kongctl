# Portal customization and AI configuration

This scenario resets the configured acceptance organization, creates one
Portal, exercises its configuration, and deletes it during cleanup.

Coverage includes:

- Theme name and border radius, all eight spec renderer properties, robots,
  and menu lists, including explicitly empty menu lists.
- Portal AI settings on create and update: AI search switches from true to
  false. A final update disables top-level AI. Explicit MCP declarations
  are rejected before any remote mutation; Connected Apps is not provisioned.
- Navigation creation and full replacement, multiple path prefixes, ordered
  groups, three levels of links, visibility, and boolean flags in both states.
- Saved-plan execution, direct API readbacks, and no-op planning after apply,
  update, clearing collections, and disabling AI.
- Dump assertions for the new fields, followed by a no-op plan from the dump.
- Sync with AI/customization/navigations omitted preserves their state;
  explicitly empty navigations delete the navigation without deleting the
  Portal or modifying the omitted configuration.

Run this scenario against the acceptance organization configured for E2E:

```sh
make test-e2e-scenarios SCENARIO=portal/customization
```

Use the existing E2E profile/PAT setup described in the
[E2E guide](../../../README.md). The scenario intentionally asserts that the
supported AI toggles are accepted and retained by the backend; entitlement or
rollout restrictions should fail these assertions rather than skip them.

## Refreshing replay coverage

This scenario is enabled in `test/e2e/replay-scenarios.json`. When changing
its inputs or assertions, retain the previous cassette while preparing a
fresh recording. Normal replay checks reject stale cassettes until they are
replaced. Do not remove replay eligibility or edit fingerprints manually.

After pushing the scenario changes, run the existing recording workflow:

```sh
gh workflow run e2e-replay.yaml --repo Kong/kongctl \
  --ref gh-2886-missing-portal-fields \
  -f mode=record -f scenario=portal/customization
```

The workflow records the complete live scenario under the acceptance-3 org
lock, resets before and after recording, and validates the candidate with
three isolated replays. Review and promote the sanitized candidate into
`replay/cassette.json`, update the replay provenance notes, and include the
run links in the PR. Follow the
[refresh procedure](../../../replay-policy.md#refresh-existing-replay-coverage).
Scenario changes are incomplete until their refresh and validation pass.
