package executor

import (
	"context"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

type aiGatewaySettingsAdapter struct {
	client *state.Client
}

func (e *Executor) aiGatewaySettingsExecutor() resourceExecutor {
	base := NewBaseSingletonExecutor(&aiGatewaySettingsAdapter{client: e.client}, e.dryRun)
	update := func(ctx context.Context, change *planner.PlannedChange) (string, error) {
		id := aiGatewayIDFromChange(change, true)
		if id == "" {
			return "", fmt.Errorf("AI Gateway ID required for settings update")
		}
		return base.Update(ctx, *change, id)
	}
	return resourceExecutor{contract: base, update: update}
}

func (*aiGatewaySettingsAdapter) ResourceType() string { return planner.ResourceTypeAIGatewaySettings }

func (*aiGatewaySettingsAdapter) MapUpdateFields(
	_ context.Context, fields map[string]any, update *kkComps.PatchAIGatewaySettingsRequest,
) error {
	return mapAIGatewaySDKRequest("AI Gateway settings", fields, update)
}

func (a *aiGatewaySettingsAdapter) Update(
	ctx context.Context, gatewayID string, req kkComps.PatchAIGatewaySettingsRequest,
) error {
	stored, err := a.client.GetAIGatewaySettings(ctx, gatewayID)
	if err != nil {
		return fmt.Errorf("get settings for AI Gateway %q: %w", gatewayID, err)
	}
	if err := resources.ValidateAIGatewaySettingsWrite(gatewayID, stored.ManagedBy); err != nil {
		return err
	}
	return a.client.PatchAIGatewaySettings(ctx, gatewayID, req)
}
