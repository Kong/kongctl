package helpers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

type portalIdentityProviderCapturingClient struct {
	t           *testing.T
	request     *http.Request
	requestBody []byte
}

func (c *portalIdentityProviderCapturingClient) Do(req *http.Request) (*http.Response, error) {
	c.t.Helper()

	c.request = req.Clone(req.Context())
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	c.requestBody = body

	return &http.Response{
		StatusCode: http.StatusCreated,
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(bytes.NewReader([]byte(`{
			"id": "provider-1",
			"type": "oidc",
			"enabled": false,
			"created_at": "2026-04-17T00:00:00Z",
			"updated_at": "2026-04-17T00:00:00Z",
			"config": {
				"issuer_url": "https://accounts.google.com",
				"client_id": "client-id-1",
				"scopes": ["openid"]
			}
		}`))),
	}, nil
}

func newPortalIdentityProviderTestAPI(client kkSDK.HTTPClient) *PortalIdentityProviderAPIImpl {
	token := "test-token"
	return &PortalIdentityProviderAPIImpl{SDK: kkSDK.New(
		kkSDK.WithServerURL("https://example.test"),
		kkSDK.WithSecurity(kkComps.Security{PersonalAccessToken: &token}),
		kkSDK.WithClient(client),
	)}
}

func TestPortalIdentityProviderAPIImplCreatePortalIdentityProviderIncludesExplicitEnabled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		enabled bool
	}{
		{name: "true", enabled: true},
		{name: "false", enabled: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &portalIdentityProviderCapturingClient{t: t}
			api := newPortalIdentityProviderTestAPI(client)
			config := kkComps.CreateCreateIdentityProviderConfigOIDCIdentityProviderConfig(
				kkComps.OIDCIdentityProviderConfig{
					IssuerURL:    "https://accounts.google.com",
					ClientID:     "client-id-1",
					ClientSecret: new("client-secret-1"),
					Scopes:       []string{"openid"},
				},
			)

			resp, err := api.CreatePortalIdentityProvider(t.Context(), "portal-123", kkComps.CreateIdentityProvider{
				Type:    kkComps.IdentityProviderTypeOidc.ToPointer(),
				Enabled: &tt.enabled,
				Config:  &config,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if client.request == nil {
				t.Fatal("expected request to be captured")
			}
			if client.request.Method != http.MethodPost {
				t.Fatalf("unexpected method: %s", client.request.Method)
			}
			if got := client.request.URL.String(); got != "https://example.test/v3/portals/portal-123/identity-providers" {
				t.Fatalf("unexpected URL: %s", got)
			}

			var requestBody map[string]any
			if err := json.Unmarshal(client.requestBody, &requestBody); err != nil {
				t.Fatalf("failed to decode request body: %v", err)
			}
			if got := requestBody["enabled"]; got != tt.enabled {
				t.Fatalf("unexpected enabled: %v", got)
			}
			if got := requestBody["type"]; got != "oidc" {
				t.Fatalf("unexpected type: %v", got)
			}

			configBody, ok := requestBody["config"].(map[string]any)
			if !ok {
				t.Fatalf("expected config object, got %#v", requestBody["config"])
			}
			if _, present := configBody["backchannel_logout"]; present {
				t.Fatal("create must omit backchannel_logout")
			}
			if got := configBody["client_id"]; got != "client-id-1" {
				t.Fatalf("unexpected client_id: %v", got)
			}
			if got := configBody["client_secret"]; got != "client-secret-1" {
				t.Fatalf("unexpected client_secret: %v", got)
			}

			if resp == nil || resp.PortalIdentityProvider == nil || resp.PortalIdentityProvider.ID == nil {
				t.Fatalf("expected identity provider response, got %#v", resp)
			}
		})
	}
}

func TestPortalIdentityProviderAPIImplCreatePortalIdentityProviderRequiresOIDCClientSecret(t *testing.T) {
	t.Parallel()

	client := &portalIdentityProviderCapturingClient{t: t}
	api := newPortalIdentityProviderTestAPI(client)
	config := kkComps.CreateCreateIdentityProviderConfigOIDCIdentityProviderConfig(
		kkComps.OIDCIdentityProviderConfig{
			IssuerURL: "https://accounts.google.com",
			ClientID:  "client-id-1",
			Scopes:    []string{"openid"},
		},
	)

	_, err := api.CreatePortalIdentityProvider(t.Context(), "portal-123", kkComps.CreateIdentityProvider{
		Type:   kkComps.IdentityProviderTypeOidc.ToPointer(),
		Config: &config,
	})
	if err == nil {
		t.Fatal("expected missing client secret to return an error")
	}
	if got, want := err.Error(), "oidc client secret is required"; got != want {
		t.Fatalf("unexpected error: got %q, want %q", got, want)
	}
	if client.request != nil {
		t.Fatalf("expected no request to be sent, got %#v", client.request)
	}
}

func TestPortalIdentityProviderAPIImplCreatePortalIdentityProviderOmitsLoginPath(t *testing.T) {
	t.Parallel()

	client := &portalIdentityProviderCapturingClient{t: t}
	api := newPortalIdentityProviderTestAPI(client)
	loginPath := "oidc-login"

	_, err := api.CreatePortalIdentityProvider(t.Context(), "portal-123", kkComps.CreateIdentityProvider{
		Type:      kkComps.IdentityProviderTypeOidc.ToPointer(),
		LoginPath: &loginPath,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var requestBody map[string]any
	if err := json.Unmarshal(client.requestBody, &requestBody); err != nil {
		t.Fatalf("failed to decode request body: %v", err)
	}
	if _, ok := requestBody["login_path"]; ok {
		t.Fatalf("expected login_path to be omitted from portal create body, got %v", requestBody["login_path"])
	}
	if _, ok := requestBody["enabled"]; ok {
		t.Fatalf("expected enabled to be omitted from portal create body, got %v", requestBody["enabled"])
	}
}

func TestPortalIdentityProviderAPIImplCreatePortalIdentityProviderRejectsMissingPortalAuthSettings(t *testing.T) {
	t.Parallel()

	api := &PortalIdentityProviderAPIImpl{SDK: &kkSDK.SDK{}}
	_, err := api.CreatePortalIdentityProvider(t.Context(), "portal-123", kkComps.CreateIdentityProvider{})
	if err == nil {
		t.Fatal("expected missing portal auth settings API to return an error")
	}
}

func TestPortalIdentityProviderAPIImplRejectsMissingPortalAuthSettings(t *testing.T) {
	t.Parallel()

	api := &PortalIdentityProviderAPIImpl{SDK: &kkSDK.SDK{}}
	tests := []struct {
		name string
		call func() error
	}{
		{
			name: "list",
			call: func() error {
				_, err := api.ListPortalIdentityProviders(t.Context(), kkOps.GetPortalIdentityProvidersRequest{})
				return err
			},
		},
		{
			name: "get",
			call: func() error {
				_, err := api.GetPortalIdentityProvider(t.Context(), "portal-123", "provider-123")
				return err
			},
		},
		{
			name: "update",
			call: func() error {
				_, err := api.UpdatePortalIdentityProvider(
					t.Context(),
					kkOps.UpdatePortalIdentityProviderRequest{},
				)
				return err
			},
		},
		{
			name: "delete",
			call: func() error {
				_, err := api.DeletePortalIdentityProvider(t.Context(), "portal-123", "provider-123")
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.call(); err == nil {
				t.Fatal("expected missing portal auth settings API to return an error")
			} else if err.Error() != "SDK portal auth settings API is nil" {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestKonnectSDKGetPortalIdentityProviderAPIRejectsMissingPortalAuthSettings(t *testing.T) {
	t.Parallel()

	sdk := &KonnectSDK{SDK: &kkSDK.SDK{}}
	if api := sdk.GetPortalIdentityProviderAPI(); api != nil {
		t.Fatalf("expected nil portal identity provider API, got %#v", api)
	}
}
