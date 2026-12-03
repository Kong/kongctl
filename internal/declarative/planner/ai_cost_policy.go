package planner

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
)

const FieldAICostGatewayID = "gateway_id"

// aiCostPolicyPlanner runs after the AI Gateway planner, so a declared gateway
// in its namespace has a matched identity or a planned creation to reference.
type aiCostPolicyPlanner struct {
	*BasePlanner
}

func (p *aiCostPolicyPlanner) PlannerComponent() string {
	return string(resources.ResourceTypeAICostAttributionPolicy)
}

func (p *aiCostPolicyPlanner) PlanChanges(ctx context.Context, config *Config, plan *Plan) error {
	return p.planner.planAICostAttributionPolicies(ctx, config.Namespace, plan)
}

func (p *Planner) planAICostAttributionPolicies(ctx context.Context, namespace string, plan *Plan) error {
	var desired []*resources.AICostAttributionPolicy
	if cost := p.resources.CostManagement(); cost != nil {
		for i := range cost.AttributionPlugins {
			if policy := &cost.AttributionPlugins[i]; resources.GetNamespace(policy.Kongctl) == namespace {
				desired = append(desired, policy)
			}
		}
	}
	prune := false
	if scope := p.resources.SyncScope; scope != nil && plan.Metadata.Mode == PlanModeSync {
		_, prune = scope.AICostNamespaces[resources.ResourceTypeAICostAttributionPolicy][namespace]
	}
	if len(desired) == 0 && !prune {
		return nil
	}
	observed, err := p.listAICost(ctx, resources.ResourceTypeAICostAttributionPolicy)
	if err != nil {
		return err
	}
	return p.planAICostAttributionPolicyNamespace(plan, namespace, desired, observed, prune)
}

func (p *Planner) planAICostAttributionPolicyNamespace(
	plan *Plan,
	namespace string,
	desired []*resources.AICostAttributionPolicy,
	observed []state.AICostObject,
	prune bool,
) error {
	seen := make(map[string]string)
	byRef := make(map[string]state.AICostObject)
	byGateway := make(map[string]state.AICostObject)
	for _, item := range observed {
		byGateway[item.GetID()] = item
		metadata := item.GetManagedBy()
		ref := metadata[resources.ManagedByRefKey]
		if ref != "" && resources.AICostMatch(metadata, namespace, ref) {
			byRef[ref] = item
		}
	}
	for _, policy := range desired {
		current := byRef[policy.Ref]
		delete(byRef, policy.Ref)
		gatewayID, err := p.aiCostPolicyGateway(policy, plan)
		if err != nil {
			return err
		}
		if gatewayID == "" {
			if plan.Metadata.Mode == PlanModeDelete {
				continue
			}
			return fmt.Errorf("attribution policy %q: AI Gateway %q has no resolved ID", policy.Ref, policy.AIGateway)
		}
		if other, duplicate := seen[gatewayID]; duplicate {
			return fmt.Errorf("attribution policies %q and %q declare the same AI Gateway", other, policy.Ref)
		}
		seen[gatewayID] = policy.Ref
		if current != nil && current.GetID() != gatewayID {
			return fmt.Errorf(
				"attribution policy %q is installed on another AI Gateway; declare it with a new ref to move it",
				policy.Ref,
			)
		}
		if current == nil && plan.Metadata.Mode != PlanModeDelete {
			if err := aiCostPolicyUnclaimed(policy, byGateway[gatewayID]); err != nil {
				return err
			}
		}
		if err := p.planAICostChange(plan, policy, current, gatewayID); err != nil {
			return err
		}
	}
	if !prune {
		return nil
	}
	for _, ref := range slices.Sorted(maps.Keys(byRef)) {
		if err := p.planAICostDelete(plan, resources.ResourceTypeAICostAttributionPolicy, namespace, ref, byRef[ref],
			""); err != nil {
			return err
		}
	}
	return nil
}

// A gateway's installation that this declaration doesn't own must not be
// overwritten: one made in Konnect has no kongctl ownership, and one in
// another namespace or under another ref belongs to that declaration.
func aiCostPolicyUnclaimed(policy *resources.AICostAttributionPolicy, installed state.AICostObject) error {
	if installed == nil {
		return nil
	}
	metadata := installed.GetManagedBy()
	if metadata[resources.ManagedByToolKey] != resources.ManagedByTool {
		return fmt.Errorf("AI Gateway %q already has an attribution policy outside kongctl management",
			policy.AIGateway)
	}
	return fmt.Errorf("AI Gateway %q already has an attribution policy managed as %q in namespace %q",
		policy.AIGateway, metadata[resources.ManagedByRefKey], metadata[resources.ChildNamespaceKey])
}

// aiCostPolicyGateway returns the gateway's ID, a reference to the gateway this
// plan creates, or "" when neither exists.
func (p *Planner) aiCostPolicyGateway(policy *resources.AICostAttributionPolicy, plan *Plan) (string, error) {
	ref := resources.NormalizeResourceRef(policy.AIGateway)
	target, ok := p.resources.GetResourceByRef(ref)
	gateway, isGateway := target.(*resources.AIGatewayResource)
	if !ok || !isGateway {
		return "", fmt.Errorf("attribution policy %q requires a declared AI Gateway %q", policy.Ref, ref)
	}
	if id := gateway.GetKonnectID(); id != "" {
		return id, nil
	}
	if matched, ok := p.matchedIdentities[ref]; ok {
		if observed, ok := matched.observation.(state.AIGateway); ok && observed.ID != "" {
			return observed.ID, nil
		}
	}
	for _, change := range plan.Changes {
		if change.Action == ActionCreate && change.ResourceType == ResourceTypeAIGateway &&
			change.ResourceRef == ref {
			return tags.RefPlaceholderPrefix + ref + "#id", nil
		}
	}
	return "", nil
}

// A gateway removed in the same plan goes after its policy's removal.
func orderAICostAttributionPolicyDeletes(plan *Plan) {
	policyDeletes := make(map[string]string)
	for _, change := range plan.Changes {
		if change.Action == ActionDelete && change.ResourceType == string(resources.ResourceTypeAICostAttributionPolicy) {
			policyDeletes[change.ResourceID] = change.ID
		}
	}
	for i := range plan.Changes {
		change := &plan.Changes[i]
		if change.Action != ActionDelete || change.ResourceType != ResourceTypeAIGateway {
			continue
		}
		if dependency := policyDeletes[change.ResourceID]; dependency != "" {
			change.DependsOn = append(change.DependsOn, dependency)
		}
	}
}
