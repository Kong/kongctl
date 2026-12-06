package common

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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
