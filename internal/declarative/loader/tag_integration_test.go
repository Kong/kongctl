package loader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoader_ExternalLookupTagAliases(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
apis:
  - ref: products
    name: Products
    publications:
      - ref: external-publication
        portal_id: !external name:Shared Portal
      - ref: lookup-publication
        portal_id: !lookup {name: Shared Portal}
`), 0o600))

	rs, err := NewWithBaseDir(tmpDir).LoadFile(configFile)
	require.NoError(t, err)
	require.Len(t, rs.APIPublications, 2)

	external, ok := tags.ParseExternalPlaceholder(rs.APIPublications[0].PortalID)
	require.True(t, ok)
	lookup, ok := tags.ParseExternalPlaceholder(rs.APIPublications[1].PortalID)
	require.True(t, ok)
	require.Equal(t, external.MatchFields, lookup.MatchFields)
}

func TestLoader_NestedEnvExternalLookupTags(t *testing.T) {
	t.Setenv("BLOCK_PORTAL_NAME", "Block Portal")
	t.Setenv("FLOW_PORTAL_NAME", "Flow Portal")

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
apis:
  - ref: products
    name: Products
    publications:
      - ref: block-publication
        portal_id: !lookup
          name: !env BLOCK_PORTAL_NAME
      - ref: flow-publication
        portal_id: !external {name: !env FLOW_PORTAL_NAME}
`), 0o600))

	rs, err := NewWithBaseDir(tmpDir).LoadFile(configFile)
	require.NoError(t, err)
	require.Len(t, rs.APIPublications, 2)
	require.False(t, rs.HasEnvSources())

	blockLookup, ok := tags.ParseExternalPlaceholder(rs.APIPublications[0].PortalID)
	require.True(t, ok)
	require.Equal(t, map[string]string{"name": "Block Portal"}, blockLookup.MatchFields)
	require.Equal(t, []string{"name"}, blockLookup.SensitiveFields)

	flowLookup, ok := tags.ParseExternalPlaceholder(rs.APIPublications[1].PortalID)
	require.True(t, ok)
	require.Equal(t, map[string]string{"name": "Flow Portal"}, flowLookup.MatchFields)
	require.Equal(t, []string{"name"}, flowLookup.SensitiveFields)
}

func TestLoader_RejectsUnsupportedNestedTagWithSource(t *testing.T) {
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
apis:
  - ref: products
    name: Products
    publications:
      - ref: products-publication
        portal_id: !lookup {name: !ref portal-name}
`), 0o600))

	_, err := NewWithBaseDir(tmpDir).LoadFile(configFile)
	require.ErrorContains(t, err, configFile)
	require.ErrorContains(t, err, "nested YAML tag !ref is not supported inside !lookup")
	require.ErrorContains(t, err, "line 7, column")
}

func TestLoader_RejectsMalformedExternalLookupPlaceholder(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
apis:
  - ref: products
    name: Products
    publications:
      - ref: products-publication
        portal_id: "__EXTERNAL__:not-valid-base64"
`), 0o600))

	_, err := NewWithBaseDir(tmpDir).LoadFile(configFile)
	require.ErrorContains(t, err, "invalid external lookup placeholder")
	require.ErrorContains(t, err, "portal_id")
}

func TestLoader_NormalizesOrganizationTeamRefSelectors(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
organization:
  teams:
    - ref: platform-team
      name: Platform Team
  users:
    - ref: alice
      email: alice@example.com
  system-accounts:
    - ref: ci-bot
      name: ci-bot
organization_user_team_memberships:
  - ref: alice-platform
    user: alice
    team: !ref platform-team#id
organization_system_account_team_memberships:
  - ref: ci-bot-platform
    system_account: ci-bot
    team: !ref platform-team#id
organization_team_roles:
  - ref: platform-api-viewer
    team: !ref platform-team#id
    role_name: Viewer
    entity_id: "*"
    entity_type_name: APIs
    entity_region: us
`), 0o600))

	rs, err := NewWithBaseDir(tmpDir).LoadFile(configFile)
	require.NoError(t, err)
	require.Equal(t, "platform-team", rs.OrganizationUserTeamMemberships[0].Team)
	require.Equal(t, "platform-team", rs.OrganizationSystemAccountTeamMemberships[0].Team)
	require.Equal(t, "platform-team", rs.OrganizationTeamRoles[0].Team)
	require.True(t, rs.SyncScope.ChildInScope(
		resources.ResourceTypeOrganizationTeam,
		"platform-team",
		resources.ResourceTypeOrganizationTeamRole,
	))
}

func TestLoader_RejectsMalformedAIGatewayParentLookup(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
ai_gateway_model_providers:
  - ref: external-openai-provider
    ai_gateway: "__EXTERNAL__:not-valid-base64"
    name: external-openai-provider
    type: openai
    display_name: External OpenAI Provider
    config:
      auth:
        type: basic
        headers:
          - name: Authorization
            value: !secret {source: !env TEST_OPENAI_API_KEY}
`), 0o600))

	_, err := NewWithBaseDir(tmpDir).LoadFile(configFile)
	require.ErrorContains(t, err, "invalid external lookup placeholder")
	require.ErrorContains(t, err, "ai_gateway")
}

func TestLoader_TagProcessing(t *testing.T) {
	// Create test directory
	tmpDir, err := os.MkdirTemp("", "loader-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Create the referenced file
	portalNameContent := "test-value-from-file"
	portalFile := filepath.Join(tmpDir, "portal-name.txt")
	require.NoError(t, os.WriteFile(portalFile, []byte(portalNameContent), 0o600))

	// Test YAML with a !file tag
	yamlContent := `
portals:
  - ref: test-portal
    name: !file portal-name.txt`

	tmpfile := filepath.Join(tmpDir, "test.yaml")
	err = os.WriteFile(tmpfile, []byte(yamlContent), 0o600)
	require.NoError(t, err)

	// Create a loader
	loader := NewWithBaseDir(tmpDir)

	// Load the file
	rs, err := loader.LoadFile(tmpfile)
	assert.NoError(t, err)
	assert.NotNil(t, rs)

	// Verify the tag was processed
	assert.Len(t, rs.Portals, 1)
	assert.Equal(t, "test-portal", rs.Portals[0].Ref)
	assert.Equal(t, "test-value-from-file", rs.Portals[0].Name)
}

func TestLoader_WithoutFileTags(t *testing.T) {
	// Test YAML without any custom tags
	yamlContent := `
portals:
  - ref: test-portal
    name: Regular Name`

	tmpDir, err := os.MkdirTemp("", "loader-test2-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	tmpfile := filepath.Join(tmpDir, "test.yaml")
	err = os.WriteFile(tmpfile, []byte(yamlContent), 0o600)
	require.NoError(t, err)

	// Create a loader (file resolver is registered by default)
	loader := NewWithBaseDir(tmpDir)

	// Load should work normally
	rs, err := loader.LoadFile(tmpfile)
	assert.NoError(t, err)
	assert.NotNil(t, rs)
	assert.Len(t, rs.Portals, 1)
	assert.Equal(t, "Regular Name", rs.Portals[0].Name)
}

func TestLoader_FileTagIntegration(t *testing.T) {
	// Create test directory structure
	tmpDir, err := os.MkdirTemp("", "loader-file-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Create an OpenAPI spec file
	openapiContent := `
openapi: 3.0.0
info:
  title: Test API
  version: 1.0.0
  description: A test API for file loading
  contact:
    email: test@example.com`

	specFile := filepath.Join(tmpDir, "api-spec.yaml")
	require.NoError(t, os.WriteFile(specFile, []byte(openapiContent), 0o600))

	// Create a text description file
	descContent := "This is a comprehensive API for managing resources."
	descFile := filepath.Join(tmpDir, "description.txt")
	require.NoError(t, os.WriteFile(descFile, []byte(descContent), 0o600))

	// Create main configuration with file tags
	mainContent := `
apis:
  - ref: test-api
    name: !file
      path: api-spec.yaml
      extract: info.title
    version: !file
      path: api-spec.yaml
      extract: info.version
    description: !file description.txt`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	// Load the configuration
	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)

	// Verify the file tags were resolved correctly
	require.Len(t, rs.APIs, 1)
	api := rs.APIs[0]

	assert.Equal(t, "test-api", api.Ref)
	assert.Equal(t, "Test API", api.Name)
	ptrStr := func(s string) *string { return &s }
	assert.Equal(t, ptrStr("1.0.0"), api.Version)
	assert.Equal(t, ptrStr("This is a comprehensive API for managing resources."), api.Description)
}

func TestLoader_FileTagWithNestedFiles(t *testing.T) {
	// Create test directory structure
	tmpDir, err := os.MkdirTemp("", "loader-nested-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Create nested directory
	nestedDir := filepath.Join(tmpDir, "configs")
	require.NoError(t, os.MkdirAll(nestedDir, 0o755))

	// Create a config file in nested directory
	configContent := `
name: Production Portal
display_name: Production Developer Portal
authentication_enabled: true
settings:
  theme: dark
  language: en-US`

	configFile := filepath.Join(nestedDir, "portal-config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(configContent), 0o600))

	// Create main configuration referencing nested file
	mainContent := `
portals:
  - ref: prod-portal
    name: !file
      path: configs/portal-config.yaml
      extract: name
    display_name: !file
      path: configs/portal-config.yaml
      extract: display_name
    authentication_enabled: !file
      path: configs/portal-config.yaml
      extract: authentication_enabled`

	mainFile := filepath.Join(tmpDir, "portals.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	// Load the configuration
	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)

	// Verify the nested file tags were resolved
	require.Len(t, rs.Portals, 1)
	portal := rs.Portals[0]

	assert.Equal(t, "prod-portal", portal.Ref)
	assert.Equal(t, "Production Portal", portal.Name)
	ptrStr := func(s string) *string { return &s }
	assert.Equal(t, ptrStr("Production Developer Portal"), portal.DisplayName)
	ptrBool := func(b bool) *bool { return &b }
	assert.Equal(t, ptrBool(true), portal.AuthenticationEnabled)
}

func TestLoader_FileTagErrorHandling(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "loader-error-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	tests := []struct {
		name        string
		yamlContent string
		wantErr     string
	}{
		{
			name: "File not found",
			yamlContent: `
portals:
  - ref: test
    name: !file missing-file.yaml`,
			wantErr: "file not found",
		},
		{
			name: "Invalid extraction path",
			yamlContent: `
portals:
  - ref: test
    name: !file
      path: ../../../etc/passwd
      extract: whatever`,
			wantErr: "path resolves outside base dir",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testFile := filepath.Join(tmpDir, "test.yaml")
			require.NoError(t, os.WriteFile(testFile, []byte(tt.yamlContent), 0o600))

			loader := NewWithBaseDir(tmpDir)
			_, err := loader.LoadFile(testFile)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestLoader_EnvTagIntegration(t *testing.T) {
	t.Setenv("PORTAL_DESCRIPTION", "loaded-from-env")

	tmpDir, err := os.MkdirTemp("", "loader-env-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	mainContent := `
portals:
  - ref: env-portal
    name: env-portal
    description: !env PORTAL_DESCRIPTION`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)
	require.Len(t, rs.Portals, 1)
	require.NotNil(t, rs.Portals[0].Description)

	assert.Equal(t, "loaded-from-env", *rs.Portals[0].Description)
	assert.Equal(t, "__ENV__:PORTAL_DESCRIPTION", rs.GetEnvSources("env-portal")["/description"])
}

func TestLoader_EnvTagIntegration_DCRProviderDynamicConfig(t *testing.T) {
	t.Setenv("DCR_BASE_URL", "https://dcr.example.test/register")
	t.Setenv("DCR_API_KEY", "api-key-from-env")

	tmpDir := t.TempDir()
	mainContent := `
dcr_providers:
  - ref: env-dcr
    name: env-dcr
    provider_type: http
    issuer: https://issuer.example.test
    dcr_config:
      dcr_base_url: !env DCR_BASE_URL
      api_key: !env DCR_API_KEY
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)
	require.Len(t, rs.DCRProviders, 1)

	dcrConfig := rs.DCRProviders[0].DCRConfig
	assert.Equal(t, "https://dcr.example.test/register", dcrConfig["dcr_base_url"])
	assert.Equal(t, "__ENV__:DCR_API_KEY", dcrConfig["api_key"])

	envSources := rs.GetEnvSources("env-dcr")
	assert.Equal(t, "__ENV__:DCR_BASE_URL", envSources["/dcr_config/dcr_base_url"])
	assert.NotContains(t, envSources, "/dcr_config/api_key")
	secretSource := rs.GetSecretSources("env-dcr")["/dcr_config/api_key"]
	assert.True(t, secretSource.DeprecatedBareEnv)
	require.Len(t, secretSource.Expression.Parts, 1)
	assert.Equal(t, "DCR_API_KEY", secretSource.Expression.Parts[0].Source.Reference)
}

func TestLoader_EnvTagIntegration_OrganizationSelectors(t *testing.T) {
	t.Setenv("ORGANIZATION_USER_EMAIL", "user@example.test")
	t.Setenv("ORGANIZATION_SYSTEM_ACCOUNT_NAME", "automation-account")
	t.Setenv("ORGANIZATION_TEAM_NAME", "Environment Team")

	tmpDir := t.TempDir()
	mainContent := `
organization:
  teams:
    - ref: environment-team
      name: !env ORGANIZATION_TEAM_NAME
  users:
    - ref: environment-user
      email: !env ORGANIZATION_USER_EMAIL
  system-accounts:
    - ref: environment-system-account
      name: !env ORGANIZATION_SYSTEM_ACCOUNT_NAME
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	rs, err := NewWithBaseDir(tmpDir).LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs.Organization)
	require.Len(t, rs.Organization.Users, 1)
	require.Len(t, rs.Organization.SystemAccounts, 1)
	require.Len(t, rs.OrganizationTeams, 1)

	assert.Equal(t, "user@example.test", rs.Organization.Users[0].Email)
	assert.Equal(t, "automation-account", rs.Organization.SystemAccounts[0].Name)
	assert.Equal(t, "Environment Team", rs.OrganizationTeams[0].Name)
	assert.Empty(t, rs.GetEnvSources("environment-user"))
	assert.Empty(t, rs.GetEnvSources("environment-system-account"))
	assert.Equal(t, "__ENV__:ORGANIZATION_TEAM_NAME", rs.GetEnvSources("environment-team")["/name"])
}

func TestLoader_EnvTagIntegration_DCRProviderBoolConfigRejectsString(t *testing.T) {
	t.Setenv("DCR_DISABLE_EVENT_HOOKS", "true")

	tmpDir := t.TempDir()
	mainContent := `
dcr_providers:
  - ref: env-dcr
    name: env-dcr
    provider_type: http
    issuer: https://issuer.example.test
    dcr_config:
      dcr_base_url: https://dcr.example.test/register
      disable_event_hooks: !env DCR_DISABLE_EVENT_HOOKS
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	_, err := loader.LoadFile(mainFile)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dcr_config.disable_event_hooks must be a boolean")
}

func TestLoader_EnvTagIntegration_DCRProviderSecretDefersNonStringValidation(t *testing.T) {
	t.Setenv("DCR_SETTINGS", "api_key_enabled: true")

	tmpDir := t.TempDir()
	mainContent := `
dcr_providers:
  - ref: env-dcr
    name: env-dcr
    provider_type: http
    issuer: https://issuer.example.test
    dcr_config:
      dcr_base_url: https://dcr.example.test/register
      api_key: !env DCR_SETTINGS#api_key_enabled
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	secretSource := rs.GetSecretSources("env-dcr")["/dcr_config/api_key"]
	require.Len(t, secretSource.Expression.Parts, 1)
	assert.Equal(t, "api_key_enabled", secretSource.Expression.Parts[0].Source.Extract)
}

func TestLoader_EnvTagStringOnlyFields(t *testing.T) {
	t.Setenv("PORTAL_AUTH_ENABLED", "true")

	tmpDir, err := os.MkdirTemp("", "loader-env-bool-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	mainContent := `
portals:
  - ref: env-portal
    name: env-portal
    authentication_enabled: !env PORTAL_AUTH_ENABLED`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	_, err = loader.LoadFile(mainFile)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "!env currently supports string-typed fields only")
}

func TestLoader_EnvTagDoesNotMaskUnknownFieldErrors(t *testing.T) {
	t.Setenv("PORTAL_DESCRIPTION", "loaded-from-env")

	tmpDir, err := os.MkdirTemp("", "loader-env-unknown-field-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	mainContent := `
portals:
  - ref: env-portal
    name: env-portal
    description: !env PORTAL_DESCRIPTION
    lables:
      team: docs`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	_, err = loader.LoadFile(mainFile)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown field 'lables'")
	assert.NotContains(t, err.Error(), "!env currently supports string-typed fields only")
}

func TestLoader_EnvTagIntegration_PortalCustomDomainSSLUnion(t *testing.T) {
	t.Setenv("CUSTOM_CERT", "-----BEGIN CERTIFICATE-----\nCERT\n-----END CERTIFICATE-----")
	t.Setenv("CUSTOM_KEY", "-----BEGIN PRIVATE KEY-----\nKEY\n-----END PRIVATE KEY-----")

	tmpDir, err := os.MkdirTemp("", "loader-env-portal-domain-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	mainContent := `
portals:
  - ref: env-portal
    name: env-portal
    custom_domain:
      ref: env-portal-domain
      hostname: env-portal.example.com
      enabled: true
      ssl:
        domain_verification_method: custom_certificate
        custom_certificate: !env CUSTOM_CERT
        custom_private_key: !env CUSTOM_KEY
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)
	require.Len(t, rs.PortalCustomDomains, 1)

	envSources := rs.GetEnvSources("env-portal-domain")
	assert.Equal(t, "__ENV__:CUSTOM_CERT", envSources["/ssl/custom_certificate"])
	secret := rs.GetSecretSources("env-portal-domain")["/ssl/custom_private_key"]
	assert.True(t, secret.DeprecatedBareEnv)
	require.Len(t, secret.Expression.Parts, 1)
	assert.Equal(t, "CUSTOM_KEY", secret.Expression.Parts[0].Source.Reference)
}

func TestLoader_EnvTagIntegration_PortalIdentityProviderConfig(t *testing.T) {
	t.Setenv("IDP_ISSUER_URL", "https://example.okta.test/oauth2/default")
	t.Setenv("IDP_CLIENT_ID", "client-id-from-env")
	t.Setenv("IDP_CLIENT_SECRET", "client-secret-from-env")

	tmpDir, err := os.MkdirTemp("", "loader-env-portal-idp-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	mainContent := `
portals:
  - ref: env-portal
    name: env-portal
    identity_providers:
      - ref: env-portal-idp
        type: oidc
        config:
          issuer_url: !env IDP_ISSUER_URL
          client_id: !env IDP_CLIENT_ID
          client_secret: !env IDP_CLIENT_SECRET
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)
	require.Len(t, rs.PortalIdentityProviders, 1)

	config := rs.PortalIdentityProviders[0].Config
	require.NotNil(t, config)
	require.NotNil(t, config.UpdateOIDCIdentityProviderConfig)
	assert.Equal(t, "https://example.okta.test/oauth2/default", *config.UpdateOIDCIdentityProviderConfig.IssuerURL)
	assert.Equal(t, "client-id-from-env", *config.UpdateOIDCIdentityProviderConfig.ClientID)
	require.NotNil(t, config.UpdateOIDCIdentityProviderConfig.ClientSecret)
	assert.Equal(t, "__ENV__:IDP_CLIENT_SECRET", *config.UpdateOIDCIdentityProviderConfig.ClientSecret)

	envSources := rs.GetEnvSources("env-portal-idp")
	assert.Equal(t, "__ENV__:IDP_ISSUER_URL", envSources["/config/issuer_url"])
	assert.Equal(t, "__ENV__:IDP_CLIENT_ID", envSources["/config/client_id"])
	assert.NotContains(t, envSources, "/config/client_secret")
	secretSource := rs.GetSecretSources("env-portal-idp")["/config/client_secret"]
	assert.True(t, secretSource.DeprecatedBareEnv)
	assert.Equal(t, "IDP_CLIENT_SECRET", secretSource.Expression.Parts[0].Source.Reference)
}

func TestLoader_ControlPlaneDataPlaneCertificateTags(t *testing.T) {
	t.Setenv("DP_CERT", "-----BEGIN CERTIFICATE-----\nENV\n-----END CERTIFICATE-----")

	tmpDir := t.TempDir()
	rootCertPath := filepath.Join(tmpDir, "root.pem")
	require.NoError(t, os.WriteFile(
		rootCertPath,
		[]byte("-----BEGIN CERTIFICATE-----\nFILE\n-----END CERTIFICATE-----"),
		0o600,
	))

	mainContent := `
control_planes:
  - ref: cp
    name: cp
    data_plane_certificates:
      - ref: nested-dp-cert
        cert: !env DP_CERT

control_plane_data_plane_certificates:
  - ref: root-dp-cert
    control_plane: cp
    cert: !file ./root.pem
`

	mainFile := filepath.Join(tmpDir, "main.yaml")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0o600))

	loader := NewWithBaseDir(tmpDir)
	rs, err := loader.LoadFile(mainFile)
	require.NoError(t, err)
	require.NotNil(t, rs)

	require.Len(t, rs.ControlPlanes, 1)
	assert.Empty(t, rs.ControlPlanes[0].DataPlaneCertificates)
	require.Len(t, rs.ControlPlaneDataPlaneCertificates, 2)

	certsByRef := make(map[string]resources.ControlPlaneDataPlaneCertificateResource)
	for _, cert := range rs.ControlPlaneDataPlaneCertificates {
		certsByRef[cert.Ref] = cert
	}

	nested := certsByRef["nested-dp-cert"]
	assert.Equal(t, "nested-dp-cert", nested.Ref)
	assert.Equal(t, "cp", nested.ControlPlane)
	assert.Equal(t, "-----BEGIN CERTIFICATE-----\nENV\n-----END CERTIFICATE-----", nested.Cert)
	assert.Equal(t, "__ENV__:DP_CERT", rs.GetEnvSources("nested-dp-cert")["/cert"])

	root := certsByRef["root-dp-cert"]
	assert.Equal(t, "root-dp-cert", root.Ref)
	assert.Equal(t, "cp", root.ControlPlane)
	assert.Equal(t, "-----BEGIN CERTIFICATE-----\nFILE\n-----END CERTIFICATE-----", root.Cert)
}
