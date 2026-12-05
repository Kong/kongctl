//go:build e2e

package scenario

// Scenario is the top-level schema parsed from scenario.yaml.
type Scenario struct {
	BaseInputsPath string            `yaml:"baseInputsPath"`
	LogLevel       string            `yaml:"log-level"`
	Env            map[string]string `yaml:"env"`
	Vars           map[string]any    `yaml:"vars"`
	Defaults       Defaults          `yaml:"defaults"`
	Test           ScenarioTest      `yaml:"test"`
	Steps          []Step            `yaml:"steps"`
}

type Defaults struct {
	Retry          Retry `yaml:"retry"`
	Mask           Mask  `yaml:"mask"`
	MaxConcurrency *int  `yaml:"maxConcurrency"`
}

type ScenarioTest struct {
	PrivateTempDirVar    string            `yaml:"privateTempDirVar"`
	CleanupResources     []CleanupResource `yaml:"cleanupResources"`
	MeshControlPlanes    []string          `yaml:"meshControlPlanes"`
	PersonalAccessTokens []string          `yaml:"personalAccessTokens"`
	Enabled              *bool             `yaml:"enabled"`
	EnabledByEnvVar      string            `yaml:"enabledByEnvVar"`
	RequiredEnvVars      []string          `yaml:"requiredEnvVars"`
	RequiresPAT          *bool             `yaml:"requiresPAT"`
	AssignedEnvironment  string            `yaml:"assignedEnvironment"`
	Maturity             string            `yaml:"maturity"`
	Info                 string            `yaml:"info"`
}

// CleanupResource reserves a generated resource name for this scenario run.
type CleanupResource struct {
	UseDefaultDirectory           bool     `yaml:"useDefaultDirectory,omitempty"`
	DefaultDirectoryNamespace     string   `yaml:"defaultDirectoryNamespace,omitempty"`
	Resource                      string   `yaml:"resource"`
	NameVar                       string   `yaml:"nameVar"`
	NameEnv                       string   `yaml:"nameEnv"`
	PrincipalAPIKeys              bool     `yaml:"principalAPIKeys,omitempty"`
	PrincipalGroups               bool     `yaml:"principalGroups,omitempty"`
	GroupNamespaces               []string `yaml:"groupNamespaces,omitempty"`
	RequireEmptyTrustedIDPs       bool     `yaml:"requireEmptyTrustedIdPs,omitempty"`
	RequireEmptyVaultDependencies bool     `yaml:"requireEmptyVaultDependencies,omitempty"`
}

type Retry struct {
	Attempts      int      `yaml:"attempts"`
	Interval      string   `yaml:"interval"`
	MaxInterval   string   `yaml:"maxInterval"`
	BackoffFactor float64  `yaml:"backoffFactor"`
	Jitter        string   `yaml:"jitter"`
	Only          []string `yaml:"only"`
	Never         []string `yaml:"never"`
}

type Mask struct {
	DropKeys []string `yaml:"dropKeys"`
}

type Step struct {
	Name                 string            `yaml:"name"`
	SkipInputs           bool              `yaml:"skipInputs"`
	InputOverlayDirs     []string          `yaml:"inputOverlayDirs"`
	InputOverlayOpsFiles []string          `yaml:"inputOverlayOpsFiles"`
	InputOverlayOps      []InlineOp        `yaml:"inputOverlayOps"`
	Env                  map[string]string `yaml:"env"`
	Mask                 Mask              `yaml:"mask"`
	Retry                Retry             `yaml:"retry"`
	MaxConcurrency       *int              `yaml:"maxConcurrency"`
	Commands             []Command         `yaml:"commands"`
}

// InlineOp allows targeted overlay operations to be declared directly in scenario.yaml.
type InlineOp struct {
	File  string         `yaml:"file"`
	Match string         `yaml:"match"`
	Set   map[string]any `yaml:"set"`
}

type Command struct {
	ReplanOnRetry  []string          `yaml:"replanOnRetry"`
	Name           string            `yaml:"name"`
	Run            []string          `yaml:"run"`
	Exec           []string          `yaml:"exec"`
	Timeout        string            `yaml:"timeout"`
	Stdin          string            `yaml:"stdin"`
	StdinFile      string            `yaml:"stdinFile"`
	Env            map[string]string `yaml:"env"`
	ResetOrg       bool              `yaml:"resetOrg"`
	ResetRegions   []string          `yaml:"resetOrgRegions"`
	Workdir        string            `yaml:"workdir"`
	Mask           Mask              `yaml:"mask"`
	Retry          Retry             `yaml:"retry"`
	Assertions     []Assertion       `yaml:"assertions"`
	ExpectFail     *ExpectedFailure  `yaml:"expectFailure"`
	Create         *CreateSpec       `yaml:"create"`
	Delete         *DeleteSpec       `yaml:"delete"`
	OutputFormat   string            `yaml:"outputFormat"`
	MaxConcurrency *int              `yaml:"maxConcurrency"`
	ParseAs        string            `yaml:"parseAs"`
	StdoutFile     string            `yaml:"stdoutFile"`
	RecordVar      *RecordVar        `yaml:"recordVar"`
	RecordVars     []RecordVar       `yaml:"recordVars"`
}

type CreateSpec struct {
	UseDefaultDirectory bool              `yaml:"useDefaultDirectory"`
	RecoverTeam         bool              `yaml:"recoverTeam"`
	Resource            string            `yaml:"resource"`
	Payload             CreatePayload     `yaml:"payload"`
	ExpectStatus        int               `yaml:"expectStatus"`
	RecordVar           *RecordVar        `yaml:"recordVar"`
	RecordVars          []RecordVar       `yaml:"recordVars"`
	EndpointParams      map[string]string `yaml:"endpointParams"`
}

type DeleteSpec struct {
	Resource       string            `yaml:"resource"`
	ExpectStatus   int               `yaml:"expectStatus"`
	RecordVar      *RecordVar        `yaml:"recordVar"`
	RecordVars     []RecordVar       `yaml:"recordVars"`
	EndpointParams map[string]string `yaml:"endpointParams"`
}

type CreatePayload struct {
	Inline map[string]any `yaml:"inline"`
	File   string         `yaml:"file"`
}

type RecordVar struct {
	Name         string `yaml:"name"`
	ResponsePath string `yaml:"responsePath"`
}

// ExpectedFailure describes the failure conditions that a command is expected to hit.
// When present, the command harness treats a non-zero exit as success if it matches
// the provided expectations.
type ExpectedFailure struct {
	ExitCode *int   `yaml:"exitCode"`
	Contains string `yaml:"contains"`
}

type Assertion struct {
	Name   string       `yaml:"name"`
	Source AssertionSrc `yaml:"source"`
	Select string       `yaml:"select"`
	Expect Expect       `yaml:"expect"`
	Mask   Mask         `yaml:"mask"`
	Retry  Retry        `yaml:"retry"`
}

type AssertionSrc struct {
	Plan     []string                 `yaml:"plan"`
	Get      string                   `yaml:"get"`
	Artifact *AssertionArtifactSource `yaml:"artifact"`
}

type AssertionArtifactSource struct {
	Path    string `yaml:"path"`
	Glob    string `yaml:"glob"`
	ParseAs string `yaml:"parseAs"`
}

type Expect struct {
	File     string         `yaml:"file"`
	Overlays []string       `yaml:"overlays"`
	Fields   map[string]any `yaml:"fields"`
}
