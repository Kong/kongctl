# Portal-owned dump replay

## Missing Portal fields refresh: blocked

The navigation dump collector adds reads absent from this recording. The
replacement must be recorded and validated before this PR is complete; the
previous cassette, annotations, chunks and replay eligibility remain intact.

The fixture now creates its Portal before the independent key-auth strategy.
This avoids an implicit default strategy whose dumped ID becomes stale after
reset. The revised live scenario passes its dump, reset, reconstruction and
no-op assertions, but repeated captures contain HTTP 500 responses and are
rejected by unchanged cassette validation. No candidate is published.

- [Normal reconstruction][blocked-auth] received HTTP 500 from
  `POST /v2/application-auth-strategies` at interaction 297.
- [Serialized reconstruction][blocked-portal] also received HTTP 500, from
  `POST /v3/portals` at interaction 297. Serialization did not resolve the
  issue and is not retained.

Both failures occurred immediately after the round-trip reset. This identifies
a backend recording blocker; it does not establish its server-side cause.
Retry the recording after the backend failure is resolved, then review new
ordering annotations and complete three isolated replays before promotion.
Do not reuse the previous fingerprint or remove replay coverage.

[blocked-auth]: https://github.com/Kong/kongctl/actions/runs/46583883891
[blocked-portal]: https://github.com/Kong/kongctl/actions/runs/46585262864

## Apply child-scope refresh

The [fresh live recording][refresh-record] passed all scenario assertions
and before/after resets under the existing acceptance-2 organization lock.
It was captured from commit `155dfd85` for issue #2706.
[Three network-isolated replays][refresh-replay] each consumed all 438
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
| 1-13 | 1-13 |
| 14-21 | 14-21 |
| 22-64 | 22-64 |
| 65-118 | 65-118 |
| 119-166 | 119-161 |
| 167-220 | 162-215 |
| 221-268 | 216-258 |
| 269-281 | 259-271 |
| 287-294 | 277-284 |
| 295-339 | 285-329 |
| 340-393 | 330-383 |
| 394-441 | 384-426 |
| 442-451 | 427-436 |

The committed cassette preserves the fresh recording's requests, responses,
media types, provenance, and input fingerprint. Large recordings are packed
losslessly into hash-addressed chunks. Matcher and sanitizer rules are
unchanged. The current validation above covers the committed representation.

## Previous recording (superseded)

The [live recording][record] captured 453 exchanges on acceptance-2 under
its existing organization lock, including successful before/after cleanup.
All portal pages, snippets, teams/roles, customization, PNG assets, API
versions/documents/publications, and authentication-strategy assertions stay
intact. Normal and skip-defaults dumps both produce no-op plans. The scenario
then resets the organization, recreates resources from its dump, verifies
that dump, checks another no-op plan, and deletes the recreated resources.

### Reset and command boundaries

Both in-scenario resets run through the proxy; neither is skipped. Their
HTTP exchanges must be consumed before the following commands can run.

| Exchanges | Command |
| --- | --- |
| 1-13 | Initial reset inventory (already empty after workflow cleanup) |
| 14-64 | Initial apply |
| 65-118 | Full dump |
| 119-166 | No-op plan from full dump |
| 167-220 | Skip-defaults dump |
| 221-268 | No-op plan from skip-defaults dump |
| 269-286 | Mid-round-trip reset |
| 287-339 | Reconstruction from full dump |
| 340-393 | Dump after reconstruction |
| 394-441 | No-op plan after reconstruction |
| 442-453 | Final declarative deletion |

The annotation is bound to the exact source cassette SHA-256. Reset
inventory phases 1-13 and 269-281 permit independent category reads. Reset
deletions 282-286 remain strict: both APIs, the portal's absent custom domain,
the portal, and the authentication strategy are removed before reconstruction.

Initial planning reads (14-21), creation (22-64), reconstruction planning
(287-294), and reconstruction (295-339) stay within their respective CLI
commands. Generated-ID dependencies, repeated requests, and read/write
dependencies remain mandatory. Child creation cannot precede its parents.
Each of the six read-only dump/no-op-plan commands has its own phase matching
the table above. Team-role and API-version enumeration can vary in order;
every read still matches exactly once within that command's unchanged state.
Repeated portal ID lookups within creation can cross customization and
authentication-settings PATCHes only under the verifier's unchanged-inventory
rule: the recorded lookup responses differ solely in the target portal's
`updated_at` timestamp. Actual response bytes and repeated-request ordering
remain unchanged. This avoids assigning a concurrent child's lookup to an
update that is waiting for that very lookup.
Final deletion groups planning/protection lookups and API/portal deletes in
one phase (442-451). Independent resources execute concurrently: the first
API or portal can be deleted while the second API's protection lookup is
still pending. Splitting reads (442-448) from deletes (449-451) incorrectly
rejected that valid schedule at interaction 448 in PRs #2261 and #2262.
Each delete still depends on its own lookup, and ancestor inventory reads
remain prerequisites. Authentication-strategy lookup/deletion (452-453)
remains a strict barrier after those deletes. No annotation crosses a command
or reset boundary; reset inventory/deletion barriers are unchanged.

The regression test deliberately holds lookup 448 while consuming deletes
449 and 450 in either order. It also rejects deletion 451 before its lookup,
early authentication-strategy cleanup, and duplicate consumption. All 453
original request/response exchanges, chunk hashes, and input fingerprints
are unchanged; only the reviewed cleanup phase is corrected.

### Environment and measurement limitations

Both attempts of the [initial acceptance-3 recording][initial] failed to
recreate a portal whose dumped default auth-strategy ID no longer existed
after reset. No candidate was published. The same code's [normal live
scenario][live] passed on acceptance-2 with no default-ID field in its dump.
Recording therefore selects acceptance-2, without permanently pinning the
live scenario or changing its assertions. The acceptance-3 portability
problem is not claimed fixed by this replay addition.

Three [network-isolated replays][replay] consumed all 453 exchanges each.
Scenario execution took 3.118–3.151 seconds; wrappers took 3.796–3.803 seconds.
The validated cassette is losslessly stored in nine hash-addressed chunks.
Its 20 PNG payload occurrences match the checked-in fixture bytes exactly.

The frozen 20-run live median is 32.925 seconds, including scenario resets.
Recording took 140.394 scenario seconds and includes serialized proxy
overhead; it is not the live performance baseline. Compare isolated replay
wrapper time, including setup, with the historical median as execution work,
not as a causal estimate of parallel workflow wall-clock savings.

[record]: https://github.com/Kong/kongctl/actions/runs/35470184997
[replay]: https://github.com/Kong/kongctl/actions/runs/35471335714
[initial]: https://github.com/Kong/kongctl/actions/runs/35469445499
[live]: https://github.com/Kong/kongctl/actions/runs/35469673919

[refresh-record]: https://github.com/Kong/kongctl/actions/runs/41902154025
[refresh-replay]: https://github.com/Kong/kongctl/actions/runs/41906245119
