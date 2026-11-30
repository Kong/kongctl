package planner

import (
	"context"
	"encoding/json"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

type navigationListStub struct {
	kkSDK.PortalNavigationSDK
	items []kkComps.PortalNavigationResponse
}

func (s navigationListStub) ListPortalNavigations(
	_ context.Context,
	_ kkOps.ListPortalNavigationsRequest,
	_ ...kkOps.Option,
) (*kkOps.ListPortalNavigationsResponse, error) {
	return &kkOps.ListPortalNavigationsResponse{
		ListPortalNavigationsResponse: &kkComps.ListPortalNavigationsResponse{Data: s.items},
	}, nil
}

func TestNavigationReconciliation(t *testing.T) {
	desired := resources.PortalNavigationResource{
		Ref:    "guides",
		Portal: "portal",
		CreatePortalNavigationRequest: kkComps.CreatePortalNavigationRequest{
			Name:               "Guides",
			ShowOnPathPrefixes: []string{"/guides"},
			Groups:             []kkComps.NavigationLinkGroup{},
		},
	}
	current := kkComps.PortalNavigationResponse{
		ID:                 "nav-id",
		Name:               "Guides",
		ShowOnPathPrefixes: []string{"/old"},
		Groups:             desired.Groups,
	}
	client := state.NewClient(
		state.ClientConfig{PortalNavigationAPI: navigationListStub{items: []kkComps.PortalNavigationResponse{current}}},
	)
	p := NewPlanner(client, nil)
	plan := &Plan{}
	require.NoError(
		t,
		p.planPortalNavigations(
			t.Context(),
			"default",
			"portal-id",
			"portal",
			[]resources.PortalNavigationResource{desired},
			plan,
		),
	)
	require.Len(t, plan.Changes, 1)
	change := plan.Changes[0]
	require.Equal(t, ActionUpdate, change.Action)
	require.Equal(t, "nav-id", change.ResourceID)
	require.Equal(t, "portal-id", change.Parent.ID)
	require.Equal(t, "Guides", change.Fields[FieldName])
	require.Contains(t, change.Fields, FieldGroups)
	require.Len(t, change.ChangedFields, 1)
	plan = &Plan{}
	require.NoError(
		t,
		p.planPortalNavigations(
			t.Context(),
			"default",
			"",
			"portal",
			[]resources.PortalNavigationResource{desired},
			plan,
		),
	)
	require.Equal(t, ActionCreate, plan.Changes[0].Action)
	require.Equal(t, "portal", plan.Changes[0].References[FieldPortalID].Ref)
	plan = &Plan{}
	require.NoError(t, p.planPortalNavigations(t.Context(), "default", "portal-id", "portal", nil, plan))
	require.Empty(t, plan.Changes)
	plan.Metadata.Mode = PlanModeSync
	require.NoError(t, p.planPortalNavigations(t.Context(), "default", "portal-id", "portal", nil, plan))
	require.Equal(t, ActionDelete, plan.Changes[0].Action)
	desired.ShowOnPathPrefixes = current.ShowOnPathPrefixes
	plan = &Plan{}
	require.NoError(
		t,
		p.planPortalNavigations(
			t.Context(),
			"default",
			"portal-id",
			"portal",
			[]resources.PortalNavigationResource{desired},
			plan,
		),
	)
	require.Empty(t, plan.Changes)
}

func TestPortalMissingFieldPlanning(t *testing.T) {
	p := &Planner{}
	var desired resources.PortalCustomizationResource
	require.NoError(t, json.Unmarshal([]byte(`{
  "theme": {
    "name": "grove",
    "border_radius": "sharp"
  },
  "spec_renderer": {
    "try_it_ui_audience": "registered"
  }
}`), &desired))
	current := desired.PortalCustomization
	current.Theme = &kkComps.Theme{Name: new("grove"), BorderRadius: kkComps.BorderRadiusRound.ToPointer()}
	current.SpecRenderer = &kkComps.PortalCustomizationSpecRenderer{
		TryItUIAudience: kkComps.PortalCustomizationTryItUIAudienceAll.ToPointer(),
	}
	changed, fields, _ := p.shouldUpdatePortalCustomization(&current, desired)
	require.True(t, changed)
	require.Equal(t, "sharp", fields[FieldTheme].(map[string]any)[FieldBorderRadius])
	require.Equal(t, "registered", fields[FieldSpecRenderer].(map[string]any)[FieldTryItUIAudience])
	current = desired.PortalCustomization
	changed, _, _ = p.shouldUpdatePortalCustomization(&current, desired)
	require.False(t, changed)
}

func TestNavigationComparisonDefaults(t *testing.T) {
	current := []kkComps.NavigationLinkGroup{
		{
			Links: []kkComps.NavigationLink{
				{
					Text:       "Intro",
					Href:       "/intro",
					Visibility: kkComps.NavigationLinkVisibilityPublic,
					External:   new(false),
					Expanded:   new(false),
					Children:   []kkComps.NavigationLink{},
				},
			},
		},
	}
	desired := []kkComps.NavigationLinkGroup{
		{
			Links: []kkComps.NavigationLink{
				{Text: "Intro", Href: "/intro", Visibility: kkComps.NavigationLinkVisibilityPublic},
			},
		},
	}
	require.True(t, equalNavigationGroups(current, desired))
	desired[0].Links[0].Expanded = new(true)
	require.False(t, equalNavigationGroups(current, desired))
}
