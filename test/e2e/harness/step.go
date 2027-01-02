//go:build e2e

package harness

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/util"
	"sigs.k8s.io/yaml"
)

// Step groups inputs, per-command captures, and checks under a per-step directory.
// Example layout:
// <TestDir>/steps/001-init/{inputs,commands,checks.log}
type Step struct {
	Name       string
	Dir        string
	InputsDir  string
	ChecksPath string
	cli        *CLI
}

type CreateResourceOptions struct {
	DefaultDirectoryID string
	RecoverTeam        bool
	Slug               string
	ExpectStatus       int
	PathParams         map[string]string
}

type CreateResourceResult struct {
	Status   int
	Body     []byte
	Parsed   any
	Method   string
	URL      string
	Duration time.Duration
	TimedOut bool
}

type DeleteResourceOptions struct {
	Slug         string
	ExpectStatus int
	PathParams   map[string]string
}

type DeleteResourceResult struct {
	Status   int
	Body     []byte
	Parsed   any
	Method   string
	URL      string
	Duration time.Duration
	TimedOut bool
}

// NewStep initializes a new step directory under the CLI's TestDir and
// sets the CLI to capture command artifacts under this step. Command numbering
// is reset for readability within the step.
func NewStep(t *testing.T, cli *CLI, name string) (*Step, error) {
	t.Helper()
	if cli == nil {
		return nil, fmt.Errorf("nil cli")
	}
	if cli.TestDir == "" {
		return nil, fmt.Errorf("cli.TestDir not set")
	}
	dir := filepath.Join(cli.TestDir, "steps", sanitizeName(name))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	inputs := filepath.Join(dir, "inputs")
	if err := os.MkdirAll(inputs, 0o755); err != nil {
		return nil, err
	}
	s := &Step{
		Name:       name,
		Dir:        dir,
		InputsDir:  inputs,
		ChecksPath: filepath.Join(dir, "checks.log"),
		cli:        cli,
	}
	// Point CLI captures at this step and reset command sequence.
	cli.StepDir = dir
	cli.cmdSeq = 0
	Infof("Step initialized: %s", dir)
	return s, nil
}

// SaveJSON writes v as pretty JSON to a file relative to the step directory.
func (s *Step) SaveJSON(rel string, v any) error {
	if s == nil {
		return fmt.Errorf("nil step")
	}
	path := filepath.Join(s.Dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// AppendCheck appends a human-readable assertion message to checks.log.
func (s *Step) AppendCheck(format string, args ...any) {
	if s == nil || s.ChecksPath == "" {
		return
	}
	msg := sanitizeCheckMessage(fmt.Sprintf(format, args...))
	f, err := os.OpenFile(s.ChecksPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(msg + "\n")
}

// WriteObservation writes a single observation.json tied to the last executed command under
// <step>/commands/<SEQ>-<slug>/observation.json.
// - For list-like reads, pass all (full parsed result), target (filtered subset), and optional selector.
// - For other cases, consider WriteApplyObservation for apply summaries.
func (s *Step) WriteObservation(all any, target any, selector any) error {
	if s == nil || s.cli == nil || s.cli.LastCommandDir == "" {
		return fmt.Errorf("no last command directory available for observations")
	}
	obsPath := filepath.Join(s.cli.LastCommandDir, "observation.json")
	payload := map[string]any{
		"type":   "list_observation",
		"all":    all,
		"target": target,
	}
	if selector != nil {
		payload["selector"] = selector
	}
	return s.writePrettyJSON(obsPath, payload)
}

func (s *Step) writePrettyJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func (s *Step) writePrettyRedactedJSON(path string, v any) error {
	return s.writePrettyJSON(path, redactSensitiveJSON(v))
}

// WriteApplyObservation records an apply summary as observation.json in the last command directory.
// The value 'summary' is typically the decoded apply response struct used in tests.
func (s *Step) WriteApplyObservation(summary any) error {
	if s == nil || s.cli == nil || s.cli.LastCommandDir == "" {
		return fmt.Errorf("no last command directory available for observations")
	}
	obsPath := filepath.Join(s.cli.LastCommandDir, "observation.json")
	payload := map[string]any{
		"type": "apply_summary",
		"data": summary,
	}
	return s.writePrettyJSON(obsPath, payload)
}

// CopyInput copies a file from src into the step inputs directory as dstName and returns the destination path.
func (s *Step) CopyInput(src, dstName string) (string, error) {
	if s == nil {
		return "", fmt.Errorf("nil step")
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	dstPath := filepath.Join(s.InputsDir, dstName)
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return "", err
	}
	out, err := os.Create(dstPath)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return "", err
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	return dstPath, nil
}

// ExpectFromYAML unmarshals a YAML file into out. Useful for deriving expectations from inputs.
func (s *Step) ExpectFromYAML(path string, out any) error {
	if s == nil {
		return fmt.Errorf("nil step")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(b, out)
}

// ApplySummary is the parsed structure used by tests for apply assertions.
type ApplySummary struct {
	Execution struct {
		DryRun bool `json:"dry_run"`
	} `json:"execution"`
	Summary struct {
		Applied      int    `json:"applied"`
		Failed       int    `json:"failed"`
		Status       string `json:"status"`
		TotalChanges int    `json:"total_changes"`
	} `json:"summary"`
}

// Apply runs kongctl apply for the provided manifests, records an apply_summary observation,
// and returns the parsed summary for assertions.
func (s *Step) Apply(manifests ...string) (ApplySummary, error) {
	var out ApplySummary
	if s == nil || s.cli == nil {
		return out, fmt.Errorf("nil step/cli")
	}
	args := []string{"apply"}
	for _, m := range manifests {
		args = append(args, "-f", m)
	}
	args = append(args, "--auto-approve")
	res, err := s.cli.RunJSON(context.Background(), &out, args...)
	if err != nil {
		_ = res
		return out, err
	}
	_ = s.WriteApplyObservation(out)
	return out, nil
}

// GetAndObserve runs kongctl get <resource>, decodes into out, and writes a list_observation with the provided selector.
func (s *Step) GetAndObserve(resource string, out any, selector any) error {
	if s == nil || s.cli == nil {
		return fmt.Errorf("nil step/cli")
	}
	if _, err := s.cli.RunJSON(context.Background(), out, "get", resource); err != nil {
		return err
	}
	return s.WriteObservation(out, nil, selector)
}

type resourceEndpoint struct {
	Method        string
	Path          string
	ParamKeys     []string
	UUIDParam     string
	SuccessStatus int
	UseGlobal     bool // Use global URL instead of regional URL; necessary for Identity API resources
}

func (re resourceEndpoint) expandPath(params map[string]string) (string, error) {
	path := re.Path
	if len(re.ParamKeys) == 0 {
		if strings.Contains(path, "{") {
			return "", fmt.Errorf("endpoint path %q contains placeholders but no parameters provided", path)
		}
		return path, nil
	}

	for _, key := range re.ParamKeys {
		value, ok := params[key]
		if !ok {
			return "", fmt.Errorf("missing endpoint parameter %q", key)
		}
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return "", fmt.Errorf("endpoint parameter %q resolved to empty string", key)
		}
		if key == re.UUIDParam && !util.IsValidUUID(trimmed) {
			return "", fmt.Errorf("endpoint parameter %q must be a UUID", key)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", url.PathEscape(trimmed))
	}

	if strings.Contains(path, "{") {
		return "", fmt.Errorf("endpoint path still contains placeholders after substitution: %q", path)
	}

	return path, nil
}

var createResourceEndpoints = map[string]resourceEndpoint{
	"mesh-control-plane": {Method: http.MethodPost, Path: "/v3/mesh/control-planes"},
	"portal":             {Method: http.MethodPost, Path: "/v3/portals"},
	"portals":            {Method: http.MethodPost, Path: "/v3/portals"},
	"portal-page": {
		Method:    http.MethodPost,
		Path:      "/v3/portals/{portalId}/pages",
		ParamKeys: []string{"portalId"},
	},
	"api":                  {Method: http.MethodPost, Path: "/v3/apis"},
	"apis":                 {Method: http.MethodPost, Path: "/v3/apis"},
	"auth-strategy":        {Method: http.MethodPost, Path: "/v2/application-auth-strategies"},
	"auth_strategy":        {Method: http.MethodPost, Path: "/v2/application-auth-strategies"},
	"authstrategy":         {Method: http.MethodPost, Path: "/v2/application-auth-strategies"},
	"dcr-provider":         {Method: http.MethodPost, Path: "/v2/dcr-providers"},
	"dcr_provider":         {Method: http.MethodPost, Path: "/v2/dcr-providers"},
	"identity_auth_server": {Method: http.MethodPost, Path: "/v1/auth-servers"},
	"identity_auth_server_scope": {
		Method: http.MethodPost, Path: "/v1/auth-servers/{authServerId}/scopes",
		ParamKeys: []string{"authServerId"},
	},
	"identity_auth_server_claim": {
		Method: http.MethodPost, Path: "/v1/auth-servers/{authServerId}/claims",
		ParamKeys: []string{"authServerId"},
	},
	"identity_auth_server_client": {
		Method: http.MethodPost, Path: "/v1/auth-servers/{authServerId}/clients",
		ParamKeys: []string{"authServerId"},
	},
	"identity_auth_server_client_secret": {
		Method: http.MethodPost, Path: "/v1/auth-servers/{authServerId}/clients/{clientId}/secrets",
		ParamKeys: []string{"authServerId", "clientId"},
	},
	string(resources.ResourceTypeIdentityGroup): {
		Method: http.MethodPost, Path: "/v2/directories/{directoryId}/groups", ParamKeys: []string{"directoryId"},
	},
	string(resources.ResourceTypeIdentityGroupMembership): {
		Method: http.MethodPost, Path: "/v2/directories/{directoryId}/groups/{groupId}/membership",
		ParamKeys: []string{"directoryId", "groupId"},
	},
	"identity_directory": {Method: http.MethodPost, Path: "/v2/directories"},
	"identity_principal": {
		Method: http.MethodPost, Path: "/v2/directories/{directoryId}/principals",
		ParamKeys: []string{"directoryId"},
	},
	"dcrprovider":   {Method: http.MethodPost, Path: "/v2/dcr-providers"},
	"dashboard":     {Method: http.MethodPost, Path: "/v2/dashboards"},
	"dashboards":    {Method: http.MethodPost, Path: "/v2/dashboards"},
	"control-plane": {Method: http.MethodPost, Path: "/v2/control-planes"},
	"control_plane": {Method: http.MethodPost, Path: "/v2/control-planes"},
	"controlplane":  {Method: http.MethodPost, Path: "/v2/control-planes"},
	"control_plane_group_membership": {
		Method:        http.MethodPut,
		Path:          "/v2/control-planes/{controlPlaneId}/group-memberships",
		ParamKeys:     []string{"controlPlaneId"},
		UUIDParam:     "controlPlaneId",
		SuccessStatus: http.StatusNoContent,
	},
	"gateway-service": {
		Method:    http.MethodPost,
		Path:      "/v2/control-planes/{controlPlaneId}/core-entities/services",
		ParamKeys: []string{"controlPlaneId"},
	},
	"gateway_service": {
		Method:    http.MethodPost,
		Path:      "/v2/control-planes/{controlPlaneId}/core-entities/services",
		ParamKeys: []string{"controlPlaneId"},
	},
	"gatewayservice": {
		Method:    http.MethodPost,
		Path:      "/v2/control-planes/{controlPlaneId}/core-entities/services",
		ParamKeys: []string{"controlPlaneId"},
	},
	"core-entity-service": {
		Method:    http.MethodPost,
		Path:      "/v2/control-planes/{controlPlaneId}/core-entities/services",
		ParamKeys: []string{"controlPlaneId"},
	},
	"portal-team-developer": {
		Method:    http.MethodPost,
		Path:      "/v3/portals/{portalId}/teams/{teamId}/developers",
		ParamKeys: []string{"portalId", "teamId"},
	},
	"portal_team_developer": {
		Method:    http.MethodPost,
		Path:      "/v3/portals/{portalId}/teams/{teamId}/developers",
		ParamKeys: []string{"portalId", "teamId"},
	},
	"system-account": {Method: http.MethodPost, Path: "/v3/system-accounts", UseGlobal: true},
	"system_account": {Method: http.MethodPost, Path: "/v3/system-accounts", UseGlobal: true},
	"systemaccount":  {Method: http.MethodPost, Path: "/v3/system-accounts", UseGlobal: true},
	"system-account-access-token": {
		Method:    http.MethodPost,
		Path:      "/v3/system-accounts/{systemAccountId}/access-tokens",
		ParamKeys: []string{"systemAccountId"},
		UseGlobal: true,
	},
	"system_account_access_token": {
		Method:    http.MethodPost,
		Path:      "/v3/system-accounts/{systemAccountId}/access-tokens",
		ParamKeys: []string{"systemAccountId"},
		UseGlobal: true,
	},
	"systemaccountaccesstoken": {
		Method:    http.MethodPost,
		Path:      "/v3/system-accounts/{systemAccountId}/access-tokens",
		ParamKeys: []string{"systemAccountId"},
		UseGlobal: true,
	},
	"organization_teams": {Method: http.MethodPost, Path: "/v3/teams", UseGlobal: true},
	"organization_team":  {Method: http.MethodPost, Path: "/v3/teams", UseGlobal: true},
	"team":               {Method: http.MethodPost, Path: "/v3/teams", UseGlobal: true},
	"event-gateway":      {Method: http.MethodPost, Path: "/v1/event-gateways"},
	"event_gateway":      {Method: http.MethodPost, Path: "/v1/event-gateways"},
	"eventgateway":       {Method: http.MethodPost, Path: "/v1/event-gateways"},
	"event-gateway-backend-cluster": {
		Method:    http.MethodPost,
		Path:      "/v1/event-gateways/{gatewayId}/backend-clusters",
		ParamKeys: []string{"gatewayId"},
	},
	"event_gateway_backend_cluster": {
		Method:    http.MethodPost,
		Path:      "/v1/event-gateways/{gatewayId}/backend-clusters",
		ParamKeys: []string{"gatewayId"},
	},
	"eventgatewaybackendcluster": {
		Method:    http.MethodPost,
		Path:      "/v1/event-gateways/{gatewayId}/backend-clusters",
		ParamKeys: []string{"gatewayId"},
	},
	"event-gateway-virtual-cluster": {
		Method:    http.MethodPost,
		Path:      "/v1/event-gateways/{gatewayId}/virtual-clusters",
		ParamKeys: []string{"gatewayId"},
	},
	"event_gateway_virtual_cluster": {
		Method:    http.MethodPost,
		Path:      "/v1/event-gateways/{gatewayId}/virtual-clusters",
		ParamKeys: []string{"gatewayId"},
	},
	"eventgatewayvirtualcluster": {
		Method:    http.MethodPost,
		Path:      "/v1/event-gateways/{gatewayId}/virtual-clusters",
		ParamKeys: []string{"gatewayId"},
	},
	"ai-gateway":  {Method: http.MethodPost, Path: "/v1/ai-gateways"},
	"ai_gateway":  {Method: http.MethodPost, Path: "/v1/ai-gateways"},
	"ai-gateways": {Method: http.MethodPost, Path: "/v1/ai-gateways"},
	"ai_gateways": {Method: http.MethodPost, Path: "/v1/ai-gateways"},
	"aigw":        {Method: http.MethodPost, Path: "/v1/ai-gateways"},
	"ai-gateway-consumer-group": {
		Method:    http.MethodPost,
		Path:      "/v1/ai-gateways/{gatewayId}/consumer-groups",
		ParamKeys: []string{"gatewayId"},
	},
	"audit-log-destination": {
		Method:    http.MethodPost,
		Path:      "/v3/audit-log-destinations",
		UseGlobal: true,
	},
	"audit_log_destination": {
		Method:    http.MethodPost,
		Path:      "/v3/audit-log-destinations",
		UseGlobal: true,
	},
	"auditlogdestination": {
		Method:    http.MethodPost,
		Path:      "/v3/audit-log-destinations",
		UseGlobal: true,
	},
}

var deleteResourceEndpoints = map[string]resourceEndpoint{
	"mesh-control-plane": {
		Method:    http.MethodDelete,
		Path:      "/v3/mesh/control-planes/{meshControlPlaneId}",
		ParamKeys: []string{"meshControlPlaneId"},
	},
	"portal-application-registration": {
		Method:    http.MethodDelete,
		Path:      "/v3/portals/{portalId}/applications/{applicationId}/registrations/{registrationId}",
		ParamKeys: []string{"portalId", "applicationId", "registrationId"},
	},
	"portal_application_registration": {
		Method:    http.MethodDelete,
		Path:      "/v3/portals/{portalId}/applications/{applicationId}/registrations/{registrationId}",
		ParamKeys: []string{"portalId", "applicationId", "registrationId"},
	},
	"portalapplicationregistration": {
		Method:    http.MethodDelete,
		Path:      "/v3/portals/{portalId}/applications/{applicationId}/registrations/{registrationId}",
		ParamKeys: []string{"portalId", "applicationId", "registrationId"},
	},
	"portal-application": {
		Method:    http.MethodDelete,
		Path:      "/v3/portals/{portalId}/applications/{applicationId}",
		ParamKeys: []string{"portalId", "applicationId"},
	},
	"portal_application": {
		Method:    http.MethodDelete,
		Path:      "/v3/portals/{portalId}/applications/{applicationId}",
		ParamKeys: []string{"portalId", "applicationId"},
	},
	"portalapplication": {
		Method:    http.MethodDelete,
		Path:      "/v3/portals/{portalId}/applications/{applicationId}",
		ParamKeys: []string{"portalId", "applicationId"},
	},
	"audit-log-destination": {
		Method:    http.MethodDelete,
		Path:      "/v2/audit-log-destinations/{destinationId}",
		ParamKeys: []string{"destinationId"},
	},
	"audit_log_destination": {
		Method:    http.MethodDelete,
		Path:      "/v2/audit-log-destinations/{destinationId}",
		ParamKeys: []string{"destinationId"},
	},
	"auditlogdestination": {
		Method:    http.MethodDelete,
		Path:      "/v2/audit-log-destinations/{destinationId}",
		ParamKeys: []string{"destinationId"},
	},
}

func defaultStatusForMethod(method string) int {
	switch method {
	case http.MethodPost:
		return http.StatusCreated
	case http.MethodDelete:
		return http.StatusNoContent
	default:
		return http.StatusOK
	}
}

type resourceRequestOptions struct {
	// DiagnosticsOnly reuses ArtifactDir and omits inventory payload artifacts.
	DiagnosticsOnly bool
	ArtifactDir     string
	Context         context.Context
	Slug            string
	ExpectStatus    int
	PathParams      map[string]string
	SlugPrefix      string
}

type resourceRequestResult struct {
	BodyReadFailed bool
	Status         int
	Body           []byte
	Parsed         any
	Method         string
	URL            string
	Duration       time.Duration
	TimedOut       bool
}

// CreateResource issues an authenticated Konnect API call to create an unmanaged resource and
// records artifacts under the current step similar to CLI commands.
func (s *Step) CreateResource(resource string, body []byte, opts CreateResourceOptions) (CreateResourceResult, error) {
	var desired map[string]any
	var marker string
	endpoint := createResourceEndpoints[strings.ToLower(strings.TrimSpace(resource))]
	endpoints := createResourceEndpoints
	if opts.DefaultDirectoryID != "" {
		if resource != string(resources.ResourceTypeIdentityDirectory) || !util.IsValidUUID(opts.DefaultDirectoryID) {
			return CreateResourceResult{}, fmt.Errorf("default directory fixture requires an identity directory UUID")
		}
		var configured map[string]any
		if err := json.Unmarshal(body, &configured); err != nil || configured["name"] != "default" {
			return CreateResourceResult{}, fmt.Errorf("default directory fixture requires name default")
		}
		desired := identityDirectoryBaseline(false)
		maps.Copy(desired, configured)
		var err error
		body, err = json.Marshal(desired)
		if err != nil {
			return CreateResourceResult{}, err
		}
		endpoints = map[string]resourceEndpoint{resource: {
			Method: http.MethodPut, Path: "/v2/directories/" + opts.DefaultDirectoryID,
		}}
		opts.ExpectStatus = http.StatusOK
	}
	if opts.RecoverTeam {
		if endpoint.Path != "/v3/teams" {
			return CreateResourceResult{}, fmt.Errorf("recoverTeam is only supported for organization teams")
		}
		var err error
		body, desired, marker, err = markTeamCreate(body)
		if err != nil {
			return CreateResourceResult{}, err
		}
	}

	result, err := s.requestResource(
		resource,
		body,
		endpoints,
		resourceRequestOptions{
			Slug:         opts.Slug,
			ExpectStatus: opts.ExpectStatus,
			PathParams:   opts.PathParams,
			SlugPrefix:   "create",
		},
	)
	if err != nil && result.Method == http.MethodPost && (result.Status == 0 || result.Status >= 500 ||
		(result.Status >= 200 && result.Status < 300 && result.BodyReadFailed)) {
		if marker != "" {
			recovered, recoveryErr := s.recoverTeamCreate(desired, marker, 30*time.Second)
			if recoveryErr == nil {
				result = recovered
				err = nil
			} else {
				err = &CreateOutcomeUnknownError{Cause: recoveryErr}
			}
		} else {
			err = &CreateOutcomeUnknownError{Cause: err}
		}
	}
	return CreateResourceResult{
		Status:   result.Status,
		Body:     result.Body,
		Parsed:   result.Parsed,
		Method:   result.Method,
		URL:      result.URL,
		Duration: result.Duration,
		TimedOut: result.TimedOut,
	}, err
}

// DeleteResource issues an authenticated Konnect API call to delete an unmanaged resource and
// records artifacts under the current step similar to CLI commands.
func (s *Step) DeleteResource(resource string, opts DeleteResourceOptions) (DeleteResourceResult, error) {
	result, err := s.requestResource(
		resource,
		nil,
		deleteResourceEndpoints,
		resourceRequestOptions{
			Slug:         opts.Slug,
			ExpectStatus: opts.ExpectStatus,
			PathParams:   opts.PathParams,
			SlugPrefix:   "delete",
		},
	)
	return DeleteResourceResult{
		Status:   result.Status,
		Body:     result.Body,
		Parsed:   result.Parsed,
		Method:   result.Method,
		URL:      result.URL,
		Duration: result.Duration,
		TimedOut: result.TimedOut,
	}, err
}

func (s *Step) requestResource(
	resource string,
	body []byte,
	endpoints map[string]resourceEndpoint,
	opts resourceRequestOptions,
) (result resourceRequestResult, err error) {
	if s == nil || s.cli == nil {
		return result, fmt.Errorf("nil step/cli")
	}
	endpoint, ok := endpoints[strings.ToLower(strings.TrimSpace(resource))]
	if !ok {
		return result, fmt.Errorf("unsupported resource %q", resource)
	}
	pathParams := opts.PathParams
	if pathParams == nil {
		pathParams = map[string]string{}
	}
	path, err := endpoint.expandPath(pathParams)
	if err != nil {
		return result, err
	}
	slug := opts.Slug
	if strings.TrimSpace(slug) == "" {
		slugPrefix := strings.TrimSpace(opts.SlugPrefix)
		if slugPrefix == "" {
			slugPrefix = strings.ToLower(endpoint.Method)
		}
		slug = fmt.Sprintf("%s-%s", slugPrefix, sanitizeName(resource))
	}
	dir := opts.ArtifactDir
	if !opts.DiagnosticsOnly {
		dir, err = s.cli.allocateCommandDir(slug)
		if err != nil {
			return result, err
		}
	}
	baseURL, err := KonnectBaseURL()
	if err != nil {
		return result, err
	}
	if endpoint.UseGlobal {
		baseURL, err = KonnectBaseAuthURL()
		if err != nil {
			return result, err
		}
	}
	fullURL := strings.TrimRight(baseURL, "/") + path
	token := os.Getenv("KONGCTL_E2E_KONNECT_PAT")
	if token == "" {
		return result, fmt.Errorf("KONGCTL_E2E_KONNECT_PAT not set")
	}
	timeout := HTTPRequestTimeout()
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, finishTrace := traceSyntheticRequest(ctx, dir)
	defer finishTrace()
	req, err := http.NewRequestWithContext(ctx, endpoint.Method, fullURL, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	client := newHTTPClient(timeout)
	defer client.CloseIdleConnections()
	result.Method = endpoint.Method
	result.URL = fullURL
	start := time.Now()
	defer func() {
		result.Duration = time.Since(start)
		if err != nil {
			result.TimedOut = IsTimeoutRetry(err, err.Error())
			metadata, _ := json.Marshal(map[string]any{
				"method": result.Method, "http_status": result.Status,
				"duration_ms": result.Duration.Milliseconds(), "timed_out": result.TimedOut,
			})
			if dir != "" {
				_ = os.WriteFile(filepath.Join(dir, "failure.json"), metadata, 0o600)
			}
		}
	}()
	resp, err := client.Do(req)
	defer func() { s.cli.observeHTTP(req, resp, err, start, timeout) }()
	result.Duration = time.Since(start)
	errDetail := ""
	if err != nil {
		errDetail = err.Error()
	}
	result.TimedOut = IsTimeoutRetry(err, errDetail)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	result.Status = resp.StatusCode
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		result.BodyReadFailed = true
		return result, fmt.Errorf("failed to read response body: %w", err)
	}
	duration := result.Duration
	end := time.Now()
	result.Status = resp.StatusCode
	result.Body = append([]byte(nil), bodyBytes...)
	result.Method = endpoint.Method
	result.URL = fullURL
	if len(bodyBytes) > 0 {
		var parsed any
		if err := json.Unmarshal(bodyBytes, &parsed); err == nil {
			result.Parsed = parsed
		}
	}
	expect := cmp.Or(opts.ExpectStatus, endpoint.SuccessStatus, defaultStatusForMethod(endpoint.Method))
	if resp.StatusCode != expect {
		snippet := strings.TrimSpace(string(bodyBytes))
		if len(snippet) > 2048 {
			snippet = snippet[:2048] + "…"
		}
		return result, fmt.Errorf(
			"unexpected status %d (expected %d): %w",
			resp.StatusCode,
			expect,
			&httpError{status: resp.StatusCode, body: snippet, header: resp.Header.Clone()},
		)
	}
	if opts.DiagnosticsOnly {
		return result, nil
	}
	if dir != "" {
		_ = os.WriteFile(
			filepath.Join(dir, "command.txt"),
			fmt.Appendf(nil, "HTTP %s %s\n", endpoint.Method, fullURL),
			0o644,
		)
		if len(body) > 0 {
			var reqObj any
			if err := json.Unmarshal(body, &reqObj); err == nil {
				_ = s.writePrettyRedactedJSON(filepath.Join(dir, "request.json"), reqObj)
			} else {
				_ = os.WriteFile(filepath.Join(dir, "request.json"), body, 0o644)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "stdout.txt"), redactSensitiveJSONBytes(bodyBytes), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "stderr.txt"), []byte{}, 0o644)
		envMap := snapshotEnv(os.Environ())
		if b, err := json.MarshalIndent(envMap, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "env.json"), b, 0o644)
		}
		meta := map[string]any{
			"method":   endpoint.Method,
			"url":      fullURL,
			"status":   resp.StatusCode,
			"duration": duration.String(),
			"started":  start,
			"finished": end,
		}
		if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o644)
		}
		if result.Parsed != nil {
			_ = s.writePrettyRedactedJSON(filepath.Join(dir, "response.json"), result.Parsed)
		} else if len(bodyBytes) > 0 {
			_ = os.WriteFile(filepath.Join(dir, "response.json"), redactSensitiveJSONBytes(bodyBytes), 0o644)
		}
		obs := map[string]any{
			"type":   "http_observation",
			"status": resp.StatusCode,
			"data":   result.Parsed,
		}
		_ = s.writePrettyRedactedJSON(filepath.Join(dir, "observation.json"), obs)
		// ensure LastCommandDir reflects this synthetic command
		s.cli.LastCommandDir = dir
	}
	return result, nil
}

// GetKonnectJSON performs an HTTP GET to the Konnect API and records a synthetic command
// with a single observation.json under the step's commands directory.
// - name: slug used in the command folder (e.g., "get_publication")
// - path: request path starting with '/v3/...'
// - out: decoded JSON target
// - selector: optional map describing the filter/identifiers used
func (s *Step) GetKonnectJSON(name string, path string, out any, selector any) error {
	if s == nil || s.cli == nil {
		return fmt.Errorf("nil step/cli")
	}
	baseDir := s.cli.TestDir
	if s.cli.StepDir != "" {
		baseDir = s.cli.StepDir
	}
	commandsDir := filepath.Join(baseDir, "commands")
	if err := os.MkdirAll(commandsDir, 0o755); err != nil {
		return err
	}
	seq := s.cli.cmdSeq
	s.cli.cmdSeq++
	slug := sanitizeName(name)
	dir := filepath.Join(commandsDir, fmt.Sprintf("%03d-%s", seq, slug))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	baseURL, err := KonnectBaseURL()
	if err != nil {
		return err
	}
	fullURL := strings.TrimRight(baseURL, "/") + path
	token := os.Getenv("KONGCTL_E2E_KONNECT_PAT")
	if token == "" {
		return fmt.Errorf("KONGCTL_E2E_KONNECT_PAT not set")
	}

	// Write command.txt
	_ = os.WriteFile(filepath.Join(dir, "command.txt"), []byte("HTTP GET "+fullURL+"\n"), 0o644)

	// Execute request
	client := newHTTPClient(HTTPRequestTimeout())
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	start := time.Now()
	resp, err := client.Do(req)
	dur := time.Since(start)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	// stdout/stderr
	_ = os.WriteFile(filepath.Join(dir, "stdout.txt"), body, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "stderr.txt"), []byte{}, 0o644)

	// env.json (sanitized)
	if b, err := json.MarshalIndent(snapshotEnv(os.Environ()), "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "env.json"), b, 0o644)
	}

	// meta.json
	meta := map[string]any{
		"method":   http.MethodGet,
		"url":      fullURL,
		"status":   resp.StatusCode,
		"duration": dur.String(),
		"started":  start,
		"finished": time.Now(),
	}
	if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o644)
	}

	// Decode body into out (best-effort)
	var decodeErr error
	if len(body) > 0 && out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			decodeErr = err
		}
	}

	// observation.json
	obs := map[string]any{
		"type":     "http_observation",
		"data":     out,
		"selector": selector,
		"status":   resp.StatusCode,
	}
	if b, err := json.MarshalIndent(obs, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "observation.json"), b, 0o644)
	}

	// record LastCommandDir for consistency
	s.cli.LastCommandDir = dir

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if decodeErr != nil {
			return fmt.Errorf(
				"http %d; decode error: %w",
				resp.StatusCode,
				&httpError{status: resp.StatusCode, body: decodeErr.Error(), header: resp.Header.Clone()},
			)
		}
		return &httpError{status: resp.StatusCode, body: string(body), header: resp.Header.Clone()}
	}
	if decodeErr != nil {
		return decodeErr
	}
	return nil
}

func snapshotEnv(environ []string) map[string]string {
	envMap := map[string]string{}
	for _, kv := range environ {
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
	return envMap
}

func sanitizeCheckMessage(msg string) string {
	fields := strings.Fields(msg)
	for i, field := range fields {
		key, value, ok := strings.Cut(field, "=")
		if !ok || value == "" || !isSensitiveName(strings.TrimPrefix(key, "SET VAR: ")) {
			continue
		}
		fields[i] = key + "=***"
	}
	if len(fields) == 0 {
		return msg
	}
	return strings.Join(fields, " ")
}

func redactSensitiveJSONBytes(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return data
	}
	redacted := redactSensitiveJSON(parsed)
	out, err := json.MarshalIndent(redacted, "", "  ")
	if err != nil {
		return data
	}
	out = append(out, '\n')
	return out
}

// RedactSensitiveCommandArtifactString redacts sensitive command output before
// it is persisted as a test artifact. It does not alter the in-memory command
// result used by assertions.
func RedactSensitiveCommandArtifactString(args []string, data string) string {
	if strings.TrimSpace(data) == "" {
		return data
	}

	redactedJSON := redactSensitiveJSONBytes([]byte(data))
	redacted := string(redactedJSON)
	if isCreateTokenCommand(args) && outputLooksLikeRawSecret(redacted) {
		return preserveFinalNewline(data, "***")
	}
	if json.Valid(redactedJSON) {
		return redacted
	}

	lines := strings.Split(redacted, "\n")
	changed := false
	for i, line := range lines {
		replacement, ok := redactSensitiveArtifactLine(line)
		if !ok {
			continue
		}
		lines[i] = replacement
		changed = true
	}
	if !changed {
		return redacted
	}
	return strings.Join(lines, "\n")
}

// RedactSensitiveCommandArtifactValue redacts sensitive assertion values before
// they are written to observed/expected artifact JSON.
func RedactSensitiveCommandArtifactValue(args []string, value any) any {
	return redactSensitiveCommandArtifactValue(args, value)
}

func redactSensitiveCommandArtifactValue(args []string, value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			if isSensitiveName(key) && child != nil {
				out[key] = "***"
				continue
			}
			if key == "stdout" {
				if raw, ok := child.(string); ok {
					out[key] = RedactSensitiveCommandArtifactString(args, raw)
					continue
				}
			}
			out[key] = redactSensitiveCommandArtifactValue(args, child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = redactSensitiveCommandArtifactValue(args, v[i])
		}
		return out
	case string:
		if isCreateTokenCommand(args) && outputLooksLikeRawSecret(v) {
			return RedactSensitiveCommandArtifactString(args, v)
		}
		return value
	default:
		return value
	}
}

func redactSensitiveArtifactLine(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return line, false
	}

	if before, after, ok := strings.Cut(trimmed, ":"); ok && isSensitiveName(before) && strings.TrimSpace(after) != "" {
		return leadingWhitespace(line) + before + ": ***", true
	}

	if !strings.HasPrefix(trimmed, "export ") {
		return line, false
	}
	assignment := strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
	name, _, ok := strings.Cut(assignment, "=")
	if !ok || strings.TrimSpace(name) == "" || !isSensitiveName(name) {
		return line, false
	}
	return leadingWhitespace(line) + "export " + strings.TrimSpace(name) + "=***", true
}

func leadingWhitespace(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func isCreateTokenCommand(args []string) bool {
	words := commandWords(args)
	for i, word := range words {
		if word != "create" {
			continue
		}
		for _, resource := range words[i+1:] {
			switch resource {
			case "pat", "pats", "spat", "spats":
				return true
			}
		}
	}
	return false
}

func commandWords(args []string) []string {
	words := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			break
		}
		clean := strings.ToLower(strings.TrimSpace(arg))
		if clean == "" {
			continue
		}
		words = append(words, clean)
	}
	return words
}

func outputLooksLikeRawSecret(data string) bool {
	lines := strings.Split(strings.TrimSpace(data), "\n")
	nonEmpty := make([]string, 0, len(lines))
	for _, line := range lines {
		if clean := strings.TrimSpace(line); clean != "" {
			nonEmpty = append(nonEmpty, clean)
		}
	}
	if len(nonEmpty) != 1 {
		return false
	}
	line := nonEmpty[0]
	if line == "***" || strings.ContainsAny(line, " \t{}[]:") {
		return false
	}
	return len(line) >= 8
}

func preserveFinalNewline(original, replacement string) string {
	if strings.HasSuffix(original, "\n") {
		return replacement + "\n"
	}
	return replacement
}

func redactSensitiveJSON(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			if isSensitiveName(key) && child != nil {
				out[key] = "***"
				continue
			}
			out[key] = redactSensitiveJSON(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = redactSensitiveJSON(v[i])
		}
		return out
	default:
		return value
	}
}

func isSensitiveName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	return strings.Contains(upper, "TOKEN") ||
		strings.Contains(upper, "PAT") ||
		strings.Contains(upper, "PASSWORD") ||
		strings.Contains(upper, "SECRET") ||
		strings.Contains(upper, "EMAIL")
}

// ResetOrg runs the destructive reset using the default base URL or env overrides.
func (s *Step) ResetOrg(stage string) error {
	return s.ResetOrgForRegions(stage, nil)
}

// ResetOrgForRegions runs the destructive reset across the provided regions/base URLs.
// If regions is nil or empty, the legacy single-base behavior is used.
func (s *Step) ResetOrgForRegions(stage string, regions []string) error {
	if s == nil || s.cli == nil {
		return fmt.Errorf("nil step/cli")
	}
	// Prepare command dir
	baseDir := s.cli.StepDir
	if baseDir == "" {
		baseDir = s.cli.TestDir
	}
	commandsDir := filepath.Join(baseDir, "commands")
	if err := os.MkdirAll(commandsDir, 0o755); err != nil {
		return err
	}
	seq := s.cli.cmdSeq
	s.cli.cmdSeq++
	dir := filepath.Join(commandsDir, fmt.Sprintf("%03d-%s", seq, "reset_org"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// command.txt
	_ = os.WriteFile(filepath.Join(dir, "command.txt"), fmt.Appendf(nil, "RESET ORG (stage=%s)\n", stage), 0o600)

	// Check env gating
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("KONGCTL_E2E_RESET"))); v != "" && v != "1" && v != "true" &&
		v != "yes" &&
		v != "on" &&
		v != "y" {
		// Skipped due to env
		obs := map[string]any{
			"type":     "reset_summary",
			"executed": false,
			"status":   "skipped",
			"reason":   "reset disabled",
		}
		_ = s.writePrettyJSON(filepath.Join(dir, "observation.json"), obs)
		return nil
	}
	token := os.Getenv("KONGCTL_E2E_KONNECT_PAT")
	if token == "" {
		obs := map[string]any{"type": "reset_summary", "executed": false, "status": "skipped", "reason": "missing PAT"}
		_ = s.writePrettyJSON(filepath.Join(dir, "observation.json"), obs)
		return nil
	}

	baseURLs, err := resolveResetBaseURLs(regions)
	if err != nil {
		return err
	}

	policy := resetHTTPPolicyFromEnv()
	var (
		summaries []map[string]any
		firstErr  error
	)

	for _, baseURL := range baseURLs {
		result, runErr := executeReset(baseURL, token, policy)
		status := "ok"
		reason := ""
		if runErr != nil {
			status = "error"
			reason = runErr.Error()
			if firstErr == nil {
				firstErr = runErr
			}
		}
		summaries = append(summaries, map[string]any{
			"base_url":    baseURL,
			"status":      status,
			"reason":      reason,
			"duration_ms": result.DurationMS,
			"details":     result.Details,
		})
	}

	overallStatus := "ok"
	overallReason := ""
	if firstErr != nil {
		overallStatus = "error"
		overallReason = firstErr.Error()
	}

	obs := map[string]any{
		"type":     "reset_summary",
		"executed": true,
		"status":   overallStatus,
		"reason":   overallReason,
		"regions":  summaries,
	}
	_ = s.writePrettyJSON(filepath.Join(dir, "observation.json"), obs)
	return firstErr
}

func resolveResetBaseURLs(regions []string) ([]string, error) {
	if len(regions) == 0 {
		baseURL, err := KonnectBaseURL()
		if err != nil {
			return nil, err
		}
		return []string{baseURL}, nil
	}

	seen := make(map[string]struct{})
	baseURLs := make([]string, 0, len(regions))
	for _, region := range regions {
		r := strings.TrimSpace(region)
		if r == "" {
			continue
		}
		baseURL, err := KonnectBaseURLFromRegion(r)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[baseURL]; ok {
			continue
		}
		seen[baseURL] = struct{}{}
		baseURLs = append(baseURLs, baseURL)
	}
	if len(baseURLs) == 0 {
		return nil, fmt.Errorf("no valid regions provided for reset")
	}
	return baseURLs, nil
}
