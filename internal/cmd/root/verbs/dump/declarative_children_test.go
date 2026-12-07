package dump

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	declresources "github.com/kong/kongctl/internal/declarative/resources"
	declstate "github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizePortalPageSlug(t *testing.T) {
	tests := []struct {
		name        string
		rawSlug     string
		parentPage  string
		wantSlug    string
		expectError bool
	}{
		{
			name:       "root slug",
			rawSlug:    "/",
			parentPage: "",
			wantSlug:   "/",
		},
		{
			name:        "root slug with parent",
			rawSlug:     "/",
			parentPage:  "parent-id",
			expectError: true,
		},
		{
			name:     "leading slash",
			rawSlug:  "/apis",
			wantSlug: "apis",
		},
		{
			name:     "trailing slash",
			rawSlug:  "apis/",
			wantSlug: "apis",
		},
		{
			name:     "no slashes",
			rawSlug:  "apis",
			wantSlug: "apis",
		},
		{
			name:     "trim whitespace",
			rawSlug:  "  /getting-started  ",
			wantSlug: "getting-started",
		},
		{
			name:        "multi segment with leading slash",
			rawSlug:     "/guides/publish-apis",
			expectError: true,
		},
		{
			name:        "multi segment without leading slash",
			rawSlug:     "guides/publish-apis",
			expectError: true,
		},
		{
			name:        "empty slug",
			rawSlug:     "",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizePortalPageSlug(tt.rawSlug, tt.parentPage)
			if tt.expectError {
				if err == nil {
					t.Fatalf("expected error, got nil (slug=%q)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.wantSlug {
				t.Fatalf("expected slug %q, got %q", tt.wantSlug, got)
			}
		})
	}
}

func TestAPIImplementationResourceFromStateControlPlane(t *testing.T) {
	resource, ok := apiImplementationResourceFromState(declstate.APIImplementation{
		ID: "implementation-id",
		ControlPlane: &struct{ ID string }{
			ID: "control-plane-id",
		},
	})
	require.True(t, ok)
	assert.Equal(t, "implementation-id", resource.Ref)
	require.NotNil(t, resource.ControlPlaneReference)
	assert.Equal(t, "control-plane-id", resource.ControlPlaneReference.GetControlPlane().ID)
}

func TestMapPortalPageToResourceOmitsMetadataPresentInFrontmatter(t *testing.T) {
	t.Parallel()

	resource, err := mapPortalPageToResource(&declstate.PortalPage{
		ID:          "page-1",
		Slug:        "/getting-started",
		Title:       "API title",
		Description: "API description",
		Content: `---
title: Frontmatter title
description: Frontmatter description
---

# Body
`,
		Visibility: "public",
		Status:     "published",
	})
	require.NoError(t, err)

	require.Nil(t, resource.Title)
	require.Nil(t, resource.Description)
	require.Equal(t, "getting-started", resource.Slug)
	require.Contains(t, resource.Content, "title: Frontmatter title")
}

func TestMapPortalSnippetToResourceOmitsMetadataPresentInFrontmatter(t *testing.T) {
	t.Parallel()

	resource := mapPortalSnippetToResource(&declstate.PortalSnippet{
		ID:          "snippet-1",
		Name:        "welcome",
		Title:       "API title",
		Description: "API description",
		Content: `---
title: Frontmatter title
description: Frontmatter description
---

<div>Welcome</div>
`,
		Visibility: "public",
		Status:     "published",
	})

	require.Nil(t, resource.Title)
	require.Nil(t, resource.Description)
	require.Equal(t, "welcome", resource.Name)
	require.Contains(t, resource.Content, "description: Frontmatter description")
}

func TestMapAPIDocumentToResourceOmitsMetadataPresentInFrontmatter(t *testing.T) {
	t.Parallel()

	resource := mapAPIDocumentToResource(&declstate.APIDocument{
		ID:     "doc-1",
		Title:  "API title",
		Slug:   "api-slug",
		Status: "published",
		Content: `---
title: Frontmatter title
slug: frontmatter-slug
status: unpublished
---

# Body
`,
	})

	require.Nil(t, resource.Title)
	require.Nil(t, resource.Slug)
	require.Nil(t, resource.Status)
	require.Contains(t, resource.Content, "status: unpublished")
}

func TestMapAPIDocumentToResourceKeepsMetadataAbsentFromFrontmatter(t *testing.T) {
	t.Parallel()

	resource := mapAPIDocumentToResource(&declstate.APIDocument{
		ID:     "doc-1",
		Title:  "API title",
		Slug:   "api-slug",
		Status: "published",
		Content: `---
title: Frontmatter title
---

# Body
`,
	})

	require.Nil(t, resource.Title)
	require.NotNil(t, resource.Slug)
	require.Equal(t, "api-slug", *resource.Slug)
	require.NotNil(t, resource.Status)
	require.Equal(t, "published", string(*resource.Status))
}

func TestBuildEventGatewayVirtualClustersPreservesTopicAliases(t *testing.T) {
	t.Parallel()

	condition := "context.auth.type == 'anonymous'"
	conflict := kkComps.VirtualClusterTopicAliasConflictIgnore
	description := "virtual cluster"
	client := declstate.NewClient(declstate.ClientConfig{
		EventGatewayVirtualClusterAPI: &stubDumpEventGatewayVirtualClusterAPI{
			clusters: []kkComps.VirtualCluster{{
				ID:          "virtual-cluster-id",
				Name:        "virtual-cluster",
				Description: &description,
				Destination: kkComps.BackendClusterReference{
					ID:   "backend-cluster-id",
					Name: "backend-cluster",
				},
				Authentication: []kkComps.VirtualClusterAuthenticationSensitiveDataAwareScheme{
					kkComps.CreateVirtualClusterAuthenticationSensitiveDataAwareSchemeAnonymous(
						kkComps.VirtualClusterAuthenticationAnonymous{},
					),
				},
				TopicAliases: []kkComps.VirtualClusterTopicAlias{{
					Alias:     "public-orders",
					Topic:     "tenant-a.orders",
					Condition: &condition,
					Conflict:  &conflict,
				}},
				ACLMode:  kkComps.VirtualClusterACLModePassthrough,
				DNSLabel: "vc-default",
			}},
		},
	})

	resources, err := buildEventGatewayVirtualClusters(context.Background(), nil, client, "gateway-id", "gateway")
	require.NoError(t, err)
	require.Len(t, resources, 1)
	require.NotNil(t, resources[0].Destination.BackendClusterReferenceByName)
	require.Equal(t, "backend-cluster", resources[0].Destination.BackendClusterReferenceByName.Name)
	require.Nil(t, resources[0].Destination.BackendClusterReferenceByID)
	require.Equal(t, []kkComps.VirtualClusterTopicAlias{{
		Alias:     "public-orders",
		Topic:     "tenant-a.orders",
		Condition: &condition,
		Conflict:  &conflict,
	}}, resources[0].TopicAliases)
}

func TestConvertBackendClusterDestination(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		destination kkComps.BackendClusterReference
		want        kkComps.BackendClusterReferenceModify
	}{
		{
			name:        "prefer name over ID for recreation",
			destination: kkComps.BackendClusterReference{ID: "old-backend-id", Name: "backend"},
			want: kkComps.CreateBackendClusterReferenceModifyBackendClusterReferenceByName(
				kkComps.BackendClusterReferenceByName{Name: "backend"},
			),
		},
		{
			name:        "retain ID when name is unavailable",
			destination: kkComps.BackendClusterReference{ID: "backend-id"},
			want: kkComps.CreateBackendClusterReferenceModifyBackendClusterReferenceByID(
				kkComps.BackendClusterReferenceByID{ID: "backend-id"},
			),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, convertBackendClusterDestination(tc.destination))
		})
	}
}

func TestResolveAPIPublicationRef(t *testing.T) {
	apiID := "api-123"
	portalID := "portal-456"

	t.Run("uses publication id when provided", func(t *testing.T) {
		ref, err := resolveAPIPublicationRef(apiID, portalID, "pub-789")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ref != "pub-789" {
			t.Fatalf("expected ref to be publication id, got %q", ref)
		}
	})

	t.Run("generates ref when id missing", func(t *testing.T) {
		ref, err := resolveAPIPublicationRef(apiID, portalID, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		expected := buildChildRef("api-publication", apiID, portalID)
		if ref != expected {
			t.Fatalf("expected ref %q, got %q", expected, ref)
		}
	})

	t.Run("errors when portal id missing", func(t *testing.T) {
		if _, err := resolveAPIPublicationRef(apiID, "", ""); err == nil {
			t.Fatalf("expected error, got nil")
		}
	})
}

type stubDumpEventGatewayVirtualClusterAPI struct {
	clusters []kkComps.VirtualCluster
}

func (s *stubDumpEventGatewayVirtualClusterAPI) ListEventGatewayVirtualClusters(
	context.Context,
	kkOps.ListEventGatewayVirtualClustersRequest,
	...kkOps.Option,
) (*kkOps.ListEventGatewayVirtualClustersResponse, error) {
	return &kkOps.ListEventGatewayVirtualClustersResponse{
		ListVirtualClustersResponse: &kkComps.ListVirtualClustersResponse{
			Meta: &kkComps.CursorMeta{
				Page: kkComps.CursorMetaPage{
					Size: float64(len(s.clusters)),
				},
			},
			Data: s.clusters,
		},
	}, nil
}

func (s *stubDumpEventGatewayVirtualClusterAPI) FetchEventGatewayVirtualCluster(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.GetEventGatewayVirtualClusterResponse, error) {
	return nil, nil
}

func (s *stubDumpEventGatewayVirtualClusterAPI) CreateEventGatewayVirtualCluster(
	context.Context,
	string,
	kkComps.CreateVirtualClusterRequest,
	...kkOps.Option,
) (*kkOps.CreateEventGatewayVirtualClusterResponse, error) {
	return nil, nil
}

func (s *stubDumpEventGatewayVirtualClusterAPI) UpdateEventGatewayVirtualCluster(
	context.Context,
	string,
	string,
	kkComps.UpdateVirtualClusterRequest,
	...kkOps.Option,
) (*kkOps.UpdateEventGatewayVirtualClusterResponse, error) {
	return nil, nil
}

func (s *stubDumpEventGatewayVirtualClusterAPI) DeleteEventGatewayVirtualCluster(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.DeleteEventGatewayVirtualClusterResponse, error) {
	return nil, nil
}

type stubDumpPortalAuthSettingsAPI struct {
	getResponse *kkOps.GetPortalAuthenticationSettingsResponse
	getErr      error
}

func (s *stubDumpPortalAuthSettingsAPI) UpdatePortalAuthenticationSettings(
	context.Context,
	string,
	*kkComps.PortalAuthenticationSettingsUpdateRequest,
	...kkOps.Option,
) (*kkOps.UpdatePortalAuthenticationSettingsResponse, error) {
	return nil, nil
}

func (s *stubDumpPortalAuthSettingsAPI) GetPortalAuthenticationSettings(
	_ context.Context,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.GetPortalAuthenticationSettingsResponse, error) {
	if s.getResponse != nil || s.getErr != nil {
		return s.getResponse, s.getErr
	}
	return &kkOps.GetPortalAuthenticationSettingsResponse{
		PortalAuthenticationSettingsResponse: &kkComps.PortalAuthenticationSettingsResponse{},
	}, nil
}

func (s *stubDumpPortalAuthSettingsAPI) ListPortalTeamGroupMappings(
	context.Context,
	kkOps.ListPortalTeamGroupMappingsRequest,
	...kkOps.Option,
) (*kkOps.ListPortalTeamGroupMappingsResponse, error) {
	return &kkOps.ListPortalTeamGroupMappingsResponse{}, nil
}

func (s *stubDumpPortalAuthSettingsAPI) UpdatePortalTeamGroupMappings(
	context.Context,
	string,
	*kkComps.PortalTeamGroupMappingsUpdateRequest,
	...kkOps.Option,
) (*kkOps.UpdatePortalTeamGroupMappingsResponse, error) {
	return &kkOps.UpdatePortalTeamGroupMappingsResponse{}, nil
}

type stubDumpPortalIdentityProviderAPI struct {
	listResponse *kkOps.GetPortalIdentityProvidersResponse
	listErr      error
}

func (s *stubDumpPortalIdentityProviderAPI) ListPortalIdentityProviders(
	_ context.Context,
	_ kkOps.GetPortalIdentityProvidersRequest,
	_ ...kkOps.Option,
) (*kkOps.GetPortalIdentityProvidersResponse, error) {
	if s.listResponse != nil || s.listErr != nil {
		return s.listResponse, s.listErr
	}
	return &kkOps.GetPortalIdentityProvidersResponse{}, nil
}

func (s *stubDumpPortalIdentityProviderAPI) GetPortalIdentityProvider(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.GetPortalIdentityProviderResponse, error) {
	return nil, nil
}

func (s *stubDumpPortalIdentityProviderAPI) CreatePortalIdentityProvider(
	context.Context,
	string,
	kkComps.CreateIdentityProvider,
	...kkOps.Option,
) (*kkOps.CreatePortalIdentityProviderResponse, error) {
	return nil, nil
}

func (s *stubDumpPortalIdentityProviderAPI) UpdatePortalIdentityProvider(
	context.Context,
	kkOps.UpdatePortalIdentityProviderRequest,
	...kkOps.Option,
) (*kkOps.UpdatePortalIdentityProviderResponse, error) {
	return nil, nil
}

func (s *stubDumpPortalIdentityProviderAPI) DeletePortalIdentityProvider(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.DeletePortalIdentityProviderResponse, error) {
	return nil, nil
}

type stubDumpPortalAuditLogsAPI struct {
	getResponse *kkOps.GetPortalAuditLogWebhookResponse
	getErr      error
}

func (s *stubDumpPortalAuditLogsAPI) GetPortalAuditLogWebhook(
	_ context.Context,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.GetPortalAuditLogWebhookResponse, error) {
	if s.getResponse != nil || s.getErr != nil {
		return s.getResponse, s.getErr
	}
	return &kkOps.GetPortalAuditLogWebhookResponse{}, nil
}

func (s *stubDumpPortalAuditLogsAPI) UpdatePortalAuditLogWebhook(
	context.Context,
	string,
	*kkComps.UpdatePortalAuditLogWebhook,
	...kkOps.Option,
) (*kkOps.UpdatePortalAuditLogWebhookResponse, error) {
	return nil, nil
}

func (s *stubDumpPortalAuditLogsAPI) DeletePortalAuditLogWebhook(
	context.Context,
	string,
	...kkOps.Option,
) (*kkOps.DeletePortalAuditLogWebhookResponse, error) {
	return nil, nil
}

func TestBuildPortalAuthSettings_IncludesOnlySupportedFields(t *testing.T) {
	t.Parallel()

	client := declstate.NewClient(declstate.ClientConfig{
		PortalAuthSettingsAPI: &stubDumpPortalAuthSettingsAPI{
			getResponse: &kkOps.GetPortalAuthenticationSettingsResponse{
				PortalAuthenticationSettingsResponse: &kkComps.PortalAuthenticationSettingsResponse{
					BasicAuthEnabled:       true,
					KonnectMappingEnabled:  true,
					IdpMappingEnabled:      new(false),
					OidcAuthEnabled:        true,
					SamlAuthEnabled:        new(true),
					OidcTeamMappingEnabled: true,
				},
			},
		},
	})

	resource, err := buildPortalAuthSettings(context.Background(), client, "portal-1")
	require.NoError(t, err)
	require.NotNil(t, resource)
	require.NotEmpty(t, resource.Ref)
	require.NotNil(t, resource.BasicAuthEnabled)
	require.True(t, *resource.BasicAuthEnabled)
	require.NotNil(t, resource.KonnectMappingEnabled)
	require.True(t, *resource.KonnectMappingEnabled)
	require.NotNil(t, resource.IdpMappingEnabled)
	require.False(t, *resource.IdpMappingEnabled)
	require.Nil(t, resource.OidcAuthEnabled)
	require.Nil(t, resource.SamlAuthEnabled)
	require.Nil(t, resource.OidcTeamMappingEnabled)
	require.Nil(t, resource.OidcIssuer)
	require.Nil(t, resource.OidcClientID)
	require.Nil(t, resource.OidcClientSecret)
	require.Nil(t, resource.OidcClaimMappings)
	require.Nil(t, resource.OidcScopes)
}

func TestBuildPortalIdentityProviders_MapsOIDCAndSAMLChildren(t *testing.T) {
	t.Parallel()

	oidcID := "portal-idp-oidc"
	samlID := "portal-idp-saml"
	oidcEnabled := true
	samlEnabled := false
	oidcType := kkComps.IdentityProviderTypeOidc
	samlType := kkComps.IdentityProviderTypeSaml

	client := declstate.NewClient(declstate.ClientConfig{
		PortalIdentityProviderAPI: &stubDumpPortalIdentityProviderAPI{
			listResponse: &kkOps.GetPortalIdentityProvidersResponse{
				PortalIdentityProviders: []kkComps.PortalIdentityProvider{
					{
						ID:      &oidcID,
						Type:    &oidcType,
						Enabled: &oidcEnabled,
						Config: &kkComps.PortalIdentityProviderConfig{
							Type: kkComps.PortalIdentityProviderConfigTypePortalOIDCIdentityProviderConfig,
							PortalOIDCIdentityProviderConfig: &kkComps.PortalOIDCIdentityProviderConfig{
								IssuerURL:         "https://issuer.example.test",
								BackchannelLogout: &kkComps.OIDCIdentityProviderBackChannelLogout{Enabled: new(false)},
								ClientID:          "client-id",
								Scopes:            []string{"openid", "email"},
								ClaimMappings: &kkComps.OIDCIdentityProviderClaimMappings{
									Email: new("email"),
								},
							},
						},
					},
					{
						ID:      &samlID,
						Type:    &samlType,
						Enabled: &samlEnabled,
						Config: &kkComps.PortalIdentityProviderConfig{
							Type: kkComps.PortalIdentityProviderConfigTypePortalSAMLIdentityProviderConfig,
							PortalSAMLIdentityProviderConfig: &kkComps.PortalSAMLIdentityProviderConfig{
								IdpMetadataURL: new("https://issuer.example.test/saml.xml"),
							},
						},
					},
				},
			},
		},
	})

	resources, err := buildPortalIdentityProviders(context.Background(), client, "portal-1")
	require.NoError(t, err)
	require.Len(t, resources, 2)

	require.Equal(t, kkComps.IdentityProviderTypeOidc, *resources[0].Type)
	require.Equal(t, oidcEnabled, *resources[0].Enabled)
	require.NotNil(t, resources[0].Config)
	require.Equal(
		t,
		kkComps.PortalUpdateIdentityProviderConfigTypeUpdateOIDCIdentityProviderConfig,
		resources[0].Config.Type,
	)
	require.NotNil(t, resources[0].Config.UpdateOIDCIdentityProviderConfig)
	require.Equal(t, "https://issuer.example.test", *resources[0].Config.UpdateOIDCIdentityProviderConfig.IssuerURL)
	require.Equal(t, "client-id", *resources[0].Config.UpdateOIDCIdentityProviderConfig.ClientID)
	require.Nil(t, resources[0].Config.UpdateOIDCIdentityProviderConfig.ClientSecret)
	require.Equal(t, new(false), resources[0].Config.UpdateOIDCIdentityProviderConfig.BackchannelLogout.Enabled)

	require.Equal(t, kkComps.IdentityProviderTypeSaml, *resources[1].Type)
	require.Equal(t, samlEnabled, *resources[1].Enabled)
	require.NotNil(t, resources[1].Config)
	require.Equal(
		t,
		kkComps.PortalUpdateIdentityProviderConfigTypeUpdateSAMLIdentityProviderConfig,
		resources[1].Config.Type,
	)
	require.NotNil(t, resources[1].Config.UpdateSAMLIdentityProviderConfig)
	require.Equal(
		t,
		"https://issuer.example.test/saml.xml",
		*resources[1].Config.UpdateSAMLIdentityProviderConfig.IdpMetadataURL,
	)
}

func TestBuildPortalAuditLogWebhook_OnlyIncludesConfiguredWebhooks(t *testing.T) {
	t.Parallel()

	boolPtr := func(v bool) *bool { return &v }
	stringPtr := func(v string) *string { return &v }

	tests := []struct {
		name              string
		webhook           *kkComps.PortalAuditLogWebhook
		wantResource      bool
		wantEnabled       *bool
		wantDestinationID string
	}{
		{
			name:         "nil webhook",
			webhook:      nil,
			wantResource: false,
		},
		{
			name: "disabled without destination",
			webhook: &kkComps.PortalAuditLogWebhook{
				Enabled: boolPtr(false),
			},
			wantResource: false,
		},
		{
			name: "disabled with destination",
			webhook: &kkComps.PortalAuditLogWebhook{
				Enabled:               boolPtr(false),
				AuditLogDestinationID: stringPtr("destination-1"),
			},
			wantResource:      true,
			wantEnabled:       boolPtr(false),
			wantDestinationID: "destination-1",
		},
		{
			name: "destination without enabled",
			webhook: &kkComps.PortalAuditLogWebhook{
				AuditLogDestinationID: stringPtr("destination-1"),
			},
			wantResource:      true,
			wantDestinationID: "destination-1",
		},
		{
			name: "enabled with destination",
			webhook: &kkComps.PortalAuditLogWebhook{
				Enabled:               boolPtr(true),
				AuditLogDestinationID: stringPtr("destination-1"),
			},
			wantResource:      true,
			wantEnabled:       boolPtr(true),
			wantDestinationID: "destination-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := declstate.NewClient(declstate.ClientConfig{
				PortalAuditLogsAPI: &stubDumpPortalAuditLogsAPI{
					getResponse: &kkOps.GetPortalAuditLogWebhookResponse{
						PortalAuditLogWebhook: tt.webhook,
					},
				},
			})

			resource, err := buildPortalAuditLogWebhook(context.Background(), client, "portal-1")
			require.NoError(t, err)
			if !tt.wantResource {
				require.Nil(t, resource)
				return
			}

			require.NotNil(t, resource)
			require.NotEmpty(t, resource.Ref)
			if tt.wantEnabled == nil {
				require.Nil(t, resource.Enabled)
			} else {
				require.NotNil(t, resource.Enabled)
				require.Equal(t, *tt.wantEnabled, *resource.Enabled)
			}
			require.Equal(t, tt.wantDestinationID, resource.AuditLogDestinationID)
		})
	}
}

type stubDumpSystemAccountAPI struct {
	list func(context.Context, kkOps.GetSystemAccountsRequest) (*kkOps.GetSystemAccountsResponse, error)
}

func (s stubDumpSystemAccountAPI) ListSystemAccounts(
	ctx context.Context,
	request kkOps.GetSystemAccountsRequest,
) (*kkOps.GetSystemAccountsResponse, error) {
	return s.list(ctx, request)
}

func (s stubDumpSystemAccountAPI) GetSystemAccount(
	context.Context,
	string,
) (*kkOps.GetSystemAccountsIDResponse, error) {
	return nil, nil
}

type stubDumpSystemAccountMembershipAPI struct {
	list func(
		context.Context,
		kkOps.GetSystemAccountsAccountIDTeamsRequest,
		...kkOps.Option,
	) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error)
}

func (s stubDumpSystemAccountMembershipAPI) ListSystemAccountTeams(
	ctx context.Context,
	request kkOps.GetSystemAccountsAccountIDTeamsRequest,
	opts ...kkOps.Option,
) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
	return s.list(ctx, request, opts...)
}

func (s stubDumpSystemAccountMembershipAPI) AddSystemAccountToTeam(
	context.Context,
	string,
	*kkComps.AddSystemAccountToTeam,
	...kkOps.Option,
) (*kkOps.PostTeamsTeamIDSystemAccountsResponse, error) {
	return nil, nil
}

func (s stubDumpSystemAccountMembershipAPI) RemoveSystemAccountFromTeam(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.DeleteTeamsTeamIDSystemAccountsAccountIDResponse, error) {
	return nil, nil
}

type stubDumpSystemAccountRolesAPI struct {
	list func(
		context.Context,
		string,
		*kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
		...kkOps.Option,
	) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error)
}

func (s stubDumpSystemAccountRolesAPI) ListSystemAccountRoles(
	ctx context.Context,
	accountID string,
	filter *kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error) {
	return s.list(ctx, accountID, filter, opts...)
}

func (s stubDumpSystemAccountRolesAPI) AssignSystemAccountRole(
	context.Context,
	string,
	*kkComps.AssignRole,
	...kkOps.Option,
) (*kkOps.PostSystemAccountsAccountIDAssignedRolesResponse, error) {
	return nil, nil
}

func (s stubDumpSystemAccountRolesAPI) RemoveSystemAccountRole(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.DeleteSystemAccountsAccountIDAssignedRolesRoleIDResponse, error) {
	return nil, nil
}

func TestCollectOrganizationSystemAccountsFromTeamMemberships(t *testing.T) {
	t.Parallel()

	accountID := "sa-123"
	accountName := "system-account-one"
	teamID := "team-123"
	teamName := "team-one"
	roleID := "role-123"
	roleName := "Viewer"
	entityID := "*"
	entityTypeName := "APIs"
	entityRegion := "us"

	client := declstate.NewClient(declstate.ClientConfig{
		SystemAccountAPI: &stubDumpSystemAccountAPI{
			list: func(
				context.Context, kkOps.GetSystemAccountsRequest,
			) (*kkOps.GetSystemAccountsResponse, error) {
				return &kkOps.GetSystemAccountsResponse{
					SystemAccountCollection: &kkComps.SystemAccountCollection{
						Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
						Data: []kkComps.SystemAccount{{ID: &accountID, Name: &accountName}},
					},
				}, nil
			},
		},
		SystemAccountMembershipAPI: &stubDumpSystemAccountMembershipAPI{
			list: func(
				context.Context,
				kkOps.GetSystemAccountsAccountIDTeamsRequest,
				...kkOps.Option,
			) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
				return &kkOps.GetSystemAccountsAccountIDTeamsResponse{
					TeamCollection: &kkComps.TeamCollection{
						Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
						Data: []kkComps.Team{{ID: &teamID, Name: &teamName}},
					},
				}, nil
			},
		},
		SystemAccountRolesAPI: &stubDumpSystemAccountRolesAPI{
			list: func(
				context.Context,
				string,
				*kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
				...kkOps.Option,
			) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error) {
				region := kkComps.AssignedRoleEntityRegion(entityRegion)
				return &kkOps.GetSystemAccountsAccountIDAssignedRolesResponse{
					AssignedRoleCollection: &kkComps.AssignedRoleCollection{
						Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
						Data: []kkComps.AssignedRole{
							{
								ID:             &roleID,
								RoleName:       &roleName,
								EntityID:       &entityID,
								EntityTypeName: &entityTypeName,
								EntityRegion:   &region,
							},
						},
					},
				}, nil
			},
		},
	})

	got, err := collectOrganizationSystemAccountsFromTeamMemberships(
		t.Context(), client,
		[]declresources.OrganizationTeamResource{{BaseResource: declresources.BaseResource{Ref: teamID}}}, 100,
	)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, accountName, got[0].Ref)
	require.Equal(t, accountName, got[0].Name)
	require.Len(t, got[0].Teams, 1)
	require.Equal(t, accountName, got[0].Teams[0].SystemAccount)
	require.Equal(t, teamID, got[0].Teams[0].Team)
	require.Len(t, got[0].Roles, 1)
	require.Equal(t, roleName, got[0].Roles[0].RoleName)
	require.Equal(t, entityTypeName, got[0].Roles[0].EntityTypeName)
	require.Equal(t, entityRegion, got[0].Roles[0].EntityRegion)
}

func TestPopulateOrganizationTeamChildrenIncludesEveryRolePage(t *testing.T) {
	var pages []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page[number]"))
		require.NoError(t, err)
		pages = append(pages, page)
		roles := make([]kkComps.AssignedRole, 0)
		for i := (page - 1) * 10; i < min(page*10, 29); i++ {
			roles = append(roles, kkComps.AssignedRole{
				ID: new(
					fmt.Sprintf("role-%d", i),
				), RoleName: new("Viewer"), EntityID: new(fmt.Sprintf("cp-%d", i)),
				EntityTypeName: new(
					"Control Planes",
				), EntityRegion: new(kkComps.AssignedRoleEntityRegionEu),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(kkComps.AssignedRoleCollection{
			Data: roles, Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 29}},
		}))
	}))
	defer server.Close()
	client := declstate.NewClient(
		declstate.ClientConfig{OrganizationTeamRolesAPI: &helpers.OrganizationTeamRolesAPIImpl{
			OrganizationAssignedRolesClientConfig: helpers.OrganizationAssignedRolesClientConfig{
				BaseURL:    server.URL,
				HTTPClient: server.Client(),
			},
		}},
	)
	teams := []declresources.OrganizationTeamResource{
		{BaseResource: declresources.BaseResource{Ref: "team-id"}},
	}
	require.NoError(t, populateOrganizationTeamChildren(t.Context(), client, teams, 100))
	require.Len(t, teams[0].Roles, 29)
	require.Equal(t, []int{1, 2, 3}, pages)
	for i, role := range teams[0].Roles {
		require.Equal(t, fmt.Sprintf("role-%d", i), role.Ref)
		require.Equal(t, fmt.Sprintf("cp-%d", i), role.EntityID)
		require.Equal(t, "Control Planes", role.EntityTypeName)
		require.Equal(t, "Viewer", role.RoleName)
		require.Equal(t, "eu", role.EntityRegion)
	}
}

func TestPopulateOrganizationTeamChildrenHonorsPageSize(t *testing.T) {
	for _, size := range []int{1, 10, 99, 100, 101, 1000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			requestSize := min(size, 100)
			var pages []int
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Query().Get("page[size]") != strconv.Itoa(requestSize) {
						http.Error(w, `{"message":"page[size] > max page size"}`, http.StatusBadRequest)
						return
					}
					page, err := strconv.Atoi(r.URL.Query().Get("page[number]"))
					require.NoError(t, err)
					pages = append(pages, page)
					data := make([]kkComps.AssignedRole, 0)
					for i := (page - 1) * requestSize; i < min(page*requestSize, 101); i++ {
						data = append(
							data,
							kkComps.AssignedRole{ID: new(fmt.Sprintf("role-%d", i))},
						)
					}
					w.Header().Set("Content-Type", "application/json")
					require.NoError(
						t,
						json.NewEncoder(w).
							Encode(kkComps.AssignedRoleCollection{
								Data: data,
								Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 101}},
							}),
					)
				}),
			)
			defer server.Close()
			client := declstate.NewClient(
				declstate.ClientConfig{
					OrganizationTeamRolesAPI: &helpers.OrganizationTeamRolesAPIImpl{
						OrganizationAssignedRolesClientConfig: helpers.OrganizationAssignedRolesClientConfig{
							BaseURL:    server.URL,
							HTTPClient: server.Client(),
						},
					},
				},
			)
			teams := []declresources.OrganizationTeamResource{
				{BaseResource: declresources.BaseResource{Ref: "team-1"}},
			}
			require.NoError(
				t,
				populateOrganizationTeamChildren(t.Context(), client, teams, int64(size)),
			)
			require.Len(t, teams[0].Roles, 101)
			require.Len(t, pages, (101+requestSize-1)/requestSize)
		})
	}
}

func (s stubDumpSystemAccountRolesAPI) ListSystemAccountRolesPage(
	ctx context.Context, accountID string, pageSize, pageNumber int64,
) (*kkComps.AssignedRoleCollection, error) {
	response, err := s.ListSystemAccountRoles(ctx, accountID, nil)
	if err != nil || response == nil {
		return nil, err
	}
	collection := response.AssignedRoleCollection
	if collection == nil {
		return nil, nil
	}
	start := min((pageNumber-1)*pageSize, int64(len(collection.Data)))
	end := min(start+pageSize, int64(len(collection.Data)))
	return &kkComps.AssignedRoleCollection{Meta: collection.Meta, Data: collection.Data[start:end]}, nil
}

func TestSystemAccountDumpHonorsPageSizeAndReadsEveryRole(t *testing.T) {
	for _, size := range []int{1, 10, 99, 100, 101, 1000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			requestSize := min(size, 100)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				require.Equal(t, strconv.Itoa(requestSize), r.URL.Query().Get("page[size]"))
				page, err := strconv.Atoi(r.URL.Query().Get("page[number]"))
				require.NoError(t, err)
				data := make([]kkComps.AssignedRole, 0)
				for i := (page - 1) * requestSize; i < min(page*requestSize, 101); i++ {
					data = append(data, kkComps.AssignedRole{ID: new(fmt.Sprintf("role-%d", i))})
				}
				w.Header().Set("Content-Type", "application/json")
				require.NoError(t, json.NewEncoder(w).Encode(kkComps.AssignedRoleCollection{
					Data: data,
					Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 101}},
				}))
			}))
			defer server.Close()
			client := declstate.NewClient(declstate.ClientConfig{
				SystemAccountAPI: &stubDumpSystemAccountAPI{list: func(
					context.Context, kkOps.GetSystemAccountsRequest,
				) (*kkOps.GetSystemAccountsResponse, error) {
					return &kkOps.GetSystemAccountsResponse{SystemAccountCollection: &kkComps.SystemAccountCollection{
						Data: []kkComps.SystemAccount{{ID: new("account-1"), Name: new("automation")}},
						Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
					}}, nil
				}},
				SystemAccountMembershipAPI: &stubDumpSystemAccountMembershipAPI{list: func(
					context.Context, kkOps.GetSystemAccountsAccountIDTeamsRequest, ...kkOps.Option,
				) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
					return &kkOps.GetSystemAccountsAccountIDTeamsResponse{TeamCollection: &kkComps.TeamCollection{
						Data: []kkComps.Team{
							{ID: new("team-1")},
						}, Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
					}}, nil
				}},
				SystemAccountRolesAPI: &helpers.SystemAccountRolesAPIImpl{
					OrganizationAssignedRolesClientConfig: helpers.OrganizationAssignedRolesClientConfig{
						BaseURL: server.URL, HTTPClient: server.Client(),
					},
				},
			})
			accounts, err := collectOrganizationSystemAccountsFromTeamMemberships(
				t.Context(), client,
				[]declresources.OrganizationTeamResource{{BaseResource: declresources.BaseResource{Ref: "team-1"}}},
				int64(size),
			)
			require.NoError(t, err)
			require.Len(t, accounts, 1)
			require.Len(t, accounts[0].Roles, 101)
			require.Equal(t, (101+requestSize-1)/requestSize, calls)
		})
	}
}
