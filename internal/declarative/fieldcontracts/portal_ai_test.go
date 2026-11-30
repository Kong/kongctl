package fieldcontracts

import (
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

func TestPortalAIContract(t *testing.T) {
	var ai kkComps.AISettings
	require.NoError(t, json.Unmarshal([]byte(`{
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
}`), &ai))
	desired := kkComps.CreatePortal{Ai: &ai}
	fields := map[string]any{}
	ExtractPortalFields(desired, fields)
	require.Equal(t, &ai, fields[FieldAI])
	current := kkComps.ListPortalsResponsePortal{Ai: ai}
	require.Empty(t, ComparePortalFields(desired, current))
	current.Ai.Enabled = new(false)
	require.Contains(t, ComparePortalFields(desired, current), FieldAI)
	require.Empty(t, ComparePortalFields(kkComps.CreatePortal{}, current))
	var exported kkComps.CreatePortal
	ExportPortalFields(current, &exported)
	require.Equal(t, &current.Ai, exported.Ai)
	ExportPortalResponseFields(kkComps.PortalResponse{Ai: ai}, &exported)
	require.Equal(t, &ai, exported.Ai)
}
