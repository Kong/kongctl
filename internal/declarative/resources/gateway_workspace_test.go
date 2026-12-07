package resources

import (
	"testing"

	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestGatewayServiceWorkspaceRoundTrip(t *testing.T) {
	for _, workspace := range []string{"", "finance"} {
		t.Run(workspace, func(t *testing.T) {
			original := GatewayServiceResource{
				Ref: "payments", ControlPlane: "production", Workspace: workspace,
				External: &ExternalBlock{ID: "service-id"},
			}
			data, err := yaml.Marshal(original)
			require.NoError(t, err)
			var decoded GatewayServiceResource
			require.NoError(t, yaml.Unmarshal(data, &decoded))
			require.Equal(t, workspace, decoded.Workspace)
			require.Nil(t, decoded.Service, "workspace is lookup metadata, not a service payload")
			require.NoError(t, decoded.Validate())
			if workspace == "" {
				require.Equal(t, "default", decoded.WorkspaceName())
			}
		})
	}
}
