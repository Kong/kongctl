package resources

import (
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
	yamlv3 "gopkg.in/yaml.v3" //nolint:gomodguard_v2 // yaml.v3 required to exercise MarshalYAML directly
	sigsyaml "sigs.k8s.io/yaml"
)

func TestPortalIdentityProviderResourceMarshalIncludesMetadata(t *testing.T) {
	t.Parallel()

	enabled := false
	loginPath := "/login/oidc"
	config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateOIDCIdentityProviderConfig(
		kkComps.UpdateOIDCIdentityProviderConfig{
			IssuerURL: new("https://accounts.google.com"),
			ClientID:  new("client-id-1"),
			Scopes:    []string{"openid", "email"},
		},
	)
	resource := PortalIdentityProviderResource{
		Ref:    "portal-oidc",
		Portal: "portal-1",
		Type:   kkComps.IdentityProviderTypeOidc.ToPointer(), LoginPath: &loginPath,
		PortalUpdateIdentityProvider: kkComps.PortalUpdateIdentityProvider{
			Enabled: &enabled,
			Config:  &config,
		},
	}

	raw, err := json.Marshal(resource)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))

	require.Equal(t, "portal-oidc", payload["ref"])
	require.Equal(t, "portal-1", payload["portal"])
	require.Equal(t, "oidc", payload["type"])
	require.Equal(t, false, payload["enabled"])
	require.Equal(t, "/login/oidc", payload["login_path"])

	configPayload, ok := payload["config"].(map[string]any)
	require.True(t, ok, "expected config payload, got %v", payload["config"])
	require.Equal(t, "client-id-1", configPayload["client_id"])
	require.Equal(t, "https://accounts.google.com", configPayload["issuer_url"])

	yamlBytes, err := sigsyaml.Marshal(resource)
	require.NoError(t, err)

	var yamlPayload map[string]any
	require.NoError(t, sigsyaml.Unmarshal(yamlBytes, &yamlPayload))
	requirePortalIdentityProviderYAMLMetadata(t, yamlPayload)

	directYAMLBytes, err := yamlv3.Marshal(resource)
	require.NoError(t, err)

	var directYAMLPayload map[string]any
	require.NoError(t, yamlv3.Unmarshal(directYAMLBytes, &directYAMLPayload))
	requirePortalIdentityProviderYAMLMetadata(t, directYAMLPayload)
}

func requirePortalIdentityProviderYAMLMetadata(t *testing.T, payload map[string]any) {
	t.Helper()

	require.Equal(t, "portal-oidc", payload["ref"])
	require.Equal(t, "portal-1", payload["portal"])
	require.Equal(t, "oidc", payload["type"])
	_, exists := payload["konnectID"]
	require.False(t, exists)
}

func TestPortalIdentityProviderResourceUnmarshalJSON_OmittedEnabledStaysNil(t *testing.T) {
	t.Parallel()

	input := []byte(`{
		"ref": "portal-oidc",
		"portal": "portal-1",
		"type": "oidc",
		"config": {
			"issuer_url": "https://accounts.google.com",
			"client_id": "client-id-1",
			"client_secret": "client-secret-1",
			"scopes": ["openid"]
		}
	}`)

	var resource PortalIdentityProviderResource
	if err := json.Unmarshal(input, &resource); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resource.Enabled != nil {
		t.Fatalf("expected enabled to remain nil when omitted, got %v", *resource.Enabled)
	}
}

func TestPortalIdentityProviderResourceUnmarshalJSON_PreservesExplicitEnabled(t *testing.T) {
	t.Parallel()

	input := []byte(`{
		"ref": "portal-oidc",
		"portal": "portal-1",
		"type": "oidc",
		"enabled": true,
		"config": {
			"issuer_url": "https://accounts.google.com",
			"client_id": "client-id-1",
			"client_secret": "client-secret-1",
			"scopes": ["openid"]
		}
	}`)

	var resource PortalIdentityProviderResource
	if err := json.Unmarshal(input, &resource); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resource.Enabled == nil {
		t.Fatal("expected enabled to be set")
	}
	if !*resource.Enabled {
		t.Fatal("expected enabled to be true")
	}
}

func TestPortalIdentityProviderResourceValidate_RejectsMismatchedOIDCType(t *testing.T) {
	t.Parallel()

	config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateOIDCIdentityProviderConfig(
		kkComps.UpdateOIDCIdentityProviderConfig{
			IssuerURL: new("https://accounts.google.com"),
			ClientID:  new("client-id-1"),
		},
	)
	resource := PortalIdentityProviderResource{
		Ref:  "portal-idp",
		Type: kkComps.IdentityProviderTypeSaml.ToPointer(),
		PortalUpdateIdentityProvider: kkComps.PortalUpdateIdentityProvider{
			Config: &config,
		},
	}

	err := resource.Validate()
	require.EqualError(t, err, `identity provider type "saml" does not match oidc config`)
}

func TestPortalIdentityProviderResourceValidate_RejectsMismatchedSAMLType(t *testing.T) {
	t.Parallel()

	config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateSAMLIdentityProviderConfig(
		kkComps.UpdateSAMLIdentityProviderConfig{
			IdpMetadataURL: new("https://example.test/saml.xml"),
		},
	)
	resource := PortalIdentityProviderResource{
		Ref:  "portal-idp",
		Type: kkComps.IdentityProviderTypeOidc.ToPointer(),
		PortalUpdateIdentityProvider: kkComps.PortalUpdateIdentityProvider{
			Config: &config,
		},
	}

	err := resource.Validate()
	require.EqualError(t, err, `identity provider type "oidc" does not match saml config`)
}

func TestPortalIdentityProviderBackchannelLogoutRoundTrip(t *testing.T) {
	for _, setting := range []string{
		"", ", backchannel_logout: {enabled: true}", ", backchannel_logout: {enabled: false}", ", backchannel_logout: {}",
	} {
		input := "ref: oidc\ntype: oidc\nconfig: {issuer_url: 'https://issuer.test', client_id: client" + setting + "}"
		var resource PortalIdentityProviderResource
		require.NoError(t, sigsyaml.UnmarshalStrict([]byte(input), &resource))
		encoded, err := json.Marshal(resource)
		require.NoError(t, err)
		var decoded PortalIdentityProviderResource
		require.NoError(t, json.Unmarshal(encoded, &decoded))
		require.Equal(
			t,
			resource.Config.UpdateOIDCIdentityProviderConfig.GetBackchannelLogout().GetEnabled(),
			decoded.Config.UpdateOIDCIdentityProviderConfig.GetBackchannelLogout().GetEnabled(),
		)
		require.Equal(
			t,
			setting == "" || setting == ", backchannel_logout: {}",
			decoded.Config.UpdateOIDCIdentityProviderConfig.GetBackchannelLogout().GetEnabled() == nil,
		)
	}
}

func TestPortalIdentityProviderBackchannelLogoutExplainScaffold(t *testing.T) {
	subject, err := ResolveExplainSubject("portal_identity_provider.config.backchannel_logout")
	require.NoError(t, err)
	require.NotNil(t, subject)
	subject, err = ResolveExplainSubject("portal_identity_provider")
	require.NoError(t, err)
	scaffold, err := RenderScaffoldYAML(subject)
	require.NoError(t, err)
	require.Contains(t, scaffold, "backchannel_logout")
}

func TestPortalIdentityProviderRejectsInvalidBackchannelLogout(t *testing.T) {
	for _, setting := range []string{
		"true", "{enabled: wrong}", "{supported: true}", "{session_supported: true}", "{typo: true}",
	} {
		input := "ref: oidc\ntype: oidc\nconfig: {issuer_url: 'https://issuer.test', client_id: client, " +
			"backchannel_logout: " + setting + "}"
		var resource PortalIdentityProviderResource
		require.Error(t, sigsyaml.UnmarshalStrict([]byte(input), &resource))
	}
	input := `{"ref":"saml","type":"saml","config":{"idp_metadata_url":"https://idp.test",` +
		`"backchannel_logout":{"enabled":true}}}`
	var resource PortalIdentityProviderResource
	require.Error(t, json.Unmarshal([]byte(input), &resource))
}

func TestPortalIdentityProviderLogoutFalseSurvivesDumpDefaults(t *testing.T) {
	input := []byte(`
portal_identity_providers:
  - ref: oidc
    portal: portal
    type: oidc
    config:
      issuer_url: https://issuer.test
      client_id: client
      backchannel_logout:
        enabled: false
portals:
  - ref: portal
    name: portal
    identity_providers:
      - ref: nested-oidc
        type: oidc
        config:
          issuer_url: https://issuer.test
          client_id: client
          backchannel_logout:
            enabled: false
`)
	output, err := OmitAPIDefaults(input)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, sigsyaml.Unmarshal(output, &decoded))
	root := decoded["portal_identity_providers"].([]any)[0].(map[string]any)
	nested := decoded["portals"].([]any)[0].(map[string]any)["identity_providers"].([]any)[0].(map[string]any)
	for _, provider := range []map[string]any{root, nested} {
		require.Equal(t, false, provider["config"].(map[string]any)["backchannel_logout"].(map[string]any)["enabled"])
	}
}
