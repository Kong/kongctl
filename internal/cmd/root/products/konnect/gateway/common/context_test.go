package common

import (
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

func TestControlPlaneScopeRejectsTypedNilParent(t *testing.T) {
	var cp *kkComps.ControlPlane
	scope, err := ControlPlaneScopeFromParent(cp)
	require.Error(t, err)
	require.Nil(t, scope)
}

func TestChildContextsPreserveWorkspace(t *testing.T) {
	service, err := ServiceContextFromParent(
		&ServiceContext{ControlPlaneID: "cp", ServiceID: "service", Workspace: "finance"},
	)
	require.NoError(t, err)
	require.Equal(t, "finance", service.Workspace)
	route, err := RouteContextFromParent(&RouteContext{ControlPlaneID: "cp", RouteID: "route", Workspace: "finance"})
	require.NoError(t, err)
	require.Equal(t, "finance", route.Workspace)
	consumer, err := ConsumerContextFromParent(
		&ConsumerContext{ControlPlaneID: "cp", ConsumerID: "consumer", Workspace: "finance"},
	)
	require.NoError(t, err)
	require.Equal(t, "finance", consumer.Workspace)
	group, err := ConsumerGroupContextFromParent(
		&ConsumerGroupContext{ControlPlaneID: "cp", ConsumerGroupID: "group", Workspace: "finance"},
	)
	require.NoError(t, err)
	require.Equal(t, "finance", group.Workspace)
	upstream, err := UpstreamContextFromParent(
		&UpstreamContext{ControlPlaneID: "cp", UpstreamID: "upstream", Workspace: "finance"},
	)
	require.NoError(t, err)
	require.Equal(t, "finance", upstream.Workspace)
}
