package state

import (
	"testing"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

func TestScopedCloudGatewayConfigurations(t *testing.T) {
	rows := []components.ConfigurationManifest{
		{ID: "a", ControlPlaneID: "plane", ControlPlaneGeo: "us", EntityVersion: 1},
		{ID: "b", ControlPlaneID: "plane", ControlPlaneGeo: "us", EntityVersion: 1},
		{ID: "latest", ControlPlaneID: "plane", ControlPlaneGeo: "us", EntityVersion: 2},
		{ControlPlaneID: "unrelated"},
	}
	include := func(row components.ConfigurationManifest) bool {
		return CloudGatewayConfigurationMatches(row, "plane", "us")
	}
	current, err := ScopedCloudGatewayConfigurations(rows, include)
	require.NoError(t, err)
	require.Equal(t, "latest", current[[2]string{"plane", "us"}].ID)

	_, err = ScopedCloudGatewayConfigurations(rows[:2], include)
	require.ErrorContains(t, err, "ambiguous")

	rows[2].ID = ""
	_, err = ScopedCloudGatewayConfigurations(rows, include)
	require.ErrorContains(t, err, "missing an ID")
}
