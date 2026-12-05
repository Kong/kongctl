# Portal teams replay

## Declarative delete cleanup

The [fresh live recording][cleanup-record] covers the final delete cleanup
using the last team-role overlay, with successful execution and read-back
confirming the portal and API are gone. The complete scenario and both resets
passed under the existing acceptance-3 lock.
[Three isolated replays][cleanup-replay] each passed all assertions and
consumed all 120 exchanges.

Review confirmed that all original 108 exchanges retain their command ranges
and mutation barriers. New inventory reads at 109-114 remain strict, with
one bounded read-only phase for executor lookups at 115-116.
Exchanges 117-118 are successful, independent portal and API parent deletions
within one command; their paths, queries and empty bodies remain exact.
The following verification commands remain strict. All prior annotations
and mandatory dependency rules are preserved and bound to the new candidate.
The packed representation preserves the validated recording losslessly.
[Three further isolated replays][cleanup-committed] verified the committed
representation, consuming all 120 exchanges each.

[cleanup-record]: https://github.com/Kong/kongctl/actions/runs/47390994543
[cleanup-replay]: https://github.com/Kong/kongctl/actions/runs/47394501361
[cleanup-committed]: https://github.com/Kong/kongctl/actions/runs/47395941698

## Navigation dump refresh

The [live recording][navigation-record]
passed all scenario assertions and before/after resets under the existing
acceptance-3 organization lock, from commit `4d33f969`.
[Three network-isolated replays][navigation-replay]
each consumed all 108 exchanges and passed every assertion.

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
| 3-5 | 3-5 |
| 39-41 | 39-41 |
| 43-45 | 43-45 |
| 52-54 | 52-54 |
| 61-63 | 62-64 |
| 85-87 | 86-88 |
| 93-95 | 94-96 |
| 106-107 | 107-108 |

The committed representation preserves the validated requests, responses,
media types, provenance and input fingerprint exactly. Large recordings use
lossless hash-addressed chunks. Matching and sanitization are unchanged.
Committed-representation validation links are included in
[PR #2887](https://github.com/Kong/kongctl/pull/2887).

[navigation-record]:
  https://github.com/Kong/kongctl/actions/runs/46733489122
[navigation-replay]:
  https://github.com/Kong/kongctl/actions/runs/46736390192

## Earlier recordings (superseded)

### Application ownership refresh

The [fresh live recording][ownership-record] passed the expanded scenario
and before/after resets under the existing acceptance-3 organization lock.
It was captured from commit `fc28c698` for issue #2745.
[Three network-isolated replays][ownership-replay] each consumed all 107
exchanges and passed every assertion.

Coverage now includes creating the backend team with
`can_own_applications: true`, updating it to `false`, plan and diff field
assertions, remote readback, and the declarative dump round trip. Later
input overlays explicitly retain `false` to preserve the updated state.

The first strict replay stopped at exchange 3 because independent team
creations execute concurrently. Review of the fresh exchanges confirmed
that the existing eight parallel ranges still cover the same independent
team creations and team-role operations. The annotation was rebound to the
exact raw candidate SHA-256; its ranges and dependencies are unchanged.
All other exchanges remain strictly ordered.

The committed cassette is the isolated workflow's validated output. It
preserves the recording's requests, responses, media types, provenance,
and input fingerprint. Replay eligibility and matching rules are unchanged.

### Apply child-scope refresh (superseded)

The [fresh live recording][refresh-record] passed all scenario assertions
and before/after resets under the existing acceptance-3 organization lock.
It was captured from commit `155dfd85` for issue #2706.
[Three network-isolated replays][refresh-replay] each consumed all 107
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
| 3-5 | 3-5 |
| 73-75 | 39-41 |
| 78-80 | 43-45 |
| 93-95 | 52-54 |
| 103-105 | 61-63 |
| 133-135 | 85-87 |
| 142-144 | 93-95 |
| 161-162 | 106-107 |

The committed cassette preserves the fresh recording's requests, responses,
media types, provenance, and input fingerprint. Large recordings are packed
losslessly into hash-addressed chunks. Matcher and sanitizer rules are
unchanged. The current validation above covers the committed representation.

### Previous recording (superseded)

The [live recording][record] captured 163 HTTP exchanges under the existing
acceptance-3 organization lock, with successful before/after resets. Three
[network-isolated replays][replay] passed using the reviewed annotations.
The only scenario edits remove ten command-local HTTP debug-dump environment
blocks. Inputs, overlays, commands, and assertions are otherwise unchanged.

#### Coverage and ordering

Coverage includes nested and root-level teams, lookup by name, description
updates, sync deletion, API role assignment and removal, no-op plans, and
the declarative dump round trip.

The first strict replay failed at exchange 3 because independent team
creations execute concurrently. The annotation in `parallel-phases.json`
is bound to the exact candidate SHA-256. It permits reordering only within
these small groups of independent operations:

| Exchanges | Operation |
| --- | --- |
| 3-5 | Create mobile, backend, and frontend teams |
| 73-75 | Read each team's roles during the role-assignment plan |
| 78-80 | Assign one API role to each of the three teams |
| 93-95 | Read team roles during the idempotent plan |
| 103-105 | Read team roles for the dump |
| 133-135 | Read team roles during the plan from the dump |
| 142-144 | Read team roles during the removal plan |
| 161-162 | Read the remaining desired roles in the final no-op plan |

Role planning iterates a Go map keyed by team, so independent reads can
arrive in different orders even without concurrent HTTP calls. No phase
crosses a command or mixes reads with writes. All other exchanges remain
strictly ordered. Portal creation (2) precedes team creation; API creation
(77) precedes role assignments. The backend update (31), mobile deletion
(48), QA team creation (61), and QA role removal (148) remain strict
barriers before their verification commands.

Request methods, paths, queries, bodies, response content types, and all
163 required exchanges remain checked by the existing matcher. No matcher
or sanitizer changes are needed. The dump includes public default logo
and favicon payloads, identical to the existing visibility cassette.
The validated cassette is losslessly packed into hash-addressed chunks to
keep every file below the repository's size limit. Packing does not change
interactions or their order.

#### Measurements

The three loopback-only runs passed all scenario assertions and consumed
all 163 exchanges. Scenario durations were 3.405, 3.530, and 3.321 seconds;
wrapper durations were 4.104, 4.124, and 4.018 seconds. Ten consecutive
local replays also passed before isolated validation.

The frozen weighted-v1 baseline contains 20 successful live observations
with a 20.340-second median. Relative to that historical median, replay
saves about 16.2 seconds of execution work per eligible PR. This is not a
same-source benchmark or a measured workflow speedup. Live scenario time
already includes its reset, so do not count that avoided reset twice.
Shared shard resets, job setup, replay startup, and other shards remain.

Recording's 25.722-second scenario duration includes proxy overhead and
is not the normal live baseline.

Main and force-live runs remain live. Eligible PR replay skips the scenario
reset entirely; it does not replay reset transactions. Recording's final
reset removes remaining resources outside the cassette.

Input or assertion changes require a new reviewed recording in the same
PR; follow the repository replay refresh procedure.

[record]: https://github.com/Kong/kongctl/actions/runs/35419035814
[replay]: https://github.com/Kong/kongctl/actions/runs/35419655877

[refresh-record]: https://github.com/Kong/kongctl/actions/runs/41902501492
[refresh-replay]: https://github.com/Kong/kongctl/actions/runs/41906270080

[ownership-record]: https://github.com/Kong/kongctl/actions/runs/43494073814
[ownership-replay]: https://github.com/Kong/kongctl/actions/runs/43497341414
