package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/kong/kongctl/internal/build"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func (p *Planner) planAIGatewayConsumerCredentialChanges(
	ctx context.Context,
	namespace string,
	gatewayRef string,
	gatewayID string,
	consumerRef string,
	consumerName string,
	consumerID string,
	owner *state.AIGatewayConsumer,
	desired []resources.AIGatewayConsumerCredentialResource,
	plan *Plan,
) error {
	p.logger.Debug(
		"Planning AI Gateway Consumer Credential changes",
		slog.String("gateway_ref", gatewayRef),
		slog.String("gateway_id", gatewayID),
		slog.String("consumer_ref", consumerRef),
		slog.String("consumer_id", consumerID),
		slog.Int("desired_count", len(desired)),
	)

	if owner == nil {
		var err error
		owner, err = p.client.GetAIGatewayConsumer(ctx, gatewayID, consumerID)
		if err != nil {
			return err
		}
	}
	if owner == nil {
		return fmt.Errorf("AI Gateway consumer disappeared during credential planning")
	}
	if err := resources.ValidateChildOwnership("AI Gateway consumer", owner.ManagedBy, namespace); err != nil {
		return err
	}
	initialChanges := len(plan.Changes)

	currentCredentials, err := p.client.ListAIGatewayConsumerCredentials(ctx, gatewayID, consumerID)
	if err != nil {
		return fmt.Errorf(
			"failed to list AI Gateway Consumer Credentials for consumer %s: %w",
			consumerID,
			err,
		)
	}

	currentByName := indexAIGatewayConsumerCredentials(currentCredentials)
	desiredNames := make(map[string]bool)

	for _, desiredCredential := range desired {
		current, exists := currentByName[desiredCredential.Name]
		desiredNames[desiredCredential.Name] = true

		if !exists {
			p.planAIGatewayConsumerCredentialCreate(
				namespace,
				gatewayRef,
				gatewayID,
				consumerRef,
				consumerName,
				consumerID,
				desiredCredential,
				nil,
				plan,
			)
			continue
		}

		credentialID := resources.AIGatewayConsumerCredentialID(current.AIGatewayConsumerCredential)
		if credential := p.resources.GetAIGatewayConsumerCredentialByRef(desiredCredential.Ref); credential != nil {
			credential.SetKonnectID(credentialID)
		}

		needsReplace, changedFields, err := shouldReplaceAIGatewayConsumerCredential(current, desiredCredential)
		if err != nil {
			return err
		}
		if !needsReplace {
			if drift, exists := changedFields[FieldManagedBy]; exists {
				before, _ := json.Marshal(drift.Old)
				after, _ := json.Marshal(resources.ManagedByWithProvenance(nil, build.Version(ctx)))
				plan.AddWarning(desiredCredential.Ref, fmt.Sprintf(
					"AI Gateway consumer credential %q has managed_by drift (%s -> %s); credentials cannot be updated in place; "+
						"no replacement was planned for metadata alone; explicitly replace the credential if needed",
					desiredCredential.Name,
					before,
					after,
				))
			}
			continue
		}

		deleteChangeID := p.planAIGatewayConsumerCredentialDelete(
			namespace,
			gatewayRef,
			gatewayID,
			consumerRef,
			consumerID,
			credentialID,
			desiredCredential.Ref,
			resources.AIGatewayConsumerCredentialName(current.AIGatewayConsumerCredential),
			changedFields,
			plan,
		)
		p.planAIGatewayConsumerCredentialCreate(
			namespace,
			gatewayRef,
			gatewayID,
			consumerRef,
			consumerName,
			consumerID,
			desiredCredential,
			[]string{deleteChangeID},
			plan,
		)
	}

	if plan.Metadata.Mode == PlanModeSync {
		for _, current := range currentCredentials {
			credentialID := resources.AIGatewayConsumerCredentialID(current.AIGatewayConsumerCredential)
			credentialName := resources.AIGatewayConsumerCredentialName(current.AIGatewayConsumerCredential)
			if desiredNames[credentialName] {
				continue
			}
			resourceRef := credentialName
			if resourceRef == "" {
				resourceRef = credentialID
			}
			isProtected := labels.IsProtectedResource(current.NormalizedLabels)
			if err := p.validateProtection(
				ResourceTypeAIGatewayConsumerCredential,
				resourceRef,
				isProtected,
				ActionDelete,
			); err != nil {
				return err
			}
			p.planAIGatewayConsumerCredentialDelete(
				namespace,
				gatewayRef,
				gatewayID,
				consumerRef,
				consumerID,
				credentialID,
				resourceRef,
				credentialName,
				nil,
				plan,
			)
		}
	}

	if len(plan.Changes) > initialChanges && resources.IsChildProtected(owner.ManagedBy) {
		return fmt.Errorf("AI Gateway consumer is protected; credential writes are not allowed")
	}

	return nil
}

func (p *Planner) planAIGatewayConsumerCredentialCreatesForNewConsumer(
	namespace string,
	gatewayRef string,
	gatewayID string,
	consumerRef string,
	consumerName string,
	consumerCreateID string,
	credentials []resources.AIGatewayConsumerCredentialResource,
	plan *Plan,
) {
	if len(credentials) == 0 {
		return
	}
	var dependsOn []string
	if consumerCreateID != "" {
		dependsOn = []string{consumerCreateID}
	}
	for _, credential := range credentials {
		p.planAIGatewayConsumerCredentialCreate(
			namespace,
			gatewayRef,
			gatewayID,
			consumerRef,
			consumerName,
			"",
			credential,
			dependsOn,
			plan,
		)
	}
}

func (p *Planner) planAIGatewayConsumerCredentialCreate(
	namespace string,
	gatewayRef string,
	gatewayID string,
	consumerRef string,
	consumerName string,
	consumerID string,
	credential resources.AIGatewayConsumerCredentialResource,
	dependsOn []string,
	plan *Plan,
) {
	fields, err := credential.MutablePayloadMap()
	if err != nil {
		plan.AddWarning(
			credential.GetRef(),
			fmt.Sprintf("failed to build AI Gateway Consumer Credential create payload: %s", err),
		)
		return
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypeAIGatewayConsumerCredential, credential.Ref),
		ResourceType: ResourceTypeAIGatewayConsumerCredential,
		ResourceRef:  credential.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		Namespace:    namespace,
		DependsOn:    dependsOn,
		Parent:       &ParentInfo{Ref: consumerRef, ID: consumerID},
		References: map[string]ReferenceInfo{
			FieldAIGatewayID: {
				Ref: gatewayRef,
				ID:  gatewayID,
				LookupFields: map[string]string{
					FieldName: gatewayRef,
				},
			},
			FieldAIGatewayConsumerID: {
				Ref: consumerRef,
				ID:  consumerID,
				LookupFields: map[string]string{
					FieldName: consumerName,
				},
			},
		},
	}

	plan.AddChange(change)
}

func (p *Planner) planAIGatewayConsumerCredentialDelete(
	namespace string,
	gatewayRef string,
	gatewayID string,
	consumerRef string,
	consumerID string,
	credentialID string,
	resourceRef string,
	credentialName string,
	changedFields map[string]FieldChange,
	plan *Plan,
) string {
	change := PlannedChange{
		ID:            p.nextChangeID(ActionDelete, ResourceTypeAIGatewayConsumerCredential, resourceRef),
		ResourceType:  ResourceTypeAIGatewayConsumerCredential,
		ResourceRef:   resourceRef,
		ResourceID:    credentialID,
		Action:        ActionDelete,
		ChangedFields: changedFields,
		Namespace:     namespace,
		Fields: map[string]any{
			FieldName: credentialName,
		},
		Parent: &ParentInfo{Ref: consumerRef, ID: consumerID},
		References: map[string]ReferenceInfo{
			FieldAIGatewayID: {
				Ref: gatewayRef,
				ID:  gatewayID,
			},
			FieldAIGatewayConsumerID: {
				Ref: consumerRef,
				ID:  consumerID,
			},
		},
	}
	plan.AddChange(change)
	return change.ID
}

func shouldReplaceAIGatewayConsumerCredential(
	current state.AIGatewayConsumerCredential,
	desired resources.AIGatewayConsumerCredentialResource,
) (bool, map[string]FieldChange, error) {
	currentPayload, err := resources.AIGatewayConsumerCredentialMutablePayloadMap(
		current.AIGatewayConsumerCredential,
	)
	if err != nil {
		return false, nil, fmt.Errorf("failed to normalize current AI Gateway Consumer Credential: %w", err)
	}
	desiredPayload, err := desired.MutablePayloadMap()
	if err != nil {
		return false, nil, fmt.Errorf(
			"failed to normalize desired AI Gateway Consumer Credential %q: %w",
			desired.Ref,
			err,
		)
	}
	delete(desiredPayload, FieldAPIKey)
	desiredPayload[FieldManagedBy] = resources.ManagedByWithProvenance(nil, "")

	currentCompare, desiredCompare := normalizeAIGatewayPayloadsForComparison(currentPayload, desiredPayload)
	changedFields := diffAIGatewayPayloads(currentPayload, desiredPayload, currentCompare, desiredCompare)
	if len(changedFields) == 0 {
		return false, nil, nil
	}
	if len(changedFields) == 1 {
		if _, metadataOnly := changedFields[FieldManagedBy]; metadataOnly {
			return false, changedFields, nil
		}
	}
	return true, changedFields, nil
}

func indexAIGatewayConsumerCredentials(
	credentials []state.AIGatewayConsumerCredential,
) map[string]state.AIGatewayConsumerCredential {
	byName := make(map[string]state.AIGatewayConsumerCredential)
	for _, credential := range credentials {
		if name := resources.AIGatewayConsumerCredentialName(credential.AIGatewayConsumerCredential); name != "" {
			byName[name] = credential
		}
	}
	return byName
}
