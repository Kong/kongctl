# Portal email templates replay

## Navigation dump refresh

The [live recording][navigation-record]
passed all scenario assertions and before/after resets under the existing
acceptance-3 organization lock, from commit `4d33f969`.
[Three network-isolated replays][navigation-replay]
each consumed all 66 exchanges and passed every assertion.

This refresh includes 1 navigation collection reads added by the Portal
dump collector. Scenario inputs, overlays, assertions and replay eligibility
are unchanged. All previous requests are retained; generated IDs and ordering
can differ between live recordings.

The annotations were reviewed against this exact raw candidate and bound to
its SHA-256. They preserve the prior command scopes and strict mutation
barriers. Every method, path, query and body must still match exactly once;
generated-ID, repeated-request and read-before-write dependencies remain
enforced. No phase crosses a command or reset boundary.

| Previous phase | Refreshed phase |
| --- | --- |
| 4-5 | 4-5 |
| 8-9 | 8-9 |
| 11-16 | 11-16 |
| 37-38 | 38-39 |
| 56-61 | 57-62 |

The committed representation preserves the validated requests, responses,
media types, provenance and input fingerprint exactly. Large recordings use
lossless hash-addressed chunks. Matching and sanitization are unchanged.
Committed-representation validation links are included in
[PR #2887](https://github.com/Kong/kongctl/pull/2887).

[navigation-record]:
  https://github.com/Kong/kongctl/actions/runs/46733441443
[navigation-replay]:
  https://github.com/Kong/kongctl/actions/runs/46736378593

## Earlier recordings (superseded)

### Apply child-scope refresh

The [fresh live recording][refresh-record] passed all scenario assertions
and before/after resets under the existing acceptance-3 organization lock.
It was captured from commit `155dfd85` for issue #2706.
[Three network-isolated replays][refresh-replay] each consumed all 65
recorded exchanges and passed every assertion.

Scenario inputs, overlays, assertions, and replay eligibility are unchanged.
Apply planning now skips children absent from the manifest, so the recording
omits their former comparison reads. Declared-child reads and mutations
retain their assertions, and command/reset boundaries stay intact.

The annotations were reviewed against the new recording and rebound to its
exact raw-candidate SHA-256. These ranges retain the previous command scopes;
all other exchanges remain strictly ordered. Mandatory creation, repeated
request, and read-before-write dependencies remain enforced.

| Previous range | Refreshed range |
| --- | --- |
| 4-5 | 4-5 |
| 14-15 | 8-9 |
| 19-24 | 11-16 |
| 51-52 | 37-38 |
| 88-93 | 56-61 |

The committed cassette preserves the fresh recording's requests, responses,
media types, provenance, and input fingerprint. Large recordings are packed
losslessly into hash-addressed chunks. Matcher and sanitizer rules are
unchanged. The current validation above covers the committed representation.

### Previous recording (superseded)

The [live recording][record] captured 97 HTTP exchanges under the existing
acceptance-3 organization lock, with successful before/after resets. The
scenario, inputs, overlays, commands, and assertions are unchanged.
Three [network-isolated replays][replay] passed with the reviewed
annotations. The validated cassette is losslessly packed into two
hash-addressed chunks to keep each file below the repository size limit.

#### Coverage and ordering

Coverage includes initial template creation, content updates and null field
handling, disabling a template, dump round-trip planning, content-only
updates without re-enabling the template, idempotency, sync removal, and
final portal deletion.

The first strict replay failed at exchange 21 because independent template
updates can read and write their separate targets in different orders.
The annotation in `parallel-phases.json` is bound to the exact recording
SHA-256. It permits reordering only within five bounded groups:

| Exchanges | Operation |
| --- | --- |
| 4-5 | Create the two custom templates using independent PATCH requests |
| 14-15 | Read the two templates during update planning |
| 19-24 | Read inventory and update the two templates in one apply command |
| 51-52 | Read the templates during planning from the dump |
| 88-93 | Read inventory, remove one template, and update the other in sync |

Command boundaries were checked against local replay harness timestamps.
Initial planning consumes 1-2, initial apply 3-5, update planning 6-18, and
update apply 19-24. Dump and round-trip planning consume 25-41 and 42-57.
Content-only planning, apply, and idempotency consume 58-69, 70-72, and
73-83. Removal planning and sync consume 84-87 and 88-93; final deletion
consumes 94-97. No phase spans commands.

The existing matcher's mandatory dependencies preserve repeated requests
and read-before-write ordering on the same template or its ancestors.
One template's update does not depend on the other template's update.
Portal creation (3) precedes both template creations; the content-only
update (72) and final portal deletion (97) remain strictly ordered.
No later-state response can satisfy an earlier command.

No matcher or sanitizer changes are needed. All request methods, paths,
queries, bodies, response media types, and required exchanges remain
checked. Default logo/favicon responses are identical to the previously
approved Portal teams cassette; no credentials are recorded.

#### Measurements

The three loopback-only runs passed all assertions and matched all 97
exchanges. Scenario durations were 2.118, 2.109, and 2.101 seconds; wrapper
durations were 2.870, 2.742, and 2.692 seconds. Ten consecutive local
replays with the reviewed phases also passed before isolated validation.

The frozen weighted-v1 baseline has 20 successful live observations with
a 16.530-second median. Relative to that historical median, replay saves
about 13.8 seconds of execution work per eligible PR. This is not a
same-source benchmark or a measured workflow wall-clock speedup. Live
scenario time already includes its reset; do not add that saving twice.
Shared shard resets, setup, replay startup, and work on other shards remain.

Recording's 14.664-second scenario duration includes proxy overhead and
is not the normal live baseline.

Only eligible PRs replay this scenario. Main and force-live runs remain
live. Replay skips the initial scenario reset entirely, rather than
replaying reset transactions. Shared live-shard resets remain unchanged.

Input or assertion changes require a new reviewed recording in the same
PR; follow the repository replay refresh procedure.

[record]: https://github.com/Kong/kongctl/actions/runs/35446057376
[replay]: https://github.com/Kong/kongctl/actions/runs/35446555297

[refresh-record]: https://github.com/Kong/kongctl/actions/runs/41902479438
[refresh-replay]: https://github.com/Kong/kongctl/actions/runs/41906254635
