package planner

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"strings"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func (p *Planner) planAIGatewayProviderChanges(
	ctx context.Context,
	_ *Config,
	namespace string,
	gatewayName string,
	gatewayID string,
	gatewayRef string,
	gatewayChangeID string,
	desired []resources.AIGatewayProviderResource,
	plan *Plan,
) error {
	p.logger.Debug(
		"Planning AI Gateway Model Provider changes",
		slog.String("gateway_name", gatewayName),
		slog.String("gateway_id", gatewayID),
		slog.String("gateway_ref", gatewayRef),
		slog.String("gateway_change_id", gatewayChangeID),
		slog.Int("desired_count", len(desired)),
		slog.String("namespace", namespace),
	)

	if gatewayID == "" {
		p.planAIGatewayProviderCreatesForNewGateway(
			namespace,
			gatewayRef,
			gatewayName,
			gatewayChangeID,
			desired,
			plan,
		)
		return nil
	}

	currentProviders, err := p.listAIGatewayProviders(ctx, gatewayID)
	if err != nil {
		return fmt.Errorf(
			"failed to list AI Gateway Model Providers for gateway %s: %w",
			gatewayID,
			err,
		)
	}

	return p.reconcileOwnedAIGatewayProviders(ctx, gatewayRef, gatewayName, gatewayID, desired, currentProviders, plan)
}

func (p *Planner) planAIGatewayProviderCreatesForNewGateway(
	namespace string,
	gatewayRef string,
	gatewayName string,
	gatewayChangeID string,
	providers []resources.AIGatewayProviderResource,
	plan *Plan,
) {
	var dependsOn []string
	if gatewayChangeID != "" {
		dependsOn = []string{gatewayChangeID}
	}

	for _, provider := range providers {
		p.planAIGatewayProviderCreate(
			namespace,
			gatewayRef,
			gatewayName,
			"",
			provider,
			dependsOn,
			plan,
		)
	}
}

func (p *Planner) planAIGatewayProviderCreate(
	_ string,
	gatewayRef string,
	_ string,
	gatewayID string,
	provider resources.AIGatewayProviderResource,
	dependsOn []string,
	plan *Plan,
) {
	provider.ManagedBy = resources.BuildChildManagedBy(
		resources.GetNamespace(provider.Kongctl), provider.Protected(), "",
	)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypeAIGatewayProvider, provider.Ref),
		ResourceType: ResourceTypeAIGatewayProvider,
		ResourceRef:  provider.Ref,
		Action:       ActionCreate,
		Fields:       extractAIGatewayProviderFields(provider),
		Namespace:    resources.GetNamespace(provider.Kongctl),
		Protection:   provider.Protected(),
		DependsOn:    dependsOn,
	}

	if gatewayID != "" {
		change.Parent = &ParentInfo{
			Ref: gatewayRef,
			ID:  gatewayID,
		}
	} else {
		change.References = map[string]ReferenceInfo{
			FieldAIGatewayID: {
				Ref: gatewayRef,
				LookupFields: map[string]string{
					FieldName: gatewayRef,
				},
			},
		}
	}

	plan.AddChange(change)
	plan.recordProviderVaultReferences(provider, nil)
}

func (p *Planner) planAIGatewayProviderUpdate(
	_ string,
	gatewayRef string,
	gatewayID string,
	providerID string,
	provider resources.AIGatewayProviderResource,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	if len(updateFields) == 0 {
		return
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypeAIGatewayProvider, provider.Ref),
		ResourceType:  ResourceTypeAIGatewayProvider,
		ResourceRef:   provider.Ref,
		ResourceID:    providerID,
		Action:        ActionUpdate,
		Fields:        updateFields,
		ChangedFields: changedFields,
		Namespace:     resources.GetNamespace(provider.Kongctl),
		Parent: &ParentInfo{
			Ref: gatewayRef,
			ID:  gatewayID,
		},
	}
	plan.AddChange(change)
}

func (p *Planner) planAIGatewayProviderDelete(
	namespace string,
	gatewayRef string,
	gatewayID string,
	providerID string,
	providerName string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypeAIGatewayProvider, providerName),
		ResourceType: ResourceTypeAIGatewayProvider,
		ResourceRef:  providerName,
		ResourceID:   providerID,
		Action:       ActionDelete,
		Namespace:    namespace,
		Fields: map[string]any{
			FieldName: providerName,
		},
		Parent: &ParentInfo{
			Ref: gatewayRef,
			ID:  gatewayID,
		},
	}
	plan.AddChange(change)
}

func shouldUpdateAIGatewayProvider(
	current state.AIGatewayProvider,
	desired resources.AIGatewayProviderResource,
	resourceSets ...*resources.ResourceSet,
) (bool, map[string]any, map[string]FieldChange, error) {
	updateFields := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	if current.Type != desired.Type {
		return false, nil, nil, fmt.Errorf(
			"changing AI Gateway Model Provider type from %s to %s is not supported. Please delete and recreate the provider",
			current.Type,
			desired.Type,
		)
	}

	if current.DisplayName != desired.DisplayName {
		changedFields[FieldDisplayName] = FieldChange{
			Old: current.DisplayName,
			New: desired.DisplayName,
		}
	}

	if desired.Labels != nil && labels.CompareUserLabels(current.Labels, desired.Labels) {
		changedFields[FieldLabels] = FieldChange{
			Old: labels.GetUserLabels(current.Labels),
			New: labels.GetUserLabels(desired.Labels),
		}
	}

	if desired.ManagedBy != nil && !managedByValuesEqual(current.ManagedBy, desired.ManagedBy) {
		changedFields[FieldManagedBy] = FieldChange{Old: current.ManagedBy, New: desired.ManagedBy}
	}

	if desired.Config != nil && aiGatewayProviderConfigChanged(current.Config, desired.Config) {
		currentConfig, desiredConfig := normalizeAIGatewayPayloadsForComparison(
			current.Config,
			desired.Config,
		)
		currentConfig = scrubAIGatewayWriteOnlyFields(currentConfig, isAIGatewayProviderSecretField).(map[string]any)
		desiredConfig = scrubAIGatewayWriteOnlyFields(desiredConfig, isAIGatewayProviderSecretField).(map[string]any)
		changedFields[FieldConfig] = FieldChange{
			Old: currentConfig,
			New: desiredConfig,
		}
	}

	desiredPayload, err := desired.PayloadMap()
	if err != nil {
		return false, nil, nil, err
	}
	if err := addAIGatewayTokenVaultChanges(
		current.Datastores, current.TokenVault, desiredPayload, changedFields,
		firstResourceSet(resourceSets), desired.AIGateway,
	); err != nil {
		return false, nil, nil, err
	}

	if len(changedFields) == 0 {
		return false, updateFields, changedFields, nil
	}

	updateFields = extractAIGatewayProviderFields(desired)
	return true, updateFields, changedFields, nil
}

func extractAIGatewayProviderFields(provider resources.AIGatewayProviderResource) map[string]any {
	fields := map[string]any{
		FieldName:        provider.Name,
		FieldType:        provider.Type,
		FieldDisplayName: provider.DisplayName,
		FieldConfig:      provider.Config,
	}
	if provider.Labels != nil {
		fields[FieldLabels] = provider.Labels
	}
	if provider.ManagedBy != nil {
		fields[FieldManagedBy] = provider.ManagedBy
	}
	if provider.Datastores != nil {
		fields[FieldDatastores] = provider.Datastores
	}
	if provider.TokenVault != nil {
		fields[FieldTokenVault] = provider.TokenVault
	}
	return fields
}

func aiGatewayProviderConfigChanged(current, desired map[string]any) bool {
	currentComparable, desiredComparable := comparableAIGatewayProviderConfigs(current, desired)
	return !reflect.DeepEqual(currentComparable, desiredComparable)
}

func comparableAIGatewayProviderConfigs(
	current, desired map[string]any,
) (map[string]any, map[string]any) {
	return comparableAIGatewayWriteOnlyPayloads(
		current,
		desired,
		normalizeAIGatewayPayloadsForComparison,
		isAIGatewayProviderSecretField,
	)
}

func isAIGatewayProviderSecretField(key string) bool {
	switch strings.ToLower(key) {
	case FieldValue, FieldClientSecret, "secret_access_key", "session_token", "service_account_json":
		return true
	default:
		return false
	}
}
