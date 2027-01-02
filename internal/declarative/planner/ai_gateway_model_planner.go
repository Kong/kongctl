package planner

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/kong/kongctl/internal/build"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func (p *Planner) planAIGatewayModelChanges(
	ctx context.Context,
	gatewayRef string,
	gatewayID string,
	gatewayChangeID string,
	providerCreateDepsByName map[string]string,
	policyCreateDepsByName map[string]string,
	desired []resources.AIGatewayModelResource,
	plan *Plan,
) error {
	p.logger.Debug(
		"Planning AI Gateway model changes",
		slog.String("gateway_ref", gatewayRef),
		slog.String("gateway_id", gatewayID),
		slog.String("gateway_change_id", gatewayChangeID),
		slog.Int("desired_count", len(desired)),
	)

	if gatewayID == "" {
		p.planAIGatewayModelCreatesForNewGateway(
			ctx,
			gatewayRef,
			gatewayChangeID,
			providerCreateDepsByName,
			policyCreateDepsByName,
			desired,
			plan,
		)
		return nil
	}
	if p.resourceCache != nil && p.resourceCache.aiGatewayModelsPlanned[gatewayID] {
		return nil
	}
	desired, namespaces, err := p.modelGatewayDeclarations(gatewayRef, gatewayID)
	if err != nil {
		return err
	}

	currentModels, err := p.listAIGatewayModels(ctx, gatewayID)
	if err != nil {
		return fmt.Errorf("failed to list AI Gateway models for gateway %s: %w", gatewayID, err)
	}

	if err := p.reconcileOwnedAIGatewayModels(ctx, gatewayRef, gatewayID,
		providerCreateDepsByName, policyCreateDepsByName, desired, currentModels, namespaces, plan); err != nil {
		return err
	}
	if p.resourceCache != nil {
		p.resourceCache.aiGatewayModelsPlanned[gatewayID] = true
	}
	return nil
}

func (p *Planner) planAIGatewayModelCreatesForNewGateway(
	ctx context.Context,
	gatewayRef string,
	gatewayChangeID string,
	providerCreateDepsByName map[string]string,
	policyCreateDepsByName map[string]string,
	models []resources.AIGatewayModelResource,
	plan *Plan,
) {
	var dependsOn []string
	if gatewayChangeID != "" {
		dependsOn = []string{gatewayChangeID}
	}
	for _, model := range models {
		modelDependsOn := slices.Clone(dependsOn)
		for _, dep := range aiGatewayModelCreateDependencies(model, providerCreateDepsByName, policyCreateDepsByName) {
			modelDependsOn = appendDependsOn(modelDependsOn, dep)
		}
		p.planAIGatewayModelCreate(ctx, gatewayRef, "", model, modelDependsOn, plan)
	}
}

func (p *Planner) planAIGatewayModelCreate(
	ctx context.Context,
	gatewayRef string,
	gatewayID string,
	model resources.AIGatewayModelResource,
	dependsOn []string,
	plan *Plan,
) {
	fields, err := model.MutablePayloadMap()
	if err != nil {
		plan.AddWarning(model.GetRef(), fmt.Sprintf("failed to build AI Gateway model create payload: %s", err))
		return
	}

	fields[FieldManagedBy] = resources.BuildModelManagedBy(
		resources.GetNamespace(model.Kongctl), model.Protected(), build.Version(ctx),
	)

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypeAIGatewayModel, model.Ref),
		ResourceType: ResourceTypeAIGatewayModel,
		ResourceRef:  model.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		Namespace:    resources.GetNamespace(model.Kongctl),
		Protection:   model.Protected(),
		DependsOn:    dependsOn,
	}
	if gatewayID != "" {
		change.Parent = &ParentInfo{Ref: gatewayRef, ID: gatewayID}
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

func (p *Planner) planAIGatewayModelUpdate(
	gatewayRef string,
	gatewayID string,
	modelID string,
	model resources.AIGatewayModelResource,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	dependsOn []string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypeAIGatewayModel, model.Ref),
		ResourceType:  ResourceTypeAIGatewayModel,
		ResourceRef:   model.Ref,
		ResourceID:    modelID,
		Action:        ActionUpdate,
		Fields:        updateFields,
		ChangedFields: changedFields,
		Namespace:     resources.GetNamespace(model.Kongctl),
		Protection:    model.Protected(),
		DependsOn:     dependsOn,
		Parent:        &ParentInfo{Ref: gatewayRef, ID: gatewayID},
	}
	plan.AddChange(change)
}

func (p *Planner) planAIGatewayModelDelete(
	namespace string,
	gatewayRef string,
	gatewayID string,
	modelID string,
	modelName string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypeAIGatewayModel, modelName),
		ResourceType: ResourceTypeAIGatewayModel,
		ResourceRef:  modelName,
		ResourceID:   modelID,
		Action:       ActionDelete,
		Namespace:    namespace,
		Fields: map[string]any{
			FieldName: modelName,
		},
		Parent: &ParentInfo{Ref: gatewayRef, ID: gatewayID},
	}
	plan.AddChange(change)
}

func (p *Planner) shouldUpdateAIGatewayModel(
	current state.AIGatewayModel,
	desired resources.AIGatewayModelResource,
) (bool, map[string]any, map[string]FieldChange, error) {
	currentPayload, err := resources.AIGatewayModelMutablePayloadMap(current.AIGatewayModel)
	if err != nil {
		return false, nil, nil, fmt.Errorf("failed to normalize current AI Gateway model: %w", err)
	}
	desiredPayload, err := desired.MutablePayloadMap()
	if err != nil {
		return false, nil, nil, fmt.Errorf("failed to normalize desired AI Gateway model %q: %w", desired.Ref, err)
	}

	currentCompare, desiredCompare := comparableAIGatewayWriteOnlyPayloads(
		currentPayload, desiredPayload, normalizeAIGatewayPayloadsForComparison,
		func(key string) bool { return key == "password" },
	)
	restoreAIGatewayModelMaxRequestBodySize(currentPayload, currentCompare)
	restoreAIGatewayModelMaxRequestBodySize(desiredPayload, desiredCompare)
	normalizeAIGatewayModelVisibilityForComparison(currentCompare, desiredCompare)
	normalizeAIGateway23References(desiredCompare, p.resources, desired.AIGateway)
	normalizeAIGatewayModelVectorDBForComparison(currentCompare, desiredCompare)
	normalizeAIGatewaySessionAffinityForComparison(currentCompare, desiredCompare)
	currentCompare, desiredCompare = normalizeAIGatewayModelSelectorForComparison(currentCompare, desiredCompare)
	currentCompare, desiredCompare = normalizeAIGatewayPolicyReferencesForComparison(
		currentCompare,
		desiredCompare,
		p.resources,
	)
	currentCompare, desiredCompare = normalizeAIGatewayAuthStrategyReferencesForComparison(
		currentCompare,
		desiredCompare,
		p.resources,
	)

	changedFields := diffAIGatewayPayloads(currentPayload, desiredPayload, currentCompare, desiredCompare)
	if len(changedFields) == 0 {
		return false, nil, nil, nil
	}

	return true, clonePayloadMap(desiredPayload), changedFields, nil
}

func normalizeAIGatewayModelVisibilityForComparison(current, desired map[string]any) {
	currentConfig, _ := current[FieldConfig].(map[string]any)
	desiredConfig, _ := desired[FieldConfig].(map[string]any)
	defaults := map[string]any{FieldListed: true}
	pruneAIGatewayLiteralDefaults(currentConfig, desiredConfig, defaults)
	pruneAIGatewayLiteralDefaults(desiredConfig, currentConfig, defaults)
}

func normalizeAIGatewayModelSelectorForComparison(
	currentPayload map[string]any,
	desiredPayload map[string]any,
) (map[string]any, map[string]any) {
	desiredConfig, ok := desiredPayload[FieldConfig].(map[string]any)
	if !ok {
		return currentPayload, desiredPayload
	}
	if desiredRoute, ok := desiredConfig[FieldRoute].(map[string]any); ok {
		if _, configured := desiredRoute[FieldModel]; configured {
			return currentPayload, desiredPayload
		}
	}

	currentConfig, ok := currentPayload[FieldConfig].(map[string]any)
	if !ok {
		return currentPayload, desiredPayload
	}
	currentRoute, ok := currentConfig[FieldRoute].(map[string]any)
	if !ok {
		return currentPayload, desiredPayload
	}
	delete(currentRoute, FieldModel)
	pruneEmptyContainersMissingFromPeer(currentPayload, desiredPayload)
	return currentPayload, desiredPayload
}

// restoreAIGatewayModelMaxRequestBodySize undoes the shared comparison
// pruner's 8388608 default for this one key. Unlike the agent and MCP
// server configs, the model's max_request_body_size has no literal SDK
// default: the gateway falls back to a value its providers publish, which
// is commonly but not always 8 MB. Treating an explicit 8388608 as always
// prunable here could mask a real difference for a provider whose
// published limit happens to differ.
func restoreAIGatewayModelMaxRequestBodySize(original, compare map[string]any) {
	originalConfig, ok := original[FieldConfig].(map[string]any)
	if !ok {
		return
	}
	value, present := originalConfig["max_request_body_size"]
	if !present {
		return
	}
	compareConfig, ok := compare[FieldConfig].(map[string]any)
	if !ok {
		return
	}
	if _, exists := compareConfig["max_request_body_size"]; !exists {
		compareConfig["max_request_body_size"] = value
	}
}

func aiGatewayProviderCreateDependencies(plan *Plan, gatewayRef string) map[string]string {
	if plan == nil {
		return nil
	}

	depsByName := make(map[string]string)
	for _, change := range plan.Changes {
		if change.Action != ActionCreate ||
			change.ResourceType != ResourceTypeAIGatewayProvider ||
			!aiGatewayChildChangeMatchesParent(change, gatewayRef) {
			continue
		}

		name, ok := change.Fields[FieldName].(string)
		if ok && name != "" {
			depsByName[name] = change.ID
		}
	}
	if len(depsByName) == 0 {
		return nil
	}
	return depsByName
}

func aiGatewayChildChangeMatchesParent(change PlannedChange, gatewayRef string) bool {
	if change.Parent != nil && change.Parent.Ref == gatewayRef {
		return true
	}
	if refInfo, ok := change.References[FieldAIGatewayID]; ok && refInfo.Ref == gatewayRef {
		return true
	}
	return false
}

func aiGatewayModelCreateDependencies(
	model resources.AIGatewayModelResource,
	providerCreateDepsByName map[string]string,
	policyCreateDepsByName map[string]string,
) []string {
	var deps []string
	for _, dep := range aiGatewayModelProviderCreateDependencies(model, providerCreateDepsByName) {
		deps = appendDependsOn(deps, dep)
	}

	payload, err := model.MutablePayloadMap()
	if err != nil {
		return deps
	}
	for _, dep := range aiGatewayPolicyReferenceDependencies(payload, policyCreateDepsByName) {
		deps = appendDependsOn(deps, dep)
	}
	return deps
}

func aiGatewayModelProviderCreateDependencies(
	model resources.AIGatewayModelResource,
	providerCreateDepsByName map[string]string,
) []string {
	if len(providerCreateDepsByName) == 0 {
		return nil
	}

	payload, err := model.MutablePayloadMap()
	if err != nil {
		return nil
	}
	var deps []string
	for _, providerName := range aiGatewayModelProviderNames(payload) {
		if dep := providerCreateDepsByName[providerName]; dep != "" {
			deps = appendDependsOn(deps, dep)
		}
	}
	return deps
}
