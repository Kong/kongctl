package executor

import (
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/stretchr/testify/require"
)

func TestPortalMissingFieldsSavedPlanMapping(t *testing.T) {
	var fields map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{
  "theme": {
    "name": "grove",
    "border_radius": "sharp"
  },
  "spec_renderer": {
    "try_it_ui": false,
    "try_it_ui_audience": "registered"
  }
}`), &fields))
	var customization kkComps.PortalCustomization
	require.NoError(t, NewPortalCustomizationAdapter(nil).MapUpdateFields(t.Context(), fields, &customization))
	require.Equal(t, "grove", *customization.Theme.Name)
	require.Equal(t, kkComps.BorderRadiusSharp, *customization.Theme.BorderRadius)
	require.Equal(t, kkComps.PortalCustomizationTryItUIAudienceRegistered, *customization.SpecRenderer.TryItUIAudience)
	require.False(t, *customization.SpecRenderer.TryItUI)
	require.NoError(t, json.Unmarshal([]byte(`{
  "ai": {
    "enabled": true,
    "features": {
      "ai_search": {
        "enabled": false
      },
      "mcp_server": {
        "enabled": true,
        "write_operations_enabled": false
      }
    }
  }
}`), &fields))
	adapter := NewPortalAdapter(nil)
	var create kkComps.CreatePortal
	require.NoError(t, adapter.MapCreateFields(t.Context(), &ExecutionContext{}, fields, &create))
	var update kkComps.UpdatePortal
	require.NoError(t, adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil))
	require.Equal(t, create.Ai, update.Ai)
	require.True(t, *update.Ai.Enabled)
	require.False(t, *update.Ai.Features.AiSearch.Enabled)
	require.True(t, *update.Ai.Features.McpServer.Enabled)
	require.False(t, *update.Ai.Features.McpServer.WriteOperationsEnabled)
}

func TestNavigationSavedPlanReplacement(t *testing.T) {
	var fields map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{
  "name": "Guides",
  "show_on_path_prefixes": [
    "/guides"
  ],
  "groups": [
    {
      "links": [
        {
          "text": "Intro",
          "href": "/guides/intro",
          "visibility": "public",
          "external": false,
          "expanded": true,
          "children": [
            {
              "text": "Next",
              "href": "/guides/next",
              "visibility": "private"
            }
          ]
        }
      ]
    }
  ]
}`), &fields))
	adapter := NewPortalNavigationAdapter(nil)
	var create kkComps.CreatePortalNavigationRequest
	require.NoError(t, adapter.MapCreateFields(t.Context(), nil, fields, &create))
	var update kkComps.ReplacePortalNavigationRequest
	require.NoError(t, adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil))
	require.Equal(t, create.Groups, update.Groups)
	require.False(t, *update.Groups[0].Links[0].External)
	require.Len(t, update.Groups[0].Links[0].Children, 1)
	fields[planner.FieldGroups] = []any{}
	require.NoError(t, adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil))
	require.Empty(t, update.Groups)
	delete(fields, planner.FieldName)
	require.ErrorContains(t, adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil), "name is required")
}
