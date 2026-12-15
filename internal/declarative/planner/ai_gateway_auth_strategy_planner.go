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

func (p *Planner) planAIGatewayAuthStrategyChanges(
	ctx context.Context,
	_ *Config,
	namespace string,
	gatewayName string,
	gatewayID string,
	gatewayRef string,
	gatewayChangeID string,
	desired []resources.AIGatewayAuthStrategyResource,
	plan *Plan,
) error {
	p.logger.Debug(
		"Planning AI Gateway Auth Strategy changes",
		slog.String("gateway_name", gatewayName),
		slog.String("gateway_id", gatewayID),
		slog.String("gateway_ref", gatewayRef),
		slog.String("gateway_change_id", gatewayChangeID),
		slog.Int("desired_count", len(desired)),
		slog.String("namespace", namespace),
	)

	if gatewayID == "" {
		p.planAIGatewayAuthStrategyCreatesForNewGateway(
			namespace,
			gatewayRef,
			gatewayName,
			gatewayChangeID,
			desired,
			plan,
		)
		return nil
	}

	currentProviders, err := p.listAIGatewayAuthStrategies(ctx, gatewayID)
	if err != nil {
		return fmt.Errorf(
			"failed to list AI Gateway Auth Strategies for gateway %s: %w",
			gatewayID,
			err,
		)
	}

	return p.reconcileOwnedAIGatewayAuthStrategies(
		ctx, gatewayRef, gatewayName, gatewayID, desired, currentProviders, plan,
	)
}

func (p *Planner) planAIGatewayAuthStrategyCreatesForNewGateway(
	namespace string,
	gatewayRef string,
	gatewayName string,
	gatewayChangeID string,
	providers []resources.AIGatewayAuthStrategyResource,
	plan *Plan,
) {
	var dependsOn []string
	if gatewayChangeID != "" {
		dependsOn = []string{gatewayChangeID}
	}

	for _, provider := range providers {
		p.planAIGatewayAuthStrategyCreate(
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

func (p *Planner) planAIGatewayAuthStrategyCreate(
	_ string,
	gatewayRef string,
	_ string,
	gatewayID string,
	provider resources.AIGatewayAuthStrategyResource,
	dependsOn []string,
	plan *Plan,
) {
	provider.ManagedBy = resources.BuildChildManagedBy(
		resources.GetNamespace(provider.Kongctl), provider.Protected(), "",
	)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypeAIGatewayAuthStrategy, provider.Ref),
		ResourceType: ResourceTypeAIGatewayAuthStrategy,
		ResourceRef:  provider.Ref,
		Action:       ActionCreate,
		Fields:       extractAIGatewayAuthStrategyFields(provider),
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
}

func (p *Planner) planAIGatewayAuthStrategyUpdate(
	_ string,
	gatewayRef string,
	gatewayID string,
	providerID string,
	provider resources.AIGatewayAuthStrategyResource,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	if len(updateFields) == 0 {
		return
	}

	change := PlannedChange{
		ID: p.nextChangeID(
			ActionUpdate,
			ResourceTypeAIGatewayAuthStrategy,
			provider.Ref,
		),
		ResourceType:  ResourceTypeAIGatewayAuthStrategy,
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

func (p *Planner) planAIGatewayAuthStrategyDelete(
	namespace string,
	gatewayRef string,
	gatewayID string,
	providerID string,
	providerName string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypeAIGatewayAuthStrategy, providerName),
		ResourceType: ResourceTypeAIGatewayAuthStrategy,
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

func shouldUpdateAIGatewayAuthStrategy(
	current state.AIGatewayAuthStrategy,
	desired resources.AIGatewayAuthStrategyResource,
	resourceSets ...*resources.ResourceSet,
) (bool, map[string]any, map[string]FieldChange, error) {
	updateFields := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	if current.Type != desired.Type {
		return false, nil, nil, fmt.Errorf(
			"changing AI Gateway Auth Strategy type from %s to %s is not supported. Please delete and recreate the provider",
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

	if desired.Config != nil && aiGatewayAuthStrategyConfigChanged(current.Config, desired.Config) {
		currentConfig, desiredConfig := comparableAIGatewayAuthStrategyConfigs(
			current.Config,
			desired.Config,
		)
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

	updateFields = extractAIGatewayAuthStrategyUpdateFields(current, desired)
	return true, updateFields, changedFields, nil
}

func extractAIGatewayAuthStrategyUpdateFields(
	current state.AIGatewayAuthStrategy,
	desired resources.AIGatewayAuthStrategyResource,
) map[string]any {
	fields := extractAIGatewayAuthStrategyFields(desired)
	fields[FieldConfig] = MergeAIGatewayAuthStrategyConfig(desired.Type, current.Config, desired.Config)
	if desired.Labels == nil && current.Labels != nil {
		fields[FieldLabels] = current.Labels
	}
	if desired.ManagedBy == nil && current.ManagedBy != nil {
		fields[FieldManagedBy] = current.ManagedBy
	}
	return fields
}

func extractAIGatewayAuthStrategyFields(
	provider resources.AIGatewayAuthStrategyResource,
) map[string]any {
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

func aiGatewayAuthStrategyConfigChanged(current, desired map[string]any) bool {
	currentComparable, desiredComparable := comparableAIGatewayAuthStrategyConfigs(current, desired)
	return !reflect.DeepEqual(currentComparable, desiredComparable)
}

func comparableAIGatewayAuthStrategyConfigs(
	current, desired map[string]any,
) (map[string]any, map[string]any) {
	currentComparable, desiredComparable := comparableAIGatewayWriteOnlyPayloads(
		current,
		desired,
		normalizeAIGatewayAuthStrategyConfigsForComparison,
		isAIGatewayAuthStrategySecretField,
	)
	pruneEmptyContainersMissingFromPeer(currentComparable, desiredComparable)
	pruneEmptyContainersMissingFromPeer(desiredComparable, currentComparable)
	return currentComparable, desiredComparable
}

func normalizeAIGatewayAuthStrategyConfigsForComparison(
	current map[string]any,
	desired map[string]any,
) (map[string]any, map[string]any) {
	currentComparable := normalizeAIGatewayJSONMap(current)
	desiredComparable := normalizeAIGatewayJSONMap(desired)
	normalizeAIGatewayActorSourceDefaults(currentComparable)
	normalizeAIGatewayActorSourceDefaults(desiredComparable)
	projectAIGatewayAuthStrategyConfigForComparison(currentComparable, desiredComparable)
	return currentComparable, desiredComparable
}

func normalizeAIGatewayActorSourceDefaults(config map[string]any) {
	principals, _ := config[FieldPrincipals].(map[string]any)
	actors, _ := principals[FieldActors].(map[string]any)
	sources, _ := actors[FieldSources].([]any)
	for _, source := range sources {
		if fields, ok := source.(map[string]any); ok {
			if _, declared := fields[FieldMaxDepth]; !declared {
				// The OIDC actor source schema supplies this even for source types that ignore it.
				fields[FieldMaxDepth] = float64(5)
			}
		}
	}
}

func projectAIGatewayAuthStrategyConfigForComparison(
	currentCompare map[string]any,
	desiredCompare map[string]any,
) {
	if currentCompare == nil || desiredCompare == nil {
		return
	}
	for key := range currentCompare {
		desiredValue, declared := desiredCompare[key]
		if !declared {
			delete(currentCompare, key)
			continue
		}
		currentMap, currentIsMap := currentCompare[key].(map[string]any)
		desiredMap, desiredIsMap := desiredValue.(map[string]any)
		if currentIsMap && desiredIsMap {
			projectAIGatewayAuthStrategyConfigForComparison(currentMap, desiredMap)
		}
	}
}

// aiGatewayAuthStrategyResponseOnlyConfigFields lists config keys the API
// echoes on reads but rejects on create/update, by auth strategy type. Key-auth
// "anonymous" moved off the shared request/response config onto a
// response-only type in v0.88.0, so the observed value must not be merged
// back into a write payload.
var aiGatewayAuthStrategyResponseOnlyConfigFields = map[string][]string{
	"key-auth": {"anonymous"},
}

// MergeAIGatewayAuthStrategyConfig preserves the public configuration needed for a full PUT.
func MergeAIGatewayAuthStrategyConfig(strategyType string, current, desired map[string]any) map[string]any {
	merged := publicAIGatewayAuthStrategyConfig(current)
	if merged == nil {
		merged = make(map[string]any)
	}
	for _, field := range aiGatewayAuthStrategyResponseOnlyConfigFields[strategyType] {
		delete(merged, field)
	}
	mergeAIGatewayAuthStrategyConfigValues(merged, normalizeAIGatewayJSONMap(desired))
	return merged
}

func mergeAIGatewayAuthStrategyConfigValues(current, desired map[string]any) {
	for key, desiredValue := range desired {
		currentMap, currentIsMap := current[key].(map[string]any)
		desiredMap, desiredIsMap := desiredValue.(map[string]any)
		if currentIsMap && desiredIsMap {
			mergeAIGatewayAuthStrategyConfigValues(currentMap, desiredMap)
			continue
		}
		current[key] = desiredValue
	}
}

func isAIGatewayAuthStrategySecretField(key string) bool {
	switch strings.ToLower(key) {
	case FieldClientSecret, "http_proxy_authorization", "https_proxy_authorization", FieldPepper:
		return true
	default:
		return false
	}
}

func publicAIGatewayAuthStrategyConfig(config map[string]any) map[string]any {
	return scrubAIGatewayWriteOnlyFields(
		normalizeAIGatewayJSONMap(config), isAIGatewayAuthStrategySecretField,
	).(map[string]any)
}
