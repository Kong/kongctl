//go:build e2e

package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kong/kongctl/test/e2e/harness"
	"github.com/stretchr/testify/require"
)

func TestCommandRetryPreservesOutput(t *testing.T) {
	for _, replan := range []bool{false, true} {
		name := "ordinary"
		if replan {
			name = "saved-plan"
		}
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				name   string
				format string
				args   []string
				want   string
			}{
				{name: "text", format: "text", want: " -o text"},
				{name: "none", format: "none"},
				{name: "disable", format: "disable"},
				{name: "inherit", format: "inherit", want: " -o json"},
				{name: "default", want: " -o json"},
				{name: "explicit-short", format: "yaml", args: []string{"-o", "text"}, want: " -o text"},
				{name: "explicit-long", format: "yaml", args: []string{"--output", "text"}, want: " --output text"},
				{name: "explicit-equals", format: "yaml", args: []string{"--output=text"}, want: " --output=text"},
				{name: "explicit-disabled", format: "none", args: []string{"-o", "text"}, want: " -o text"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := t.TempDir()
					bin := filepath.Join(dir, "kongctl-fixture")
					const script = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$STATE/invocations"
if [ "$1" = plan ]; then
 echo '{}'
 exit 0
fi
if [ ! -f "$STATE/attempted" ]; then
 touch "$STATE/attempted"
 echo 'read: connection reset by peer' >&2
 exit 1
fi
echo 'Plan: 2 to add, 8 to change, 3 to destroy'
`
					//nolint:gosec // Executable test fixture.
					require.NoError(t, os.WriteFile(bin, []byte(script), 0o700))
					cli := &harness.CLI{
						BinPath: bin, TestDir: dir, Timeout: time.Second, AutoOutput: "json",
						Env: append(os.Environ(), "STATE="+dir),
					}
					cmd := Command{
						Name: "retry-output", Run: []string{"diff", "--full-content"},
						OutputFormat: tc.format, ParseAs: "raw",
						Retry: Retry{Attempts: 2, Interval: "1ms", MaxInterval: "1ms", Jitter: "0s"},
						Assertions: []Assertion{{Expect: Expect{Fields: map[string]any{
							"stdout": "Plan: 2 to add, 8 to change, 3 to destroy\n",
						}}}},
					}
					if replan {
						cmd.Run = []string{"apply", "--plan", "plan.json"}
						cmd.ReplanOnRetry = []string{"config.yaml"}
					}
					original := strings.Join(cmd.Run, " ") + tc.want
					cmd.Run = append(cmd.Run, tc.args...)
					s := Scenario{Steps: []Step{{Name: "retry", SkipInputs: true, Commands: []Command{cmd}}}}
					d := newScenarioDiagnostics(filepath.Join(dir, "diagnostics.json"), "fixture.yaml")
					require.NoError(t, executeScenario(t, "fixture.yaml", s, cli, d))
					invocations, err := os.ReadFile(filepath.Join(dir, "invocations"))
					require.NoError(t, err)
					want := []string{original, original}
					if replan {
						want = []string{original, "plan --mode apply --output-file plan.json -f config.yaml", original}
					}
					require.Equal(t, want, strings.Split(strings.TrimSpace(string(invocations)), "\n"))
				})
			}
		})
	}
}
