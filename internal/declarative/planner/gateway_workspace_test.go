package planner

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

type scopedServiceAPI struct{ calls []string }

func (a *scopedServiceAPI) ListService(_ context.Context, request kkOps.ListServiceRequest,
	_ ...kkOps.Option,
) (*kkOps.ListServiceResponse, error) {
	a.calls = append(a.calls, request.Workspace)
	return &kkOps.ListServiceResponse{Object: &kkOps.ListServiceResponseBody{
		Data: []kkComps.Service{{ID: new(request.Workspace + "-id"), Name: new("payments")}},
	}}, nil
}

func TestServiceDeclarationsKeepWorkspaceIdentity(t *testing.T) {
	api := &scopedServiceAPI{}
	p := NewPlanner(state.NewClient(state.ClientConfig{GatewayServiceAPI: api}), slog.Default())
	resolver := newExternalLookupResolver(p)
	services := []resources.GatewayServiceResource{}
	for _, entry := range []struct{ ref, workspace string }{
		{"default-service", ""}, {"finance-service", "finance"}, {"finance-alias", "finance"},
	} {
		services = append(services, resources.GatewayServiceResource{
			Ref: entry.ref, ControlPlane: "11111111-1111-1111-1111-111111111111", Workspace: entry.workspace,
			External: &resources.ExternalBlock{Selector: &resources.ExternalSelector{MatchFields: map[string]string{
				FieldName: "payments",
			}}},
		})
	}
	rs := &resources.ResourceSet{GatewayServices: services}
	require.NoError(t, resolver.resolveScopedDeclarations(t.Context(), rs))
	require.Equal(t, "default-id", rs.GatewayServices[0].GetKonnectID())
	require.Equal(t, "finance-id", rs.GatewayServices[1].GetKonnectID())
	require.Equal(t, "finance-id", rs.GatewayServices[2].GetKonnectID())
	require.Equal(t, []string{"default", "finance"}, api.calls)

	selected, err := collectDeckGatewayServices(
		services,
		services[0].ControlPlane,
		map[string]bool{"finance-service": true},
	)
	require.NoError(t, err)
	targets := deckPostResolutionTargets(selected, "cp", "cp-id", "production")
	encoded, err := json.Marshal(targets)
	require.NoError(t, err)
	var restored []PostResolutionTarget
	require.NoError(t, json.Unmarshal(encoded, &restored))
	require.Equal(t, "finance", restored[0].Workspace, "saved plans must preserve post-decK lookup scope")
}
