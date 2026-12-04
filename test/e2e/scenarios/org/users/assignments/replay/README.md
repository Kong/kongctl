# Organization user assignments replay

## Control Plane and wildcard role refresh

The [fresh live recording][cp-record] captured 129 exchanges and passed the
complete expanded scenario and before/after resets under the existing
acceptance lock. [Three isolated replays][cp-replay] each consumed all 129
exchanges and passed every assertion.

Coverage now includes exact user-role counts, wildcard roles by email and ID,
Control Plane entity references and creation dependencies, resolved role
IDs, no-op diff, explicit role removal, and Control Plane cleanup.

Four new wildcard lookup reads shift the prior ranges after exchange 34 by
four. Review confirmed that every original command range and mutation barrier
is retained. Four new read-only inventory phases cover individual Control
Plane planning, diff, role removal and parent cleanup commands. Creates,
role writes and deletions retain strict ordering. Annotations are bound to
the raw candidate's SHA-256; matching and mandatory dependencies are unchanged.
The packed representation preserves the validated recording losslessly.

[cp-record]: https://github.com/Kong/kongctl/actions/runs/47383562495
[cp-replay]: https://github.com/Kong/kongctl/actions/runs/47385768685

## Earlier recording

The [live recording][record] captured 97 exchanges under the existing primary
acceptance organization lock with successful before/after resets. Existing
users remain lookup targets; replay substitutes reserved synthetic identities.

Coverage retains memberships, direct/team roles, jq filtering, email/ID
selectors, dump/no-op planning, cleanup, and Portal entity references. The
coverage includes a user-role text command that verifies role/entity/region
headers, expected content, and omission of internal columns. JSON checks
remain intact.

This refresh records explicit page-size and page-number queries for every
team and user assigned-role read. Dump also passes its configured page size
to the team-role reader. Scenario inputs and replay eligibility are unchanged.

## Coverage and ordering

Reviewed phases are bound to the exact source recording SHA-256:

| Exchanges | Independent work within one command |
| --- | --- |
| 4–8 | Initial per-user membership and role reads |
| 9–17 | API/team creation and independent assignments |
| 22–27 | Per-user reads during the no-op diff |
| 39–41 | Per-user role reads during dump |
| 46–51 | Team/user assignment reads during planning from dump |
| 55–60 | Team/user assignment reads during cleanup planning |
| 61–67 | Membership removal and role lookup/deletion |

The added text read is exchange 35 and remains strictly ordered. Mutation
phases retain mandatory parent-creation, generated-ID, repeated-target, and
read-before-delete dependencies. Distinct users added to the same team retain
exact user-ID/body matching under the existing bounded membership exception.
No phase crosses a command boundary or changes request/response matching.

All three [isolated replays][replay] passed, consuming all 97 exchanges each.
The promoted cassette contains the validated annotations. Its complete user
collections, active states, roles, and memberships remain represented without
real emails, profile names, or real-to-synthetic mappings.

Only eligible PRs replay this scenario. Main and force-live runs remain live
and require the registered user email inputs. Scenario changes require a new
recording in the same PR; replay eligibility is preserved.

[record]: https://github.com/Kong/kongctl/actions/runs/43512577589
[replay]: https://github.com/Kong/kongctl/actions/runs/43515327447
