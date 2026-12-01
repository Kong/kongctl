# Organization teams dump replay

The [live recording][record] captured 507 exchanges under the acceptance-2
organization lock with successful before/after resets. Its
scenario passed in 267.911 seconds. Selected users are existing lookup
subjects, not created users. Live runs still require their email inputs;
replay uses reserved synthetic identities without Konnect credentials.

## Coverage

The original membership and reconstruction coverage remains: temporary
system-account creation, both teams and their roles, user and account
memberships, dump/no-op planning, a reset boundary, reconstruction from the
dump, and final read-back.

A separate namespace contains 51 APIs and one team with 101 assigned Admin
and Viewer roles. Five dumps use `--page-size` values 1, 10, 99, 100 and
101 and must export all 101 assignments. Both apply and sync plans use the
complete original manifest and must report zero changes, independently of
dump output.

The recording verifies the actual assigned-role HTTP requests:

| Configured page size | Role request size | Pages | Returned role counts |
| --- | --- | --- | --- |
| 1 | 1 | 101 | One role on every page |
| 10 | 10 | 11 | Ten roles on ten pages, then one |
| 99 | 99 | 2 | 99, 2 |
| 100 | 100 | 2 | 100, 1 |
| 101 | 100 | 2 | 100, 1 |

Konnect rejects assigned-role page sizes above 100. The reader caps larger
CLI settings for this endpoint and continues paging; the team collection
still receives the configured size. No pagination reads are skipped.

Two subsequent syncs each remove exactly one assignment. Dump and no-op
apply/sync planning are repeated at 100 and 99 roles. Each of those role
collections takes exactly one page, with no extra empty-page request.
Deletion lookup stops on the page containing the target, while planning
reads every page. Unit tests additionally cover empty collections, 1-item
pages, boundaries around 10 and 200, capped responses, larger configured
page sizes, and later-page failures.

The refreshed recording includes all four system-account assigned-role
observations with explicit `page[size]=10` and `page[number]=1` queries.
Those collections are empty in this dump scenario. The dedicated
`org/system-accounts/role-pagination` live scenario covers 101 direct account
assignments, get/list at sizes 1, 10 and 101, and no-op apply/sync plans
configured at sizes 3 and 1000. It checks 99, 100 and 101 roles against the
complete original manifests.

## Command boundaries and ordering

| Exchanges | Scenario operation |
| --- | --- |
| 1-16 | Initial reset |
| 17 | Create temporary system account |
| 18-30 | Bootstrap teams, roles and memberships |
| 31-40 | Original organization-team dump |
| 41-47 | No-op plan from that dump |
| 48-67 | Reset before reconstruction |
| 68 | Recreate temporary system account |
| 69-83 | Reconstruct teams and memberships from the dump |
| 84-97 | Read back reconstructed teams and memberships |
| 98-252 | Bootstrap pagination APIs, team and 101 roles |
| 253-357 | Dump 101 roles with page size 1 |
| 358-372 | Dump 101 roles with page size 10 |
| 373-378 | Dump 101 roles with page size 99 |
| 379-384 | Dump 101 roles with page size 100 |
| 385-390 | Dump 101 roles with page size 101 |
| 391-394, 395-398 | Original 101-role manifest apply and sync plans |
| 399-406 | Remove one assignment to reach 100 roles |
| 407-411 | Dump exactly 100 roles |
| 412-414, 415-417 | Original 100-role manifest apply and sync plans |
| 418-424 | Remove one assignment to reach 99 roles |
| 425-429 | Dump 99 roles |
| 430-432, 433-435 | Original 99-role manifest apply and sync plans |
| 436-507 | Final reset, including all 51 APIs |

Reviewed phases are bound to the exact candidate SHA-256:

| Exchanges | Independent work within one command |
| --- | --- |
| 4-16 | Initial reset resource inventory |
| 25-30 | Independent team creation and assignments |
| 33-37 | Team/user reads during the initial dump |
| 44-47 | Team/user/account reads in the no-op plan |
| 52-64 | Mid-round-trip reset resource inventory |
| 78-83 | Independent reconstruction operations |
| 90-94 | Team/user reads during the verification dump |
| 440-452 | Final reset resource inventory |

The bulk pagination bootstrap uses `maxConcurrency: 1` to keep its creation
order deterministic. Its 153 writes have a five-minute command budget to
allow recording-only POST pacing.
Those requests, all pagination reads and both single-assignment deletions
remain strictly ordered. Every phase is bounded to one command; parent
creation, repeated-target order and read-before-delete dependencies remain
enforced by the existing matcher. No matching or sanitization rules changed.

The [isolated candidate validation][replay] matched all 507 exchanges three
times with only loopback networking before promotion. Packing preserves
all requests, responses, ordering and provenance. The committed packed
representation is verified separately in isolated CI.

Only eligible PRs replay this scenario. Main and force-live runs remain
live and require the registered users. Input, command or assertion changes
require a new recording in the same PR; replay eligibility is unchanged.

[record]: https://github.com/Kong/kongctl/actions/runs/46579960130
[replay]: https://github.com/Kong/kongctl/actions/runs/46580772116
