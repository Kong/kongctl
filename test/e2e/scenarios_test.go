//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/kong/kongctl/test/e2e/harness"
	"github.com/kong/kongctl/test/e2e/harness/scenario"
)

// Test_Scenarios discovers and executes scenario.yaml files under test/e2e/scenarios.
func Test_Scenarios(t *testing.T) {
	// Discover scenario.yaml files by walking under known roots relative to this package
	var scenarios []string
	roots := []string{"scenarios", "test/e2e/scenarios"}
	for _, root := range roots {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info != nil && !info.IsDir() && info.Name() == "scenario.yaml" {
				scenarios = append(scenarios, p)
			}
			return nil
		})
	}
	if len(scenarios) == 0 {
		t.Skip("no scenarios found")
		return
	}

	sort.Strings(scenarios)

	// Optional filter: KONGCTL_E2E_SCENARIO exact match on scenario directory.
	// When a specific scenario is selected, bypass sharding to keep local
	// iteration predictable.
	filt := strings.TrimSpace(os.Getenv("KONGCTL_E2E_SCENARIO"))
	shard := scenarioShard{}
	if filt == "" {
		var err error
		shard, err = loadScenarioShard()
		if err != nil {
			t.Fatalf("invalid e2e shard configuration: %v", err)
		}
	}
	if filt != "" && os.Getenv("KONGCTL_E2E_REPLAY_PLAN") != "" {
		t.Fatal("a scenario filter cannot be combined with PR replay routing")
	}
	scenarios, replayAllocationSuffix, err := liveScenarioInventory(scenarios, os.Getenv("KONGCTL_E2E_REPLAY_PLAN"))
	if err != nil {
		t.Fatalf("route live scenarios: %v", err)
	}

	assignments, err := loadScenarioAssignments(scenarios)
	if err != nil {
		t.Fatalf("load scenario assignments: %v", err)
	}
	allowedEnvs, err := loadScenarioOrgNames(os.Getenv("KONGCTL_E2E_ORGS_JSON"))
	if err != nil {
		t.Fatalf("parse KONGCTL_E2E_ORGS_JSON: %v", err)
	}
	validateEnvs := shouldValidateScenarioEnvironments(
		os.Getenv("KONGCTL_E2E_KONNECT_ENV"),
		shard,
		allowedEnvs,
	)

	selectionConfig := scenarioSelectionConfig{
		ReplaySuffix: replayAllocationSuffix,
		Strategy:     os.Getenv("KONGCTL_E2E_SHARD_STRATEGY"),
		Filter:       filt,
		Shard:        shard,
		CurrentEnv:   os.Getenv("KONGCTL_E2E_MATRIX_ORG"),
		AllowedEnvs:  allowedEnvs,
		Assignments:  assignments,
		ValidateEnvs: validateEnvs,
		EnforceEnv:   shard.Enabled,
	}
	assignedScenarios, allocation, err := selectScenariosForExecution(scenarios, selectionConfig)
	if err != nil {
		t.Fatalf("select scenarios: %v", err)
	}
	excluded := missingAssignedEnvironmentScenarios(scenarios, assignments, allowedEnvs, validateEnvs)
	if err := writeScenarioAllocation(os.Getenv("KONGCTL_E2E_ARTIFACTS_DIR"), shard, allocation); err != nil {
		t.Fatalf("write scenario allocation: %v", err)
	}
	if err := writeScenarioShardManifest(
		os.Getenv("KONGCTL_E2E_ARTIFACTS_DIR"), shard, assignedScenarios, excluded,
	); err != nil {
		t.Fatalf("write shard manifest: %v", err)
	}
	if err := writeWeightedScenarioReport(os.Getenv("KONGCTL_E2E_ARTIFACTS_DIR"), scenarios, selectionConfig); err != nil {
		t.Logf("WARNING: sharding comparison unavailable (allocation %s): %v", allocation.ID, err)
	}

	// Resume evidence is validated against the complete routed assignment above.
	// Keep it out of allocation so manifests also cover retained scenarios.
	if os.Getenv("KONGCTL_E2E_ALLOCATION_ONLY") == "1" {
		return
	}
	selected := assignedScenarios
	if retainedPath := os.Getenv("KONGCTL_E2E_RETAINED"); retainedPath != "" {
		data, err := os.ReadFile(retainedPath)
		if err != nil {
			t.Fatalf("read retained scenario evidence: %v", err)
		}
		var retained map[string]json.RawMessage
		if err := json.Unmarshal(data, &retained); err != nil {
			t.Fatalf("parse retained scenario evidence: %v", err)
		}
		selected, err = outstandingScenarios(assignedScenarios, retained)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("Retained %d terminal scenario results from prior workflow attempts", len(retained))
	}

	// Lets a compact-mode caller (test/e2e/cmd/scenariorunner) learn the selected
	// count up front, before any scenario subtest has started.
	fmt.Println("##KONGCTL_E2E_TOTAL=" + strconv.Itoa(len(selected)))

	if len(selected) == 0 {
		switch {
		case filt != "":
			t.Skipf("no scenarios matched filter %q", filt)
		case shard.Enabled:
			t.Skipf("no scenarios assigned to shard %d/%d", shard.Index, shard.Total)
		default:
			t.Skip("no scenarios found")
		}
		return
	}

	betaMode, err := scenario.BetaModeFromEnv()
	if err != nil {
		t.Fatalf("invalid beta scenario configuration: %v", err)
	}

	recoveryMode, err := scenario.RecoveryModeFromEnv()
	if err != nil {
		t.Fatalf("invalid scenario recovery configuration: %v", err)
	}

	// test/e2e/cmd/scenariorunner renders its own compact progress from the
	// -json event stream; skip the stderr heartbeat/redraw here so it doesn't
	// show up as noise once that wrapper owns the terminal.
	compact := os.Getenv("KONGCTL_E2E_COMPACT") != ""
	var progress *scenarioProgress
	if !compact {
		progress = newScenarioProgress(os.Stderr, len(selected), isInteractiveWriter(os.Stderr))
		defer progress.stop()
	}

	for _, p := range selected {
		t.Run(p, func(t *testing.T) {
			if !compact {
				progress.startScenario(progressScenarioName(p))
				defer progress.completeScenario()
			}

			maturity, err := scenario.RunWithRecovery(t, p, betaMode, recoveryMode)
			if err == nil {
				return
			}
			if t.Failed() || scenario.IsRecoveryBlocked(err) || !scenario.IsAdvisoryFailure(maturity, betaMode) {
				t.Fatalf("scenario failed: %v", err)
			}

			harness.Warnf("Beta scenario failed: %s: %v", normalizeScenarioPath(p), err)
			_, recordErr := scenario.RecordAdvisoryFailure(p, maturity, betaMode, err, nil)
			cleanupErr := harness.ResetOrgWithCapture("after_beta_failure")
			if cleanupErr != nil {
				harness.Warnf("Beta scenario cleanup failed: %s: %v", normalizeScenarioPath(p), cleanupErr)
			}
			if recordErr != nil {
				t.Fatalf("record beta scenario advisory failure: %v (original failure: %v)", recordErr, err)
			}
			artifactPath, recordErr := scenario.RecordAdvisoryFailure(p, maturity, betaMode, err, cleanupErr)
			if recordErr != nil {
				t.Fatalf("update beta scenario advisory failure: %v (original failure: %v)", recordErr, err)
			}
			t.Logf("beta scenario failure recorded at %s", artifactPath)
		})
	}
}

func loadScenarioShard() (scenarioShard, error) {
	indexRaw := strings.TrimSpace(os.Getenv("KONGCTL_E2E_SHARD_INDEX"))
	totalRaw := strings.TrimSpace(os.Getenv("KONGCTL_E2E_SHARD_TOTAL"))
	if indexRaw == "" && totalRaw == "" {
		return scenarioShard{}, nil
	}
	if indexRaw == "" || totalRaw == "" {
		return scenarioShard{}, fmt.Errorf("both KONGCTL_E2E_SHARD_INDEX and KONGCTL_E2E_SHARD_TOTAL must be set")
	}

	index, err := strconv.Atoi(indexRaw)
	if err != nil {
		return scenarioShard{}, fmt.Errorf("parse KONGCTL_E2E_SHARD_INDEX: %w", err)
	}
	total, err := strconv.Atoi(totalRaw)
	if err != nil {
		return scenarioShard{}, fmt.Errorf("parse KONGCTL_E2E_SHARD_TOTAL: %w", err)
	}
	if total < 1 {
		return scenarioShard{}, fmt.Errorf("KONGCTL_E2E_SHARD_TOTAL must be >= 1")
	}
	if index < 0 || index >= total {
		return scenarioShard{}, fmt.Errorf(
			"KONGCTL_E2E_SHARD_INDEX must be between 0 and %d inclusive",
			total-1,
		)
	}

	return scenarioShard{
		Enabled: true,
		Index:   index,
		Total:   total,
	}, nil
}

func outstandingScenarios(selected []string, retained map[string]json.RawMessage) ([]string, error) {
	for path := range retained {
		if !slices.ContainsFunc(selected, func(p string) bool { return normalizeScenarioPath(p) == path }) {
			return nil, fmt.Errorf("retained scenario %q is outside original assignment", path)
		}
	}
	return slices.DeleteFunc(slices.Clone(selected), func(p string) bool {
		_, found := retained[normalizeScenarioPath(p)]
		return found
	}), nil
}
