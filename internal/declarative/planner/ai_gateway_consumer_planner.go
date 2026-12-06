package planner

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func (p *Planner) planAIGatewayConsumerChanges(
	ctx context.Context,
	namespace string,
	gatewayRef string,
	gatewayName string,
	gatewayID string,
	gatewayChangeID string,
	policyCreateDepsByRefOrName map[string]string,
	desired []resources.AIGatewayConsumerResource,
	plan *Plan,
) error {
	p.logger.Debug(
		"Planning AI Gateway Consumer changes",
		slog.String("gateway_ref", gatewayRef),
		slog.String("gateway_id", gatewayID),
		slog.String("gateway_change_id", gatewayChangeID),
		slog.Int("desired_count", len(desired)),
	)

	if gatewayID == "" {
		p.planAIGatewayConsumerCreatesForNewGateway(
			namespace,
			gatewayRef,
			gatewayName,
			gatewayChangeID,
			policyCreateDepsByRefOrName,
			desired,
			plan,
		)
		return nil
	}

	currentConsumers, err := p.listAIGatewayConsumers(ctx, gatewayID)
	if err != nil {
		return fmt.Errorf("failed to list AI Gateway Consumers for gateway %s: %w", gatewayID, err)
	}

	create := func(consumer resources.AIGatewayConsumerResource) {
		consumerCreateID := p.planAIGatewayConsumerCreate(
			namespace, gatewayRef, gatewayName, gatewayID, consumer,
			aiGatewayConsumerPolicyCreateDependencies(consumer, policyCreateDepsByRefOrName), plan,
		)
		p.planAIGatewayConsumerCredentialCreatesForNewConsumer(
			resources.GetNamespace(
				consumer.Kongctl,
			), gatewayRef, gatewayID, consumer.Ref, consumer.Name, consumerCreateID,
			p.resources.GetAIGatewayConsumerCredentialsForConsumer(consumer.Ref), plan,
		)
	}
	return reconcileNameMatchedCollection(p, ResourceTypeAIGatewayConsumer, desired, currentConsumers,
		nameMatchedCollectionOperations[resources.AIGatewayConsumerResource, state.AIGatewayConsumer]{
			ownership:   &ownedChildCollectionScope{gatewayRef, gatewayID},
			desiredName: func(consumer resources.AIGatewayConsumerResource) string { return consumer.Name },
			currentName: func(consumer state.AIGatewayConsumer) (string, bool) {
				name := resources.AIGatewayConsumerName(consumer.AIGatewayConsumer)
				return name, name != ""
			},
			reconcile: func(desiredConsumer resources.AIGatewayConsumerResource, current *state.AIGatewayConsumer) error {
				if current == nil {
					create(desiredConsumer)
					return nil
				}
				consumerID := resources.AIGatewayConsumerID(current.AIGatewayConsumer)
				if consumer := p.resources.GetAIGatewayConsumerByRef(desiredConsumer.Ref); consumer != nil {
					consumer.SetKonnectID(consumerID)
				}
				fullConsumer, err := p.client.GetAIGatewayConsumer(ctx, gatewayID, consumerID)
				if err != nil {
					return fmt.Errorf("failed to get AI Gateway Consumer %s: %w", consumerID, err)
				}
				if fullConsumer == nil {
					return fmt.Errorf(
						"AI Gateway consumer disappeared during planning; retry planning",
					)
				}
				if err := resources.ValidateChildOwnership(
					"AI Gateway consumer", fullConsumer.ManagedBy, resources.GetNamespace(desiredConsumer.Kongctl),
				); err != nil {
					return err
				}
				needsUpdate, updateFields, changedFields, err := p.shouldUpdateAIGatewayConsumer(
					*fullConsumer,
					desiredConsumer,
				)
				if err != nil {
					return err
				}
				if needsUpdate {
					if err := validateOwnedChildReconciliation(
						"AI Gateway consumer", *fullConsumer, desiredConsumer, updateFields, changedFields,
					); err != nil {
						return err
					}
					p.planAIGatewayConsumerUpdate(
						namespace, gatewayRef, gatewayID, consumerID, desiredConsumer, updateFields, changedFields,
						aiGatewayConsumerPolicyCreateDependencies(desiredConsumer, policyCreateDepsByRefOrName), plan,
					)
				}
				credentials := p.resources.GetAIGatewayConsumerCredentialsForConsumer(desiredConsumer.Ref)
				if p.shouldPlanChild(
					plan, resources.ResourceTypeAIGatewayConsumer, desiredConsumer.Ref,
					resources.ResourceTypeAIGatewayConsumerCredential,
				) && (len(credentials) > 0 || plan.Metadata.Mode == PlanModeSync) {
					return p.planAIGatewayConsumerCredentialChanges(
						ctx,
						resources.GetNamespace(
							desiredConsumer.Kongctl,
						),
						gatewayRef,
						gatewayID,
						desiredConsumer.Ref,
						desiredConsumer.Name,
						consumerID,
						fullConsumer,
						credentials,
						plan,
					)
				}
				return nil
			},
			protected: func(current state.AIGatewayConsumer) bool {
				return labels.IsProtectedResource(current.NormalizedLabels)
			},
			remove: func(current state.AIGatewayConsumer) {
				p.planAIGatewayConsumerDelete(namespace, gatewayRef, gatewayID,
					resources.AIGatewayConsumerID(current.AIGatewayConsumer),
					resources.AIGatewayConsumerName(current.AIGatewayConsumer), plan)
			},
		}, plan)
}

func (p *Planner) planAIGatewayConsumerCreatesForNewGateway(
	namespace string,
	gatewayRef string,
	gatewayName string,
	gatewayChangeID string,
	policyCreateDepsByRefOrName map[string]string,
	consumers []resources.AIGatewayConsumerResource,
	plan *Plan,
) {
	var dependsOn []string
	if gatewayChangeID != "" {
		dependsOn = []string{gatewayChangeID}
	}
	for _, consumer := range consumers {
		consumerDependsOn := slices.Clone(dependsOn)
		for _, dep := range aiGatewayConsumerPolicyCreateDependencies(consumer, policyCreateDepsByRefOrName) {
			consumerDependsOn = appendDependsOn(consumerDependsOn, dep)
		}
		consumerCreateID := p.planAIGatewayConsumerCreate(
			namespace,
			gatewayRef,
			gatewayName,
			"",
			consumer,
			consumerDependsOn,
			plan,
		)
		p.planAIGatewayConsumerCredentialCreatesForNewConsumer(
			namespace,
			gatewayRef,
			"",
			consumer.Ref,
			consumer.Name,
			consumerCreateID,
			p.resources.GetAIGatewayConsumerCredentialsForConsumer(consumer.Ref),
			plan,
		)
	}
}

func (p *Planner) planAIGatewayConsumerCreate(
	namespace string,
	gatewayRef string,
	_ string,
	gatewayID string,
	consumer resources.AIGatewayConsumerResource,
	dependsOn []string,
	plan *Plan,
) string {
	fields, err := consumer.MutablePayloadMap()
	if err != nil {
		plan.AddWarning(consumer.GetRef(), fmt.Sprintf("failed to build AI Gateway Consumer create payload: %s", err))
		return ""
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypeAIGatewayConsumer, consumer.Ref),
		ResourceType: ResourceTypeAIGatewayConsumer,
		ResourceRef:  consumer.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		Namespace:    namespace,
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

	stampOwnedChildChange(&change, consumer.Kongctl)
	plan.AddChange(change)
	return change.ID
}

func (p *Planner) planAIGatewayConsumerUpdate(
	namespace string,
	gatewayRef string,
	gatewayID string,
	consumerID string,
	consumer resources.AIGatewayConsumerResource,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	dependsOn []string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypeAIGatewayConsumer, consumer.Ref),
		ResourceType:  ResourceTypeAIGatewayConsumer,
		ResourceRef:   consumer.Ref,
		ResourceID:    consumerID,
		Action:        ActionUpdate,
		Fields:        updateFields,
		ChangedFields: changedFields,
		Namespace:     namespace,
		DependsOn:     dependsOn,
		Parent:        &ParentInfo{Ref: gatewayRef, ID: gatewayID},
	}
	plan.AddChange(change)
}

func (p *Planner) planAIGatewayConsumerDelete(
	namespace string,
	gatewayRef string,
	gatewayID string,
	consumerID string,
	consumerName string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypeAIGatewayConsumer, consumerName),
		ResourceType: ResourceTypeAIGatewayConsumer,
		ResourceRef:  consumerName,
		ResourceID:   consumerID,
		Action:       ActionDelete,
		Namespace:    namespace,
		Fields: map[string]any{
			FieldName: consumerName,
		},
		Parent: &ParentInfo{Ref: gatewayRef, ID: gatewayID},
	}
	plan.AddChange(change)
}

func (p *Planner) shouldUpdateAIGatewayConsumer(
	current state.AIGatewayConsumer,
	desired resources.AIGatewayConsumerResource,
) (bool, map[string]any, map[string]FieldChange, error) {
	currentPayload, err := resources.AIGatewayConsumerMutablePayloadMap(current.AIGatewayConsumer)
	if err != nil {
		return false, nil, nil, fmt.Errorf("failed to normalize current AI Gateway Consumer: %w", err)
	}
	desiredPayload, err := desired.MutablePayloadMap()
	if err != nil {
		return false, nil, nil, fmt.Errorf(
			"failed to normalize desired AI Gateway Consumer %q: %w",
			desired.Ref,
			err,
		)
	}

	if err := prepareOwnedChildDiff(currentPayload, desiredPayload, &desired, desired.Labels); err != nil {
		return false, nil, nil, err
	}

	currentCompare, desiredCompare := normalizeAIGatewayPayloadsForComparison(currentPayload, desiredPayload)
	updateFields := clonePayloadMap(desiredPayload)
	currentCompare, desiredCompare = normalizeAIGatewayPolicyReferencesForComparison(
		currentCompare,
		desiredCompare,
		p.resources,
	)

	changedFields := diffAIGatewayPayloads(currentPayload, desiredPayload, currentCompare, desiredCompare)
	if len(changedFields) == 0 {
		return false, nil, nil, nil
	}

	return true, updateFields, changedFields, nil
}

func aiGatewayConsumerPolicyCreateDependencies(
	consumer resources.AIGatewayConsumerResource,
	policyCreateDepsByRefOrName map[string]string,
) []string {
	payload, err := consumer.MutablePayloadMap()
	if err != nil {
		return nil
	}
	return aiGatewayPolicyReferenceDependencies(payload, policyCreateDepsByRefOrName)
}
