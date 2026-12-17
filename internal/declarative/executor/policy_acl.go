package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"

	"github.com/kong/kongctl/internal/build"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/util"
)

type policyACLExecutor struct{ api *state.PolicyACLAPI }

func (e *Executor) registerPolicyACLExecutor() {
	a := &policyACLExecutor{}
	if e.client != nil {
		a.api = e.client.PolicyACLs
	}
	e.registerResourceExecutor(resourceExecutor{contract: a, create: a.write, update: a.write, remove: a.remove})
}

func (*policyACLExecutor) ResourceType() string { return planner.ResourceTypePolicyACL }

func (a *policyACLExecutor) ValidatePayload(_ context.Context, change planner.PlannedChange) error {
	if err := resources.ValidateRef(change.ResourceRef); err != nil {
		return err
	}
	switch change.Action {
	case planner.ActionDelete, planner.ActionUpdate:
		if !util.IsValidUUID(change.ResourceID) {
			return fmt.Errorf("policy ACL update or delete requires a UUID")
		}
		if change.Action == planner.ActionDelete {
			return nil
		}
	case planner.ActionCreate:
		if change.ResourceID != "" {
			return fmt.Errorf("policy ACL create cannot select an existing ID")
		}
	case planner.ActionExternalTool:
		return fmt.Errorf("unsupported policy ACL action %q", change.Action)
	default:
		return fmt.Errorf("invalid policy ACL action")
	}
	// Validate the full replacement before mapping into the SDK union, which
	// otherwise silently drops fields from the wrong branch.
	data, err := json.Marshal(change.Fields)
	if err != nil {
		return err
	}
	if err := resources.ValidatePolicyACLInput(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var body struct {
		resources.PolicyACLConfig
		ManagedBy map[string]string `json:"managed_by"`
	}
	if err := decoder.Decode(&body); err != nil {
		return fmt.Errorf("invalid policy ACL payload: %w", err)
	}
	if !resources.PolicyACLMatch(body.ManagedBy, change.Namespace, change.ResourceRef) {
		return fmt.Errorf("policy ACL requires matching kongctl ownership metadata")
	}
	if err := validateChildPayloadOwnership(a.ResourceType(), body.ManagedBy, change.Namespace); err != nil {
		return err
	}
	return body.Validate()
}

func (a *policyACLExecutor) current(ctx context.Context, change *planner.PlannedChange) (*state.PolicyACL, error) {
	current, err := a.api.Get(ctx, change.ResourceID)
	if err != nil || current == nil {
		return current, err
	}
	if !resources.PolicyACLMatch(current.ManagedBy, change.Namespace, change.ResourceRef) {
		return nil, fmt.Errorf("policy ACL ownership changed; regenerate the plan")
	}
	if err := resources.ValidateChildOwnership(a.ResourceType(), current.ManagedBy, change.Namespace); err != nil {
		return nil, err
	}
	if err := validateChildPlannedProtection(a.ResourceType(), current.ManagedBy, change); err != nil {
		return nil, err
	}
	return current, nil
}

func (a *policyACLExecutor) write(ctx context.Context, change *planner.PlannedChange) (string, error) {
	if err := a.ValidatePayload(ctx, *change); err != nil {
		return "", err
	}
	if err := validateResolvedRequest(ctx, change.Fields); err != nil {
		return "", err
	}
	metadata, err := resources.PrepareManagedBy(
		resources.ResourceTypePolicyACL,
		childPayloadManagedBy(change.Fields),
		build.Version(ctx),
	)
	if err != nil {
		return "", err
	}
	if change.Action == planner.ActionCreate {
		rows, err := a.api.List(ctx, 100, nil)
		if err != nil {
			return "", err
		}
		for _, row := range rows {
			if resources.PolicyACLMatch(row.ManagedBy, change.Namespace, change.ResourceRef) {
				return "", fmt.Errorf("policy ACL %q already exists; regenerate the plan", change.ResourceRef)
			}
		}
	} else {
		current, err := a.current(ctx, change)
		if err != nil {
			return "", err
		}
		if current == nil {
			return "", fmt.Errorf("policy ACL disappeared after planning")
		}
		if resources.IsChildProtected(current.ManagedBy) {
			before, err := current.PayloadMap()
			if err != nil {
				return "", err
			}
			after := maps.Clone(change.Fields)
			delete(after, planner.FieldManagedBy)
			if !childUnprotectOnly(change, current.ManagedBy, metadata) || !reflect.DeepEqual(before, after) {
				return "", fmt.Errorf("policy ACL is protected; unprotect in a separate update")
			}
		}
	}
	result, err := a.api.Write(ctx, change.ResourceID, change.Fields)
	if err != nil {
		return "", err
	}
	if change.ResourceID != "" && result.ID != change.ResourceID {
		return "", fmt.Errorf("policy ACL response ID mismatch")
	}
	if !maps.Equal(result.ManagedBy, metadata) {
		return "", fmt.Errorf("policy ACL %s did not retain kongctl ownership", result.ID)
	}
	return result.ID, nil
}

func (a *policyACLExecutor) remove(ctx context.Context, change *planner.PlannedChange) error {
	if err := a.ValidatePayload(ctx, *change); err != nil {
		return err
	}
	current, err := a.current(ctx, change)
	if err != nil || current == nil {
		return err
	}
	if resources.IsChildProtected(current.ManagedBy) {
		return fmt.Errorf("policy ACL %q is protected", change.ResourceRef)
	}
	return a.api.Delete(ctx, change.ResourceID)
}
