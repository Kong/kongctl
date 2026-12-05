# PR scenario replay

`replay-scenarios.json` is the explicit list of replay-enabled scenarios. A
cassette on disk alone does not enable a scenario. Every enabled scenario
must have a reviewed, sanitized live recording beside its inputs, pass all
normal scenario assertions in isolation, and have a current input fingerprint.

The enabled subset is `control-plane/get`, `control-plane/apply`,
`control-plane/plan/apply-workflow`, `control-plane/sync`,
`dump/organization-teams`, `dump/portal-owned`, `event-gateway/consume-policy`,
`org/users/assignments`, `org/users/get`, `org/users/plan/apply-workflow`,
`org/users/plan/sync-workflow`, `org/users/sync`,
`portal/api_docs_with_children`, `portal/customization`, `portal/email-templates`,
`portal/ip-allow-list`, `portal/pages`,
`portal/sync`, `portal/teams`, and `portal/visibility`.

| Scenario | Successful recording and three isolated replays |
| --- | --- |
| get | [34377519108][get] |
| apply | [34427742802][apply] |
| plan/apply-workflow | [34428189915][plan] |
| sync | [Recording][sync], [isolated phases][sync-replay] |
| event-gateway/consume-policy | [Recording][consume-record], [isolated replays][consume-replay] |
| portal/sync | [Recording][portal-record], [isolated replays][portal-replay] |
| portal/visibility | [Recording][visibility-record], [isolated replays][visibility-replay] |
| portal/api_docs_with_children | [Recording][docs-record], [isolated replays][docs-replay] |
| portal/customization | [Recording and isolated replays][customization-record] |
| portal/ip-allow-list | [Recording][ip-record], [isolated replays][ip-replay] |
| portal/pages | [Recording and isolated replays][pages-record] |
| portal/teams | [Recording][teams-record], [isolated replays][teams-replay] |
| portal/email-templates | [Recording][email-record], [isolated replays][email-replay] |
| dump/organization-teams | [Recording][org-dump-record], [isolated replays][org-dump-replay] |
| dump/portal-owned | [Recording][portal-dump-record], [isolated replays][portal-dump-replay] |
| org/users/assignments | [Recording][user-assign-record], [isolated replays][user-assign-replay] |
| org/users/get | [Recording and isolated replays][user-get-record] |
| org/users/plan/apply-workflow | [Recording][user-apply-record], [isolated replays][user-apply-replay] |
| org/users/plan/sync-workflow | [Recording][user-plan-sync-record], [isolated replays][user-plan-sync-replay] |
| org/users/sync | [Recording][user-sync-record], [isolated replays][user-sync-replay] |

[get]: https://github.com/Kong/kongctl/actions/runs/34377519108
[apply]: https://github.com/Kong/kongctl/actions/runs/34427742802
[plan]: https://github.com/Kong/kongctl/actions/runs/34428189915
[sync]: https://github.com/Kong/kongctl/actions/runs/39666956462
[sync-replay]: https://github.com/Kong/kongctl/actions/runs/39670010464
[consume-record]:
  https://github.com/Kong/kongctl/actions/runs/42966353556/job/130345970498
[consume-replay]: https://github.com/Kong/kongctl/actions/runs/42967692887
[portal-record]: https://github.com/Kong/kongctl/actions/runs/42733116346
[portal-replay]: https://github.com/Kong/kongctl/actions/runs/42735053013
[visibility-record]: https://github.com/Kong/kongctl/actions/runs/41902506032
[visibility-replay]: https://github.com/Kong/kongctl/actions/runs/41906275369
[docs-record]: https://github.com/Kong/kongctl/actions/runs/41902468557
[docs-replay]: https://github.com/Kong/kongctl/actions/runs/41906250011
[customization-record]: https://github.com/Kong/kongctl/actions/runs/41902473830
[ip-record]: https://github.com/Kong/kongctl/actions/runs/41902484095
[ip-replay]: https://github.com/Kong/kongctl/actions/runs/41906260296
[pages-record]: https://github.com/Kong/kongctl/actions/runs/41902492036
[teams-record]: https://github.com/Kong/kongctl/actions/runs/43494073814
[teams-replay]: https://github.com/Kong/kongctl/actions/runs/43497341414
[email-record]: https://github.com/Kong/kongctl/actions/runs/41902479438
[email-replay]: https://github.com/Kong/kongctl/actions/runs/41906254635
[org-dump-record]: https://github.com/Kong/kongctl/actions/runs/46579960130
[org-dump-replay]: https://github.com/Kong/kongctl/actions/runs/46580772116
[portal-dump-record]: https://github.com/Kong/kongctl/actions/runs/41902154025
[portal-dump-replay]: https://github.com/Kong/kongctl/actions/runs/41906245119
[user-assign-record]: https://github.com/Kong/kongctl/actions/runs/43512577589
[user-assign-replay]: https://github.com/Kong/kongctl/actions/runs/43515327447
[user-get-record]: https://github.com/Kong/kongctl/actions/runs/35553891533
[user-apply-record]: https://github.com/Kong/kongctl/actions/runs/43512587152
[user-apply-replay]: https://github.com/Kong/kongctl/actions/runs/43515329887
[user-plan-sync-record]: https://github.com/Kong/kongctl/actions/runs/43512591997
[user-plan-sync-replay]: https://github.com/Kong/kongctl/actions/runs/43514939484
[user-sync-record]: https://github.com/Kong/kongctl/actions/runs/43512582107
[user-sync-replay]: https://github.com/Kong/kongctl/actions/runs/43514937010

## Routing

Same-repository PRs targeting `.com` run the enabled subset through a local
HTTPS replay proxy. All other scenarios still run against real Konnect.
There is no agent, code-path mapping, model call, or per-PR approval step.

Main's overnight runs, merge queues, manual runs, trusted fork runs and `.tech`
runs stay fully live. Add the `e2e:force-live` PR label to request an all-live
run. Adding/removing the label reevaluates the readiness controller. Maintain
the label with the same permissions as other workflow-control labels.
The required status returns to pending on that label change; an already
running replay cannot overwrite it after force-live has been requested.

`e2e.yaml` builds once and publishes a deterministic `e2e-routing.json` plan.
The live harness validates that the plan partitions the complete inventory
exactly once, removes replay scenarios before weighted allocation, and never
enters their reset or scenario code. The separate replay job uses the same
compiled binaries without Konnect credentials or external networking.

For readiness dispatches, replay execution and verification load scripts,
parser dependencies, and the isolation wrapper from the workflow's pinned
revision (the default branch for automatic dispatch). A
separate `scenario-data` artifact from the admitted build supplies its
inventory, inputs, and cassettes through `--root`. The job's admitted head SHA
is supplied as `--commit` for provenance; replay jobs never check out the PR
or execute its scripts or Makefile outside isolation. The compiled PR
binaries execute only inside the loopback network namespace with a clean
environment and dropped capabilities.

The final verifier independently checks the routing plan, replay job outcome,
recorded/isolated replay results, and exact live manifest/result coverage.
Missing, duplicated, skipped or failed replay scenarios fail `E2E Required`.
A stale cassette or unexpected request fails; there is no automatic live
fallback. No scenarios run in a mixture of live and replay mode.

The environment-wide workflow queue, per-org locks and superseded-PR checks
remain in effect. Main uses the [overnight scheduler](main-validation.md).
Replay does not acquire an org lock, but the enclosing workflow still holds
its environment queue slot.

## Recording and expansion

Use this shared procedure for new replay coverage and cassette refreshes.
The manual **E2E / Cassettes** workflow (`e2e-replay.yaml`) uses CI credentials,
the existing organization lock, and before/after resets. It needs neither a
local PAT nor a new organization. Recordings of the six organization-user
scenarios use `kongctl-acceptance`. Live runs can distribute them across all
acceptance shards, which each have the required users and email variables.
Both dump scenarios record on acceptance-2 with its configured lookup users.
For `dump/portal-owned`, acceptance-3 supplies a default auth-strategy ID that
fails reconstruction after the scenario's reset. Other recordings use
acceptance-3.
The selected environment, credentials, and lock always refer to the same org.
The recording proxy spaces POST request starts by at least one second to avoid
bursts against the shared live write quota. It still captures every response
and rejects redirects, rate limits and transient failures; replay is unpaced.
After pushing the scenario changes, record the complete scenario
and replay it three times in the separate network-isolated job (replace
both placeholders):

```sh
gh workflow run e2e-replay.yaml --repo Kong/kongctl \
  --ref YOUR_BRANCH -f mode=record -f scenario=SUITE/SCENARIO
```

The candidate is uploaded only after a passing live scenario and final reset.
Monitor the run and download its sanitized `replay-candidate` artifact.
Review the exchanges against the scenario and its assertions. The candidate
remains usable if subsequent isolated replay fails. If concurrent operations
need annotations, follow [ordering validation](#recording-format-and-ordering)
below to iterate with `source_run` without another live recording.

After all three isolated replays pass, promote the candidate (or the
annotated `validated-cassette.json`) under the scenario's
`replay/cassette.json`, together with corresponding annotations and any
packed chunks. For newly enabled scenarios, add the directory to the sorted
policy list. The recorder never commits or overwrites reviewed cassettes
automatically. Verify the committed representation with isolated replay,
run applicable repository checks, and include recording and replay-validation
run links in the PR.

### Refresh existing replay coverage

Use this procedure when modifying an enabled scenario's steps, inputs,
overlays, or assertions/expected files, or when validation reports a stale
cassette. Replay coverage is intentional: completing the scenario change
includes refreshing its recording in the same PR.

1. Check `test/e2e/replay-scenarios.json`, including the PR's base version if
   eligibility has already been edited. Preserve existing membership and
   keep the old cassette while preparing its replacement. Removing coverage
   requires explicit maintainer authorization; a stale recording alone is
   not authorization. Keep assertions and replay validation strict rather
   than removing eligibility or changing routing tests to accept its loss.
2. Follow [Recording and expansion](#recording-and-expansion) above for the
   updated scenario on the working branch.
   The old cassette may remain stale during this step. The manual workflow
   defers only the selected old cassette's input-fingerprint comparison;
   schema, provenance, sanitization, eligibility, and other cassettes remain
   checked. The same exception applies to `source_run` validation. Normal
   PR tests and fresh candidates still require current fingerprints.
3. If scenario inputs change again, record again; manually editing the
   fingerprint is not a refresh.

If recording or validation is blocked, report the blocker while preserving
replay eligibility. Keep the PR incomplete rather than switching it to
live-only routing or weakening matching, sanitization, or fingerprint checks.

### Recording format and ordering

New recordings use cassette schema v2, which also preserves an allowlisted
response media type (`application/json` or `application/problem+json`; absent
is allowed only for an empty body). This is significant: the SDK uses the
problem media type to classify expected 404s as typed not-found errors.
Remaining v1 Control Plane cassettes retain their original JSON response
behavior. Arbitrary response headers, cookies, and authorization are never
recorded. A failed scenario publishes no candidate; diagnostics contain only
local command names and bounded, already-sanitized HTTP error exchanges.

V2 cassettes may explicitly annotate `parallel_phases`: disjoint, one-based
interaction ranges of 2–64 exchanges. Outside those ranges, order stays strict.
Inside a range every method, path, query, and body must still match exactly,
once. Generated UUID references depend on their recorded creation. Repeated
targets keep their stream order, except distinct successful creates with
distinct generated IDs. Another narrow exception permits successful, empty
201 responses to global `POST /v3/teams/{id}/users` with distinct, exact
`{"id": "user UUID"}` bodies and no query. These membership additions commute,
but duplicate additions stay ordered and team creation remains a prerequisite.
No other empty-response create is exempt. In a wholly read-only phase,
bodyless GETs with
different queries may also reorder (for example, publications filtered by
different API IDs). Queries still match exactly; repeated identical requests
retain their stream order. Ancestor reads cannot cross updates or deletes.
One bounded exception handles indistinguishable portal ID lookups around
successful regional customization/authentication-settings PATCHes. It applies
only to `GET /v3/portals?page[number]=1&page[size]=100` when responses on both
sides of the update, within the same phase, agree in every field except the
target portal's ISO `updated_at` timestamp. Real field changes, filters,
other endpoints, and deletes retain their dependencies. Repeated lookups
still consume their recorded responses in order, without changing responses
or matching rules; parent-creation and explicit dependencies remain enforced.
This prevents an ID lookup from waiting for the child update that needs it.
Additional `after` dependencies can constrain ordering but cannot remove these
mandatory dependencies. Never annotate a whole scenario as unordered.

An exact-match request within the current parallel phase may arrive before
its prerequisites finish. The proxy reserves that exchange and waits up to
five seconds, releasing its lock so other requests can satisfy the dependency.
It never consumes the response early or searches a later phase. Missing
dependencies time out with recorded interaction numbers; unexpected requests
and duplicate consumption still fail. Proxy failure or shutdown wakes waiters.
This accommodates concurrent CLI scheduling without relaxing matching or
changing the cassette's dependency rules.

The Portal candidate annotations separate initial inventory, initial creation,
individual read-only planning/dump commands, and final cleanup. Publication
removal and API deletion remain barriers; reads from later scenario states
cannot satisfy earlier requests. An annotation is a reviewed assertion about
independent operations, not a general simulation of Konnect state.

Control Plane sync annotates only exchanges 12–14: creating the new control
plane is independent of looking up/deleting the old one, but the old lookup
must precede its deletion. All inventory and final-cleanup requests retain
strict order. Its refreshed v2 cassette covers UPDATE and idempotency after
CREATE and UPDATE, default sync-mode diffs and a dump-to-sync-plan round
trip. Its validation covers all 20 exchanges.
The [scenario replay review](scenarios/control-plane/sync/replay/README.md)
documents the command boundaries and recording provenance.

To iterate on an existing candidate without resetting a live organization:

```sh
gh workflow run e2e-replay.yaml --repo Kong/kongctl \
  --ref YOUR_REVIEWED_BRANCH -f mode=replay -f scenario=portal/sync \
  -f source_run=34517553668
```

Only candidate JSON is downloaded from the source run; executables are built
from the selected branch. Optional `replay/parallel-phases.json` annotations
are bound to the exact source cassette SHA-256. A different recording requires
new review, not reuse of old positional assumptions. When refreshing an
annotated cassette, use `replay/candidate-parallel-phases.json` for the new
candidate; `source_run` prefers that file while the committed cassette and
its annotations stay together. After validation, promote the cassette and
annotations together and remove the candidate annotation file. All three
isolated replays must pass before promoting `validated-cassette.json` from the
result artifact. Recording never applies annotations from another run.

Large validated v2 cassettes can be stored as ordered JSON chunks, each at
most 400,000 bytes, below the repository's per-file limit:

```sh
python3 scripts/e2e_replay.py pack --scenario portal/sync \
  --cassette PATH_TO_VALIDATED_CASSETTE --output-dir NEW_DIRECTORY
```

The new directory contains `cassette.json` and `interactions/*.json`. Promote
both together. Chunk names are SHA-256 digests checked on every load; chunks
are local, bounded, and cannot be symlinks. Packing verifies an exact round
trip: all recorded requests, responses, ordering and provenance are unchanged.
It is only a storage format, not a sanitizer or approval mechanism. Run the
packed cassette through isolated replay as part of PR validation too.

Scenario-local overlays and workdir-local generated plan files are supported.
Inline `inputOverlayOps` may set literal boolean/plain-string fields in an
existing YAML file at the scenario's `testdata` root. Selectors must be literal
`ref` filters (optionally nested), ending in `| [0]`. The unchanged Go harness
performs the edits; replay validation does not implement another overlay
engine. Operations, targets and assertions remain input-fingerprinted.
Templates, nested replacement values, external ops files, YAML aliases and
duplicate keys require separate support and remain rejected.
Only the fixed `KONGCTL_LOG_LEVEL: info` scenario environment block is allowed.
Scenario control checks use parsed YAML: fields inside command assertion
`expect.fields` are data, so a header named `env` is not an environment
override. Actual scenario/step/command overrides remain rejected, including
flow-style declarations. Duplicate keys, YAML aliases and custom tags are
rejected before eligibility is evaluated.

Normally only a standalone `resetOrg: true` as the first command of the first
step is supported. Recording uses the existing locked before/after reset;
replay skips that initial reset. A later reset would invalidate a stateful
round-trip test if skipped, so it fails eligibility. The explicit exception
is the reviewed dump subset, `dump/organization-teams` and
`dump/portal-owned`: all in-scenario reset HTTP calls are recorded and
replayed, including the mid-round-trip reset. Only the organization-teams
scenario permits its reviewed inline system-account creation commands.

Plain scalar `!file` references may resolve to existing files inside scenario
`testdata`, or the referencing file's own overlay copied onto that tree.
Overlay-only document/spec files are fingerprinted and receive the same
exact-content public-fixture checks; another overlay is not a fallback search
path. Remote files, parent traversal, symlinks, arbitrary environment overrides
and custom creation commands remain unsupported. Every input, overlay and
assertion file is fingerprinted, including document and OpenAPI content.
Document and binary-asset bytes are opaque, fingerprinted payloads, not YAML
configuration. Tag syntax in documentation is not an executable dependency;
configuration files still undergo the local-input checks above.

### Pre-registered organization users

`dump/organization-teams` and the five `org/users` scenarios retain their
primary acceptance organization pin and required live email inputs. Their
only allowed environment dependencies are the declared
`KONGCTL_E2E_ORG_USER_EMAIL_1`, `_2`, and `_3` lookup selectors. Input tags
must be plain `email: !env VARIABLE` fields; arbitrary environment inputs,
shell execution, and credentials embedded in fixtures remain unsupported.
Shell wrappers in the user scenarios are expressed as equivalent CLI argv
commands and recorded variables, retaining their assertions and jq coverage.

Live recording requires distinct, nonempty real user inputs from the selected
CI environment. Recording normalizes those users to stable
`replay-user-N@example.invalid` addresses. Other returned users are assigned
additional pseudonyms; they are not removed from list responses. User IDs
use the existing UUID normalization. Names and account timestamps are
pseudonymized; missing/null names, active states, collection ordering,
memberships, and roles are preserved. The optional `account_type` is retained
only for the SDK's documented `google`, `github`, `microsoft`, `basic-auth`,
and `sso` values (or null). Other values and unknown user profile fields fail
closed for review. No real-to-synthetic mapping is uploaded or committed.

Offline execution supplies synthetic inputs without inheriting the caller's
email values or requiring registered users in any organization. Matching
remains exact: only recording sanitizes identities, not incoming replay
requests. Cassette validation rejects unsanitized user names and timestamps
as well as real email addresses. Live main and force-live runs still require
the pre-registered users; replay is not a way to provision those users.

To run a committed user cassette locally without Konnect credentials:

```sh
make build-e2e-replay
python3 scripts/e2e_replay.py replay --scenario org/users/get \
  --test-binary .e2e-artifacts/replay-bin/e2e.test
```

CI additionally enforces loopback-only networking. In the dump scenario,
the mid-run reset executes against the replay proxy, so a missing cleanup or
an incorrect reconstruction still fails instead of silently being skipped.

Public document/spec strings containing example credentials or email addresses
are preserved only when they match a fingerprinted input file: exact text for
documents, or the complete parsed OpenAPI object when kongctl serializes a YAML
spec as JSON. This does not exempt substrings, changed fields, sensitive JSON
field names outside an opaque public spec, or the recording credential itself.
Literal URLs in these payloads are data, not permission to fetch them; replay
still has loopback-only networking.

The secret-scan baseline lists only reviewed integrity hashes and the exact
existing public example value repeated in the Portal fixture. It does not
exclude cassette directories or weaken the recorder's sensitive-data checks.

`make setup-e2e-replay` installs the pinned test-only YAML parser into ignored
`.e2e-artifacts/replay-python`. Build/check/metrics Make targets include this
setup; CI performs it before network isolation. No kongctl dependency changes.
Dependency installation belongs to job setup, not scenario execution savings.

`event-gateway/consume-policy` passed its expanded live scenario and three
isolated replays, each matching all 478 exchanges. Eight bounded phases cover
independent creates, cleanup, chain observations, and scoped moves. Existing
CRUD and field-policy coverage remains intact. New checks cover sibling order,
saved plans, recreation, parent changes, convergence, and dump reconstruction.
Replay scenario execution took 28.238–28.699 seconds; wrappers took
28.754–29.272 seconds. Recording's 112.336-second scenario includes proxy
overhead and is not a live baseline. The scenario-local replay README records
provenance, phase boundaries, and measurement limitations.

`portal/sync` passed its expanded live recording and three isolated replays
of the committed packed cassette (374 HTTP interactions each). All scenario
assertions remain intact, including direct empty-publications readback after
SMS publication removal. The isolated wrappers took 7.549–7.711 seconds;
scenario execution took 7.012–7.136 seconds. Recording's 111.381-second
scenario duration includes proxy overhead and is not a live baseline. Older
live timings cover a smaller scenario and are not a same-source comparison
or a measured workflow speedup. The scenario-local replay README records the
recording and validation provenance and reviewed phase boundaries.

Group scenarios have exhibited nondeterministic independent request ordering
and stay live pending reviewed phase annotations and isolated validation.
Serverless additionally uses a harness creation command. The
certificate scenario needs a reviewed public-PEM and environment-input policy.
Product maturity alone is not sufficient to enable these scenarios.

`portal/visibility` is enabled after its complete live recording and three
isolated replays passed (390 HTTP interactions each). All visibility updates,
no-op plans, dumps and cleanup assertions remain intact. The isolated wrappers
took 4.81–4.96 seconds, compared with a 38.70-second historical live median
(20 observations). This is not a same-source comparison or a measured workflow
speedup. Recording's 50.07-second scenario includes proxy overhead and is not
the live baseline. Its scenario-local replay README documents the reviewed
phase boundaries, including the strict private/public visibility barriers.

`portal/api_docs_with_children` is enabled after its complete live recording
and three isolated replays passed (268 HTTP interactions each). The scenario
still asserts document hierarchy, content/status updates, child and parent
deletion, and dump round-trip behavior. Its replay README records the reviewed
command boundaries. Replay wrappers took 3.90–4.56 seconds; promotion avoids
one additional scenario reset on PRs. Main continues to run it live.

`portal/pages` is enabled after live recording and three strict, isolated
replays of all 71 exchanges. Page hierarchy, metadata and content updates,
no-op and malformed-frontmatter plans, and leaf deletion assertions remain
intact. No ordering annotations or matcher changes were needed. Its
[replay review](scenarios/portal/pages/replay/README.md) records provenance
and the timing comparison, including the avoided scenario reset.

`portal/teams` is enabled after live recording and three isolated replays
of all 163 exchanges. Team creation, updates, sync deletion, role assignment
and removal, no-op plans, and dump round-trip assertions remain intact.
Only small groups of independent team operations may reorder; mutation
and command boundaries stay strict. Its
[replay review](scenarios/portal/teams/replay/README.md) documents those
groups, provenance, and timing. PR replay avoids one more scenario reset;
main continues to run the complete scenario live.

`portal/email-templates` is enabled after live recording and three isolated
replays of all 97 exchanges. The scenario and its assertions are unchanged,
including disabled-template content updates, null fields, idempotency,
sync removal, and the dump round trip. Five bounded phases permit only
independent operations within individual commands; read-before-write
dependencies remain enforced. Its
[replay review](scenarios/portal/email-templates/replay/README.md) records
provenance, exact command boundaries, and measurements. Eligible PR replay
skips its scenario reset; main remains fully live.

`portal/customization` is enabled after live recording and three strict,
isolated replays of all 71 exchanges. Theme, layout, renderer settings,
robots, menu updates, clearing all three menu lists, no-op plans, and final
deletion assertions remain intact. Only diagnostic logging changes from
`debug` to the replay-supported `info` level. No ordering annotations or
matcher changes are needed. Its
[replay review](scenarios/portal/customization/replay/README.md) records
provenance, mutation boundaries, and timing. PR replay skips its scenario
reset; main and force-live runs remain live.

`dump/portal-owned` is enabled after live recording and three isolated replays
of all 453 exchanges. Both resets execute through the replay proxy, including
the reset before reconstruction from the dump. Portal children, API documents
and publications, binary assets, no-op plans, and final deletion assertions
remain intact. Its [replay review](scenarios/dump/portal-owned/replay/README.md)
records command boundaries and the recording environment limitation. Isolated
wrappers took 3.796–3.803 seconds versus a 32.925-second historical live median;
this comparison describes execution work, not measured workflow savings.
Main and force-live runs remain fully live.

## Measurement

The routing artifact records exact live/replay membership. Replay artifacts
contain per-scenario execution and wrapper durations, interaction counts and
an execution-bound result report. They use separate artifact names, not live
`e2e-metrics-*` artifacts. Reduced live runs receive an allocation ID suffix
`:pr-replay:<membership hash>` so they cannot match the old full-live cohort.

Count avoided scenario resets as well as API execution time. Record-mode
before/after resets are useful feasibility evidence, not a direct estimate of
normal shard savings. Shared shard setup/reset remains while any live work
uses that shard. Measure the longest shard and total workflow duration,
including replay startup/download overhead, before claiming a net speedup.

The PR replay job summary compares each scenario's wrapper duration with its
historical live median and sample count from
`baselines/weighted-v1-2026-09-observations.json`. Missing history is shown as
`n/a`, not zero. This frozen September 6–9 baseline includes normal scenario
resets. The percentages describe execution work, not a causal estimate of PR
completion time. Keep collecting reduced-live allocation cohorts separately
to evaluate the longest remaining shard and queue/admission delays.

Use `make collect-e2e-progress E2E_PROGRESS_MODE=pr` for an ongoing snapshot
of the current reduced-live allocation. Its cumulative observations continue
growing after the initial 20-run target; its report shows the latest window.
The default `live` mode selects the full-live allocation separately. See the
[harness README](README.md#ongoing-progress-after-a-baseline-is-complete) for
retention and cache-category reporting.
