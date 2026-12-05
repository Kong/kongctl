//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOutstandingScenarios(t *testing.T) {
	selected := []string{"scenarios/a/scenario.yaml", "scenarios/b/scenario.yaml", "scenarios/c/scenario.yaml"}
	original := append([]string(nil), selected...)
	retained := map[string]json.RawMessage{"a/scenario.yaml": nil}
	got, err := outstandingScenarios(selected, retained)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, original[1:]) || !reflect.DeepEqual(selected, original) {
		t.Fatalf("outstanding=%v original assignment=%v", got, selected)
	}
	if _, err := outstandingScenarios(selected, map[string]json.RawMessage{"other/scenario.yaml": nil}); err == nil {
		t.Fatal("accepted a retained result outside the routed assignment")
	}
}

func TestNativeResumePreservesAssignment(t *testing.T) {
	dir := t.TempDir()
	artifacts := filepath.Join(dir, "artifacts")
	for _, name := range []string{"a", "b", "c", "d"} {
		path := filepath.Join(dir, "scenarios", name)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "scenario.yaml"), []byte("test:\n  enabled: false\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	routing := filepath.Join(dir, "routing.json")
	plan := `{"schema_version":1,"mode":"pr",
    "live":["a/scenario.yaml","b/scenario.yaml","c/scenario.yaml"],"replay":["d/scenario.yaml"]}`
	if err := os.WriteFile(routing, []byte(plan), 0o600); err != nil {
		t.Fatal(err)
	}
	retained := filepath.Join(dir, "retained.json")
	data := []byte(`{"a/scenario.yaml":{"category":"passed","source_attempt":1}}`)
	if err := os.WriteFile(retained, data, 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(allocationOnly string) string {
		t.Helper()
		//nolint:gosec // Re-execute this test binary with fixed fixture arguments.
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^Test_Scenarios$", "-test.v")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "KONGCTL_E2E_ARTIFACTS_DIR="+artifacts,
			"KONGCTL_E2E_BIN=/bin/true", "KONGCTL_E2E_SHARD_INDEX=0", "KONGCTL_E2E_SHARD_TOTAL=1",
			"KONGCTL_E2E_SCENARIO=", "KONGCTL_E2E_REPLAY_PLAN="+routing, "KONGCTL_E2E_SHARD_STRATEGY=modulo",
			"KONGCTL_E2E_MATRIX_ORG=", "KONGCTL_E2E_ORGS_JSON=", "KONGCTL_E2E_KONNECT_ENV=",
			"KONGCTL_E2E_ALLOCATION_ONLY="+allocationOnly, "KONGCTL_E2E_RETAINED="+retained,
			"KONGCTL_E2E_NATIVE_RERUN=1", "KONGCTL_E2E_RESET=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("fixture failed: %v\n%s", err, out)
		}
		return string(out)
	}
	probe := run("1")
	if strings.Contains(probe, "=== RUN   Test_Scenarios/scenarios/") {
		t.Fatal("allocation probe ran scenarios")
	}
	before, err := os.ReadFile(filepath.Join(artifacts, "assigned-scenarios.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := run("")
	if strings.Contains(out, "=== RUN   Test_Scenarios/scenarios/a/") ||
		!strings.Contains(out, "--- SKIP: Test_Scenarios/scenarios/b/scenario.yaml") ||
		!strings.Contains(out, "--- SKIP: Test_Scenarios/scenarios/c/scenario.yaml") {
		t.Fatalf("incorrect retained or authorized-skip execution:\n%s", out)
	}
	after, err := os.ReadFile(filepath.Join(artifacts, "assigned-scenarios.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || !strings.Contains(string(after), "a/scenario.yaml") ||
		strings.Contains(string(after), "d/scenario.yaml") {
		t.Fatalf("lost original assignment: %s", after)
	}
}
