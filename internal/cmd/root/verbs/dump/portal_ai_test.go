package dump

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	declexport "github.com/kong/kongctl/internal/declarative/export"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/require"

	"sigs.k8s.io/yaml"
)

func TestPortalAIDumpExcludesMCPAndReloads(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		observed := kkComps.PortalResponse{
			ID:   "portal",
			Name: "Portal",
			Ai: kkComps.AISettings{
				Enabled: &enabled,
				Features: kkComps.AISettingsFeatures{
					AiSearch: kkComps.AiSearch{Enabled: new(false)},
					McpServer: kkComps.AISettingsFeaturesMcpServer{
						Enabled:                new(true),
						WriteOperationsEnabled: new(true),
					},
				},
			},
		}
		portal := declexport.MapPortalResponseToDeclarativeResource(observed)
		data, err := json.Marshal(map[string]any{"portals": []any{portal}})
		require.NoError(t, err)
		require.NotContains(t, string(data), "mcp_server")
		data, err = yaml.JSONToYAML(data)
		require.NoError(t, err)
		data, err = resources.OmitAPIDefaults(data)
		require.NoError(t, err)
		path := filepath.Join(t.TempDir(), "dump.yaml")
		require.NoError(t, os.WriteFile(path, data, 0o600))
		rs, err := loader.New().LoadFile(path)
		require.NoError(t, err)
		require.Equal(t, enabled, *rs.Portals[0].Ai.Enabled)
		require.False(t, *rs.Portals[0].Ai.Features.AiSearch.Enabled)
		require.Nil(t, rs.Portals[0].Ai.Features.McpServer.Enabled)
	}
}
