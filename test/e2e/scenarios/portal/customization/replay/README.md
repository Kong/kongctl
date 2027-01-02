# Portal customization replay

The [live recording][record] passed all 12 scenario steps, 37 commands, and
47 assertions on acceptance-3, including before/after organization resets.
It records commit `63f8785dc9ae4b8a19469967358f90a5a2b0f89d` for issue #2886.
[Three network-isolated replays][replay] each consumed all 94 exchanges and
passed every scenario assertion. The committed cassette is byte-for-byte
the validated artifact shared by all three successful replays.

Coverage includes AI-search create/update/disable, unsupported MCP-block
rejection, theme name/border radius, all renderer properties, navigation
creation/full replacement/deletion with three-level links, API readbacks,
dump assertions and no-op planning, omitted sync scope, empty menu arrays,
and final Portal deletion. No Connected Apps calls are made. SDK-required
MCP request values remain disabled throughout the recording.

## Reviewed ordering

| Exchanges | Scope |
| --- | --- |
| 4-6 | Parent lookup and independent navigation/customization writes |
| 21-26 | Child lookups and writes after the Portal AI update completes |

Only these two command-local ranges may reorder. Portal creation and the
AI update remain earlier barriers. Navigation detail reads still precede
replacement; repeated lookup streams retain their dependencies. Readbacks,
dumps, later plans, menu operations, navigation deletion, and cleanup retain
strict boundaries. The annotation file is bound to the raw candidate's exact
SHA-256. Requests, responses, media types, and input fingerprints are unchanged.
No matcher or sanitizer changes were needed. The 94 exchanges were also
checked locally in forward and reverse dependency-respecting ready order.

Replay eligibility remains unchanged. Scenario input or assertion changes
require a new reviewed recording; follow the
[refresh procedure](../../../../replay-policy.md#refresh-existing-replay-coverage).

[record]: https://github.com/Kong/kongctl/actions/runs/46576727315
[replay]: https://github.com/Kong/kongctl/actions/runs/46578004512
