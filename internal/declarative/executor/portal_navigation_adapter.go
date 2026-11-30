package executor

import (
	"context"
	"encoding/json"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

type PortalNavigationAdapter struct{ client *state.Client }

func NewPortalNavigationAdapter(client *state.Client) *PortalNavigationAdapter {
	return &PortalNavigationAdapter{client: client}
}

func mapNavigationFields(fields map[string]any) (kkComps.CreatePortalNavigationRequest, error) {
	var request kkComps.CreatePortalNavigationRequest
	payload := map[string]any{}
	for _, key := range []string{planner.FieldName, planner.FieldShowOnPathPrefixes, planner.FieldGroups} {
		value, ok := fields[key]
		if !ok {
			return request, fmt.Errorf("navigation %s is required", key)
		}
		payload[key] = value
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return request, fmt.Errorf("encode navigation: %w", err)
	}
	if err := json.Unmarshal(data, &request); err != nil {
		return request, fmt.Errorf("decode navigation: %w", err)
	}
	resource := resources.PortalNavigationResource{Ref: "navigation", CreatePortalNavigationRequest: request}
	return request, resource.Validate()
}

func (p *PortalNavigationAdapter) MapCreateFields(
	_ context.Context,
	_ *ExecutionContext,
	fields map[string]any,
	req *kkComps.CreatePortalNavigationRequest,
) error {
	request, err := mapNavigationFields(fields)
	*req = request
	return err
}

func (p *PortalNavigationAdapter) MapUpdateFields(
	_ context.Context,
	_ *ExecutionContext,
	fields map[string]any,
	req *kkComps.ReplacePortalNavigationRequest,
	_ map[string]string,
) error {
	request, err := mapNavigationFields(fields)
	*req = kkComps.ReplacePortalNavigationRequest(request)
	return err
}

// Create creates a new portal navigation.
func (p *PortalNavigationAdapter) Create(
	ctx context.Context, req kkComps.CreatePortalNavigationRequest, _ string, execCtx *ExecutionContext,
) (string, error) {
	portalID, err := p.getPortalID(execCtx)
	if err != nil {
		return "", err
	}

	return p.client.CreatePortalNavigation(ctx, portalID, req)
}

// Update updates an existing portal navigation.
func (p *PortalNavigationAdapter) Update(
	ctx context.Context, id string, req kkComps.ReplacePortalNavigationRequest, _ string, execCtx *ExecutionContext,
) (string, error) {
	portalID, err := p.getPortalID(execCtx)
	if err != nil {
		return "", err
	}

	if err := p.client.ReplacePortalNavigation(ctx, portalID, id, req); err != nil {
		return "", err
	}

	return id, nil
}

// Delete deletes a portal navigation.
func (p *PortalNavigationAdapter) Delete(ctx context.Context, id string, execCtx *ExecutionContext) error {
	portalID, err := p.getPortalID(execCtx)
	if err != nil {
		return err
	}
	return p.client.DeletePortalNavigation(ctx, portalID, id)
}

// GetByName returns nil because portal navigations are looked up by ID.
func (p *PortalNavigationAdapter) GetByName(_ context.Context, _ string) (ResourceInfo, error) {
	return nil, nil
}

// GetByID gets a portal navigation by ID.
func (p *PortalNavigationAdapter) GetByID(
	ctx context.Context, id string, execCtx *ExecutionContext,
) (ResourceInfo, error) {
	portalID, err := p.getPortalID(execCtx)
	if err != nil {
		return nil, fmt.Errorf("failed to get portal ID for navigation lookup: %w", err)
	}

	navigation, err := p.client.GetPortalNavigation(ctx, portalID, id)
	if err != nil {
		return nil, err
	}
	if navigation == nil {
		return nil, nil
	}

	return &portalNavigationInfo{navigation: navigation}, nil
}

// ResourceType returns the resource type name.
func (p *PortalNavigationAdapter) ResourceType() string {
	return planner.ResourceTypePortalNavigation
}

// RequiredFields returns the required fields for creation.
func (p *PortalNavigationAdapter) RequiredFields() []string {
	return []string{planner.FieldName, planner.FieldShowOnPathPrefixes, planner.FieldGroups}
}

// SupportsUpdate returns true.
func (p *PortalNavigationAdapter) SupportsUpdate() bool {
	return true
}

func (p *PortalNavigationAdapter) getPortalID(execCtx *ExecutionContext) (string, error) {
	if execCtx == nil || execCtx.PlannedChange == nil {
		return "", fmt.Errorf("execution context is required for portal navigation operations")
	}

	change := *execCtx.PlannedChange
	if portalRef, ok := change.References[planner.FieldPortalID]; ok && portalRef.ID != "" {
		return portalRef.ID, nil
	}
	if change.Parent != nil && change.Parent.ID != "" {
		return change.Parent.ID, nil
	}
	return "", fmt.Errorf("portal ID is required for portal navigation operations")
}

type portalNavigationInfo struct {
	navigation *kkComps.PortalNavigationResponse
}

func (p *portalNavigationInfo) GetID() string                          { return p.navigation.ID }
func (p *portalNavigationInfo) GetName() string                        { return p.navigation.Name }
func (p *portalNavigationInfo) GetLabels() map[string]string           { return nil }
func (p *portalNavigationInfo) GetNormalizedLabels() map[string]string { return nil }
