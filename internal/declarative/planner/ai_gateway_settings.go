package planner

import (
	"context"
	"fmt"
	"reflect"

	"github.com/kong/kongctl/internal/declarative/protection"
	"github.com/kong/kongctl/internal/declarative/resources"
)

// Settings is an update-only singleton, including when the parent is new.
// Only records that appear in the manifest participate in PATCH and sync.
func (p *Planner) planAIGatewaySettings(
	ctx context.Context, namespace string, gateway resources.AIGatewayResource,
	gatewayID, gatewayChangeID string, plan *Plan,
) error {
	desired := p.resources.GetAIGatewaySettingsForGateway(gateway.Ref)
	if desired == nil {
		return nil
	}
	fields, err := desired.MutablePayloadMap()
	if err != nil {
		return err
	}
	var current map[string]any
	var metadata map[string]string
	if gatewayID != "" {
		stored, err := p.client.GetAIGatewaySettings(ctx, gatewayID)
		if err != nil {
			return fmt.Errorf("get settings for AI Gateway %q: %w", gateway.Ref, err)
		}
		metadata = stored.ManagedBy
		if observed := resources.AIGatewaySettingsFromResponse(stored); observed != nil {
			current, err = observed.MutablePayloadMap()
			if err != nil {
				return err
			}
		}
	}
	changed := diffAIGatewaySettings(fields, current)
	if len(changed) == 0 {
		return nil
	}
	if err := resources.ValidateAIGatewaySettingsWrite(gateway.Ref, metadata); err != nil {
		return err
	}
	// The gateway change runs before the settings PATCH. Protecting the
	// gateway in that change would block the PATCH partway through apply.
	if gateway.Kongctl.IsProtected() {
		return fmt.Errorf(
			"AI Gateway %q settings cannot change while protected. Configure protection separately", gateway.Ref,
		)
	}
	if gateway.IsExternal() {
		if err := protection.ValidateAIGatewaySettingsParent(ctx, p.client, gatewayID, namespace); err != nil {
			return err
		}
	}
	change := PlannedChange{
		ID:           p.nextChangeID(ActionUpdate, ResourceTypeAIGatewaySettings, desired.GetRef()),
		Action:       ActionUpdate,
		ResourceType: ResourceTypeAIGatewaySettings,
		ResourceRef:  desired.GetRef(),
		Namespace:    namespace,
		Parent:       &ParentInfo{Ref: gateway.Ref, ID: gatewayID},
		References: map[string]ReferenceInfo{
			FieldAIGatewayID: {
				Ref:          gateway.Ref,
				ID:           gatewayID,
				LookupFields: map[string]string{FieldName: gateway.Name},
			},
		},
		Fields:        fields,
		ChangedFields: changed,
	}
	if gatewayChangeID != "" {
		change.DependsOn = []string{gatewayChangeID}
	}
	plan.AddChange(change)
	return nil
}

// A supplied top-level record replaces the entire previous record. In particular,
// a null needs a PATCH only when the server currently stores that record.
func diffAIGatewaySettings(fields, current map[string]any) map[string]FieldChange {
	changed := make(map[string]FieldChange)
	for key, want := range fields {
		old := current[key]
		if reflect.DeepEqual(want, old) || (key == FieldLabels && old == nil && isEmptySettingsLabels(want)) {
			delete(fields, key)
			continue
		}
		changed[key] = FieldChange{Old: old, New: want}
	}
	return changed
}

func isEmptySettingsLabels(value any) bool {
	labels, ok := value.(map[string]any)
	return ok && len(labels) == 0
}
