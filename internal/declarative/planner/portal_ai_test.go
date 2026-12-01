package planner

import (
	"log/slog"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPortalPlanningRejectsDisablingUnmanagedMCP(t *testing.T) {
	api := new(MockPortalAPI)
	portal := kkComps.ListPortalsResponsePortal{
		ID: "portal-id", Name: "Portal", Labels: map[string]string{"KONGCTL-namespace": "default"},
		Ai: kkComps.AISettings{
			Enabled: new(true),
			Features: kkComps.AISettingsFeatures{
				AiSearch:  kkComps.AiSearch{Enabled: new(false)},
				McpServer: kkComps.AISettingsFeaturesMcpServer{Enabled: new(true), WriteOperationsEnabled: new(false)},
			},
		},
	}
	response := &kkOps.ListPortalsResponse{
		ListPortalsResponse: &kkComps.ListPortalsResponse{
			Data: []kkComps.ListPortalsResponsePortal{portal},
			Meta: kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
		},
	}
	api.On("ListPortals", mock.Anything, mock.Anything).Return(response, nil)

	desired := resources.PortalResource{
		BaseResource: resources.BaseResource{Ref: "portal", Kongctl: &resources.KongctlMeta{Namespace: new("default")}},
		CreatePortal: kkComps.CreatePortal{
			Name: "Portal",
			Ai: &kkComps.AISettings{
				Enabled:  new(false),
				Features: kkComps.AISettingsFeatures{AiSearch: kkComps.AiSearch{Enabled: new(false)}},
			},
		},
	}
	client := state.NewClient(state.ClientConfig{PortalAPI: api})
	p := NewPlanner(client, slog.Default())
	_, err := p.GeneratePlan(
		t.Context(), &resources.ResourceSet{Portals: []resources.PortalResource{desired}}, Options{Mode: PlanModeApply},
	)
	require.ErrorContains(t, err, "cannot disable ai while MCP settings are enabled")
	api.AssertNotCalled(t, "UpdatePortal", mock.Anything, mock.Anything, mock.Anything)
}
