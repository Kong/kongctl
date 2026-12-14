//go:build e2e

package scenario

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	jmespath "github.com/jmespath/go-jmespath"
	"github.com/kong/kongctl/internal/declarative/executor"
	"github.com/kong/kongctl/test/e2e/harness"
	yamlstream "go.yaml.in/yaml/v4"
	"sigs.k8s.io/yaml"
)

const (
	maxConcurrencyEnvName       = "KONGCTL_E2E_KONNECT_DECLARATIVE_MAX_CONCURRENCY"
	maxConcurrencyValuesEnvName = "KONGCTL_E2E_MAX_CONCURRENCY_VALUES"
)

// checkAndStopAfter checks if execution should stop after the current command.
// If the stop-after condition is met, it logs an info message and returns true.
// Otherwise, it returns false and execution continues.
func checkAndStopAfter(stepName, cmdName, stopAfterSpec string, isLastCmdInStep bool) bool {
	if shouldStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
		harness.Infof("Stopping after step %s, command %s (matched KONGCTL_E2E_STOP_AFTER)", stepName, cmdName)
		return true
	}
	return false
}

// Run executes the scenario using the e2e harness.
func Run(t *testing.T, scenarioPath string, betaMode BetaMode) (Maturity, error) {
	t.Helper()
	s, maturity, err := loadForRun(t, scenarioPath, betaMode)
	if err != nil {
		return maturity, err
	}
	return maturity, runScenario(t, scenarioPath, s)
}

func loadForRun(t *testing.T, path string, beta BetaMode) (Scenario, Maturity, error) {
	t.Helper()
	s, err := Load(path)
	if err != nil {
		return s, "", err
	}
	preflight, err := preflightScenario(s, beta)
	if err != nil {
		return s, "", err
	}
	if preflight.SkipReason != "" {
		t.Skip(preflight.SkipReason)
	}
	return s, preflight.Maturity, nil
}

func runScenario(t *testing.T, scenarioPath string, s Scenario) (runErr error) {
	harness.RequireBinary(t)
	if scenarioRequiresPAT(s) {
		_ = harness.RequirePAT(t, "e2e")
	}

	cli, err := harness.NewCLIT(t)
	if err != nil {
		return fmt.Errorf("harness init failed: %w", err)
	}
	if s.Vars == nil {
		s.Vars = map[string]any{}
	}
	if err := registerPrivateTempDirectory(t, s.Test.PrivateTempDirVar, s.Vars); err != nil {
		return err
	}
	if err := registerResourceCleanup(t, cli, s.Test.CleanupResources, s.Vars); err != nil {
		return fmt.Errorf("register scenario resource cleanup: %w", err)
	}
	if err := registerPersonalAccessTokenCleanup(t, cli, s.Test.PersonalAccessTokens, s.Vars); err != nil {
		return fmt.Errorf("register scenario PAT cleanup: %w", err)
	}
	if err := provisionMeshControlPlanes(t, cli, s.Test.MeshControlPlanes, s.Vars); err != nil {
		return fmt.Errorf("provision Mesh control planes: %w", err)
	}
	diagnostics := newScenarioDiagnostics(filepath.Join(cli.TestDir, "scenario-diagnostics.json"), scenarioPath)
	cli.ObserveHTTP = diagnostics.http
	completed := false
	defer func() {
		diagnosticErr := runErr
		if !completed {
			diagnostics.phase = "interrupted"
			diagnosticErr = fmt.Errorf("scenario did not return")
		}
		if err := diagnostics.finish(diagnosticErr); err != nil {
			t.Logf("Scenario diagnostics unavailable: %v", err)
		}
	}()
	runErr = executeScenario(t, scenarioPath, s, cli, diagnostics)
	// Only an operation failure can authorize restarting the scenario. Earlier
	// recovered failures must not classify assertions, output, or configuration.
	if runErr != nil && diagnostics.phase == "http" {
		runErr = harness.ScenarioOperationFailure(runErr)
	}
	completed = true
	return runErr
}

func executeScenario(
	t *testing.T,
	scenarioPath string,
	s Scenario,
	cli *harness.CLI,
	diagnostics *scenarioDiagnostics,
) error {
	if strings.TrimSpace(s.LogLevel) != "" {
		cli.SetLogLevel(s.LogLevel)
	}
	if len(s.Env) > 0 {
		cli.WithEnv(s.Env)
	}
	if s.Vars == nil {
		s.Vars = map[string]any{}
	}
	envVars := requiredEnvValues(s.Test.RequiredEnvVars)
	suiteMaxConcurrency, err := suiteMaxConcurrencyForScenario(scenarioPath)
	if err != nil {
		return err
	}
	if suiteMaxConcurrency != nil {
		harness.Infof(
			"Scenario maxConcurrency: %s=%d selected from %s",
			maxConcurrencyEnvName,
			*suiteMaxConcurrency,
			maxConcurrencyValuesEnvName,
		)
	}

	// Execute steps
	skipPatterns := getSkipPatterns()
	stopAfterSpec := getStopAfter()
	startIdx := 0
	for i, st := range s.Steps {
		stepName := st.Name
		if strings.TrimSpace(stepName) == "" {
			stepName = fmt.Sprintf("step-%03d", startIdx+i)
		}

		// Check if step should be skipped
		if shouldSkipStep(stepName, skipPatterns) {
			harness.Infof("Skipping step %s (matched KONGCTL_E2E_SKIP_STEPS pattern)", stepName)
			continue
		}

		diagnostics.finishCommand(nil)
		diagnostics.step, diagnostics.phase = stepName, "setup"
		step, err := harness.NewStep(t, cli, stepName)
		if err != nil {
			return err
		}

		// Prepare inputs: copy base into step inputs unless skipInputs
		if !st.SkipInputs {
			if s.BaseInputsPath == "" {
				return fmt.Errorf("baseInputsPath is required")
			}
			basePath := s.BaseInputsPath
			if !filepath.IsAbs(basePath) {
				basePath = filepath.Join(ScenarioRoot(scenarioPath), basePath)
			}
			if err := copyTree(basePath, step.InputsDir); err != nil {
				return fmt.Errorf("copy base inputs failed: %w", err)
			}
		}

		// Apply overlays (dirs) only when inputs are present
		repoRoot := repoRootFromScenario(scenarioPath)
		tmplCtx := map[string]any{
			"vars":         s.Vars,
			"env":          envVars,
			"scenario_dir": ScenarioRoot(scenarioPath),
			"repo_dir":     repoRoot,
			"bin":          cli.BinPath,
			"step":         stepName,
			"workdir":      step.InputsDir,
		}
		if !st.SkipInputs {
			for _, od := range st.InputOverlayDirs {
				if err := ApplyOverlayDir(step.InputsDir, filepath.Join(ScenarioRoot(scenarioPath), od), tmplCtx); err != nil {
					return fmt.Errorf("overlay dir %s failed: %w", od, err)
				}
			}
			for _, opf := range st.InputOverlayOpsFiles {
				if err := ApplyOverlayOps(step.InputsDir, filepath.Join(ScenarioRoot(scenarioPath), opf), tmplCtx); err != nil {
					return fmt.Errorf("overlay ops %s failed: %w", opf, err)
				}
			}
			if len(st.InputOverlayOps) > 0 {
				if err := ApplyOverlayOpsInline(step.InputsDir, st.InputOverlayOps, tmplCtx); err != nil {
					return fmt.Errorf("overlay inline ops failed: %w", err)
				}
			}
		}

		// Execute commands
		for j, cmd := range st.Commands {
			cmdName := cmd.Name
			if strings.TrimSpace(cmdName) == "" {
				cmdName = fmt.Sprintf("command-%03d", j)
			}
			diagnostics.begin(stepName, cmdName)
			isLastCmdInStep := j == len(st.Commands)-1
			envOverrides := renderEnvScope(mergeEnvScopes(st.Env, cmd.Env), tmplCtx)
			if len(cmd.ReplanOnRetry) > 0 &&
				(cmd.ResetOrg || len(cmd.Exec) > 0 || cmd.Create != nil || cmd.Delete != nil) {
				return fmt.Errorf("command %s: replanOnRetry requires a run command using apply --plan", cmdName)
			}
			// Handle resetOrg synthetic command
			if cmd.ResetOrg {
				diagnostics.phase = "reset"
				if err := step.ResetOrgForRegions("scenario", cmd.ResetRegions); err != nil {
					return fmt.Errorf("command %s resetOrg failed: %w", cmdName, err)
				}
				// no assertions for reset
				// Check if we should stop after this command
				if checkAndStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
					return nil
				}
				continue
			}
			if strings.TrimSpace(cmd.Stdin) != "" && strings.TrimSpace(cmd.StdinFile) != "" {
				return fmt.Errorf("command %s: stdin and stdinFile cannot both be set", cmdName)
			}
			if strings.TrimSpace(cmd.Stdin) != "" {
				cli.OverrideNextStdin(renderString(cmd.Stdin, tmplCtx))
			} else if strings.TrimSpace(cmd.StdinFile) != "" {
				stdinPath := renderString(cmd.StdinFile, tmplCtx)
				if strings.TrimSpace(stdinPath) == "" {
					return fmt.Errorf("command %s stdinFile resolved to empty path", cmdName)
				}
				if !filepath.IsAbs(stdinPath) {
					stdinPath = filepath.Join(step.Dir, stdinPath)
				}
				b, err := os.ReadFile(stdinPath)
				if err != nil {
					return fmt.Errorf("command %s stdinFile read failed: %w", cmdName, err)
				}
				cli.OverrideNextStdin(string(b))
			}
			if len(cmd.Exec) > 0 {
				if len(cmd.Run) > 0 {
					return fmt.Errorf("command %s: exec and run cannot both be set", cmdName)
				}
				renderedArgs := make([]string, 0, len(cmd.Exec))
				for _, a := range cmd.Exec {
					renderedArgs = append(renderedArgs, renderString(a, tmplCtx))
				}
				if len(renderedArgs) == 0 {
					return fmt.Errorf("command %s: exec command is empty", cmdName)
				}
				if strings.TrimSpace(cmd.Name) != "" {
					cli.OverrideNextCommandSlug(cmd.Name)
				}
				workdir := renderString(cmd.Workdir, tmplCtx)
				timeout, err := commandTimeout(cmdName, cmd, cli.Timeout, tmplCtx)
				if err != nil {
					return err
				}
				diagnostics.phase = "execution"
				res, err := cli.RunProgramTimeout(
					context.Background(),
					renderedArgs[0],
					renderedArgs[1:],
					envOverrides,
					strings.TrimSpace(workdir),
					timeout,
				)
				diagnostics.subprocess(res, timeout, cli.LastCommandDir)
				diagnostics.current.AttemptLimit = 1
				diagnostics.current.RetryStop = "not_configured"
				if err != nil {
					return fmt.Errorf("command %s external execution failed: %w", cmdName, err)
				}
				diagnostics.phase = "output"
				if err := writeStdoutFile(cmd.StdoutFile, res.Stdout, tmplCtx, step); err != nil {
					return fmt.Errorf("command %s stdoutFile failed: %w", cmdName, err)
				}
				parseMode := strings.TrimSpace(cmd.ParseAs)
				parentData, err := parseCommandOutput(parseMode, res.Stdout)
				if err != nil {
					mode := parseMode
					if strings.TrimSpace(mode) == "" || strings.EqualFold(mode, "inherit") {
						mode = "json"
					}
					snippet := res.Stdout
					if len(snippet) > 2048 {
						snippet = snippet[:2048] + "…"
					}
					return fmt.Errorf(
						"command %s produced unparsable output (mode=%s): %w\nstdout: %q",
						cmdName,
						mode,
						err,
						snippet,
					)
				}
				if err := maybeRecordVars(&s, cmd.RecordVar, cmd.RecordVars, parentData.Value(), tmplCtx, step); err != nil {
					return fmt.Errorf("command %s recordVar failed: %w", cmdName, err)
				}
				diagnostics.phase = "assertion"
				if err := executeAssertions(cli, scenarioPath, s, st, cmd, parentData.Value(), step.InputsDir, stepName, cmdName, envOverrides); err != nil {
					return err
				}
				// Check if we should stop after this command
				if checkAndStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
					return nil
				}
				continue
			}
			if cmd.Create != nil {
				if len(cmd.Run) > 0 {
					return fmt.Errorf("command %s: create commands cannot set run", cmdName)
				}
				if len(cmd.Exec) > 0 {
					return fmt.Errorf("command %s: create commands cannot set exec", cmdName)
				}
				if cmd.ExpectFail != nil {
					return fmt.Errorf("command %s: expectFailure not supported for create commands", cmdName)
				}
				if cmd.Delete != nil {
					return fmt.Errorf("command %s: create and delete cannot both be set", cmdName)
				}
				retryCfg := effectiveHTTPRetry(s.Defaults.Retry, st.Retry, cmd.Retry)
				backoffCfg := harness.NormalizeBackoffConfig(backoffConfigFromRetry(retryCfg))
				attempts := backoffCfg.Attempts
				diagnostics.current.AttemptLimit = attempts
				backoff := harness.BuildBackoffSchedule(backoffCfg)
				var (
					lastErr             error
					result              harness.CreateResourceResult
					consecutiveTimeouts int
				)
				for atry := range attempts {
					diagnostics.phase = "setup"
					if strings.TrimSpace(cmd.Name) != "" {
						cli.OverrideNextCommandSlug(cmd.Name)
					}
					payload, perr := prepareCreatePayload(cmd.Create, scenarioPath, tmplCtx)
					if perr != nil {
						return fmt.Errorf("command %s build payload failed: %w", cmdName, perr)
					}
					pathParams, perr := prepareEndpointParams(cmd.Create.EndpointParams, tmplCtx)
					if perr != nil {
						return fmt.Errorf("command %s build endpoint params failed: %w", cmdName, perr)
					}
					diagnostics.phase = "http"
					defaultDirectoryID := ""
					if cmd.Create.UseDefaultDirectory && !harness.IdentityAdditionalDirectoryCapacity() {
						defaultDirectoryID, _ = s.Vars["identity_default_directory_id"].(string)
						if defaultDirectoryID == "" {
							return fmt.Errorf("useDefaultDirectory requires shared default directory cleanup")
						}
					}
					result, lastErr = step.CreateResource(
						cmd.Create.Resource,
						payload,
						harness.CreateResourceOptions{
							DefaultDirectoryID: defaultDirectoryID,
							RecoverTeam:        cmd.Create.RecoverTeam,
							Slug:               cmdName,
							ExpectStatus:       cmd.Create.ExpectStatus,
							PathParams:         pathParams,
						},
					)
					diagnostics.current.RetryStop = "attempt_limit"
					if lastErr == nil {
						diagnostics.current.RetryStop = "succeeded"
						diagnostics.phase = "output"
						if err := maybeRecordVars(
							&s,
							cmd.Create.RecordVar,
							cmd.Create.RecordVars,
							result.Parsed,
							tmplCtx,
							step,
						); err != nil {
							return fmt.Errorf("command %s recordVar failed: %w", cmdName, err)
						}
						step.AppendCheck(
							"PASS: created %s (status=%d)",
							strings.TrimSpace(cmd.Create.Resource),
							result.Status,
						)
						break
					}
					if harness.IsCreateOutcomeUnknown(lastErr) {
						diagnostics.current.RetryStop = "outcome_unknown"
						break
					}
					if atry+1 < attempts {
						detail := createFailureDetail(result, lastErr)
						if !harness.ShouldRetryHTTPAttempt(
							lastErr,
							detail,
							harness.HTTPRequestTimeout(),
							result.Duration,
							retryCfg.Only,
							retryCfg.Never,
							consecutiveTimeouts,
						) {
							diagnostics.current.RetryStop = "retry_policy"
							break
						}
						if result.TimedOut &&
							harness.HTTPRequestTimeout() > 0 &&
							float64(
								result.Duration,
							)/float64(
								harness.HTTPRequestTimeout(),
							) >= harness.DefaultTimeoutRetryThreshold {
							consecutiveTimeouts++
						} else {
							consecutiveTimeouts = 0
						}
						preserveAttemptArtifacts(cli.LastCommandDir, atry)
						delay := harness.RetryDelayForError(lastErr, backoff, atry)
						harness.Warnf(
							"command %s create attempt %d/%d failed (%s, duration=%s): %v; retrying in %s",
							cmdName,
							atry+1,
							attempts,
							harness.ClassifyRetry(lastErr, detail),
							result.Duration.Round(time.Millisecond),
							lastErr,
							delay,
						)
						time.Sleep(delay)
					}
				}
				if lastErr != nil {
					return fmt.Errorf("command %s create failed: %w", cmdName, lastErr)
				}
				parseMode := strings.TrimSpace(cmd.ParseAs)
				stdout := string(result.Body)
				diagnostics.phase = "output"
				if err := writeStdoutFile(cmd.StdoutFile, stdout, tmplCtx, step); err != nil {
					return fmt.Errorf("command %s stdoutFile failed: %w", cmdName, err)
				}
				parentData, err := parseCommandOutput(parseMode, stdout)
				if err != nil {
					mode := parseMode
					if strings.TrimSpace(mode) == "" || strings.EqualFold(mode, "inherit") {
						mode = "json"
					}
					snippet := stdout
					if len(snippet) > 2048 {
						snippet = snippet[:2048] + "…"
					}
					t.Errorf(
						"failed to parse stdout (parseAs=%s) for command %s: %v\nstdout: %q",
						mode,
						cmdName,
						err,
						snippet,
					)
					return fmt.Errorf("command %s produced unparsable output: %w", cmdName, err)
				}
				diagnostics.phase = "assertion"
				if err := executeAssertions(cli, scenarioPath, s, st, cmd, parentData.Value(), step.InputsDir, stepName, cmdName, envOverrides); err != nil {
					return err
				}
				// Check if we should stop after this command
				if checkAndStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
					return nil
				}
				continue
			}
			if cmd.Delete != nil {
				if len(cmd.Run) > 0 {
					return fmt.Errorf("command %s: delete commands cannot set run", cmdName)
				}
				if len(cmd.Exec) > 0 {
					return fmt.Errorf("command %s: delete commands cannot set exec", cmdName)
				}
				if cmd.ExpectFail != nil {
					return fmt.Errorf("command %s: expectFailure not supported for delete commands", cmdName)
				}
				retryCfg := effectiveHTTPRetry(s.Defaults.Retry, st.Retry, cmd.Retry)
				backoffCfg := harness.NormalizeBackoffConfig(backoffConfigFromRetry(retryCfg))
				attempts := backoffCfg.Attempts
				diagnostics.current.AttemptLimit = attempts
				backoff := harness.BuildBackoffSchedule(backoffCfg)
				var (
					lastErr             error
					result              harness.DeleteResourceResult
					consecutiveTimeouts int
				)
				for atry := range attempts {
					diagnostics.phase = "setup"
					if strings.TrimSpace(cmd.Name) != "" {
						cli.OverrideNextCommandSlug(cmd.Name)
					}
					pathParams, perr := prepareEndpointParams(cmd.Delete.EndpointParams, tmplCtx)
					if perr != nil {
						return fmt.Errorf("command %s build endpoint params failed: %w", cmdName, perr)
					}
					diagnostics.phase = "http"
					result, lastErr = step.DeleteResource(
						cmd.Delete.Resource,
						harness.DeleteResourceOptions{
							Slug:         cmdName,
							ExpectStatus: cmd.Delete.ExpectStatus,
							PathParams:   pathParams,
						},
					)
					diagnostics.current.RetryStop = "attempt_limit"
					if lastErr == nil {
						diagnostics.current.RetryStop = "succeeded"
						diagnostics.phase = "output"
						if err := maybeRecordVars(
							&s,
							cmd.Delete.RecordVar,
							cmd.Delete.RecordVars,
							result.Parsed,
							tmplCtx,
							step,
						); err != nil {
							return fmt.Errorf("command %s recordVar failed: %w", cmdName, err)
						}
						step.AppendCheck(
							"PASS: deleted %s (status=%d)",
							strings.TrimSpace(cmd.Delete.Resource),
							result.Status,
						)
						break
					}
					if atry+1 < attempts {
						detail := deleteFailureDetail(result, lastErr)
						if !harness.ShouldRetryHTTPAttempt(
							lastErr,
							detail,
							harness.HTTPRequestTimeout(),
							result.Duration,
							retryCfg.Only,
							retryCfg.Never,
							consecutiveTimeouts,
						) {
							diagnostics.current.RetryStop = "retry_policy"
							break
						}
						if result.TimedOut &&
							harness.HTTPRequestTimeout() > 0 &&
							float64(
								result.Duration,
							)/float64(
								harness.HTTPRequestTimeout(),
							) >= harness.DefaultTimeoutRetryThreshold {
							consecutiveTimeouts++
						} else {
							consecutiveTimeouts = 0
						}
						preserveAttemptArtifacts(cli.LastCommandDir, atry)
						delay := harness.RetryDelayForError(lastErr, backoff, atry)
						harness.Warnf(
							"command %s delete attempt %d/%d failed (%s, duration=%s): %v; retrying in %s",
							cmdName,
							atry+1,
							attempts,
							harness.ClassifyRetry(lastErr, detail),
							result.Duration.Round(time.Millisecond),
							lastErr,
							delay,
						)
						time.Sleep(delay)
					}
				}
				if lastErr != nil {
					return fmt.Errorf("command %s delete failed: %w", cmdName, lastErr)
				}
				parseMode := strings.TrimSpace(cmd.ParseAs)
				stdout := string(result.Body)
				diagnostics.phase = "output"
				if err := writeStdoutFile(cmd.StdoutFile, stdout, tmplCtx, step); err != nil {
					return fmt.Errorf("command %s stdoutFile failed: %w", cmdName, err)
				}
				parentData, err := parseCommandOutput(parseMode, stdout)
				if err != nil {
					mode := parseMode
					if strings.TrimSpace(mode) == "" || strings.EqualFold(mode, "inherit") {
						mode = "json"
					}
					snippet := stdout
					if len(snippet) > 2048 {
						snippet = snippet[:2048] + "…"
					}
					t.Errorf(
						"failed to parse stdout (parseAs=%s) for command %s: %v\nstdout: %q",
						mode,
						cmdName,
						err,
						snippet,
					)
					return fmt.Errorf("command %s produced unparsable output: %w", cmdName, err)
				}
				diagnostics.phase = "assertion"
				if err := executeAssertions(
					cli,
					scenarioPath,
					s,
					st,
					cmd,
					parentData.Value(),
					step.InputsDir,
					stepName,
					cmdName,
					envOverrides,
				); err != nil {
					return err
				}
				// Check if we should stop after this command
				if checkAndStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
					return nil
				}
				continue
			}

			parseMode := strings.TrimSpace(cmd.ParseAs)
			if err := configureCommandOutput(cli, strings.TrimSpace(cmd.OutputFormat)); err != nil {
				return fmt.Errorf("command %s outputFormat invalid: %w", cmdName, err)
			}
			if strings.TrimSpace(cmd.Name) != "" {
				cli.OverrideNextCommandSlug(cmd.Name)
			}
			// Render args
			args := make([]string, 0, len(cmd.Run))
			for _, a := range cmd.Run {
				ra := renderString(a, tmplCtx)
				args = append(args, ra)
			}
			if maxConcurrency, ok, err := commandMaxConcurrency(cli, s, st, cmd, envOverrides, suiteMaxConcurrency); err != nil {
				return fmt.Errorf("command %s maxConcurrency invalid: %w", cmdName, err)
			} else if ok && !hasMaxConcurrencyArg(args) {
				envOverrides = mergeEnvScopes(envOverrides, map[string]string{
					maxConcurrencyEnvName: strconv.Itoa(maxConcurrency),
				})
				harness.Debugf("command %s using %s=%d", cmdName, maxConcurrencyEnvName, maxConcurrency)
			}
			var (
				res harness.Result
				err error
			)
			timeout, err := commandTimeout(cmdName, cmd, cli.Timeout, tmplCtx)
			if err != nil {
				return err
			}
			retryPlan, err := commandRetryPlan(cmd, args, tmplCtx)
			if err != nil {
				return fmt.Errorf("command %s: %w", cmdName, err)
			}
			diagnostics.phase = "execution"
			if cmd.ExpectFail != nil {
				res, err = cli.RunWithEnvTimeout(context.Background(), envOverrides, timeout, args...)
				diagnostics.subprocess(res, timeout, cli.LastCommandDir)
				diagnostics.current.AttemptLimit = 1
				diagnostics.current.RetryStop = "expected_failure"
			} else {
				retryCfg := effectiveRetry(s.Defaults.Retry, st.Retry, cmd.Retry, Retry{})
				res, err = runCLIWithRetry(
					cli, cmdName, cmd.OutputFormat, retryCfg, args, envOverrides, timeout, diagnostics, retryPlan,
				)
			}
			if cmd.ExpectFail != nil {
				diagnostics.phase = "expected_failure"
				if err == nil {
					return fmt.Errorf("command %s expected failure but succeeded", cmdName)
				}
				if cmd.ExpectFail.ExitCode != nil && res.ExitCode != *cmd.ExpectFail.ExitCode {
					return fmt.Errorf(
						"command %s expected exit code %d but got %d",
						cmdName,
						*cmd.ExpectFail.ExitCode,
						res.ExitCode,
					)
				}
				substr := strings.TrimSpace(renderString(cmd.ExpectFail.Contains, tmplCtx))
				if strings.Contains(substr, "{{") {
					return fmt.Errorf(
						"command %s expectFailure.contains has an unrendered token: %q",
						cmdName,
						substr,
					)
				}
				if substr != "" {
					combined := res.Stderr + res.Stdout
					if !strings.Contains(combined, substr) {
						return fmt.Errorf(
							"command %s expected failure output to contain %q\nstderr: %s",
							cmdName,
							substr,
							res.Stderr,
						)
					}
				}
				// expected failure satisfied; skip assertions for this command
				// Check if we should stop after this command
				if checkAndStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
					return nil
				}
				continue
			}
			if err != nil {
				snippet := strings.TrimSpace(res.Stderr)
				maxLen := 2048
				if len(snippet) > maxLen {
					snippet = snippet[:maxLen] + "…"
				}
				artifactHint := cli.LastCommandDir
				msg := fmt.Sprintf("command %s failed (exit=%d): %v", cmdName, res.ExitCode, err)
				if snippet != "" {
					msg += fmt.Sprintf("\nstderr:\n%s", snippet)
				}
				if artifactHint != "" {
					msg += fmt.Sprintf("\nartifacts: %s", artifactHint)
				}
				return harness.ScenarioCommandFailure(fmt.Errorf("%s", msg), res)
			}

			diagnostics.phase = "output"
			if err := writeStdoutFile(cmd.StdoutFile, res.Stdout, tmplCtx, step); err != nil {
				return fmt.Errorf("command %s stdoutFile failed: %w", cmdName, err)
			}

			// Parent source data (JSON/YAML) used by assertions
			parentData, err := parseCommandOutput(parseMode, res.Stdout)
			if err != nil {
				mode := parseMode
				if strings.TrimSpace(mode) == "" || strings.EqualFold(mode, "inherit") {
					mode = "json"
				}
				snippet := res.Stdout
				if len(snippet) > 2048 {
					snippet = snippet[:2048] + "…"
				}
				t.Errorf(
					"failed to parse stdout (parseAs=%s) for command %s: %v\nstdout: %q",
					mode,
					cmdName,
					err,
					snippet,
				)
				return fmt.Errorf("command %s produced unparsable output: %w", cmdName, err)
			}

			if err := maybeRecordVars(&s, cmd.RecordVar, cmd.RecordVars, parentData.Value(), tmplCtx, step); err != nil {
				return fmt.Errorf("command %s recordVar failed: %w", cmdName, err)
			}
			diagnostics.phase = "assertion"
			if err := executeAssertions(cli, scenarioPath, s, st, cmd, parentData.Value(), step.InputsDir, stepName, cmdName, envOverrides); err != nil {
				return err
			}

			// Check if we should stop after this command
			if checkAndStopAfter(stepName, cmdName, stopAfterSpec, isLastCmdInStep) {
				return nil
			}
		}
	}

	return nil
}

func scenarioRequiresPAT(s Scenario) bool {
	if s.Test.RequiresPAT == nil {
		return true
	}
	return *s.Test.RequiresPAT
}

func prepareCreatePayload(spec *CreateSpec, scenarioPath string, tmplCtx map[string]any) ([]byte, error) {
	if spec == nil {
		return nil, fmt.Errorf("create spec missing")
	}
	var obj any
	switch {
	case strings.TrimSpace(spec.Payload.File) != "":
		path := spec.Payload.File
		if !filepath.IsAbs(path) {
			path = filepath.Join(ScenarioRoot(scenarioPath), path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		b, err = renderTemplate(b, tmplCtx)
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(strings.ToLower(path), ".json") {
			if err := json.Unmarshal(b, &obj); err != nil {
				return nil, err
			}
		} else {
			if err := yaml.Unmarshal(b, &obj); err != nil {
				return nil, err
			}
		}
	case len(spec.Payload.Inline) > 0:
		b, err := yaml.Marshal(spec.Payload.Inline)
		if err != nil {
			return nil, err
		}
		b, err = renderTemplate(b, tmplCtx)
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(b, &obj); err != nil {
			return nil, err
		}
	default:
		obj = map[string]any{}
	}
	body, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func prepareEndpointParams(endpointParams map[string]string, tmplCtx map[string]any) (map[string]string, error) {
	if len(endpointParams) == 0 {
		return nil, nil
	}
	resolved := make(map[string]string, len(endpointParams))
	for key, value := range endpointParams {
		b, err := renderTemplate([]byte(value), tmplCtx)
		if err != nil {
			return nil, fmt.Errorf("template endpoint param %s: %w", key, err)
		}
		val := strings.TrimSpace(string(b))
		if val == "" {
			return nil, fmt.Errorf("endpoint param %s resolved to empty string", key)
		}
		resolved[key] = val
	}
	return resolved, nil
}

func maybeRecordVars(
	s *Scenario,
	recordVar *RecordVar,
	recordVars []RecordVar,
	parsed any,
	tmplCtx map[string]any,
	step *harness.Step,
) error {
	if recordVar == nil && len(recordVars) == 0 {
		return nil
	}

	specs := make([]*RecordVar, 0, len(recordVars)+1)
	if recordVar != nil {
		specs = append(specs, recordVar)
	}
	for i := range recordVars {
		specs = append(specs, &recordVars[i])
	}

	seen := map[string]struct{}{}
	for _, spec := range specs {
		name := strings.TrimSpace(spec.Name)
		if name == "" {
			return fmt.Errorf("recordVar name is required")
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("recordVar name %q is duplicated", name)
		}
		seen[name] = struct{}{}
	}

	for _, spec := range specs {
		if err := maybeRecordVar(s, spec, parsed, tmplCtx, step); err != nil {
			return err
		}
	}

	return nil
}

func maybeRecordVar(s *Scenario, spec *RecordVar, parsed any, tmplCtx map[string]any, step *harness.Step) error {
	if spec == nil {
		return nil
	}
	if strings.TrimSpace(spec.Name) == "" {
		return fmt.Errorf("recordVar name is required")
	}
	if parsed == nil {
		return fmt.Errorf("response body missing for recordVar %q", spec.Name)
	}
	path := strings.TrimSpace(renderString(spec.ResponsePath, tmplCtx))
	if path == "" {
		path = "id"
	}
	val, err := jmespath.Search(path, parsed)
	if err != nil {
		return err
	}
	if val == nil {
		return fmt.Errorf("recordVar %q path %q not found", spec.Name, path)
	}
	strVal := ""
	switch v := val.(type) {
	case string:
		strVal = v
	default:
		strVal = fmt.Sprint(v)
	}
	if strings.TrimSpace(strVal) == "" {
		return fmt.Errorf("recordVar %q resolved to empty value", spec.Name)
	}
	if s.Vars == nil {
		s.Vars = map[string]any{}
	}
	s.Vars[spec.Name] = strVal
	if step != nil {
		step.AppendCheck("SET VAR: %s=%s", spec.Name, strVal)
	}
	return nil
}

func requiredEnvValues(names []string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	env := make(map[string]string, len(names))
	for _, name := range names {
		n := strings.TrimSpace(name)
		if n == "" {
			continue
		}
		env[n] = os.Getenv(n)
	}
	return env
}

func executeAssertions(
	cli *harness.CLI,
	scenarioPath string,
	sc Scenario,
	st Step,
	cmd Command,
	parent any,
	workdir string,
	stepName, cmdName string,
	env map[string]string,
) error {
	if len(cmd.Assertions) == 0 {
		return nil
	}
	for k, as := range cmd.Assertions {
		asName := as.Name
		if strings.TrimSpace(asName) == "" {
			asName = fmt.Sprintf("assert-%03d", k)
		}
		retryCfg := effectiveRetry(sc.Defaults.Retry, st.Retry, cmd.Retry, as.Retry)
		// Only fresh remote reads can change while an assertion is retried.
		if strings.TrimSpace(as.Source.Get) == "" && len(as.Source.Plan) == 0 {
			retryCfg.Attempts = 1
		}
		backoffCfg := harness.NormalizeBackoffConfig(backoffConfigFromRetry(retryCfg))
		attempts := backoffCfg.Attempts
		backoff := harness.BuildBackoffSchedule(backoffCfg)
		var lastErr error
		parentDir := cli.LastCommandDir
		tmplCtx := map[string]any{
			"vars":     sc.Vars,
			"env":      requiredEnvValues(sc.Test.RequiredEnvVars),
			"scenario": filepath.Dir(scenarioPath),
			"bin":      cli.BinPath,
			"step":     stepName,
			"workdir":  workdir,
		}
		for atry := range attempts {
			lastErr = runAssertion(
				cli,
				scenarioPath,
				workdir,
				sc,
				st,
				cmd,
				as,
				parent,
				asName,
				atry,
				parentDir,
				tmplCtx,
				env,
			)
			if lastErr == nil {
				break
			}
			if atry+1 < attempts {
				time.Sleep(harness.BackoffDelay(backoff, atry))
			}
		}
		if lastErr != nil {
			return fmt.Errorf("%s/%s/%s: %w", stepName, cmdName, asName, lastErr)
		}
	}
	return nil
}

func runCLIWithRetry(
	cli *harness.CLI,
	cmdName string,
	outputFormat string,
	retryCfg Retry,
	args []string,
	env map[string]string,
	timeout time.Duration,
	diagnostics *scenarioDiagnostics,
	plan *retryPlan,
) (harness.Result, error) {
	backoffCfg := harness.NormalizeBackoffConfig(backoffConfigFromRetry(retryCfg))
	attempts := backoffCfg.Attempts
	diagnostics.current.AttemptLimit = attempts
	backoff := harness.BuildBackoffSchedule(backoffCfg)
	var (
		res harness.Result
		err error
	)
	for atry := range attempts {
		// A saved CREATE plan cannot be replayed after partial execution.
		// Replanning failures consume an attempt without executing the stale plan.
		err = nil
		if atry > 0 && plan != nil {
			cli.DisableNextOutput()
			replanName := fmt.Sprintf("%s-replan-%03d", cmdName, atry)
			cli.OverrideNextCommandSlug(replanName)
			res, err = cli.RunWithEnvTimeout(context.Background(), env, timeout, plan.args...)
			if err == nil {
				diagnostics.successfulReplan(replanName, res, timeout, cli.LastCommandDir)
			}
		}
		if err == nil {
			// CLI output overrides are consumed by each invocation, including replanning.
			if err := configureCommandOutput(cli, outputFormat); err != nil {
				return res, err
			}
			res, err = cli.RunWithEnvTimeout(context.Background(), env, timeout, args...)
		}
		diagnostics.subprocess(res, timeout, cli.LastCommandDir)
		if err == nil {
			diagnostics.current.RetryStop = "succeeded"
			return res, nil
		}

		detail := commandFailureDetail(res, err)
		if !harness.ShouldRetry(err, detail, retryCfg.Only, retryCfg.Never, res, timeout) || atry+1 >= attempts {
			diagnostics.current.RetryStop = "retry_policy"
			if atry+1 >= attempts {
				diagnostics.current.RetryStop = "attempt_limit"
			}
			return res, err
		}

		preserveAttemptArtifacts(cli.LastCommandDir, atry)
		diagnostics.preservedAttempt(atry)
		delay := harness.BackoffDelay(backoff, atry)
		harness.Warnf(
			"command %s attempt %d/%d failed (exit=%d, timed_out=%t): %v; retrying in %s",
			cmdName,
			atry+1,
			attempts,
			res.ExitCode,
			res.TimedOut,
			err,
			delay,
		)
		time.Sleep(delay)
	}
	return res, err
}

func commandTimeout(
	cmdName string,
	cmd Command,
	fallback time.Duration,
	tmplCtx map[string]any,
) (time.Duration, error) {
	raw := strings.TrimSpace(renderString(cmd.Timeout, tmplCtx))
	if raw == "" {
		return fallback, nil
	}
	timeout, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("command %s timeout invalid %q: %w", cmdName, raw, err)
	}
	if timeout < 0 {
		return 0, fmt.Errorf("command %s timeout invalid %q: must be >= 0", cmdName, raw)
	}
	return timeout, nil
}

// preserveAttemptArtifacts copies all command artifacts into a numbered
// sub-directory so that retry iterations do not overwrite each other's
// diagnostic output. The attempts/ subtree itself is excluded to avoid
// recursively copying previous attempts.
func preserveAttemptArtifacts(cmdDir string, attempt int) {
	if strings.TrimSpace(cmdDir) == "" {
		return
	}
	dstDir := filepath.Join(cmdDir, "attempts", fmt.Sprintf("%03d", attempt))
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		harness.Warnf("preserveAttemptArtifacts: mkdir failed: %v", err)
		return
	}

	// Copy all artifacts from cmdDir into dstDir, excluding the attempts/ subtree
	// to avoid recursively copying previous attempts.
	walkErr := filepath.WalkDir(cmdDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		rel, err := filepath.Rel(cmdDir, path)
		if err != nil || rel == "." {
			return nil
		}

		// Skip the attempts/ subtree so we only copy the original command artifacts.
		if rel == "attempts" || strings.HasPrefix(rel, "attempts"+string(os.PathSeparator)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		dstPath := filepath.Join(dstDir, rel)

		if d.IsDir() {
			_ = os.MkdirAll(dstPath, 0o755)
			return nil
		}

		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		_ = os.WriteFile(dstPath, data, 0o644)
		return nil
	})

	if walkErr != nil {
		harness.Warnf(
			"preserveAttemptArtifacts: walk failed (cmdDir=%q, dstDir=%q, attempt=%d): %v",
			cmdDir, dstDir, attempt, walkErr,
		)
	}
}

func commandFailureDetail(res harness.Result, err error) string {
	var parts []string
	if strings.TrimSpace(res.Stderr) != "" {
		parts = append(parts, res.Stderr)
	}
	if strings.TrimSpace(res.Stdout) != "" {
		parts = append(parts, res.Stdout)
	}
	if err != nil {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, "\n")
}

func createFailureDetail(res harness.CreateResourceResult, err error) string {
	var parts []string
	if res.Status != 0 {
		parts = append(parts, fmt.Sprintf("status=%d", res.Status))
	}
	if len(res.Body) > 0 {
		parts = append(parts, string(res.Body))
	}
	if err != nil {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, "\n")
}

func deleteFailureDetail(res harness.DeleteResourceResult, err error) string {
	var parts []string
	if res.Status != 0 {
		parts = append(parts, fmt.Sprintf("status=%d", res.Status))
	}
	if len(res.Body) > 0 {
		parts = append(parts, string(res.Body))
	}
	if err != nil {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, "\n")
}

func configureCommandOutput(cli *harness.CLI, format string) error {
	clean := strings.TrimSpace(format)
	switch strings.ToLower(clean) {
	case "", "inherit":
		return nil
	case "none", "disable":
		cli.DisableNextOutput()
		return nil
	case "json", "yaml", "text":
		cli.OverrideNextOutput(clean)
		return nil
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
}

type assertionData struct {
	Map   map[string]any
	Array []any
}

func (a assertionData) Value() any {
	if a.Map != nil {
		return a.Map
	}
	return a.Array
}

func parseCommandOutput(mode string, stdout string) (assertionData, error) {
	if strings.TrimSpace(stdout) == "" {
		return assertionData{}, nil
	}
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", "json", "inherit":
		return decodeJSONOutput([]byte(stdout))
	case "yaml":
		jb, err := yaml.YAMLToJSON([]byte(stdout))
		if err != nil {
			return assertionData{}, err
		}
		return decodeJSONOutput(jb)
	case "yaml-stream":
		decoder := yamlstream.NewDecoder(strings.NewReader(stdout))
		documents := []any{}
		for {
			var document map[string]any
			if err := decoder.Decode(&document); err != nil {
				if errors.Is(err, io.EOF) {
					data, err := json.Marshal(documents)
					if err != nil {
						return assertionData{}, err
					}
					return decodeJSONOutput(data)
				}
				return assertionData{}, err
			}
			if document != nil {
				documents = append(documents, document)
			}
		}
	case "raw":
		return assertionData{Map: map[string]any{"stdout": stdout}}, nil
	default:
		return assertionData{}, fmt.Errorf("unsupported parseAs %q", mode)
	}
}

func decodeJSONOutput(data []byte) (assertionData, error) {
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err == nil {
		return assertionData{Map: obj}, nil
	}
	var arr []any
	if err := json.Unmarshal(data, &arr); err == nil {
		return assertionData{Array: arr}, nil
	}
	return assertionData{}, fmt.Errorf("unrecognized structured output")
}

func writeStdoutFile(pathTemplate, stdout string, tmplCtx map[string]any, step *harness.Step) error {
	if strings.TrimSpace(pathTemplate) == "" {
		return nil
	}
	resolved := renderString(pathTemplate, tmplCtx)
	if strings.TrimSpace(resolved) == "" {
		return fmt.Errorf("stdoutFile resolved to empty path")
	}
	outPath := resolved
	if !filepath.IsAbs(outPath) {
		base := ""
		if step != nil {
			base = step.Dir
		}
		if strings.TrimSpace(base) == "" {
			var err error
			base, err = os.Getwd()
			if err != nil {
				return err
			}
		}
		outPath = filepath.Join(base, outPath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outPath, []byte(stdout), 0o644)
}

func renderString(s string, data any) string {
	// lightweight: only replace known tokens for .workdir to reduce template deps in args
	// we still support full templating in overlays.
	if strings.Contains(s, "{{ .workdir }}") {
		if m, ok := data.(map[string]any); ok {
			if wd, ok2 := m["workdir"].(string); ok2 {
				return strings.ReplaceAll(s, "{{ .workdir }}", wd)
			}
		}
	}
	if strings.Contains(s, "{{ .scenario_dir }}") {
		if m, ok := data.(map[string]any); ok {
			if sp, ok2 := m["scenario_dir"].(string); ok2 {
				s = strings.ReplaceAll(s, "{{ .scenario_dir }}", sp)
			}
		}
	}
	if strings.Contains(s, "{{ .repo_dir }}") {
		if m, ok := data.(map[string]any); ok {
			if rp, ok2 := m["repo_dir"].(string); ok2 {
				s = strings.ReplaceAll(s, "{{ .repo_dir }}", rp)
			}
		}
	}
	if strings.Contains(s, "{{ .bin }}") {
		if m, ok := data.(map[string]any); ok {
			if bin, ok2 := m["bin"].(string); ok2 {
				s = strings.ReplaceAll(s, "{{ .bin }}", bin)
			}
		}
	}
	// simple vars usage: {{ .vars.KEY }}
	if strings.Contains(s, "{{ .vars.") {
		if m, ok := data.(map[string]any); ok {
			if vs, ok2 := m["vars"].(map[string]any); ok2 {
				for k, v := range vs {
					ph := fmt.Sprintf("{{ .vars.%s }}", k)
					if sv, ok3 := v.(string); ok3 {
						s = strings.ReplaceAll(s, ph, sv)
					}
				}
			}
		}
	}
	// required environment variables: {{ .env.KEY }}
	if strings.Contains(s, "{{ .env.") {
		if m, ok := data.(map[string]any); ok {
			if env, ok2 := m["env"].(map[string]string); ok2 {
				for k, v := range env {
					ph := fmt.Sprintf("{{ .env.%s }}", k)
					s = strings.ReplaceAll(s, ph, v)
				}
			}
		}
	}
	return s
}

func renderEnvScope(env map[string]string, tmplCtx map[string]any) map[string]string {
	if len(env) == 0 {
		return env
	}
	rendered := make(map[string]string, len(env))
	for key, value := range env {
		rendered[key] = renderString(value, tmplCtx)
	}
	return rendered
}

func suiteMaxConcurrencyForScenario(scenarioPath string) (*int, error) {
	values, err := parseMaxConcurrencyValues(os.Getenv(maxConcurrencyValuesEnvName))
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, nil
	}
	key := stableScenarioKey(scenarioPath)
	idx := stableIndex(key, len(values))
	value := values[idx]
	return &value, nil
}

func parseMaxConcurrencyValues(raw string) ([]int, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return nil, nil
	}
	parts := strings.Split(clean, ",")
	values := make([]int, 0, len(parts))
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			return nil, fmt.Errorf("%s contains an empty value", maxConcurrencyValuesEnvName)
		}
		value, err := strconv.Atoi(token)
		if err != nil {
			return nil, fmt.Errorf("%s value %q is not an integer", maxConcurrencyValuesEnvName, token)
		}
		if err := validateMaxConcurrency(value); err != nil {
			return nil, fmt.Errorf("%s value %q invalid: %w", maxConcurrencyValuesEnvName, token, err)
		}
		values = append(values, value)
	}
	return values, nil
}

func commandMaxConcurrency(
	cli *harness.CLI,
	sc Scenario,
	st Step,
	cmd Command,
	env map[string]string,
	suite *int,
) (int, bool, error) {
	value, ok, err := yamlMaxConcurrency(sc.Defaults.MaxConcurrency, st.MaxConcurrency, cmd.MaxConcurrency)
	if err != nil {
		return 0, false, err
	}
	if ok {
		return value, true, nil
	}
	if suite == nil || maxConcurrencyEnvConfigured(cli, env) {
		return 0, false, nil
	}
	return *suite, true, nil
}

func yamlMaxConcurrency(values ...*int) (int, bool, error) {
	var (
		selected int
		ok       bool
	)
	for _, value := range values {
		if value == nil {
			continue
		}
		if err := validateMaxConcurrency(*value); err != nil {
			return 0, false, err
		}
		selected = *value
		ok = true
	}
	return selected, ok, nil
}

func validateMaxConcurrency(value int) error {
	if value < executor.MinConcurrency || value > executor.MaxConcurrency {
		return fmt.Errorf(
			"must be between %d and %d (got %d)",
			executor.MinConcurrency,
			executor.MaxConcurrency,
			value,
		)
	}
	return nil
}

func maxConcurrencyEnvConfigured(cli *harness.CLI, env map[string]string) bool {
	if strings.TrimSpace(env[maxConcurrencyEnvName]) != "" {
		return true
	}
	if cli == nil {
		return false
	}
	for _, kv := range cli.Env {
		key, value, ok := strings.Cut(kv, "=")
		if ok && key == maxConcurrencyEnvName && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func hasMaxConcurrencyArg(args []string) bool {
	for _, arg := range args {
		if arg == "--max-concurrency" || strings.HasPrefix(arg, "--max-concurrency=") {
			return true
		}
	}
	return false
}

func stableScenarioKey(scenarioPath string) string {
	root := repoRootFromScenario(scenarioPath)
	abs, err := filepath.Abs(scenarioPath)
	if err != nil {
		abs = scenarioPath
	}
	if rel, err := filepath.Rel(root, abs); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(abs)
}

func stableIndex(key string, n int) int {
	if n <= 0 {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % uint32(n))
}

func effectiveRetry(d, s, c, a Retry) Retry {
	merged := Retry{
		Attempts:      d.Attempts,
		Interval:      d.Interval,
		MaxInterval:   d.MaxInterval,
		BackoffFactor: d.BackoffFactor,
		Jitter:        d.Jitter,
	}
	if d.Only != nil {
		merged.Only = append([]string{}, d.Only...)
	}
	if d.Never != nil {
		merged.Never = append([]string{}, d.Never...)
	}
	merge := func(src Retry) {
		if src.Attempts != 0 {
			merged.Attempts = src.Attempts
		}
		if src.Interval != "" {
			merged.Interval = src.Interval
		}
		if src.MaxInterval != "" {
			merged.MaxInterval = src.MaxInterval
		}
		if src.BackoffFactor != 0 {
			merged.BackoffFactor = src.BackoffFactor
		}
		if src.Jitter != "" {
			merged.Jitter = src.Jitter
		}
		if src.Only != nil {
			merged.Only = append([]string{}, src.Only...)
		}
		if src.Never != nil {
			merged.Never = append([]string{}, src.Never...)
		}
	}
	merge(s)
	merge(c)
	merge(a)
	if merged.Attempts < 1 {
		merged.Attempts = harness.DefaultRetryAttempts
	}
	if strings.TrimSpace(merged.Interval) == "" {
		merged.Interval = harness.DefaultRetryInterval.String()
	}
	if strings.TrimSpace(merged.MaxInterval) == "" {
		merged.MaxInterval = harness.DefaultRetryMaxInterval.String()
	}
	if merged.BackoffFactor <= 0 {
		merged.BackoffFactor = harness.DefaultRetryBackoffFactor
	}
	if strings.TrimSpace(merged.Jitter) == "" {
		merged.Jitter = harness.DefaultRetryJitter.String()
	}
	return merged
}

func effectiveHTTPRetry(d, s, c Retry) Retry {
	merged := Retry{
		Attempts:      d.Attempts,
		Interval:      d.Interval,
		MaxInterval:   d.MaxInterval,
		BackoffFactor: d.BackoffFactor,
		Jitter:        d.Jitter,
	}
	if d.Only != nil {
		merged.Only = append([]string{}, d.Only...)
	}
	if d.Never != nil {
		merged.Never = append([]string{}, d.Never...)
	}
	merge := func(src Retry) {
		if src.Attempts != 0 {
			merged.Attempts = src.Attempts
		}
		if src.Interval != "" {
			merged.Interval = src.Interval
		}
		if src.MaxInterval != "" {
			merged.MaxInterval = src.MaxInterval
		}
		if src.BackoffFactor != 0 {
			merged.BackoffFactor = src.BackoffFactor
		}
		if src.Jitter != "" {
			merged.Jitter = src.Jitter
		}
		if src.Only != nil {
			merged.Only = append([]string{}, src.Only...)
		}
		if src.Never != nil {
			merged.Never = append([]string{}, src.Never...)
		}
	}
	merge(s)
	merge(c)

	defaults := harness.NormalizeBackoffConfig(harness.RawHTTPRetryDefaults())
	if merged.Attempts < 1 {
		merged.Attempts = defaults.Attempts
	}
	if strings.TrimSpace(merged.Interval) == "" {
		merged.Interval = defaults.Base.String()
	}
	if strings.TrimSpace(merged.MaxInterval) == "" {
		merged.MaxInterval = defaults.Max.String()
	}
	if merged.BackoffFactor <= 0 {
		merged.BackoffFactor = defaults.Factor
	}
	if strings.TrimSpace(merged.Jitter) == "" {
		merged.Jitter = defaults.Jitter.String()
	}
	return merged
}

func backoffConfigFromRetry(r Retry) harness.BackoffConfig {
	return harness.BackoffConfig{
		Attempts: r.Attempts,
		Base:     parseDur(r.Interval),
		Max:      parseDur(r.MaxInterval),
		Factor:   r.BackoffFactor,
		Jitter:   parseDur(r.Jitter),
	}
}

func parseDur(s string) time.Duration {
	if s == "" {
		return 0
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0
	}
	return d
}

func mergeEnvScopes(scopes ...map[string]string) map[string]string {
	merged := make(map[string]string)
	for _, scope := range scopes {
		if len(scope) == 0 {
			continue
		}
		for k, v := range scope {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			merged[key] = v
		}
	}
	return merged
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
}

func repoRootFromScenario(scenarioPath string) string {
	dir := ScenarioRoot(scenarioPath)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

func runAssertion(
	cli *harness.CLI,
	scenarioPath, workdir string,
	sc Scenario,
	st Step,
	cmd Command,
	as Assertion,
	parent any,
	asName string,
	attempt int,
	parentDir string,
	tmplCtx map[string]any,
	env map[string]string,
) error {
	// Resolve source
	baseDir := parentDir
	if baseDir == "" {
		baseDir = cli.LastCommandDir
	}
	asDir := filepath.Join(baseDir, "assertions", asName)
	_ = os.MkdirAll(asDir, 0o755)
	sourceKind := "stdout"
	if (strings.TrimSpace(as.Source.Get) != "" && as.Source.Artifact != nil) ||
		(len(as.Source.Plan) > 0 && (strings.TrimSpace(as.Source.Get) != "" || as.Source.Artifact != nil)) {
		sourceKind = "ambiguous"
	} else if strings.TrimSpace(as.Source.Get) != "" {
		sourceKind = "get"
	} else if len(as.Source.Plan) > 0 {
		sourceKind = "plan"
	} else if as.Source.Artifact != nil {
		sourceKind = "artifact"
	}
	_ = writeJSON(filepath.Join(asDir, "source.json"), map[string]any{
		"kind": sourceKind, "attempt": attempt + 1,
	})
	src, err := resolveAssertionSource(cli, as, parent, asName, attempt, parentDir, tmplCtx, env)
	if err != nil {
		return err
	}
	// Apply selector
	var observed any = src
	selUsed := ""
	if strings.TrimSpace(as.Select) != "" {
		// Render template vars inside select before evaluation
		selTpl := as.Select
		if b, rerr := renderTemplate([]byte(selTpl), tmplCtx); rerr == nil {
			selTpl = string(b)
		}
		selUsed = selTpl
		observed, err = jmespath.Search(selTpl, src)
		if err != nil {
			return fmt.Errorf("select eval failed: %w", err)
		}
	}
	// Mask dropKeys (union across scopes)
	keys := unionKeys(sc.Defaults.Mask.DropKeys, st.Mask.DropKeys, cmd.Mask.DropKeys, as.Mask.DropKeys)
	observed = dropKeysDeep(observed, keys)

	// Build expected and comparison target
	var (
		exp     any
		expPath string
		diff    string
	)
	fieldsMode := len(as.Expect.Fields) > 0
	if fieldsMode {
		// Inline fields comparison: extract actual subset and compare against provided fields
		actualSubset := map[string]any{}
		expectedSubset := map[string]any{}
		for k, v := range as.Expect.Fields {
			fieldExpr := k
			if rb, rerr := renderTemplate([]byte(k), tmplCtx); rerr == nil {
				fieldExpr = string(rb)
			}
			// Template string values in expected
			var ev any = v
			if sv, ok := v.(string); ok {
				if rb, rerr := renderTemplate([]byte(sv), tmplCtx); rerr == nil {
					ev = string(rb)
				}
			}
			expectedSubset[fieldExpr] = ev
			// Resolve from observed using JMESPath over the selected object
			av, aerr := jmespath.Search(fieldExpr, observed)
			if aerr != nil {
				// record nil if not found
				actualSubset[fieldExpr] = nil
			} else {
				actualSubset[fieldExpr] = av
			}
		}
		// Normalize numeric types in both subsets to avoid int vs float64 diffs
		actualSubset = normalizeNumbersDeep(actualSubset).(map[string]any)
		expectedSubset = normalizeNumbersDeep(expectedSubset).(map[string]any)
		// Write expected as the subset map for artifacts
		exp = expectedSubset
		// Compute diff on subsets
		diff = cmp.Diff(expectedSubset, actualSubset)
	} else {
		// File-based expected
		if strings.TrimSpace(as.Expect.File) == "" {
			return fmt.Errorf("expect.file not set and no expect.fields provided")
		}
		expPath = filepath.Join(ScenarioRoot(scenarioPath), as.Expect.File)
		var load any
		load, err = readYAMLOrJSON(expPath)
		if err != nil {
			return fmt.Errorf("read expect.file: %w", err)
		}
		for _, ov := range as.Expect.Overlays {
			ovPath := filepath.Join(ScenarioRoot(scenarioPath), ov)
			ovVal, err := readYAMLOrJSON(ovPath)
			if err != nil {
				return fmt.Errorf("read expect overlay: %w", err)
			}
			load = mergeGeneric(load, ovVal)
		}
		// Apply masking to expected load for symmetry
		exp = dropKeysDeep(load, keys)
		diff = cmp.Diff(exp, observed)
	}

	// Persist the selector used for this assertion (post-templating)
	if selUsed != "" {
		_ = os.WriteFile(filepath.Join(asDir, "select.txt"), []byte(selUsed+"\n"), 0o644)
	}
	_ = writeJSON(filepath.Join(asDir, "observed.json"), harness.RedactSensitiveCommandArtifactValue(cmd.Run, observed))
	_ = writeJSON(filepath.Join(asDir, "expected.json"), harness.RedactSensitiveCommandArtifactValue(cmd.Run, exp))

	// Compare and write single result.txt
	updateMode := os.Getenv("KONGCTL_E2E_UPDATE_EXPECT") == "1"
	pass := diff == "" || updateMode
	// If update mode and there is a diff, update the source expect.file
	if updateMode && diff != "" && !fieldsMode {
		if err := writeJSON(expPath, observed); err != nil {
			return fmt.Errorf("update expect failed: %w", err)
		}
	}
	// Build result.txt contents
	var result strings.Builder
	if pass {
		result.WriteString("pass\n")
	} else {
		result.WriteString("fail\n")
	}
	result.WriteString("------\n")
	if diff == "" {
		result.WriteString("(no diff)\n")
	} else {
		result.WriteString(diff)
		if !strings.HasSuffix(diff, "\n") {
			result.WriteString("\n")
		}
	}
	_ = os.WriteFile(filepath.Join(asDir, "result.txt"), []byte(result.String()), 0o644)
	if pass {
		return nil
	}
	return fmt.Errorf("assertion mismatch; see %s", asDir)
}

func resolveAssertionSource(
	cli *harness.CLI,
	as Assertion,
	parent any,
	asName string,
	attempt int,
	parentDir string,
	tmplCtx map[string]any,
	env map[string]string,
) (any, error) {
	sourceModes := 0
	if strings.TrimSpace(as.Source.Get) != "" {
		sourceModes++
	}
	if len(as.Source.Plan) > 0 {
		sourceModes++
	}
	if as.Source.Artifact != nil {
		sourceModes++
	}
	if sourceModes > 1 {
		return nil, fmt.Errorf("assertion source supports only one of get, plan or artifact")
	}

	switch {
	case strings.TrimSpace(as.Source.Get) != "" || len(as.Source.Plan) > 0:
		// Run a fresh read-only command, carefully tracking the command capture dir to relocate under retries
		prevCmdDir := cli.LastCommandDir
		defer func() { cli.LastCommandDir = prevCmdDir }()
		args := append([]string{"get"}, strings.Fields(as.Source.Get)...)
		if len(as.Source.Plan) > 0 {
			args = []string{"plan"}
			for _, arg := range as.Source.Plan {
				args = append(args, renderString(arg, tmplCtx))
			}
			cli.DisableNextOutput()
		}
		var raw any
		_, err := cli.RunJSONWithEnv(context.Background(), env, &raw, args...)
		readCmdDir := cli.LastCommandDir
		// Keep each read attempt beneath its parent assertion.
		if readCmdDir != "" && parentDir != "" && readCmdDir != prevCmdDir {
			dstBase := filepath.Join(parentDir, "assertions", asName, "retries", fmt.Sprintf("%03d", attempt))
			if err := os.MkdirAll(dstBase, 0o755); err != nil {
				return nil, fmt.Errorf("create assertion retry directory: %w", err)
			}
			dst := filepath.Join(dstBase, filepath.Base(readCmdDir))
			if err := os.Rename(readCmdDir, dst); err != nil {
				return nil, fmt.Errorf("preserve assertion read artifacts: %w", err)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("source.%s failed: %w", args[0], err)
		}
		return raw, nil
	case as.Source.Artifact != nil:
		baseDir := parentDir
		if strings.TrimSpace(baseDir) == "" {
			baseDir = cli.LastCommandDir
		}
		return loadArtifactAssertionSource(baseDir, *as.Source.Artifact, tmplCtx)
	default:
		return parent, nil
	}
}

func loadArtifactAssertionSource(
	baseDir string,
	src AssertionArtifactSource,
	tmplCtx map[string]any,
) (any, error) {
	if strings.TrimSpace(baseDir) == "" {
		return nil, fmt.Errorf("artifact source requires a captured command directory")
	}

	pathTpl := strings.TrimSpace(src.Path)
	globTpl := strings.TrimSpace(src.Glob)
	parseMode := strings.TrimSpace(src.ParseAs)

	switch {
	case pathTpl != "" && globTpl != "":
		return nil, fmt.Errorf("artifact source supports only one of path or glob")
	case pathTpl == "" && globTpl == "":
		return nil, fmt.Errorf("artifact source requires path or glob")
	}

	if globTpl != "" {
		if parseMode != "" {
			return nil, fmt.Errorf("artifact glob does not support parseAs")
		}

		pattern := renderString(globTpl, tmplCtx)
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(baseDir, pattern)
		}
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, fmt.Errorf("artifact glob %q failed: %w", globTpl, err)
		}
		slices.Sort(matches)

		relativeMatches := make([]any, 0, len(matches))
		for _, match := range matches {
			rel := match
			if r, err := filepath.Rel(baseDir, match); err == nil {
				rel = r
			}
			relativeMatches = append(relativeMatches, filepath.ToSlash(rel))
		}

		return map[string]any{
			"count":   len(matches),
			"matches": relativeMatches,
		}, nil
	}

	path := renderString(pathTpl, tmplCtx)
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read artifact %q failed: %w", pathTpl, err)
	}

	return parseArtifactAssertionSource(path, parseMode, data)
}

func parseArtifactAssertionSource(path, parseMode string, data []byte) (any, error) {
	mode := strings.ToLower(strings.TrimSpace(parseMode))
	if mode == "" {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".json":
			mode = "json"
		case ".yaml", ".yml":
			mode = "yaml"
		default:
			mode = "text"
		}
	}

	switch mode {
	case "json":
		decoded, err := decodeJSONOutput(data)
		if err != nil {
			return nil, fmt.Errorf("parse artifact as json: %w", err)
		}
		return decoded.Value(), nil
	case "yaml", "yml":
		jsonBytes, err := yaml.YAMLToJSON(data)
		if err != nil {
			return nil, fmt.Errorf("parse artifact as yaml: %w", err)
		}
		decoded, err := decodeJSONOutput(jsonBytes)
		if err != nil {
			return nil, fmt.Errorf("parse artifact as yaml: %w", err)
		}
		return decoded.Value(), nil
	case "text":
		return map[string]any{"text": string(data)}, nil
	default:
		return nil, fmt.Errorf("unsupported artifact parseAs %q", parseMode)
	}
}

func unionKeys(sets ...[]string) []string {
	m := map[string]struct{}{}
	for _, s := range sets {
		for _, k := range s {
			if k == "" {
				continue
			}
			m[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func dropKeysDeep(v any, keys []string) any {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		// remove keys and recurse
		out := make(map[string]any, len(t))
		for k, val := range t {
			if contains(keys, k) {
				continue
			}
			out[k] = dropKeysDeep(val, keys)
		}
		return out
	case []any:
		arr := make([]any, len(t))
		for i := range t {
			arr[i] = dropKeysDeep(t[i], keys)
		}
		return arr
	default:
		return v
	}
}

func contains(ss []string, s string) bool {
	return slices.Contains(ss, s)
}

// normalizeNumbersDeep recursively converts all integer and float32-like values to float64.
//
// This normalization is necessary for test assertions that compare data structures
// deserialized from JSON and YAML, as JSON numbers are always float64, while YAML
// numbers may be int, uint, or float types. By converting all numeric types to float64,
// we ensure that numbers compare equal regardless of their original representation.
//
// Note: Converting large uint64 values to float64 may result in precision loss,
// as float64 cannot exactly represent all uint64 values above 2^53. This is
// acceptable for test assertions, but should be considered if exact numeric
// fidelity is required.
func normalizeNumbersDeep(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeNumbersDeep(val)
		}
		return out
	case []any:
		arr := make([]any, len(t))
		for i := range t {
			arr[i] = normalizeNumbersDeep(t[i])
		}
		return arr
	case int:
		return float64(t)
	case int8:
		return float64(t)
	case int16:
		return float64(t)
	case int32:
		return float64(t)
	case int64:
		return float64(t)
	case uint:
		return float64(t)
	case uint8:
		return float64(t)
	case uint16:
		return float64(t)
	case uint32:
		return float64(t)
	case uint64:
		// may lose precision for very large values, acceptable for test assertions
		return float64(t)
	case float32:
		return float64(t)
	default:
		return v
	}
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func readYAMLOrJSON(path string) (any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// If YAML, convert to JSON bytes then unmarshal as generic
	var out any
	if strings.HasSuffix(strings.ToLower(path), ".yaml") || strings.HasSuffix(strings.ToLower(path), ".yml") {
		jb, err := yaml.YAMLToJSON(b)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(jb, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// mergeGeneric merges o into b (returning a new value).
// - map[string]any: deep merge
// - []any: replace
// - other: replace
func mergeGeneric(base, overlay any) any {
	switch b := base.(type) {
	case map[string]any:
		o, ok := overlay.(map[string]any)
		if !ok {
			return overlay
		}
		out := make(map[string]any, len(b))
		maps.Copy(out, b)
		for k, v := range o {
			if bv, ok2 := out[k]; ok2 {
				out[k] = mergeGeneric(bv, v)
			} else {
				out[k] = v
			}
		}
		return out
	case []any:
		// replace
		return overlay
	default:
		return overlay
	}
}
