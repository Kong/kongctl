package common

import (
	"fmt"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/util"
)

// ControlPlaneScope carries the workspace selected in the resource viewer.
type ControlPlaneScope struct {
	Workspaces     []kkComps.Workspace
	ControlPlaneID string
	Workspace      string
}

func ControlPlaneScopeFromParent(parent any) (*ControlPlaneScope, error) {
	var scope ControlPlaneScope
	switch value := parent.(type) {
	case *ControlPlaneScope:
		if value == nil {
			return nil, fmt.Errorf("control plane parent is nil")
		}
		scope = *value
	case *kkComps.ControlPlane:
		if value == nil {
			return nil, fmt.Errorf("control plane parent is nil")
		}
		scope.ControlPlaneID = value.ID
	case kkComps.ControlPlane:
		scope.ControlPlaneID = value.ID
	default:
		return nil, fmt.Errorf("unexpected control plane parent type %T", parent)
	}
	scope.ControlPlaneID = strings.TrimSpace(scope.ControlPlaneID)
	if scope.ControlPlaneID == "" {
		return nil, fmt.Errorf("control plane identifier is missing")
	}
	if err := util.ValidateWorkspaceName(scope.Workspace); err != nil {
		return nil, fmt.Errorf("control plane scope: %w", err)
	}
	if scope.Workspace == "" {
		scope.Workspace = "default"
	}
	return &scope, nil
}

type ServiceContext struct {
	Workspace      string
	ControlPlaneID string
	ServiceID      string
}

type RouteContext struct {
	Workspace      string
	ControlPlaneID string
	RouteID        string
}

type ConsumerContext struct {
	Workspace      string
	ControlPlaneID string
	ConsumerID     string
}

type ConsumerGroupContext struct {
	Workspace       string
	ControlPlaneID  string
	ConsumerGroupID string
}

type UpstreamContext struct {
	Workspace      string
	ControlPlaneID string
	UpstreamID     string
}

func ServiceContextFromParent(parent any) (*ServiceContext, error) {
	ctx, ok := parent.(*ServiceContext)
	if !ok || ctx == nil {
		return nil, fmt.Errorf("unexpected parent type %T", parent)
	}
	controlPlaneID := strings.TrimSpace(ctx.ControlPlaneID)
	if controlPlaneID == "" {
		return nil, fmt.Errorf("control plane identifier is missing")
	}
	serviceID := strings.TrimSpace(ctx.ServiceID)
	if serviceID == "" {
		return nil, fmt.Errorf("service identifier is missing")
	}
	return &ServiceContext{
		ControlPlaneID: controlPlaneID,
		Workspace:      ctx.Workspace,
		ServiceID:      serviceID,
	}, nil
}

func RouteContextFromParent(parent any) (*RouteContext, error) {
	ctx, ok := parent.(*RouteContext)
	if !ok || ctx == nil {
		return nil, fmt.Errorf("unexpected parent type %T", parent)
	}
	controlPlaneID := strings.TrimSpace(ctx.ControlPlaneID)
	if controlPlaneID == "" {
		return nil, fmt.Errorf("control plane identifier is missing")
	}
	routeID := strings.TrimSpace(ctx.RouteID)
	if routeID == "" {
		return nil, fmt.Errorf("route identifier is missing")
	}
	return &RouteContext{
		ControlPlaneID: controlPlaneID,
		Workspace:      ctx.Workspace,
		RouteID:        routeID,
	}, nil
}

func ConsumerContextFromParent(parent any) (*ConsumerContext, error) {
	ctx, ok := parent.(*ConsumerContext)
	if !ok || ctx == nil {
		return nil, fmt.Errorf("unexpected parent type %T", parent)
	}
	controlPlaneID := strings.TrimSpace(ctx.ControlPlaneID)
	if controlPlaneID == "" {
		return nil, fmt.Errorf("control plane identifier is missing")
	}
	consumerID := strings.TrimSpace(ctx.ConsumerID)
	if consumerID == "" {
		return nil, fmt.Errorf("consumer identifier is missing")
	}
	return &ConsumerContext{
		ControlPlaneID: controlPlaneID,
		Workspace:      ctx.Workspace,
		ConsumerID:     consumerID,
	}, nil
}

func ConsumerGroupContextFromParent(parent any) (*ConsumerGroupContext, error) {
	ctx, ok := parent.(*ConsumerGroupContext)
	if !ok || ctx == nil {
		return nil, fmt.Errorf("unexpected parent type %T", parent)
	}
	controlPlaneID := strings.TrimSpace(ctx.ControlPlaneID)
	if controlPlaneID == "" {
		return nil, fmt.Errorf("control plane identifier is missing")
	}
	groupID := strings.TrimSpace(ctx.ConsumerGroupID)
	if groupID == "" {
		return nil, fmt.Errorf("consumer group identifier is missing")
	}
	return &ConsumerGroupContext{
		ControlPlaneID:  controlPlaneID,
		Workspace:       ctx.Workspace,
		ConsumerGroupID: groupID,
	}, nil
}

func UpstreamContextFromParent(parent any) (*UpstreamContext, error) {
	ctx, ok := parent.(*UpstreamContext)
	if !ok || ctx == nil {
		return nil, fmt.Errorf("unexpected parent type %T", parent)
	}
	controlPlaneID := strings.TrimSpace(ctx.ControlPlaneID)
	if controlPlaneID == "" {
		return nil, fmt.Errorf("control plane identifier is missing")
	}
	upstreamID := strings.TrimSpace(ctx.UpstreamID)
	if upstreamID == "" {
		return nil, fmt.Errorf("upstream identifier is missing")
	}
	return &UpstreamContext{
		ControlPlaneID: controlPlaneID,
		Workspace:      ctx.Workspace,
		UpstreamID:     upstreamID,
	}, nil
}
