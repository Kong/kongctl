# Portal IP allow-list replay

## Navigation dump refresh

The [live recording][navigation-record]
passed all scenario assertions and before/after resets under the existing
acceptance-3 organization lock, from commit `4d33f969`.
[Three network-isolated replays][navigation-replay]
each consumed all 98 exchanges and passed every assertion.

This refresh includes 4 navigation collection reads added by the Portal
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
| 4-7 | 4-7 |
| 8-39 | 8-41 |
| 40-42 | 42-44 |
| 43-45 | 45-47 |
| 46-53 | 48-55 |
| 54-56 | 56-58 |
| 57-88 | 59-92 |
| 89-94 | 93-98 |

The committed representation preserves the validated requests, responses,
media types, provenance and input fingerprint exactly. Large recordings use
lossless hash-addressed chunks. Matching and sanitization are unchanged.
Committed-representation validation links are included in
[PR #2887](https://github.com/Kong/kongctl/pull/2887).

[navigation-record]:
  https://github.com/Kong/kongctl/actions/runs/46733482260
[navigation-replay]:
  https://github.com/Kong/kongctl/actions/runs/46736383154

## Earlier recordings (superseded)

### Apply child-scope refresh

The [fresh live recording][refresh-record] passed all scenario assertions
and before/after resets under the existing acceptance-3 organization lock.
It was captured from commit `155dfd85` for issue #2706.
[Three network-isolated replays][refresh-replay] each consumed all 94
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
| 4-7 | 4-7 |
| 8-39 | 8-39 |
| 40-56 | 40-42 |
| 57-73 | 43-45 |
| 74-81 | 46-53 |
| 82-98 | 54-56 |
| 99-130 | 57-88 |
| 131-136 | 89-94 |

The committed cassette preserves the fresh recording's requests, responses,
media types, provenance, and input fingerprint. Large recordings are packed
losslessly into hash-addressed chunks. Matcher and sanitizer rules are
unchanged. The current validation above covers the committed representation.

### Previous recording (superseded)

The unchanged scenario passed [live recording][record] with 136 exchanges,
under the existing acceptance-3 lock and with both before/after resets.
Scenario inputs and assertions are unchanged. Coverage includes nested and
root-level allow-list creation, updates, no-op plans, dump assertions and
portal cleanup. The IP addresses are the existing public example fixtures.

Strict replay stopped at exchange 6: the two independent allow-list creates
arrived in a different order. The candidate-bound `parallel-phases.json`
describes independent operations within individual commands using the existing
matcher. All method, path, query and body matching remains exact, once only.

| Exchanges | Scenario command |
| --- | --- |
| 4–7 | Apply independent portals and their allow lists |
| 8–39 | Dump portals and their children |
| 40–56 | No-op plan after creation |
| 57–73 | Plan allow-list updates |
| 74–81 | Apply the two independent allow-list updates |
| 82–98 | No-op plan after updates |
| 99–130 | Dump updated portals and their children |
| 131–136 | Cleanup inventory, lookups and portal deletion |

Initial inventory at 1–3 remains strict. Mandatory generated-ID dependencies
keep each allow-list create after its portal create. The update phase keeps
inventory and each allow-list GET before its PATCH; post-update assertions
cannot consume pre-update responses. Cleanup reads remain before deletion.
Identical requests retain stream order. No phase crosses a command boundary,
and no later-state response can satisfy an earlier-state command.

The annotated candidate passed [three loopback-only replays][replay], each
matching all 136 exchanges. Scenario durations were 1.732, 1.715 and 1.683
seconds; wrapper durations were 2.297, 2.388 and 2.399 seconds. The committed
chunks preserve the validated candidate exactly, including all response data,
ordering annotations and provenance. No matcher or sanitizer rules changed.

The ordinary [PR run at the recording's source commit][live] measured 13.01
seconds live. This suggests about 11 seconds less scenario work, not a
controlled benchmark or a measured end-to-end workflow saving. Live subtest
timing includes the scenario reset, so reset savings must not be added again.
Replay's scenario timer additionally includes test-process startup. Recording's
43.845-second scenario duration includes proxy overhead and is not a normal
live baseline.

Only eligible PRs use this cassette. Main and force-live runs stay live. Input
or assertion changes invalidate the fingerprint and require a new reviewed
recording or removal from replay policy.

[record]: https://github.com/Kong/kongctl/actions/runs/35165520273
[replay]: https://github.com/Kong/kongctl/actions/runs/35166388118
[live]: https://github.com/Kong/kongctl/actions/runs/35165525053

[refresh-record]: https://github.com/Kong/kongctl/actions/runs/41902484095
[refresh-replay]: https://github.com/Kong/kongctl/actions/runs/41906260296
