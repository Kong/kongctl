# Proposal for inherited protection lookups during planning

## Cost of a plan with many parents

A plan for ten new APIs, each with one version, sent 21 API list requests.
Each response fit on one page. The planner had already read the API list to
match names. It read that list twice more for each new parent.

To reproduce the counts at commit `8022913e`, use one namespace and an
empty API inventory. Give each API a unique name. Run the command
`kongctl plan --mode apply -f apis.yaml --log-level debug`. Count the
`http retry policy active` entries for `GET /v3/apis`. Each entry marks one
logical request before any retries.

| New APIs | Versions per API | API list requests |
| ---: | ---: | ---: |
| 1 | 1 | 3 |
| 3 | 1 | 7 |
| 5 | 1 | 11 |
| 10 | 1 | 21 |

[Inherited protection][inherit] caches the result for each parent. Each new
parent still triggers a [protection lookup][lookup]. For APIs, the [state
client][client] lists managed APIs in all namespaces. If the name is absent,
it lists all APIs to find a match with any kongctl label. Both operations
can read multiple pages.

## Proposed change

1. Start with APIs. Build a name index from the complete managed API list
   in the [planning cache][cache]. Load this list on demand if the planner
   has only a namespace-specific result.
2. On the first miss, load all APIs once. Index the entries that qualify
   for the existing label fallback. Keep the first match in each index.
   Check the managed index first. Preserve the current name comparison.
3. Publish an index only after all pages succeed. Keep the existing error
   handling. Discard both indexes at the end of each plan, including a new
   planning pass after reference resolution.
4. Keep the parent identity in the saved plan. The [executor][executor]
   must read current protection before a write. A user can change protection
   between plan generation and execution.
5. Measure other parent types separately. Reuse the approach where the
   list scope, identity rules, and fallback behavior agree.

## Acceptance checks

- The ten-API example needs at most two single-page API list requests.
  With pagination, request counts depend on page count and lookup scope.
- Compare plans before and after the change. Check parent identity,
  dependencies, warnings, and protection errors. Include multiple namespaces,
  duplicate names, a fallback match, and an empty result.
- Check that a failed page returns an error and a later plan retries.
- Save a plan, protect a parent in Konnect, then execute the saved plan.
  Confirm that the executor rejects the affected child update or deletion.

[inherit]: ../../internal/declarative/planner/protection_inheritance.go
[lookup]: ../../internal/declarative/protection/lookup.go
[client]: ../../internal/declarative/state/client.go
[cache]: ../../internal/declarative/planner/resource_cache.go
[executor]: ../../internal/declarative/executor/protection_inheritance.go
