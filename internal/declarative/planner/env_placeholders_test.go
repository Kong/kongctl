package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestGeneratePlan_PreservesDeferredEnvPlaceholders(t *testing.T) {
	ctx := context.Background()
	mockPortalAPI := new(MockPortalAPI)
	mockAPIAPI := new(MockAPIAPI)
	mockAppAuthAPI := new(MockAppAuthStrategiesAPI)
	client := state.NewClient(state.ClientConfig{
		PortalAPI:  mockPortalAPI,
		APIAPI:     mockAPIAPI,
		AppAuthAPI: mockAppAuthAPI,
	})
	planner := NewPlanner(client, slog.Default())

	mockPortalAPI.On("ListPortals", mock.Anything, mock.Anything).Return(&kkOps.ListPortalsResponse{
		ListPortalsResponse: &kkComps.ListPortalsResponse{
			Data: []kkComps.ListPortalsResponsePortal{},
			Meta: kkComps.PaginatedMeta{
				Page: kkComps.PageMeta{Total: 0},
			},
		},
	}, nil)
	mockAppAuthAPI.On("ListAppAuthStrategies", mock.Anything, mock.Anything).
		Return(&kkOps.ListAppAuthStrategiesResponse{
			ListAppAuthStrategiesResponse: &kkComps.ListAppAuthStrategiesResponse{
				Data: []kkComps.AppAuthStrategy{},
				Meta: kkComps.PaginatedMeta{
					Page: kkComps.PageMeta{Total: 0},
				},
			},
		}, nil).Maybe()
	mockEmptyAPIsList(ctx, mockAPIAPI)

	description := "resolved secret"
	authRef := "basic-auth"

	rs := &resources.ResourceSet{
		ApplicationAuthStrategies: []resources.ApplicationAuthStrategyResource{
			{
				BaseResource: resources.BaseResource{Ref: "basic-auth"},
				CreateAppAuthStrategyRequest: kkComps.CreateCreateAppAuthStrategyRequestKeyAuth(
					kkComps.AppAuthStrategyKeyAuthRequest{
						Name:         "basic-auth",
						DisplayName:  "Basic Auth",
						StrategyType: kkComps.StrategyTypeKeyAuth,
						Configs: kkComps.AppAuthStrategyKeyAuthRequestConfigs{
							KeyAuth: kkComps.AppAuthStrategyConfigKeyAuth{},
						},
					},
				),
			},
		},
		Portals: []resources.PortalResource{
			{
				BaseResource: resources.BaseResource{Ref: "env-portal"},
				CreatePortal: kkComps.CreatePortal{
					Name:                             "env-portal",
					Description:                      &description,
					DefaultApplicationAuthStrategyID: &authRef,
					Labels:                           map[string]*string{},
				},
			},
		},
		EnvSources: map[string]map[string]string{
			"env-portal": {
				"/description":                          "__ENV__:PORTAL_DESCRIPTION",
				"/default_application_auth_strategy_id": "__ENV__:PORTAL_AUTH_STRATEGY",
			},
		},
	}

	plan, err := planner.GeneratePlan(ctx, rs, Options{Mode: PlanModeSync})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 2)

	var portalChange *PlannedChange
	for i := range plan.Changes {
		if plan.Changes[i].ResourceType == "portal" {
			portalChange = &plan.Changes[i]
			break
		}
	}
	require.NotNil(t, portalChange)

	assert.Equal(t, "__ENV__:PORTAL_DESCRIPTION", portalChange.Fields["description"])
	require.NotNil(t, portalChange.References)
	assert.Equal(
		t,
		"__ENV__:PORTAL_AUTH_STRATEGY",
		portalChange.References["default_application_auth_strategy_id"].Ref,
	)
	assert.Empty(t, portalChange.References["default_application_auth_strategy_id"].ID)
	assert.Equal(t, []string{
		"1:c:application_auth_strategy:basic-auth",
		"2:c:portal:env-portal",
	}, plan.ExecutionOrder)

	require.Len(t, plan.Warnings, 1)
	assert.Equal(t, portalChange.ID, plan.Warnings[0].ChangeID)
	assert.Contains(t, plan.Warnings[0].Message, "Contains deferred !env values")

	mockPortalAPI.AssertExpectations(t)
	mockAppAuthAPI.AssertExpectations(t)
	mockAPIAPI.AssertExpectations(t)
}

func TestApplyDeferredEnvPlaceholders_UnionFields(t *testing.T) {
	planner := &Planner{}
	plan := NewPlan("1.0", "test", PlanModeApply)
	plan.Changes = []PlannedChange{
		{
			ID:           "1:c:portal_custom_domain:env-domain",
			ResourceType: "portal_custom_domain",
			ResourceRef:  "env-domain",
			Action:       ActionCreate,
			Fields: map[string]any{
				"hostname": "env.example.com",
				"ssl": map[string]any{
					"domain_verification_method": "custom_certificate",
					"custom_certificate":         "resolved-cert",
					"custom_private_key":         "resolved-key",
					"skip_ca_check":              true,
				},
			},
		},
	}

	rs := &resources.ResourceSet{
		EnvSources: map[string]map[string]string{
			"env-domain": {
				"/ssl/custom_certificate": "__ENV__:CUSTOM_CERT",
				"/ssl/custom_private_key": "__ENV__:CUSTOM_KEY",
			},
		},
	}

	planner.applyDeferredEnvPlaceholders(plan, rs)

	require.Len(t, plan.Changes, 1)
	sslFields, ok := plan.Changes[0].Fields["ssl"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "__ENV__:CUSTOM_CERT", sslFields["custom_certificate"])
	assert.Equal(t, "__ENV__:CUSTOM_KEY", sslFields["custom_private_key"])
	require.Len(t, plan.Warnings, 1)
	assert.Contains(t, plan.Warnings[0].Message, "Contains deferred !env values")
}

func TestPlanPortalIdentityProviderCreate_PreservesDeferredEnvPlaceholders(t *testing.T) {
	planner := &Planner{}
	plan := NewPlan("1.0", "test", PlanModeApply)

	enabled := true
	clientSecret := "resolved-client-secret"
	config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateOIDCIdentityProviderConfig(
		kkComps.UpdateOIDCIdentityProviderConfig{
			IssuerURL:    new("https://resolved.example.test/oauth2/default"),
			ClientID:     new("resolved-client-id"),
			ClientSecret: &clientSecret,
			Scopes:       []string{"openid", "profile"},
		},
	)
	provider := resources.PortalIdentityProviderResource{
		Ref:    "env-portal-idp",
		Portal: "env-portal",
		Type:   kkComps.IdentityProviderTypeOidc.ToPointer(),
		PortalUpdateIdentityProvider: kkComps.PortalUpdateIdentityProvider{
			Enabled: &enabled,
			Config:  &config,
		},
	}

	planner.planPortalIdentityProviderCreate("test-ns", provider, "", plan)

	rs := &resources.ResourceSet{
		EnvSources: map[string]map[string]string{
			"env-portal-idp": { // #nosec G101 -- deferred !env placeholder names are not credentials.
				"/config/issuer_url": "__ENV__:PORTAL_IDP_ISSUER_URL",
				"/config/client_id":  "__ENV__:PORTAL_IDP_CLIENT_ID",
				// #nosec G101
				"/config/client_secret": "__ENV__:PORTAL_IDP_CLIENT_SECRET",
			},
		},
	}

	planner.applyDeferredEnvPlaceholders(plan, rs)

	require.Len(t, plan.Changes, 1)
	configFields, ok := plan.Changes[0].Fields["config"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "__ENV__:PORTAL_IDP_ISSUER_URL", configFields["issuer_url"])
	assert.Equal(t, "__ENV__:PORTAL_IDP_CLIENT_ID", configFields["client_id"])
	assert.Equal(t, "__ENV__:PORTAL_IDP_CLIENT_SECRET", configFields["client_secret"])
	require.Len(t, plan.Warnings, 1)
	assert.Contains(t, plan.Warnings[0].Message, "Contains deferred !env values")
}

func TestDeferredEnvPlanRedactsCurrentPolicyValues(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%t", legacy), func(t *testing.T) {
			oldConfig := map[string]any{"redis": map[string]any{
				"password": "remote-test-credential", "port": 6379,
			}}
			newConfig := map[string]any{"redis": map[string]any{
				"password": "desired-test-credential", "port": 6380,
			}}
			fc := FieldChange{Old: oldConfig, New: newConfig}
			change := PlannedChange{
				ID: "update-policy", Action: ActionUpdate,
				ResourceType: ResourceTypeAIGatewayPolicy, ResourceRef: "default-rate-limit",
			}
			if legacy {
				change.Fields = map[string]any{FieldConfig: fc}
			} else {
				change.Fields = map[string]any{FieldConfig: newConfig}
				change.ChangedFields = map[string]FieldChange{FieldConfig: fc}
			}
			plan := NewPlan("1.0", "test", PlanModeApply)
			plan.AddChange(change)
			rs := &resources.ResourceSet{EnvSources: map[string]map[string]string{
				// #nosec G101 -- deferred reference, not a credential.
				"default-rate-limit": {"/config/redis/password": "__ENV__:TEST_REDIS_PASSWORD"},
			}}
			(&Planner{}).applyDeferredEnvPlaceholders(plan, rs)
			encoded, err := json.Marshal(plan)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), "remote-test-credential")
			assert.NotContains(t, string(encoded), "desired-test-credential")
			assert.Contains(t, string(encoded), "__ENV__:TEST_REDIS_PASSWORD")
			assert.Contains(t, string(encoded), "[redacted from !env]")
			assert.Contains(t, string(encoded), `"port":6379`)
			assert.Contains(t, string(encoded), `"port":6380`)
			assert.Equal(t, "remote-test-credential", oldConfig["redis"].(map[string]any)["password"])
			assert.Equal(t, "desired-test-credential", newConfig["redis"].(map[string]any)["password"])
		})
	}
}
