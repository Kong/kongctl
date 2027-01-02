//go:build e2e

package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type CLI struct {
	BinPath   string
	Env       []string
	WorkDir   string
	Profile   string
	ConfigDir string // XDG_CONFIG_HOME
	Timeout   time.Duration
	TestName  string
	TestDir   string
	// Optional step scope: when set, command artifacts are captured under this directory
	// instead of the test root. Intended to group inputs/commands/snapshots per step.
	StepDir string
	// LastCommandDir records the directory where the most recent command's artifacts
	// were captured. Useful for attaching observations to a specific command.
	LastCommandDir string
	// ObserveHTTP receives metadata for direct scenario HTTP operations, including
	// failures whose result is discarded by the resource helper. It does not
	// participate in retry decisions.
	ObserveHTTP func(HTTPAttempt)
	// If set, inject --log-level into command args unless caller overrides.
	AutoLogLevel string
	AutoOutput   string
	cmdSeq       int
	logSeq       int
	nextOutput   struct {
		set     bool
		disable bool
		value   string
	}
	nextStdin struct {
		set   bool
		value string
	}
	nextSlug struct {
		set   bool
		value string
	}
	pendingHTTPDumps []httpDump
	pendingLogPath   string
}

// SetLogLevel overrides the auto log level for subsequent commands and refreshes the profile config.
func (c *CLI) SetLogLevel(level string) {
	clean := strings.TrimSpace(level)
	if clean == "" {
		return
	}
	c.AutoLogLevel = clean
	_ = writeProfileConfig(c.ConfigDir, c.Profile, c.AutoOutput, c.AutoLogLevel)
}

// OverrideNextStdin sets the stdin payload for the next command execution.
func (c *CLI) OverrideNextStdin(value string) {
	c.nextStdin = struct {
		set   bool
		value string
	}{set: true, value: value}
}

type httpDump struct {
	Kind string
	Body string
}

func profileConfigPath(cfgDir string) string {
	return filepath.Join(cfgDir, "kongctl", "config.yaml")
}

func cliEnvironment(cfgDir string) []string {
	// External helpers can start kongctl without the harness's --config-file
	// flag. A host KONGCTL_CONFIG_FILE would take precedence over XDG_CONFIG_HOME.
	return mergeEnvSlices(os.Environ(), map[string]string{
		"XDG_CONFIG_HOME":     cfgDir,
		"KONGCTL_CONFIG_FILE": profileConfigPath(cfgDir),
	})
}

// NewCLI constructs a CLI instance with a temp config dir and default profile "e2e".
// Kept for backward-compat; prefer NewCLIT to place artifacts under the run dir.
func NewCLI() (*CLI, error) {
	bin, err := BinPath()
	if err != nil {
		return nil, err
	}
	cfgDir, err := os.MkdirTemp("", "kongctl-e2e-xdg-")
	if err != nil {
		return nil, err
	}
	cli := &CLI{
		BinPath:      bin,
		Env:          cliEnvironment(cfgDir),
		WorkDir:      "",
		Profile:      "e2e",
		ConfigDir:    cfgDir,
		Timeout:      60 * time.Second,
		TestName:     "",
		TestDir:      "",
		AutoLogLevel: getHarnessLogLevel(),
		AutoOutput:   getHarnessDefaultOutput(),
	}
	// Pre-write a minimal profile config to align artifacts with e2e defaults.
	if err := writeProfileConfig(cli.ConfigDir, cli.Profile, cli.AutoOutput, cli.AutoLogLevel); err != nil {
		return nil, err
	}
	Infof(
		"TestConfig: bin=%s configDir=%s profile=%s timeout=%s log-level=%s output=%s",
		bin,
		cfgDir,
		cli.Profile,
		cli.Timeout,
		cli.AutoLogLevel,
		cli.AutoOutput,
	)
	return cli, nil
}

// NewCLIT constructs a CLI instance under the per-run artifacts dir using the test's name.
func NewCLIT(t *testing.T) (*CLI, error) {
	t.Helper()
	return NewCLIForArtifacts(t.Name(), "tests")
}

// NewCLIForArtifacts constructs a CLI instance under the per-run artifacts dir.
// The group controls the subdirectory under the run root, for example "tests"
// or "benchmarks".
func NewCLIForArtifacts(name, group string) (*CLI, error) {
	bin, err := BinPath()
	if err != nil {
		return nil, err
	}
	rd, err := ensureRunDir()
	if err != nil {
		return nil, err
	}
	name = sanitizeName(name)
	group = sanitizeName(group)
	if strings.TrimSpace(name) == "" {
		name = "run"
	}
	if strings.TrimSpace(group) == "" {
		group = "runs"
	}
	testDir := filepath.Join(rd, group, name)
	cfgDir := filepath.Join(testDir, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return nil, err
	}
	cli := &CLI{
		BinPath:      bin,
		Env:          cliEnvironment(cfgDir),
		WorkDir:      "",
		Profile:      "e2e",
		ConfigDir:    cfgDir,
		Timeout:      60 * time.Second,
		TestName:     name,
		TestDir:      testDir,
		AutoLogLevel: getHarnessLogLevel(),
		AutoOutput:   getHarnessDefaultOutput(),
	}
	// Pre-write a minimal profile config to align artifacts with e2e defaults.
	if err := writeProfileConfig(cli.ConfigDir, cli.Profile, cli.AutoOutput, cli.AutoLogLevel); err != nil {
		return nil, err
	}
	Infof(
		"TestConfig: test=%s dir=%s bin=%s configDir=%s log-level=%s output=%s",
		name,
		testDir,
		bin,
		cfgDir,
		cli.AutoLogLevel,
		cli.AutoOutput,
	)
	return cli, nil
}

// WithEnv sets additional environment variables.
func (c *CLI) WithEnv(kv map[string]string) *CLI {
	if len(kv) == 0 {
		return c
	}
	c.Env = mergeEnvSlices(c.Env, kv)
	for k, v := range kv {
		Debugf("WithEnv: set %s", redactEnv(fmt.Sprintf("%s=%s", k, v)))
	}
	return c
}

// WithWorkdir sets the working directory for command execution.
func (c *CLI) WithWorkdir(dir string) *CLI {
	c.WorkDir = dir
	Debugf("WithWorkdir: %s", dir)
	return c
}

// WithProfile sets the CLI profile.
func (c *CLI) WithProfile(p string) *CLI {
	if p != "" {
		c.Profile = p
	}
	Debugf("WithProfile: %s", c.Profile)
	return c
}

// OverrideNextOutput sets the output format used for the next kongctl command
// executed by Run. The override is cleared after the command completes.
func (c *CLI) OverrideNextOutput(format string) {
	c.nextOutput.set = true
	c.nextOutput.disable = false
	c.nextOutput.value = format
}

// DisableNextOutput instructs the CLI to skip injecting any -o/--output flag for
// the next command executed by Run. The override is cleared after the command completes.
func (c *CLI) DisableNextOutput() {
	c.nextOutput.set = true
	c.nextOutput.disable = true
	c.nextOutput.value = ""
}

// OverrideNextCommandSlug sets the directory slug used for the next captured command.
// The override is cleared after the command completes.
func (c *CLI) OverrideNextCommandSlug(name string) {
	c.nextSlug.set = true
	c.nextSlug.value = sanitizeName(strings.TrimSpace(name))
}

type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
	TimedOut bool
}

// CommandError wraps execution failures with the captured Result for richer retry diagnostics.
type CommandError struct {
	Result Result
	Err    error
}

func (e *CommandError) Error() string {
	if e == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *CommandError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Run executes kongctl with the provided args and returns a Result.
func (c *CLI) Run(ctx context.Context, args ...string) (Result, error) {
	return c.runWithEnvTimeout(ctx, nil, c.Timeout, args...)
}

// RunWithEnv executes kongctl with additional environment variables applied only to this invocation.
func (c *CLI) RunWithEnv(ctx context.Context, env map[string]string, args ...string) (Result, error) {
	return c.runWithEnvTimeout(ctx, env, c.Timeout, args...)
}

// RunWithEnvTimeout executes kongctl with a command-specific timeout.
func (c *CLI) RunWithEnvTimeout(
	ctx context.Context,
	env map[string]string,
	timeout time.Duration,
	args ...string,
) (Result, error) {
	return c.runWithEnvTimeout(ctx, env, timeout, args...)
}

func (c *CLI) runWithEnvTimeout(
	ctx context.Context,
	env map[string]string,
	timeout time.Duration,
	args ...string,
) (Result, error) {
	return c.runCommand(ctx, c.BinPath, args, env, true, "", timeout)
}

// RunProgram executes an arbitrary binary with optional env/working directory overrides while
// still capturing artifacts inside the harness.
func (c *CLI) RunProgram(
	ctx context.Context,
	bin string,
	args []string,
	env map[string]string,
	workdir string,
) (Result, error) {
	return c.runCommand(ctx, bin, args, env, false, workdir, c.Timeout)
}

// RunProgramTimeout executes an arbitrary binary with a command-specific timeout.
func (c *CLI) RunProgramTimeout(
	ctx context.Context,
	bin string,
	args []string,
	env map[string]string,
	workdir string,
	timeout time.Duration,
) (Result, error) {
	return c.runCommand(ctx, bin, args, env, false, workdir, timeout)
}

func (c *CLI) runCommand(
	ctx context.Context,
	bin string,
	args []string,
	env map[string]string,
	injectFlags bool,
	workdir string,
	timeout time.Duration,
) (Result, error) {
	if strings.TrimSpace(bin) == "" {
		return Result{}, fmt.Errorf("binary is required")
	}

	finalArgs := append([]string{}, args...)

	if injectFlags {
		// Pin the harness config even when the host sets KONGCTL_CONFIG_FILE.
		haveConfig := false
		for _, arg := range finalArgs {
			if arg == "--config-file" || strings.HasPrefix(arg, "--config-file=") {
				haveConfig = true
				break
			}
		}
		if !haveConfig && c.ConfigDir != "" {
			finalArgs = append(finalArgs, "--config-file", profileConfigPath(c.ConfigDir))
		}

		// Auto-append --profile unless already set in args.
		haveProfile := false
		for i := range finalArgs {
			if finalArgs[i] == "--profile" || strings.HasPrefix(finalArgs[i], "--profile=") {
				haveProfile = true
				break
			}
		}
		if !haveProfile && c.Profile != "" {
			finalArgs = append(finalArgs, "--profile", c.Profile)
		}

		// Inject --log-level if set at harness level and not provided by caller.
		if lvl := c.AutoLogLevel; lvl != "" {
			haveLevel := false
			for i := range finalArgs {
				if finalArgs[i] == "--log-level" || strings.HasPrefix(finalArgs[i], "--log-level=") {
					haveLevel = true
					break
				}
			}
			if !haveLevel {
				finalArgs = append(finalArgs, "--log-level", lvl)
			}
		}

		// Handle output overrides/injection for this command.
		outOverride := c.nextOutput
		c.nextOutput = struct {
			set     bool
			disable bool
			value   string
		}{}
		haveOut := hasOutputArg(finalArgs)
		supportsOut := supportsHarnessOutputArg(finalArgs)
		switch {
		case outOverride.set && outOverride.disable:
		case outOverride.set && !outOverride.disable:
			if supportsOut && !haveOut && strings.TrimSpace(outOverride.value) != "" {
				finalArgs = append(finalArgs, "-o", outOverride.value)
			}
		default:
			if out := c.AutoOutput; supportsOut && out != "" && !haveOut {
				finalArgs = append(finalArgs, "-o", out)
			}
		}
	} else {
		c.nextOutput = struct {
			set     bool
			disable bool
			value   string
		}{}
	}

	if injectFlags && captureEnabled && c.ConfigDir != "" && !hasLogFileArg(finalArgs) {
		if logPath := c.nextCommandLogPath(); logPath != "" {
			finalArgs = append(finalArgs, "--log-file", logPath)
			c.pendingLogPath = logPath
		} else {
			c.pendingLogPath = ""
		}
	} else {
		c.pendingLogPath = ""
	}

	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, bin, finalArgs...)
	if strings.TrimSpace(workdir) != "" {
		cmd.Dir = workdir
	} else if c.WorkDir != "" {
		cmd.Dir = c.WorkDir
	}
	cmd.Env = mergeEnvSlices(c.Env, env)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if c.nextStdin.set {
		cmd.Stdin = strings.NewReader(c.nextStdin.value)
		c.nextStdin = struct {
			set   bool
			value string
		}{}
	}

	start := time.Now()
	Debugf("Run: %s (dir=%s)", strings.Join(cmd.Args, " "), cmd.Dir)
	err := cmd.Run()
	dur := time.Since(start)

	res := Result{Stdout: stdout.String(), Stderr: stderr.String(), Duration: dur}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		Warnf("subprocess deadline: elapsed=%s limit=%s command=%s", dur, timeout, strings.Join(cmd.Args, " "))
	}
	res.Stdout, c.pendingHTTPDumps = extractHTTPDumps(res.Stdout)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = -1
		}
		c.captureCommand(cmd, finalArgs, res, start, time.Now())
		return res, &CommandError{
			Result: res,
			Err:    err,
		}
	}
	res.ExitCode = 0
	c.captureCommand(cmd, finalArgs, res, start, time.Now())
	return res, nil
}

// RunJSON runs the command forcing JSON output and unmarshals stdout into out.
func (c *CLI) RunJSON(ctx context.Context, out any, args ...string) (Result, error) {
	return c.runJSONWithEnv(ctx, nil, out, args...)
}

// RunJSONWithEnv matches RunJSON but applies additional environment variables.
func (c *CLI) RunJSONWithEnv(ctx context.Context, env map[string]string, out any, args ...string) (Result, error) {
	return c.runJSONWithEnv(ctx, env, out, args...)
}

func (c *CLI) runJSONWithEnv(ctx context.Context, env map[string]string, out any, args ...string) (Result, error) {
	// ensure -o json is set unless caller already set it
	if supportsHarnessOutputArg(args) && !hasOutputArg(args) {
		args = append(args, "-o", "json")
	}
	res, err := c.RunWithEnv(ctx, env, args...)
	if err != nil {
		return res, err
	}
	dec := json.NewDecoder(strings.NewReader(res.Stdout))
	if jsonStrictEnabled() {
		Debugf("RunJSON: strict unknown-field checking enabled")
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(out); err != nil {
		return res, err
	}
	return res, nil
}

// TempWorkdir creates and assigns a temp working directory.
func (c *CLI) TempWorkdir() (string, error) {
	if c.WorkDir != "" {
		return c.WorkDir, nil
	}
	var dir string
	var err error
	if c.TestDir != "" {
		dir = filepath.Join(c.TestDir, "inputs")
		err = os.MkdirAll(dir, 0o755)
	} else {
		dir, err = os.MkdirTemp("", "kongctl-e2e-work-")
	}
	if err == nil {
		// ensure path is absolute for clarity
		dir, _ = filepath.Abs(dir)
		c.WorkDir = dir
	}
	return c.WorkDir, err
}

func sanitizeName(s string) string {
	// Replace characters that may not be friendly in dir names
	repl := s
	bad := []string{"/", "\\", " ", ":", "*", "?", "\"", "<", ">", "|"}
	for _, b := range bad {
		repl = strings.ReplaceAll(repl, b, "_")
	}
	return repl
}

func (c *CLI) allocateCommandDir(slug string) (string, error) {
	seq := c.cmdSeq
	c.cmdSeq++
	if !captureEnabled || c.TestDir == "" {
		c.nextSlug = struct {
			set   bool
			value string
		}{}
		return "", nil
	}
	customSlug := false
	if c.nextSlug.set {
		if v := strings.TrimSpace(c.nextSlug.value); v != "" {
			slug = v
			customSlug = true
		}
		c.nextSlug = struct {
			set   bool
			value string
		}{}
	}
	if strings.TrimSpace(slug) == "" {
		slug = "cmd"
	}
	slug = sanitizeName(slug)
	baseDir := c.TestDir
	if c.StepDir != "" {
		baseDir = c.StepDir
	}
	commandsDir := filepath.Join(baseDir, "commands")
	if err := os.MkdirAll(commandsDir, 0o755); err != nil {
		return "", err
	}
	var dir string
	if customSlug {
		dir = filepath.Join(commandsDir, slug)
	} else {
		dir = filepath.Join(commandsDir, fmt.Sprintf("%03d-%s", seq, slug))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	c.LastCommandDir = dir
	return dir, nil
}

// captureCommand writes per-command artifacts (args, stdout, stderr, meta).
func (c *CLI) captureCommand(cmd *exec.Cmd, args []string, res Result, start, end time.Time) {
	dumps := c.pendingHTTPDumps
	c.pendingHTTPDumps = nil
	dir, err := c.allocateCommandDir(slugFromArgs(args))
	if err != nil {
		Warnf("capture: mkdir dir failed: %v", err)
		return
	}
	if dir == "" {
		return
	}
	// Write files
	_ = os.WriteFile(filepath.Join(dir, "command.txt"), []byte(strings.Join(cmd.Args, " ")+"\n"), 0o644)
	trimmedStdout := strings.TrimSpace(res.Stdout)
	if trimmedStdout != "" {
		trimmedStdout += "\n"
	}
	_ = os.WriteFile(
		filepath.Join(dir, "stdout.txt"),
		[]byte(RedactSensitiveCommandArtifactString(args, trimmedStdout)),
		0o644,
	)
	_ = os.WriteFile(
		filepath.Join(dir, "stderr.txt"),
		[]byte(RedactSensitiveCommandArtifactString(args, res.Stderr)),
		0o644,
	)
	c.movePendingLog(dir)
	c.writeHTTPDumps(dir, dumps)
	// Sanitized env snapshot
	envMap := map[string]string{}
	for _, kv := range cmd.Env {
		if i := strings.IndexByte(kv, '='); i > 0 {
			k := kv[:i]
			v := kv[i+1:]
			if isSensitiveName(k) {
				if v != "" {
					v = "***"
				}
			}
			envMap[k] = v
		}
	}
	if b, err := json.MarshalIndent(envMap, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "env.json"), b, 0o644)
	}
	// Meta JSON
	meta := struct {
		ExitCode   int       `json:"exit_code"`
		TimedOut   bool      `json:"timed_out"`
		Duration   string    `json:"duration"`
		Started    time.Time `json:"started"`
		Finished   time.Time `json:"finished"`
		Bin        string    `json:"bin"`
		WorkDir    string    `json:"work_dir"`
		Profile    string    `json:"profile"`
		ConfigDir  string    `json:"config_dir"`
		ConfigFile string    `json:"config_file"`
		Args       []string  `json:"args"`
	}{
		res.ExitCode,
		res.TimedOut,
		res.Duration.String(),
		start,
		end,
		c.BinPath,
		cmd.Dir,
		c.Profile,
		c.ConfigDir,
		profileConfigPath(c.ConfigDir),
		cmd.Args,
	}
	if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o644)
	}
	// Record the directory for potential observation attachments.
	c.LastCommandDir = dir
}

func (c *CLI) writeHTTPDumps(dir string, dumps []httpDump) {
	if dir == "" || len(dumps) == 0 {
		return
	}
	for i := range dumps {
		dumps[i].Body = sanitizeHTTPDumpBody(dumps[i].Body)
	}
	dumpDir := filepath.Join(dir, "http-dumps")
	if err := os.MkdirAll(dumpDir, 0o755); err != nil {
		Warnf("capture: mkdir http-dumps failed: %v", err)
		return
	}
	counters := map[string]int{}
	for _, d := range dumps {
		kind := strings.TrimSpace(d.Kind)
		if kind == "" {
			kind = "dump"
		}
		counters[kind]++
		name := fmt.Sprintf("%s-%03d.txt", kind, counters[kind])
		content := d.Body
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		outPath := filepath.Join(dumpDir, name)
		if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
			Warnf("capture: write http dump failed: %v", err)
		}
	}
}

func slugFromArgs(args []string) string {
	// Take first 1-2 positional tokens until a flag, join with '_'.
	var parts []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		parts = append(parts, a)
		if len(parts) == 2 {
			break
		}
	}
	if len(parts) == 0 {
		return "cmd"
	}
	// sanitize tokens
	s := strings.Join(parts, "_")
	return sanitizeName(s)
}

func hasOutputArg(args []string) bool {
	for i := range args {
		a := args[i]
		if a == "-o" {
			return true
		}
		if a == "--output" {
			return true
		}
		if strings.HasPrefix(a, "--output=") {
			return true
		}
		if strings.HasPrefix(a, "-o=") {
			return true
		}
	}
	return false
}

func supportsHarnessOutputArg(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "dump", "plan", "scaffold":
		return false
	default:
		return true
	}
}

func hasLogFileArg(args []string) bool {
	for i := range args {
		a := args[i]
		if a == "--log-file" {
			return true
		}
		if strings.HasPrefix(a, "--log-file=") {
			return true
		}
	}
	return false
}

func mergeEnvSlices(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(overrides))
	used := make(map[string]bool, len(overrides))
	for _, kv := range base {
		key, val, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		if ov, exists := overrides[key]; exists {
			out = append(out, fmt.Sprintf("%s=%s", key, ov))
			used[key] = true
			continue
		}
		out = append(out, fmt.Sprintf("%s=%s", key, val))
	}
	for k, v := range overrides {
		if used[k] {
			continue
		}
		out = append(out, fmt.Sprintf("%s=%s", k, v))
	}
	return out
}

// writeProfileConfig writes a minimal config.yaml under <cfgDir>/kongctl with the given profile defaults.
func writeProfileConfig(cfgDir, profile, output, logLevel string) error {
	appDir := filepath.Join(cfgDir, "kongctl")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return err
	}
	options := HTTPTransportOptionsFromEnv()
	konnectTarget, err := ResolveKonnectTargetFromEnv()
	if err != nil {
		return err
	}

	var y strings.Builder
	fmt.Fprintf(&y, "%s:\n", profile)
	fmt.Fprintf(&y, "  output: %s\n", output)
	fmt.Fprintf(&y, "  log-level: %s\n", logLevel)
	fmt.Fprintf(&y, "  http-timeout: %s\n", HTTPRequestTimeout())
	if options.TCPUserTimeout > 0 {
		fmt.Fprintf(&y, "  http-tcp-user-timeout: %s\n", options.TCPUserTimeout)
	}
	fmt.Fprintf(&y, "  http-disable-keepalives: %t\n", options.DisableKeepAlives)
	fmt.Fprintf(&y, "  http-recycle-connections-on-error: %t\n", options.RecycleConnectionsOnError)
	fmt.Fprintf(&y, "  konnect:\n")
	fmt.Fprintf(&y, "    http-retry-on-read-errors: true\n")
	fmt.Fprintf(&y, "    http-retry-max-attempts: 2\n")
	fmt.Fprintf(&y, "    http-retry-initial-interval: 1000\n")
	fmt.Fprintf(&y, "    http-retry-max-interval: 1000\n")
	fmt.Fprintf(&y, "    environment: %s\n", konnectTarget.Name)
	if strings.TrimSpace(os.Getenv(KonnectBaseURLEnvName)) != "" {
		fmt.Fprintf(&y, "    base-url: %s\n", konnectTarget.BaseURL)
	}
	if strings.TrimSpace(os.Getenv(KonnectBaseAuthURLEnvName)) != "" {
		fmt.Fprintf(&y, "    base-auth-url: %s\n", konnectTarget.BaseAuthURL)
	}
	if strings.TrimSpace(os.Getenv(KonnectMachineClientIDEnvName)) != "" {
		fmt.Fprintf(&y, "    machine-client-id: %s\n", konnectTarget.MachineClientID)
	}

	path := profileConfigPath(cfgDir)
	// Best-effort write; if file exists, do not overwrite.
	if _, err := os.Stat(path); err == nil {
		Debugf("Config exists, not overwriting: %s", path)
		return nil
	}
	if err := os.WriteFile(path, []byte(y.String()), fs.FileMode(0o644)); err != nil {
		Warnf("Failed to write profile config: %v", err)
		return err
	}
	Infof("Wrote profile config: %s", path)
	return nil
}

func (c *CLI) nextCommandLogPath() string {
	if strings.TrimSpace(c.ConfigDir) == "" {
		return ""
	}
	base := filepath.Join(c.ConfigDir, "logs")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return ""
	}
	c.logSeq++
	return filepath.Join(base, fmt.Sprintf("cmd-%06d.log", c.logSeq))
}

func (c *CLI) movePendingLog(dir string) {
	path := c.pendingLogPath
	c.pendingLogPath = ""
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(path) == "" {
		return
	}
	dst := filepath.Join(dir, "kongctl.log")
	if err := os.Rename(path, dst); err == nil {
		return
	}
	// Fallback: copy then remove if rename failed (e.g., cross-device)
	data, err := os.ReadFile(path)
	if err != nil {
		return // Don't remove source if we can't read it
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return // Don't remove source if copy failed
	}
	_ = os.Remove(path) // Only remove after successful copy
}

func extractHTTPDumps(stdout string) (string, []httpDump) {
	if strings.TrimSpace(stdout) == "" {
		return stdout, nil
	}
	if !strings.Contains(stdout, "request:\n") && !strings.Contains(stdout, "response:\n") &&
		!strings.Contains(stdout, "Error dumping") {
		return stdout, nil
	}
	var out strings.Builder
	var dumps []httpDump
	data := stdout
	// Only capture generic "Error: " lines when HTTP dumps are present to avoid false positives
	// from non-HTTP-related error messages in stdout
	captureGenericErrors := strings.Contains(stdout, "response:\n")
	for i := 0; i < len(data); {
		switch {
		case strings.HasPrefix(data[i:], "request:\n"):
			body, consumed := consumeHTTPDumpBlock(data[i+len("request:\n"):])
			if consumed == 0 {
				out.WriteString("request:\n")
				i += len("request:\n")
				continue
			}
			if looksLikeHTTPDump("request", body) {
				dumps = append(dumps, httpDump{Kind: "request", Body: body})
			} else {
				out.WriteString("request:\n")
				out.WriteString(body)
				if consumed >= 2 {
					out.WriteString("\n\n")
				}
			}
			i += len("request:\n") + consumed
			continue
		case strings.HasPrefix(data[i:], "response:\n"):
			body, consumed := consumeHTTPDumpBlock(data[i+len("response:\n"):])
			if consumed == 0 {
				out.WriteString("response:\n")
				i += len("response:\n")
				continue
			}
			if looksLikeHTTPDump("response", body) {
				dumps = append(dumps, httpDump{Kind: "response", Body: body})
			} else {
				out.WriteString("response:\n")
				out.WriteString(body)
				if consumed >= 2 {
					out.WriteString("\n\n")
				}
			}
			i += len("response:\n") + consumed
			continue
		case strings.HasPrefix(data[i:], "Error dumping"):
			line, consumed := readLine(data[i:])
			dumps = append(dumps, httpDump{Kind: "error", Body: line})
			i += consumed
			continue
		case captureGenericErrors && strings.HasPrefix(data[i:], "Error: "):
			line, consumed := readLine(data[i:])
			dumps = append(dumps, httpDump{Kind: "error", Body: line})
			i += consumed
			continue
		default:
			out.WriteByte(data[i])
			i++
		}
	}
	cleaned := out.String()
	if cleaned == "" {
		return "", dumps
	}
	return cleaned, dumps
}

func consumeHTTPDumpBlock(data string) (string, int) {
	if data == "" {
		return "", 0
	}
	idx := strings.Index(data, "\n\n")
	if idx == -1 {
		return data, len(data)
	}
	return data[:idx], idx + 2
}

func looksLikeHTTPDump(kind, payload string) bool {
	line := payload
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = line[:idx]
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}
	switch strings.ToLower(kind) {
	case "request":
		methods := []string{"GET ", "POST ", "PUT ", "PATCH ", "DELETE ", "OPTIONS ", "HEAD "}
		for _, m := range methods {
			if strings.HasPrefix(line, m) {
				return true
			}
		}
		return false
	case "response":
		return strings.HasPrefix(line, "HTTP/")
	default:
		return true
	}
}

func readLine(data string) (string, int) {
	if data == "" {
		return "", 0
	}
	if idx := strings.IndexByte(data, '\n'); idx >= 0 {
		return data[:idx], idx + 1
	}
	return data, len(data)
}

func sanitizeHTTPDumpBody(body string) string {
	if body == "" {
		return body
	}
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "authorization:") {
			prefixLen := len(line) - len(strings.TrimLeft(line, " \t"))
			prefix := ""
			if prefixLen > 0 {
				prefix = line[:prefixLen]
			}
			lines[i] = prefix + "Authorization: ***"
		}
	}
	return strings.Join(lines, "\n")
}
