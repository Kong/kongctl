package loader

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/require"
)

func TestPortalNewFieldsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portal.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`portals:
- ref: portal
  name: Portal
  ai:
    enabled: true
    features:
      ai_search:
        enabled: false
  customization:
    ref: appearance
    theme:
      name: grove
      border_radius: sharp
    spec_renderer:
      try_it_ui_audience: registered
  navigations:
  - ref: guides
    name: Guides
    show_on_path_prefixes: [/guides]
    groups:
    - header: Getting started
      links:
      - text: Introduction
        href: /guides/intro
        visibility: public
        external: false
        expanded: true
        children:
        - text: Next
          href: /guides/next
          visibility: private
`), 0o600))
	rs, err := New().LoadFile(path)
	require.NoError(t, err)
	require.Len(t, rs.PortalNavigations, 1)
	nav := rs.PortalNavigations[0]
	require.Equal(t, "portal", nav.Portal)
	require.Len(t, nav.Groups[0].Links[0].Children, 1)
	require.False(t, *nav.Groups[0].Links[0].External)
	require.True(t, *nav.Groups[0].Links[0].Expanded)
	require.True(t, *rs.Portals[0].Ai.Enabled)
	require.False(t, *rs.Portals[0].Ai.Features.AiSearch.Enabled)
	require.Nil(t, rs.Portals[0].Ai.Features.McpServer.Enabled)
	require.Equal(t, kkComps.BorderRadiusSharp, *rs.PortalCustomizations[0].Theme.BorderRadius)
	require.Equal(
		t,
		kkComps.PortalCustomizationTryItUIAudienceRegistered,
		*rs.PortalCustomizations[0].SpecRenderer.TryItUIAudience,
	)
	data, err := json.Marshal(nav)
	require.NoError(t, err)
	var decoded resources.PortalNavigationResource
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Equal(t, nav, decoded)
}

func TestNavigationCollectionScope(t *testing.T) {
	for _, collection := range []string{"", "  navigations: []\n"} {
		rs, err := New().LoadFile(writeLoaderTestFile(t, "portals:\n- ref: portal\n  name: Portal\n"+collection))
		require.NoError(t, err)
		require.Equal(
			t,
			collection != "",
			rs.SyncScope.ChildInScope(resources.ResourceTypePortal, "portal", resources.ResourceTypePortalNavigation),
		)
	}
}

func TestLoaderRejectsPortalMCPBlock(t *testing.T) {
	for _, block := range []string{"{}", "null", "{enabled: false}", "{write_operations_enabled: false}"} {
		input := `portals:
- ref: portal
  name: Portal
  ai:
    enabled: true
    features:
      ai_search: {enabled: false}
      mcp_server: ` + block + "\n"
		_, err := New().LoadFile(writeLoaderTestFile(t, input))
		require.ErrorContains(t, err, "ai.features.mcp_server is not supported declaratively")
	}
}
