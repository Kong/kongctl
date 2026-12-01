# Portal-owned dump replay

The [live recording][record] captures 449 exchanges from commit `093b9a7b`
on acceptance-2 under its existing organization lock. The full scenario and
before/after resets pass. [Three network-isolated replays][replay] consume
every exchange and pass the unchanged scenario assertions.

This refresh includes the navigation collector's reads in all three dumps.
Normal and skip-defaults dumps produce no-op plans. The scenario resets the
organization, reconstructs resources from the full dump, verifies that dump,
checks another no-op plan and deletes the recreated resources. Coverage
includes pages, snippets, teams/roles, customization, PNG assets, API versions,
documents, publications and application authentication strategies.

## Command and reset boundaries

The annotations are bound to the exact raw candidate SHA-256. Each parallel
phase stays within one command's planning or execution, or one reset's
inventory. All other exchanges retain strict order.

| Exchanges | Operation | Ordering |
| --- | --- | --- |
| 1-13 | Initial reset inventory | Parallel phase |
| 14-15 | Bootstrap Portal lookup and creation | Strict |
| 16-24 | Initial full apply planning | Parallel phase |
| 25-72 | Initial full apply execution | Parallel phase |
| 73-127 | Full dump | Read-only phase |
| 128-170 | No-op plan from full dump | Read-only phase |
| 171-225 | Skip-defaults dump | Read-only phase |
| 226-268 | No-op plan from skip-defaults dump | Read-only phase |
| 269-281 | Mid-round-trip reset inventory | Parallel phase |
| 282-286 | Reset deletions | Strict |
| 287-294 | Reconstruction planning | Parallel phase |
| 295-339 | Reconstruction execution | Parallel phase |
| 340-394 | Dump after reconstruction | Read-only phase |
| 395-437 | No-op plan after reconstruction | Read-only phase |
| 438-447 | Final Portal/API cleanup | Parallel phase |
| 448-449 | Authentication-strategy lookup/deletion | Strict |

Generated-ID dependencies, repeated requests and read-before-write ordering
remain enforced. Portal lookups may cross customization/authentication PATCHes
only under the existing unchanged-inventory rule. Child creation cannot
precede its parents. Each cleanup deletion depends on its own lookup; the
existing regression test holds one API lookup while independent deletions
complete and rejects early or duplicate consumption. No phase crosses a
command or reset boundary. Matching and sanitization rules are unchanged.

## Fixture and storage

The full apply and reconstruction use `--max-concurrency=1` to keep the
number of parent-reference cache misses deterministic. Parallel execution
can issue additional lookups before another worker populates the cache.
Every existing round-trip assertion remains enabled.

The fixture bootstraps its Portal before creating the independent key-auth
strategy. This prevents an implicitly assigned default strategy from becoming
a stale dumped ID after reset. It does not fix general portability of
automatically assigned authentication-strategy IDs. Earlier captures were
rejected for backend HTTP 500 responses after reset; this capture contains
none. The server-side cause of those earlier failures remains unknown.

The validated cassette is packed losslessly into hash-addressed chunks.
All requests, responses, media types, provenance and the input fingerprint
are preserved. Its 20 PNG payload occurrences match the checked-in fixture
bytes exactly. Validate the committed packed representation with isolated
replay too; final validation run links are recorded in [PR #2887][pr].

[record]: https://github.com/Kong/kongctl/actions/runs/46688259215
[replay]: https://github.com/Kong/kongctl/actions/runs/46691030090
[pr]: https://github.com/Kong/kongctl/pull/2887
