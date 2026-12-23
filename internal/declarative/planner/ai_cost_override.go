package planner

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
)

const (
	FieldAICostOverrideUpdatedAt = "override_updated_at"
	FieldAICostOverrideReason    = "reason"
)

func (p *Planner) planAICostOverrides(ctx context.Context, plan *Plan) error {
	cost := p.resources.CostManagement()
	if cost == nil {
		return nil
	}
	desired := make(map[string][]*resources.AICostOverride)
	for i := range cost.Overrides {
		override := &cost.Overrides[i]
		ref := override.GetParentRef().Ref
		desired[ref] = append(desired[ref], override)
	}
	scope := p.resources.SyncScope
	if scope != nil && plan.Metadata.Mode == PlanModeSync {
		for ref := range scope.ChildNamespaces[resources.ResourceTypeAICostOverride] {
			if _, ok := desired[ref]; !ok {
				desired[ref] = nil
			}
		}
	}
	seen := make(map[string]string)
	now := time.Now()
	for _, ref := range slices.Sorted(maps.Keys(desired)) {
		target, _ := p.resources.GetResourceByRef(ref)
		budget, ok := target.(*resources.AICostBudget)
		if !ok {
			return fmt.Errorf("budget overrides require a declared budget %q", ref)
		}
		budgetID := budget.GetKonnectID()
		if budgetID != "" {
			if earlier, exists := seen[budgetID]; exists {
				return fmt.Errorf("budget refs %q and %q select the same override collection", earlier, ref)
			}
			seen[budgetID] = ref
		}
		if err := p.planAICostBudgetOverrides(ctx, plan, budget, desired[ref], now); err != nil {
			return err
		}
	}
	return nil
}

func (p *Planner) planAICostBudgetOverrides(
	ctx context.Context, plan *Plan, budget *resources.AICostBudget, desired []*resources.AICostOverride, now time.Time,
) error {
	const kind = resources.ResourceTypeAICostOverride
	id := budget.GetKonnectID()
	if id == "" && plan.Metadata.Mode == PlanModeDelete {
		return nil
	}
	effect := budget.Effect
	if budget.IsExternal() {
		observed, err := p.client.Cost.Get(ctx, resources.ResourceTypeAICostBudget, id)
		if err != nil {
			return err
		}
		effect, _ = observed[FieldAICostEffect].(string)
	}
	if effect != "limit" {
		return fmt.Errorf("budget overrides require a limit budget; check %q", budget.Ref)
	}
	matches := make(map[[2]string]state.AICostObject)
	namespaces := p.resources.SyncScope.OwnedChildNamespaces(kind, budget.Ref)
	activeNamespaces := make(map[string]bool)
	for _, override := range desired {
		activeNamespaces[resources.GetNamespace(override.Kongctl)] = true
	}
	if plan.Metadata.Mode == PlanModeSync {
		for namespace := range namespaces {
			activeNamespaces[namespace] = true
		}
	}
	if id != "" {
		values, err := p.client.Cost.ListBudgetOverrides(ctx, id, 100)
		if err != nil {
			return fmt.Errorf("list overrides on budget %q: %w", budget.Ref, err)
		}
		for _, value := range values {
			metadata := value.GetManagedBy()
			namespace, ref := metadata[resources.ChildNamespaceKey], metadata[resources.ManagedByRefKey]
			if !activeNamespaces[namespace] || ref == "" || !resources.AICostMatch(metadata, namespace, ref) {
				continue
			}
			key := [2]string{namespace, ref}
			if other := matches[key]; other != nil {
				return fmt.Errorf("multiple overrides on budget %q match %q in namespace %q: %s and %s",
					budget.Ref, ref, namespace, other.GetID(), value.GetID())
			}
			matches[key] = value
		}
	}
	parentChange := budgetPlanChange(plan, budget.Ref, id)
	if id == "" {
		id = tags.RefPlaceholderPrefix + budget.Ref + "#id"
	}
	for _, override := range desired {
		key := [2]string{resources.GetNamespace(override.Kongctl), override.Ref}
		observed := matches[key]
		delete(matches, key)
		if err := p.planAICostOverride(plan, id, override, observed, parentChange, now); err != nil {
			return err
		}
	}
	if plan.Metadata.Mode != PlanModeSync {
		return nil
	}
	for _, key := range slices.SortedFunc(maps.Keys(matches), compareOverrideKeys) {
		if _, inScope := namespaces[key[0]]; !inScope {
			continue
		}
		if err := p.planEndBudgetOverride(plan, id, key[0], key[1], matches[key]); err != nil {
			return err
		}
	}
	return nil
}

func compareOverrideKeys(a, b [2]string) int {
	if order := strings.Compare(a[0], b[0]); order != 0 {
		return order
	}
	return strings.Compare(a[1], b[1])
}

func budgetPlanChange(plan *Plan, ref, id string) PlannedChange {
	for _, change := range plan.Changes {
		if change.ResourceType == string(resources.ResourceTypeAICostBudget) &&
			(change.ResourceRef == ref || (id != "" && change.ResourceID == id)) {
			return change
		}
	}
	return PlannedChange{}
}

func (p *Planner) planAICostOverride(
	plan *Plan, budgetID string, desired *resources.AICostOverride,
	current state.AICostObject, parent PlannedChange, now time.Time,
) error {
	const kind = resources.ResourceTypeAICostOverride
	namespace := resources.GetNamespace(desired.Kongctl)
	if plan.Metadata.Mode == PlanModeDelete {
		return p.planEndBudgetOverride(plan, budgetID, namespace, desired.Ref, current)
	}
	if end := desired.Validity["ends_at"]; end != nil {
		instant, err := resources.ParseAICostOverrideTime(*end)
		if err != nil {
			return err
		}
		if !instant.After(now) {
			plan.AddWarning("", fmt.Sprintf("budget override %q has passed its declared end time", desired.Ref))
			return nil
		}
	}
	if current != nil {
		desired.SetKonnectID(current.GetID())
		if !current.IsLiveBudgetOverride() {
			plan.AddWarning("", fmt.Sprintf("budget override %q is %v; a new approval requires a new ref",
				desired.Ref, current["state"]))
			return nil
		}
		if parent.Action == ActionUpdate && budgetEditMayStopOverrides(parent.ChangedFields) {
			plan.AddWarning(parent.ID, fmt.Sprintf("budget override %q will be left to end or cancel", desired.Ref))
			return nil
		}
	}
	fields, err := resources.AICostFields(desired)
	if err != nil {
		return err
	}
	fields[FieldManagedBy] = aiCostMetadata(desired)
	change := PlannedChange{
		Action: ActionCreate, ResourceType: string(kind), ResourceRef: desired.Ref,
		Namespace: namespace, Fields: fields, Protection: desired.Protected(),
	}
	if current != nil {
		change.Action = ActionUpdate
		change.ResourceID = current.GetID()
		change.ChangedFields = diffBudgetOverride(current, fields)
		if len(change.ChangedFields) == 0 {
			return nil
		}
		oldProtection := resources.IsChildProtected(current.GetManagedBy())
		if oldProtection && (desired.Protected() || len(change.ChangedFields) != 1 ||
			change.ChangedFields[FieldManagedBy].New == nil) {
			return fmt.Errorf("budget override %q is protected; remove protection in a separate apply", desired.Ref)
		}
		if oldProtection != desired.Protected() {
			change.Protection = ProtectionChange{Old: oldProtection, New: desired.Protected()}
		}
		fields[FieldAICostOverrideUpdatedAt] = current["updated_at"]
	}
	fields[FieldAICostBudgetID] = budgetID
	if parent.Action == ActionCreate || parent.Action == ActionUpdate {
		change.DependsOn = append(change.DependsOn, parent.ID)
	}
	change.ID = p.nextChangeID(change.Action, string(kind), desired.Ref)
	plan.AddChange(change)
	return nil
}

func (p *Planner) planEndBudgetOverride(
	plan *Plan, budgetID, namespace, ref string, current state.AICostObject,
) error {
	if !current.IsLiveBudgetOverride() {
		return nil
	}
	if resources.IsChildProtected(current.GetManagedBy()) {
		return fmt.Errorf("budget override %q is protected", ref)
	}
	const kind = string(resources.ResourceTypeAICostOverride)
	reason := "Ended by kongctl because the override was removed from configuration."
	if plan.Metadata.Mode == PlanModeDelete {
		reason = "Ended by kongctl in response to an explicit declarative delete."
	}
	change := PlannedChange{
		ID: p.nextChangeID(ActionDelete, kind, ref), Action: ActionDelete, ResourceType: kind,
		ResourceRef: ref, ResourceID: current.GetID(), Namespace: namespace,
		Fields: map[string]any{
			FieldAICostBudgetID:          budgetID,
			FieldAICostOverrideUpdatedAt: current["updated_at"],
			FieldAICostOverrideReason:    reason,
		},
	}
	plan.AddChange(change)
	for i := range plan.Changes {
		parent := &plan.Changes[i]
		if parent.Action == ActionDelete && parent.ResourceType == string(resources.ResourceTypeAICostBudget) &&
			parent.ResourceID == budgetID {
			parent.DependsOn = append(parent.DependsOn, change.ID)
		}
	}
	return nil
}

func diffBudgetOverride(current state.AICostObject, fields map[string]any) map[string]FieldChange {
	changes := make(map[string]FieldChange)
	for key, desired := range fields {
		observed := current[key]
		switch key {
		case FieldManagedBy:
			metadata := current.GetManagedBy()
			ownership := make(map[string]string)
			for _, field := range []string{
				resources.ManagedByToolKey, resources.ManagedByRefKey, resources.ChildNamespaceKey, resources.ChildProtectedKey,
			} {
				if value, exists := metadata[field]; exists {
					ownership[field] = value
				}
			}
			if !managedByValuesEqual(ownership, desired) {
				changes[key] = FieldChange{Old: metadata, New: desired}
			}
		case "validity":
			old, _ := observed.(map[string]any)
			next, _ := desired.(map[string]any)
			if !equalOverrideTime(old["ends_at"], next["ends_at"]) ||
				(next["starts_at"] != nil && !equalOverrideTime(old["starts_at"], next["starts_at"])) {
				changes[key] = FieldChange{Old: observed, New: desired}
			}
		case "limit", "amount":
			old, _ := observed.(map[string]any)
			next, _ := desired.(map[string]any)
			if decimalOverrideValue(old["value"]) != decimalOverrideValue(next["value"]) ||
				!equalAICostValue(old["currency"], next["currency"]) {
				changes[key] = FieldChange{Old: observed, New: desired}
			}
		default:
			if !equalAICostValue(observed, desired) {
				changes[key] = FieldChange{Old: observed, New: desired}
			}
		}
	}
	return changes
}

func decimalOverrideValue(value any) string {
	number, _ := value.(string)
	if strings.Contains(number, ".") {
		return strings.TrimRight(strings.TrimRight(number, "0"), ".")
	}
	return number
}

func equalOverrideTime(a, b any) bool {
	left, okLeft := a.(string)
	right, okRight := b.(string)
	if !okLeft || !okRight {
		return equalAICostValue(a, b)
	}
	x, errX := resources.ParseAICostOverrideTime(left)
	y, errY := resources.ParseAICostOverrideTime(right)
	return left == right || (errX == nil && errY == nil && x.Equal(y))
}
