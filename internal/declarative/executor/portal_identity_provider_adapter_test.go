package executor

import (
	"context"
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubPortalIdentityProviderAPI struct {
	createReq   kkComps.CreateIdentityProvider
	updateReq   kkOps.UpdatePortalIdentityProviderRequest
	updateCalls int
	getResp     *kkOps.GetPortalIdentityProviderResponse
	deleteReq   struct {
		portalID string
		id       string
	}
}

func (s *stubPortalIdentityProviderAPI) ListPortalIdentityProviders(
	context.Context,
	kkOps.GetPortalIdentityProvidersRequest,
	...kkOps.Option,
) (*kkOps.GetPortalIdentityProvidersResponse, error) {
	return nil, nil
}

func (s *stubPortalIdentityProviderAPI) GetPortalIdentityProvider(
	_ context.Context,
	_ string,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.GetPortalIdentityProviderResponse, error) {
	if s.getResp != nil {
		return s.getResp, nil
	}
	return nil, nil
}

func (s *stubPortalIdentityProviderAPI) CreatePortalIdentityProvider(
	_ context.Context,
	_ string,
	request kkComps.CreateIdentityProvider,
	_ ...kkOps.Option,
) (*kkOps.CreatePortalIdentityProviderResponse, error) {
	s.createReq = request
	id := "provider-1"
	return &kkOps.CreatePortalIdentityProviderResponse{
		PortalIdentityProvider: &kkComps.PortalIdentityProvider{ID: &id},
	}, nil
}

func (s *stubPortalIdentityProviderAPI) UpdatePortalIdentityProvider(
	_ context.Context,
	request kkOps.UpdatePortalIdentityProviderRequest,
	_ ...kkOps.Option,
) (*kkOps.UpdatePortalIdentityProviderResponse, error) {
	s.updateCalls++
	s.updateReq = request
	return &kkOps.UpdatePortalIdentityProviderResponse{}, nil
}

func (s *stubPortalIdentityProviderAPI) DeletePortalIdentityProvider(
	_ context.Context,
	portalID string,
	id string,
	_ ...kkOps.Option,
) (*kkOps.DeletePortalIdentityProviderResponse, error) {
	s.deleteReq.portalID = portalID
	s.deleteReq.id = id
	return nil, nil
}

var _ helpers.PortalIdentityProviderAPI = (*stubPortalIdentityProviderAPI)(nil)

func TestPortalIdentityProviderAdapterCreatePreservesExplicitFalseWithoutUpdate(t *testing.T) {
	t.Parallel()

	api := &stubPortalIdentityProviderAPI{}
	client := state.NewClient(state.ClientConfig{PortalIdentityProviderAPI: api})
	adapter := NewPortalIdentityProviderAdapter(client)

	enabled := false
	req := kkComps.CreateIdentityProvider{
		Type:    kkComps.IdentityProviderTypeOidc.ToPointer(),
		Enabled: &enabled,
	}
	execCtx := NewExecutionContext(&planner.PlannedChange{
		Parent: &planner.ParentInfo{ID: "portal-1"},
	})

	id, err := adapter.Create(testContextWithLogger(), req, "default", execCtx)
	require.NoError(t, err)
	assert.Equal(t, "provider-1", id)

	require.NotNil(t, api.createReq.Enabled)
	assert.False(t, *api.createReq.Enabled)
	assert.Zero(t, api.updateCalls)
}

func TestPortalIdentityProviderAdapterUpdateKeepsPatchPayloadSparse(t *testing.T) {
	t.Parallel()

	api := &stubPortalIdentityProviderAPI{}
	client := state.NewClient(state.ClientConfig{PortalIdentityProviderAPI: api})
	adapter := NewPortalIdentityProviderAdapter(client)
	update := kkComps.PortalUpdateIdentityProvider{}
	config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateOIDCIdentityProviderConfig(
		kkComps.UpdateOIDCIdentityProviderConfig{
			IssuerURL: new("https://idp.example.test"),
			ClientID:  new("client-id"),
		},
	)

	err := adapter.MapUpdateFields(
		t.Context(),
		nil,
		map[string]any{planner.FieldConfig: config},
		&update,
		nil,
	)
	require.NoError(t, err)

	execCtx := NewExecutionContext(&planner.PlannedChange{
		Parent: &planner.ParentInfo{ID: "portal-1"},
	})
	_, err = adapter.Update(testContextWithLogger(), "provider-1", update, "default", execCtx)
	require.NoError(t, err)

	body, err := json.Marshal(api.updateReq.PortalUpdateIdentityProvider)
	require.NoError(t, err)
	assert.JSONEq(t, `{"config":{"issuer_url":"https://idp.example.test","client_id":"client-id"}}`, string(body))

	var payload map[string]any
	require.NoError(t, json.Unmarshal(body, &payload))
	assert.NotContains(t, payload, planner.FieldEnabled)
}

func TestPortalIdentityProviderAdapterDeleteUsesResolvedPortalID(t *testing.T) {
	t.Parallel()

	api := &stubPortalIdentityProviderAPI{}
	client := state.NewClient(state.ClientConfig{PortalIdentityProviderAPI: api})
	adapter := NewPortalIdentityProviderAdapter(client)

	execCtx := NewExecutionContext(&planner.PlannedChange{
		Parent: &planner.ParentInfo{ID: "portal-1"},
	})

	err := adapter.Delete(testContextWithLogger(), "provider-1", execCtx)
	require.NoError(t, err)
	assert.Equal(t, "portal-1", api.deleteReq.portalID)
	assert.Equal(t, "provider-1", api.deleteReq.id)
}

func TestExecutorDeleteResourceHandlesPortalIdentityProvider(t *testing.T) {
	t.Parallel()

	providerID := "provider-1"
	providerType := kkComps.IdentityProviderTypeOidc
	api := &stubPortalIdentityProviderAPI{
		getResp: &kkOps.GetPortalIdentityProviderResponse{
			PortalIdentityProvider: &kkComps.PortalIdentityProvider{
				ID:   &providerID,
				Type: &providerType,
			},
		},
	}
	client := state.NewClient(state.ClientConfig{PortalIdentityProviderAPI: api})
	executor := New(client, nil, false)

	change := &planner.PlannedChange{
		ResourceType: "portal_identity_provider",
		ResourceID:   providerID,
		Namespace:    "default",
		Parent:       &planner.ParentInfo{ID: "portal-1", Ref: "portal-1"},
		References: map[string]planner.ReferenceInfo{
			"portal_id": {ID: "portal-1", Ref: "portal-1"},
		},
		Fields: map[string]any{
			"type": "oidc",
		},
	}

	err := executor.deleteResource(testContextWithLogger(), change)
	require.NoError(t, err)
	assert.Equal(t, "portal-1", api.deleteReq.portalID)
	assert.Equal(t, providerID, api.deleteReq.id)
}

func TestPortalIdentityProviderBackchannelLogoutSavedPlan(t *testing.T) {
	for _, value := range []*bool{nil, new(true), new(false)} {
		fields := map[string]any{
			planner.FieldType:   "oidc",
			planner.FieldConfig: map[string]any{"issuer_url": "https://issuer.test", "client_id": "client"},
		}
		if value != nil {
			fields[planner.FieldConfig].(map[string]any)[planner.FieldBackchannelLogout] = map[string]any{
				planner.FieldEnabled: *value,
			}
		}
		encoded, err := json.Marshal(fields)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(encoded, &fields))
		api := &stubPortalIdentityProviderAPI{}
		adapter := NewPortalIdentityProviderAdapter(state.NewClient(state.ClientConfig{PortalIdentityProviderAPI: api}))
		executor := NewBaseExecutor(adapter, nil, false)
		require.NoError(t, executor.ValidatePayload(t.Context(), planner.PlannedChange{
			Action: planner.ActionUpdate,
			Fields: map[string]any{planner.FieldConfig: fields[planner.FieldConfig]},
		}))
		var update kkComps.PortalUpdateIdentityProvider
		require.NoError(t, adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil))
		require.Equal(t, value, update.Config.UpdateOIDCIdentityProviderConfig.GetBackchannelLogout().GetEnabled())
		execCtx := NewExecutionContext(&planner.PlannedChange{Parent: &planner.ParentInfo{ID: "portal"}})
		_, err = adapter.Update(t.Context(), "provider", update, "default", execCtx)
		require.NoError(t, err)
		body, err := json.Marshal(api.updateReq.PortalUpdateIdentityProvider)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(body, &payload))
		if value != nil {
			require.Equal(
				t,
				*value,
				payload["config"].(map[string]any)["backchannel_logout"].(map[string]any)["enabled"],
			)
		} else {
			require.NotContains(t, payload["config"], "backchannel_logout")
		}
		var create kkComps.CreateIdentityProvider
		err = adapter.MapCreateFields(t.Context(), nil, fields, &create)
		if value != nil {
			require.ErrorContains(t, err, "backchannel_logout is update-only")
		} else {
			require.NoError(t, err)
		}
	}
}
