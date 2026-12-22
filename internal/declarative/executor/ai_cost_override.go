package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/kong/kongctl/internal/build"
	declerrors "github.com/kong/kongctl/internal/declarative/errors"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/kong/kongctl/internal/util"
)

type budgetOverrideExecutor struct {
	api *state.AICostAPI
}

func (*budgetOverrideExecutor) ResourceType() string {
	return string(resources.ResourceTypeAICostOverride)
}

func (e *budgetOverrideExecutor) ValidatePayload(_ context.Context, change planner.PlannedChange) error {
	budgetID := overrideField(change.Fields, planner.FieldAICostBudgetID)
	if !util.IsValidUUID(budgetID) {
		_, field, deferred := tags.ParseRefPlaceholder(budgetID)
		if change.Action != planner.ActionCreate || !deferred || field != "id" {
			return fmt.Errorf("budget override requires a budget UUID")
		}
	}
	switch change.Action {
	case planner.ActionCreate:
		if change.ResourceID != "" {
			return fmt.Errorf("budget override create cannot select an existing UUID")
		}
	case planner.ActionUpdate, planner.ActionDelete:
		if !util.IsValidUUID(change.ResourceID) ||
			overrideField(change.Fields, planner.FieldAICostOverrideUpdatedAt) == "" {
			return fmt.Errorf("budget override change requires its UUID and observed update time")
		}
	case planner.ActionExternalTool:
		return fmt.Errorf("unsupported budget override action %q", change.Action)
	}
	body := overrideRequestFields(change.Fields)
	if change.Action == planner.ActionDelete {
		if len(body) != 1 || strings.TrimSpace(overrideField(body, planner.FieldAICostOverrideReason)) == "" {
			return fmt.Errorf("ending a budget override requires an audit reason")
		}
		return nil
	}
	metadata := childPayloadManagedBy(body)
	if !resources.AICostMatch(metadata, change.Namespace, change.ResourceRef) {
		return fmt.Errorf("budget override requires generated kongctl ownership metadata")
	}
	if err := validateChildPayloadOwnership(e.ResourceType(), metadata, change.Namespace); err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("invalid budget override payload: %w", err)
	}
	var payload struct {
		resources.AICostOverrideConfig
		ManagedBy map[string]string `json:"managed_by"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return fmt.Errorf("invalid budget override payload: %w", err)
	}
	if err := payload.Validate(); err != nil {
		return err
	}
	return state.ValidateBudgetOverrideRequest(body, change.Action == planner.ActionCreate)
}

func (e *budgetOverrideExecutor) write(ctx context.Context, change *planner.PlannedChange) (string, error) {
	if err := e.ValidatePayload(ctx, *change); err != nil {
		return "", err
	}
	budgetID := overrideField(change.Fields, planner.FieldAICostBudgetID)
	if !util.IsValidUUID(budgetID) {
		return "", fmt.Errorf("unresolved budget UUID for override %q", change.ResourceRef)
	}
	current, err := e.observe(ctx, budgetID, change)
	if err != nil {
		return "", err
	}
	body := overrideRequestFields(change.Fields)
	if change.Action == planner.ActionCreate {
		if current != nil {
			return "", fmt.Errorf("budget override %q already exists with UUID %s; regenerate the plan",
				change.ResourceRef, current.GetID())
		}
	} else {
		if err := e.validateUpdate(current, body, change); err != nil {
			return "", err
		}
		if _, set := body["labels"]; !set {
			body["labels"] = current["labels"]
		}
	}
	validity, _ := body["validity"].(map[string]any)
	if end, ok := validity["ends_at"].(string); ok {
		instant, err := resources.ParseAICostOverrideTime(end)
		if err != nil {
			return "", err
		}
		if !instant.After(time.Now()) {
			return "", fmt.Errorf("budget override %q passed its declared end time; regenerate the plan",
				change.ResourceRef)
		}
	}
	metadata, err := resources.PrepareManagedBy(resources.ResourceTypeAICostOverride,
		childPayloadManagedBy(body), build.Version(ctx))
	if err != nil {
		return "", err
	}
	if current != nil {
		existing := current.GetManagedBy()
		maps.Copy(existing, metadata)
		metadata = existing
	}
	body[planner.FieldManagedBy] = metadata
	if err := validateResolvedRequest(ctx, body); err != nil {
		return "", err
	}
	result, err := e.api.WriteBudgetOverride(ctx, budgetID, change.ResourceID, body)
	if err != nil {
		if change.Action == planner.ActionCreate {
			return "", fmt.Errorf("create budget override %q failed; check whether it exists before retrying: %w",
				change.ResourceRef, err)
		}
		return "", err
	}
	if !util.IsValidUUID(result.GetID()) || (change.ResourceID != "" && result.GetID() != change.ResourceID) ||
		!resources.AICostMatch(result.GetManagedBy(), change.Namespace, change.ResourceRef) {
		return "", fmt.Errorf("could not verify UUID or ownership of budget override %q; check Konnect before retrying",
			change.ResourceRef)
	}
	return result.GetID(), nil
}

func (e *budgetOverrideExecutor) validateUpdate(
	current state.AICostObject, body map[string]any, change *planner.PlannedChange,
) error {
	if !current.IsLiveBudgetOverride() {
		return fmt.Errorf("budget override %q is missing or no longer active or scheduled; regenerate the plan",
			change.ResourceRef)
	}
	if err := e.validateObserved(current, change); err != nil {
		return err
	}
	if resources.IsChildProtected(current.GetManagedBy()) &&
		!childUnprotectOnly(change, current.GetManagedBy(), childPayloadManagedBy(body)) {
		return fmt.Errorf("budget override %q is protected", change.ResourceRef)
	}
	// For unprotection, use the observed writable fields to ensure a saved
	// plan cannot combine protection removal with a configuration change.
	if resources.IsChildProtected(current.GetManagedBy()) {
		for key := range body {
			if key != planner.FieldManagedBy {
				delete(body, key)
			}
		}
		for _, key := range []string{"effect", "scope", "amount", "limit", "validity", "reason", "labels"} {
			if current[key] != nil {
				body[key] = current[key]
			}
		}
	}
	return nil
}

func (e *budgetOverrideExecutor) validateObserved(current state.AICostObject, change *planner.PlannedChange) error {
	if current.GetID() != change.ResourceID ||
		current["updated_at"] != overrideField(change.Fields, planner.FieldAICostOverrideUpdatedAt) {
		return fmt.Errorf("budget override %q changed after planning; regenerate the plan", change.ResourceRef)
	}
	return validateChildPlannedProtection(e.ResourceType(), current.GetManagedBy(), change)
}

func (e *budgetOverrideExecutor) observe(
	ctx context.Context, budgetID string, change *planner.PlannedChange,
) (state.AICostObject, error) {
	values, err := e.api.ListBudgetOverrides(ctx, budgetID, 100)
	if err != nil {
		return nil, err
	}
	var current state.AICostObject
	for _, value := range values {
		if !resources.AICostMatch(value.GetManagedBy(), change.Namespace, change.ResourceRef) {
			continue
		}
		if current != nil {
			return nil, fmt.Errorf("multiple budget overrides match %q: %s and %s",
				change.ResourceRef, current.GetID(), value.GetID())
		}
		current = value
	}
	return current, nil
}

func (e *budgetOverrideExecutor) end(ctx context.Context, change *planner.PlannedChange) error {
	if err := e.ValidatePayload(ctx, *change); err != nil {
		return err
	}
	budgetID := overrideField(change.Fields, planner.FieldAICostBudgetID)
	current, err := e.observe(ctx, budgetID, change)
	if err != nil {
		return err
	}
	if current == nil || current.GetID() != change.ResourceID {
		return fmt.Errorf("budget override %q is missing or ownership changed; regenerate the plan", change.ResourceRef)
	}
	if !current.IsLiveBudgetOverride() {
		return nil
	}
	if err := e.validateObserved(current, change); err != nil {
		return err
	}
	if resources.IsChildProtected(current.GetManagedBy()) {
		return fmt.Errorf("budget override %q is protected", change.ResourceRef)
	}
	err = e.api.EndBudgetOverride(ctx, budgetID, change.ResourceID,
		overrideField(change.Fields, planner.FieldAICostOverrideReason))
	if declerrors.ExtractStatusCodeFromError(err) == http.StatusConflict {
		value, readErr := e.observe(ctx, budgetID, change)
		if readErr == nil && value.GetID() == change.ResourceID && !value.IsLiveBudgetOverride() {
			return nil
		}
	}
	return err
}

func overrideRequestFields(fields map[string]any) map[string]any {
	body := maps.Clone(fields)
	delete(body, planner.FieldAICostBudgetID)
	delete(body, planner.FieldAICostOverrideUpdatedAt)
	return body
}

func overrideField(fields map[string]any, key string) string {
	value, _ := fields[key].(string)
	return value
}
