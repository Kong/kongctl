# kongctl Repository Guidelines

## Repository Overview

kongctl is a command-line interface (CLI) tool for managing Kong Konnect and (eventually) Kong Gateway on-prem. 

Main documentation is published at:
https://developer.konghq.com/kongctl/

This file provides repository-specific guidance for AI coding agents working
with the kongctl codebase.

## Imperative write commands require human approval

**Before adding or expanding any imperative write command, obtain explicit
approval from the human user for that specific command and behavior.** If the
user has not explicitly requested or approved it, explain the proposed command
and wait for approval before implementation.

- Resource management defaults to declarative configuration through `plan`,
  `apply`, and `sync`. Imperative resource writes, including `kongctl create`,
  are not provided by default when adding support for a resource.
- This rule covers new commands, subcommands, aliases, flags, or extensions
  that introduce or expand imperative create, update, patch, delete, or other
  remote mutation behavior, regardless of the verb used.
- A request to support an API/resource, achieve SDK parity, implement CRUD,
  fill test coverage, or follow an existing command pattern is not approval
  to add imperative writes. Confirm the specific imperative behavior first.
- Existing token-creation commands, legacy implementations, examples, SDK
  capabilities, and verb constants do not authorize additional imperative
  writes. Treat them as existing behavior, not templates for new scope.
- An explicit human request for the specific imperative command satisfies
  this requirement; do not ask for the same approval again. Record the approved
  scope in the PR description when opening a PR.

For declarative resource type implementation work, use
`docs/contributor/declarative-resource-implementation-guide.md` as the
primary guide.

## Agent guidance

- Spend time on thinking, you do not need to use the commentary channel to report progress to me unecesasrily

- Before changing an E2E scenario or addressing a stale cassette, read
  [replay refresh](test/e2e/replay-policy.md#refresh-existing-replay-coverage)
  and check `test/e2e/replay-scenarios.json`. Preserve enabled replay coverage
  and refresh its recording in the same PR; removal requires explicit
  maintainer authorization.

### Communicate clearly

- Use [ASD-STE100 Simplified Technical English][ste] as the default style for
  user-facing explanations and technical docs. Treat 80% adherence as a rough
  target. Use short sentences, active voice, and one idea per sentence. Use
  familiar words and keep technical terms when they add precision.
- If the user asks essentially the same question again and your explanation
  still has not resolved it, simplify your wording and use a visual in your
  next answer. Choose a small diagram, text sketch, or image that shows the
  point the user is asking about. Add a brief caption if needed.

[ste]: https://www.asd-ste100.org/STE_faq.html

## Build, Test, and Development Commands

**CRITICAL**: CGO must be disabled for builds. Always use `make build` or set `CGO_ENABLED=0`.
**CRITICAL**: You have been given read/write access to base the directory given from `go env` 
              variables that determine cache and temp file writing for go lang tool chain. 
              You should not use `/tmp` folder for go cache or tmp file writing unless writing to
              directories provided from `go env` fail.

### Quality Gates - MUST Pass Before PR

All code changes must pass these gates in order:

1. **Modernize**: `go fix ./...` (apply Go 1.27 modernizations; no regressions)
2. **Format check**: `make format` (must produce no changes)
3. **Build check**: `make build` (must succeed)
4. **Lint check**: `make lint` (zero issues)
5. **Unit tests**: `make test` (all pass)
6. **Integration tests**: `make test-integration` (when applicable)

## Architecture and Design Patterns

### Command Structure

Commands follow a **verb-noun pattern** with `konnect` as the default product:

```
kongctl <verb> [product] <resource-type> [resource-name] [flags]
```

Examples:
- `kongctl get apis` - List all APIs (konnect implied)
- `kongctl get konnect apis` - List all APIs (explicit)
- `kongctl plan -f config.yaml` - Plan declarative resource changes

The verb-noun pattern describes command structure. It does not authorize new
imperative writes; follow the human-approval rule above.

### Error Handling

**CRITICAL**: Always return errors, never log them in functions. Bubble errors
to the highest level possible before reporting to user on STDERR.

## Go 1.27 Modernization Standards

Run `go fix ./...` after code changes to apply Go 1.27 modernizations and
catch regressions.

**Toolchain:** `go.mod` is the single source of truth for the Go version.
Keep `GOTOOLCHAIN=auto` (the default) and do not export a `GOROOT` that points
at a different Go install; a mismatched `GOROOT` causes compiler/tool version
errors.

## Coding Style & Naming Conventions

- **Documentation markdown**: Wrap at 80 characters

## Testing Guidelines

- Place tests in `*_test.go` with `TestXxx` functions.
- Use `test/integration/...` for API-backed flows (`-tags=integration`).
- Use `test/e2e/...` for CLI flows; harness lives in `test/e2e/harness`. 
- e2e test scenarios are preferred `test/e2e/scenarios`
- Keep tests deterministic; use provided helpers in `test/{cmd,config}`.
- Unit tests for core business functionality but only when necessary. Don't test other libaries or SDKs. 
- Integration tests with the `-tags=integration` build tag
- Test utilities in `test/` directory

### When to Add Tests

- **Always**: New CLI commands or subcommands
- **Always**: Authentication flow changes
- **Always**: Configuration management changes
- **Often**: API client modifications
- **Unit tests sufficient**: Pure functions, validation, string manipulation
- **Skip**: Documentation-only changes (unless doc has specific tests)

## Commit & Pull Request Guidelines

### Pull Request Titles

All pull requests, including AI-agent-authored and automation-authored PRs,
must use this title format:

```text
type(category): title
```

`type` must be one of:

- `feat`: Adds or expands user-visible behavior.
- `fix`: Corrects broken, incomplete, or misleading behavior.
- `task`: Handles maintenance, docs, CI, dependencies, releases, or other work
  that is neither a feature nor a bug fix.
- `refactor`: Restructures code without changing behavior.
- `test`: Adds or changes tests without changing product behavior.

`category` is a short, lowercase area of the codebase or workflow. Prefer the
smallest useful area, such as `declarative`, `tui`, `logging`, `cmd`,
`konnect`, `auth`, `config`, `e2e`, `integration`, `docs`, `ci`, `deps`,
`sdk`, `release`, `skills`, or `simplify`. Use a subjective but recognizable
area; do not invent agent names as categories.

`title` should be a concise, present-tense summary with no trailing period.
Do not prefix PR titles with agent or tool labels such as `[codex]:`,
`[copilot]:`, `Copilot:`, or `[agent]`.

Examples:

- `fix(declarative): add force flag for remote file save`
- `test(e2e): expand dump coverage for event gateways`
- `refactor(simplify): reduce kongctl view command boilerplate`
- `task(ci): redact UUIDs in feature-user artifacts`
- `task(deps): update sdk-konnect-go prerelease`

When creating PRs programmatically, set the PR title explicitly to this format.

- Commits: concise subject, imperative mood; prefix scope when helpful
  - Scopes: `cmd:`, `declarative:`, `konnect:`, `docs:`, `test:`, `ci:`
  - Examples: `cmd: add support for API product filtering`, `docs: update getting started guide`
- PRs: include description, rationale, and linked issue; add tests and docs when applicable.
- CI hygiene: run `make test-all` (lint, unit, integration) locally; attach E2E artifact path if relevant.

## Security & Configuration Tips

- Install hooks: `pre-commit install`; run `pre-commit run -a` before pushing (YAML lint, secrets scan).
- Avoid committing secrets; `detect-secrets` uses `.secrets.baseline`.
- Redact sensitive headers in logs (Authorization, X-Api-Key, tokens)
- Use trace logging (`--log-level trace`) for debugging HTTP requests
- Local auth/config lives under `$XDG_CONFIG_HOME/kongctl/`. Use `KONGCTL_PROFILE` and `KONGCTL_*` env vars for tests.

## Scoped Guidance

- When working under `internal/declarative/`, follow
  `internal/declarative/AGENTS.md`.
- When working under `internal/cmd/root/products/konnect/`, follow
  `internal/cmd/root/products/konnect/AGENTS.md`.

## Additional Resources

- **README.md**: User-facing documentation and getting started guide
- **docs/declarative.md**: Declarative configuration guide
- **test/e2e/README.md**: E2E test harness documentation
- **test/e2e/scenarios/README.md**: E2E scenario documentation
- **docs/troubleshooting.md**: Common issues and solutions
