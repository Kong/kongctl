.PHONY: test-all
test-all: lint test-installer test test-extension-go test-sdk-patches test-e2e-harness test-e2e-metrics test-integration

VERSION ?= $(shell (git describe --tags --exact-match 2>/dev/null || echo dev) | sed 's/^v//')
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X main.version=$(VERSION) -X main.commit=$(GIT_COMMIT) -X main.date=$(BUILD_DATE)
LATEST_E2E_LINK ?= .latest-e2e
KONGCTL_E2E_TEST_TIMEOUT ?= 55m
LATEST_BENCHMARK_LINK ?= .latest-benchmark

.PHONY: lint
lint:
	golangci-lint run -v

.PHONY: test-installer
test-installer:
	@if command -v shellcheck >/dev/null 2>&1; then \
		shellcheck scripts/install.sh test/installer/install_test.sh; \
	elif [ "$$CI" = "true" ]; then \
		echo "shellcheck is required to run installer linting in CI" >&2; \
		exit 1; \
	else \
		echo "shellcheck not found; skipping installer shell lint" >&2; \
	fi
	bash test/installer/install_test.sh

.PHONY: test-smoke
test-smoke:
	@if command -v shellcheck >/dev/null 2>&1; then \
		shellcheck scripts/smoke-test.sh scripts/smoke/adoption.sh test/smoke/smoke_test.sh; \
	elif [ "$$CI" = "true" ]; then \
		echo "shellcheck is required to lint smoke-test scripts in CI" >&2; \
		exit 1; \
	else \
		echo "shellcheck not found; skipping smoke-test shell lint" >&2; \
	fi
	bash test/smoke/smoke_test.sh

# Keep formatter versions in .tool-versions for both mise and make users.
FORMATTER_VERSION_FILE := $(dir $(abspath $(lastword $(MAKEFILE_LIST)))).tool-versions
GOFUMPT_VERSION := $(shell awk '$$1 == "gofumpt" { print $$2 }' "$(FORMATTER_VERSION_FILE)")
GOLINES_VERSION := $(shell awk '$$1 == "golines" { print $$2 }' "$(FORMATTER_VERSION_FILE)")
FORMATTER_BIN := $(CURDIR)/.cache/formatters/$(GOFUMPT_VERSION)-$(GOLINES_VERSION)/bin

$(FORMATTER_BIN)/gofumpt:
	CGO_ENABLED=0 GOBIN="$(FORMATTER_BIN)" go install mvdan.cc/gofumpt@v$(GOFUMPT_VERSION)

$(FORMATTER_BIN)/golines:
	CGO_ENABLED=0 GOBIN="$(FORMATTER_BIN)" go install github.com/segmentio/golines@v$(GOLINES_VERSION)

.PHONY: format fmt
format: $(FORMATTER_BIN)/gofumpt $(FORMATTER_BIN)/golines
	"$(FORMATTER_BIN)/gofumpt" -l -w .
	git ls-files -z -- '*.go' | PATH="$(FORMATTER_BIN):$$PATH" \
		xargs -0 "$(FORMATTER_BIN)/golines" -m 120 -w --no-reformat-tags --base-formatter=gofumpt
fmt: format

.PHONY: test-format
test-format: $(FORMATTER_BIN)/gofumpt $(FORMATTER_BIN)/golines
	FORMATTER_BIN="$(FORMATTER_BIN)" node --test scripts/tests/test-format.mjs

.PHONY: test-gh-aw
test-gh-aw:
	python3 scripts/tests/test-gh-aw-auth.py
	node --test scripts/tests/test-gh-aw-migrations.mjs

.PHONY: compile-gh-aw test-workflow-security
GH_AW ?= gh aw
compile-gh-aw:
	python3 scripts/workflow_security.py --write --sources-only
	$(GH_AW) compile
	python3 scripts/workflow_security.py --write --generated-only

test-workflow-security:
	python3 -m unittest discover -s scripts/tests -p 'test_workflow_security.py'
	python3 scripts/workflow_security.py

.PHONY: milestone-pulse
milestone-pulse:
	bash scripts/milestone-pulse.sh

.PHONY: release-preview
release-preview:
	@args=""; \
	if [ "$(EXTENDED)" = "1" ] || [ "$(EXTENDED)" = "true" ]; then args="--extended"; fi; \
	RELEASE_TYPE="$(RELEASE_TYPE)" \
		REPO="$(REPO)" \
		HEAD_REF="$(HEAD_REF)" \
		BASE_TAG="$(BASE_TAG)" \
		bash scripts/release-preview.sh $$args

.PHONY: mod
mod:
	go mod tidy
	go mod vendor

.PHONY: test-sdk-patches
test-sdk-patches:
	python3 -m unittest discover -s tools/sdk-patches -p '*_test.py'

.PHONY: test-extension-go
test-extension-go:
	cd docs/examples/extensions/go && CGO_ENABLED=0 go build -mod=readonly -o bin/kongctl-ext-hello-go .

.PHONY: build
build: mod
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o kongctl

.PHONY: site-dev site-build site-check site-test-e2e
site-dev:
	ASTRO_TELEMETRY_DISABLED=1 npm --prefix site run dev
site-build:
	ASTRO_TELEMETRY_DISABLED=1 npm --prefix site run build
site-check:
	ASTRO_TELEMETRY_DISABLED=1 npm --prefix site run check
	ASTRO_TELEMETRY_DISABLED=1 npm --prefix site test
	ASTRO_TELEMETRY_DISABLED=1 npm --prefix site run build
site-test-e2e:
	ASTRO_TELEMETRY_DISABLED=1 npm --prefix site run test:e2e

.PHONY: build-ci
build-ci:
	CGO_ENABLED=0 go build -mod=readonly -ldflags "$(LDFLAGS)" -o kongctl
# Kept typing this wrong
buld: build

.PHONY: build-docker
build-docker:
	@set -eu; \
	mkdir -p linux/amd64; \
	rm -rf linux/amd64/kongctl; \
	trap 'rm -rf linux/amd64/kongctl' 0; \
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o linux/amd64/kongctl .; \
	docker buildx build --platform linux/amd64 --load -t kongctl:$(VERSION) .

.PHONY: coverage
coverage:
	go test -race -v -count=1 -coverprofile=coverage.out.tmp ./...
	# ignoring generated code for coverage
	grep -E -v 'generated.deepcopy.go' coverage.out.tmp > coverage.out
	rm -f coverage.out.tmp

.PHONY: test
test:
	go test -race -count=1 ./...

.PHONY: test-e2e-harness
test-e2e-harness:
	go test -race -count=1 -tags=e2e ./test/e2e/harness/...

.PHONY: refresh-e2e-weights
refresh-e2e-weights:
	python3 scripts/e2e_weights.py \
		test/e2e/baselines/weights-refresh-2026-11-training-live.json.gz \
		test/e2e/baselines/weights-refresh-2026-11-training-pr.json.gz

.PHONY: test-e2e-metrics
test-e2e-metrics: setup-e2e-replay test-e2e-readiness
	PYTHONPATH=.e2e-artifacts/replay-python python3 -m unittest discover -s scripts -p 'e2e_*_test.py'

# Local recording/replay tools; CI PR eligibility lives in replay-scenarios.json.
.PHONY: build-e2e-replay test-e2e-replay check-e2e-replay
build-e2e-replay: setup-e2e-replay build
	CGO_ENABLED=0 go test -c -tags=e2e -o .e2e-artifacts/replay-bin/e2e.test ./test/e2e
	CGO_ENABLED=0 go build -tags=e2e -o .e2e-artifacts/replay-bin/reset-org ./test/e2e/harness/cmd/reset-org

check-e2e-replay: setup-e2e-replay
	python3 scripts/e2e_replay.py check

test-e2e-replay: build-e2e-replay
	python3 scripts/e2e_replay.py replay --test-binary .e2e-artifacts/replay-bin/e2e.test

.PHONY: setup-e2e-replay
setup-e2e-replay: .e2e-artifacts/replay-python/yaml/__init__.py

.e2e-artifacts/replay-python/yaml/__init__.py: scripts/e2e_replay_requirements.txt
	python3 -m pip install --disable-pip-version-check --only-binary=:all: --upgrade \
		--target .e2e-artifacts/replay-python -r scripts/e2e_replay_requirements.txt

.PHONY: test-integration
test-integration:
	go test -v -count=1 -tags=integration \
		-race \
		${GOTESTFLAGS} \
		./test/integration/...

.PHONY: test-e2e
test-e2e:
	@ART_DIR="$$KONGCTL_E2E_ARTIFACTS_DIR"; \
	if [ -z "$$ART_DIR" ]; then \
		ART_DIR=$$(mktemp -d 2>/dev/null || mktemp -d -t kongctl-e2e || echo .e2e_artifacts); \
	else \
		mkdir -p "$$ART_DIR"; \
		run_id=$$(date +%Y%m%d-%H%M%S); \
		ART_DIR="$$ART_DIR/$$run_id"; \
	fi; \
	mkdir -p "$$ART_DIR"; \
	ART_DIR=$$(cd "$$ART_DIR" && pwd); \
	( KONGCTL_E2E_ARTIFACTS_DIR="$$ART_DIR" go test -v -count=1 -tags=e2e -timeout "$(KONGCTL_E2E_TEST_TIMEOUT)" $${GOTESTFLAGS} ./test/e2e/... ; echo $$? > "$$ART_DIR/.exit_code" ) | tee "$$ART_DIR/run.log"; \
	code=$$(cat "$$ART_DIR/.exit_code"); rm -f "$$ART_DIR/.exit_code"; \
	echo "E2E artifacts: $$ART_DIR"; \
	ln -sfn "$$ART_DIR" "$(LATEST_E2E_LINK)" || true; \
	exit $$code

.PHONY: test-e2e-scenarios
test-e2e-scenarios:
	@ART_DIR="$$KONGCTL_E2E_ARTIFACTS_DIR"; \
	if [ -z "$$ART_DIR" ]; then \
		ART_DIR=$$(mktemp -d 2>/dev/null || mktemp -d -t kongctl-e2e || echo .e2e_artifacts); \
	else \
		mkdir -p "$$ART_DIR"; \
		run_id=$$(date +%Y%m%d-%H%M%S); \
		ART_DIR="$$ART_DIR/$$run_id"; \
	fi; \
	mkdir -p "$$ART_DIR"; \
	ART_DIR=$$(cd "$$ART_DIR" && pwd); \
	KONGCTL_E2E_ARTIFACTS_DIR="$$ART_DIR" \
	KONGCTL_E2E_SCENARIO="${SCENARIO}" \
	KONGCTL_E2E_STOP_AFTER="${STOP_AFTER}" \
	go run ./test/e2e/cmd/scenariorunner -artifacts-dir "$$ART_DIR" -- \
	  -count=1 -tags=e2e -timeout "$(KONGCTL_E2E_TEST_TIMEOUT)" -run '^Test_Scenarios$$' $${GOTESTFLAGS} ./test/e2e; \
	code=$$?; \
	ln -sfn "$$ART_DIR" "$(LATEST_E2E_LINK)" || true; \
	exit $$code

.PHONY: scenario
scenario: test-e2e-scenarios

.PHONY: test-e2e-ai-gateway
test-e2e-ai-gateway:
	@$(MAKE) test-e2e-scenarios SCENARIO=ai-gateway

.PHONY: benchmark-declarative
benchmark-declarative:
	@set -eu; \
	ART_DIR="$${KONGCTL_BENCHMARK_ARTIFACTS_DIR:-}"; \
	if [ -z "$$ART_DIR" ]; then \
		ART_DIR=".benchmark-artifacts"; \
	fi; \
	mkdir -p "$$ART_DIR"; \
	run_id=$$(date +%Y%m%d-%H%M%S); \
	ART_DIR="$$ART_DIR/$$run_id"; \
	mkdir -p "$$ART_DIR"; \
	ART_DIR=$$(cd "$$ART_DIR" && pwd); \
	( KONGCTL_BENCHMARK_ARTIFACTS_DIR="$$ART_DIR" \
	  KONGCTL_E2E_ARTIFACTS_DIR="$$ART_DIR" \
	  code=0; \
	  go run -tags=e2e ./test/benchmarks/declarative $(BENCHMARK_FLAGS) || code=$$?; \
	  echo $$code > "$$ART_DIR/.exit_code"; \
	  exit $$code ) | tee "$$ART_DIR/run.log"; \
	code=$$(cat "$$ART_DIR/.exit_code"); rm -f "$$ART_DIR/.exit_code"; \
	if [ -f "$$ART_DIR/summary.txt" ]; then \
		echo; \
		cat "$$ART_DIR/summary.txt"; \
		echo; \
	elif [ -f "$$ART_DIR/summary.md" ]; then \
		echo; \
		cat "$$ART_DIR/summary.md"; \
		echo; \
	fi; \
	echo "Declarative benchmark artifacts: $$ART_DIR"; \
	ln -sfn "$$ART_DIR" "$(LATEST_BENCHMARK_LINK)" || true; \
	exit $$code

.PHONY: benchmark-declarative-case
benchmark-declarative-case:
	@if [ -z "$(CASE)" ]; then \
		echo "CASE is required, for example: make benchmark-declarative-case CASE=medium-single" >&2; \
		exit 1; \
	fi
	@$(MAKE) benchmark-declarative BENCHMARK_FLAGS="--case $(CASE) $(BENCHMARK_FLAGS)"

.PHONY: open-latest-e2e
open-latest-e2e:
	@set -euo pipefail; \
	if [ -L "$(LATEST_E2E_LINK)" ]; then \
		readlink -f "$(LATEST_E2E_LINK)"; \
		exit 0; \
	fi; \
	if [ -f .e2e_artifacts_dir ]; then \
		awk 'NR==1 {print $$0}' .e2e_artifacts_dir; \
		exit 0; \
	fi; \
		echo "no latest e2e artifacts found" >&2; \
		exit 1

.PHONY: analyze-latest-e2e
analyze-latest-e2e:
	@set -euo pipefail; \
	ART_DIR=$$($(MAKE) -s open-latest-e2e 2>/dev/null) || { echo "latest e2e artifacts not found; run tests first" >&2; exit 1; }; \
	if [ ! -d "$$ART_DIR" ]; then \
		echo "artifacts dir $$ART_DIR not found" >&2; exit 1; \
	fi; \
	PROMPT_FILE="test/e2e/e2e_analysis_prompt.txt"; \
	if [ ! -f "$$PROMPT_FILE" ]; then \
		echo "prompt file $$PROMPT_FILE missing" >&2; exit 1; \
	fi; \
	PROMPT=$$(printf "%s\n\nLatest artifacts: %s (also via .latest-e2e)." "$$(cat "$$PROMPT_FILE")" "$$ART_DIR"); \
	LATEST_E2E_DIR="$$ART_DIR" codex exec --sandbox read-only --cd "$(CURDIR)" "$$PROMPT"

E2E_CI_DIAGNOSE_FLAGS ?=

.PHONY: diagnose-e2e-ci
diagnose-e2e-ci:
	@python3 scripts/e2e_ci_diagnose.py \
		$(if $(RUN),--run "$(RUN)") \
		$(if $(PR),--pr "$(PR)") \
		$(if $(WORKFLOW),--workflow "$(WORKFLOW)") \
		$(if $(ORG),--org "$(ORG)") \
		$(if $(ARTIFACT),--artifact "$(ARTIFACT)") \
		$(if $(ARTIFACTS_DIR),--artifacts-dir "$(ARTIFACTS_DIR)") \
		$(if $(DOWNLOAD_DIR),--download-dir "$(DOWNLOAD_DIR)") \
		$(E2E_CI_DIAGNOSE_FLAGS)

E2E_BASELINE_COUNT ?= 20
E2E_BASELINE_SCAN ?= 100
E2E_BASELINE_DIR ?= .e2e-artifacts/baseline
E2E_BASELINE_COHORT ?= cache-enabled
E2E_BASELINE_ALLOCATION ?= $(shell python3 scripts/e2e_weights.py --print-allocation-id)
E2E_BASELINE_OBSERVATIONS ?= test/e2e/baselines/weighted-v1-2026-11-observations.json
E2E_BASELINE_REPORT ?= test/e2e/baselines/weighted-v1-2026-11.md
E2E_PROGRESS_MODE ?= live
E2E_PROGRESS_DIR ?= .e2e-artifacts/progress

.PHONY: collect-e2e-progress
collect-e2e-progress: setup-e2e-replay
	@set -eu; \
	allocation="$$(python3 scripts/e2e_replay_routing.py allocation --mode "$(E2E_PROGRESS_MODE)")"; \
	snapshot="$$(printf '%s' "$$allocation" | tr ':' '-')"; \
	python3 scripts/e2e_baseline.py \
		--allocation-id "$$allocation" \
		--count "$(E2E_BASELINE_COUNT)" --scan "$(E2E_BASELINE_SCAN)" \
		--observations "$(E2E_PROGRESS_DIR)/$$snapshot-observations.json" \
		--output "$(E2E_PROGRESS_DIR)/$$snapshot.md" \
		--refresh --allow-partial; \
	echo "Updated $(E2E_PROGRESS_DIR)/$$snapshot-observations.json"; \
	echo "Updated $(E2E_PROGRESS_DIR)/$$snapshot.md"

.PHONY: collect-e2e-baseline
collect-e2e-baseline:
	@python3 scripts/e2e_baseline.py \
		--allocation-id "$(E2E_BASELINE_ALLOCATION)" \
		--cohort "$(E2E_BASELINE_COHORT)" \
		--count "$(E2E_BASELINE_COUNT)" \
		--scan "$(E2E_BASELINE_SCAN)" \
		--observations "$(E2E_BASELINE_OBSERVATIONS)" \
		--output "$(E2E_BASELINE_REPORT)" \
		--allow-partial
	@echo "Updated $(E2E_BASELINE_OBSERVATIONS)"
	@echo "Updated $(E2E_BASELINE_REPORT)"

.PHONY: baseline-e2e-ci
baseline-e2e-ci:
	@mkdir -p "$(E2E_BASELINE_DIR)"
	@python3 scripts/e2e_baseline.py \
		--allocation-id "$(E2E_BASELINE_ALLOCATION)" \
		--cohort "$(E2E_BASELINE_COHORT)" \
		--count "$(E2E_BASELINE_COUNT)" \
		--scan "$(E2E_BASELINE_SCAN)" \
		--output "$(E2E_BASELINE_DIR)/e2e-baseline.md" \
		--json-output "$(E2E_BASELINE_DIR)/e2e-baseline.json"
	@echo "Wrote $(E2E_BASELINE_DIR)/e2e-baseline.md"

.PHONY: reset-org
reset-org:
	@echo "Resetting Konnect org (requires KONGCTL_E2E_KONNECT_PAT, optional KONGCTL_E2E_KONNECT_ENV, KONGCTL_E2E_KONNECT_BASE_URL, KONGCTL_E2E_RESET)"
	CGO_ENABLED=0 go run -tags e2e ./test/e2e/harness/cmd/reset-org --stage make-reset

.PHONY: test-e2e-readiness
test-e2e-readiness:
	node --test scripts/tests/test-e2e-readiness.cjs scripts/tests/test-e2e-main.cjs

.PHONY: run-e2e-main status-e2e-main
run-e2e-main:
	gh workflow run e2e-main-debounce.yaml --repo Kong/kongctl --ref main

status-e2e-main:
	gh run list --repo Kong/kongctl --workflow e2e-main-debounce.yaml --branch main \
		--limit 10 --json createdAt,displayTitle,status,conclusion,url \
		--jq '.[] | [.createdAt, .displayTitle, .status, .conclusion, .url] | @tsv'

.PHONY: authorize-e2e
authorize-e2e:
	@set -eu; \
		pr=$$(gh pr view --json url,headRefOid --jq '"\(.url) \(.headRefOid)"'); \
		url=$${pr%% *}; \
		case "$$url" in \
			https://github.com/Kong/kongctl/pull/*) ;; \
			*) echo "Current PR must target Kong/kongctl" >&2; exit 1 ;; \
		esac; \
		branch=$$(gh repo view Kong/kongctl --json defaultBranchRef --jq .defaultBranchRef.name); \
		gh workflow run e2e-authorize.yaml --repo Kong/kongctl --ref "$$branch" \
			-f pr_number="$${url##*/}" -f head_sha="$${pr#* }"
