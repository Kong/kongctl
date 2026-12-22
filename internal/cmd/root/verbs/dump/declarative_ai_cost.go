package dump

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"github.com/kong/kongctl/internal/declarative/state"

	declexport "github.com/kong/kongctl/internal/declarative/export"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/tags"
	"golang.org/x/sync/errgroup"
	//nolint:gomodguard_v2 // YAML nodes preserve explicit !ref tags.
	yamlv3 "gopkg.in/yaml.v3"
)

func aiCostBudgetCollector() declarativeCollector {
	return rootCollector("ai.cost_management.budgets",
		func(ctx context.Context, d *declarativeDumpContext) ([]resources.AICostBudget, error) {
			return collectAICost(ctx, d, resources.ResourceTypeAICostBudget,
				func(base resources.BaseResource, config resources.AICostBudgetConfig) resources.AICostBudget {
					return resources.AICostBudget{BaseResource: base, AICostBudgetConfig: config}
				})
		}, func(rs *resources.ResourceSet) *[]resources.AICostBudget { return &rs.EnsureCostManagement().Budgets },
		// Override export needs a policy for manual exceptions and terminal approvals.
		collectAICostRules, resources.ResourceTypeAICostRule, resources.ResourceTypeAICostOverride)
}

func collectAICostRules(ctx context.Context, d *declarativeDumpContext, budgets []resources.AICostBudget) error {
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for i := range budgets {
		budget := &budgets[i]
		if !resources.AICostRuleApplies(budget.Effect) {
			continue
		}
		if groupCtx.Err() != nil {
			break
		}
		group.Go(func() error {
			rule, err := d.stateClient.Cost.Get(groupCtx, resources.ResourceTypeAICostRule, budget.GetKonnectID())
			if err != nil {
				return err
			}
			metadata := rule.GetManagedBy()
			if metadata[resources.ManagedByToolKey] != resources.ManagedByTool ||
				metadata[resources.ChildNamespaceKey] == "" {
				return nil
			}
			var config resources.AICostRuleConfig
			if err := decodeAICostConfig(resources.ResourceTypeAICostRule, rule, &config); err != nil {
				return err
			}
			budget.NotificationRule = &resources.AICostRule{
				Kongctl:          declexport.KongctlMetaFromLabels(resources.NormalizedChildOwnership(metadata)),
				AICostRuleConfig: config,
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	return ctx.Err()
}

func aiCostChannelCollector() declarativeCollector {
	return rootCollector("ai.cost_management.notification_channels",
		func(ctx context.Context, d *declarativeDumpContext) ([]resources.AICostChannel, error) {
			return collectAICost(ctx, d, resources.ResourceTypeAICostChannel,
				func(base resources.BaseResource, config resources.AICostChannelConfig) resources.AICostChannel {
					return resources.AICostChannel{BaseResource: base, AICostChannelConfig: config}
				})
		}, func(rs *resources.ResourceSet) *[]resources.AICostChannel {
			return &rs.EnsureCostManagement().NotificationChannels
		}, nil)
}

func aiCostScheduleCollector() declarativeCollector {
	return rootCollector("ai.cost_management.export_schedules",
		func(ctx context.Context, d *declarativeDumpContext) ([]resources.AICostSchedule, error) {
			return collectAICost(ctx, d, resources.ResourceTypeAICostSchedule,
				func(base resources.BaseResource, config resources.AICostScheduleConfig) resources.AICostSchedule {
					return resources.AICostSchedule{BaseResource: base, AICostScheduleConfig: config}
				})
		}, func(rs *resources.ResourceSet) *[]resources.AICostSchedule {
			return &rs.EnsureCostManagement().ExportSchedules
		}, nil)
}

func collectAICost[R, C any](ctx context.Context, d *declarativeDumpContext, kind resources.ResourceType,
	wrap func(resources.BaseResource, C) R,
) ([]R, error) {
	size := d.pageSize
	if size == 0 {
		size = 100
	}
	items, err := d.stateClient.Cost.List(ctx, kind, size)
	if err != nil {
		return nil, err
	}
	items = filterByNameOrID(
		items,
		d.filter,
		func(item state.AICostObject) (string, string) { return item.GetName(), item.GetID() },
	)
	slices.SortFunc(items, func(a, b state.AICostObject) int { return cmp.Compare(a.GetID(), b.GetID()) })
	result := make([]R, 0, len(items))
	for _, item := range items {
		metadata := item.GetManagedBy()
		ref := metadata[resources.ManagedByRefKey]
		if metadata[resources.ManagedByToolKey] != resources.ManagedByTool || ref == "" ||
			metadata[resources.ChildNamespaceKey] == "" {
			continue
		}
		var config C
		if err := decodeAICostConfig(kind, item, &config); err != nil {
			return nil, err
		}
		base := resources.BaseResource{
			Ref:     ref,
			Kongctl: declexport.KongctlMetaFromLabels(resources.NormalizedChildOwnership(metadata)),
		}
		base.SetKonnectID(item.GetID())
		result = append(result, wrap(base, config))
	}
	return result, nil
}

func decodeAICostConfig(kind resources.ResourceType, item state.AICostObject, dst any) error {
	data, err := json.Marshal(resources.AICostWriteFields(kind, item))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// Use refs for channels included in the dump so a reapply can create them with
// new IDs. Keep UUIDs for channels outside the selected collections.
func linkDumpedAICostRuleChannels(data []byte, cost *resources.AICostManagement) ([]byte, error) {
	if cost == nil || len(cost.Budgets) == 0 || len(cost.NotificationChannels) == 0 {
		return data, nil
	}
	refs := make(map[string]string, len(cost.NotificationChannels))
	for _, channel := range cost.NotificationChannels {
		refs[channel.GetKonnectID()] = channel.Ref
	}
	var document yamlv3.Node
	if err := yamlv3.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 {
		return data, nil
	}
	budgets := aiCostDumpYAMLField(document.Content[0], "ai", "cost_management", "budgets")
	changed := false
	for _, budget := range budgets.Content {
		actions := aiCostDumpYAMLField(budget, "notification_rule", "actions")
		for _, action := range actions.Content {
			channels := aiCostDumpYAMLField(action, "channels")
			for _, channel := range channels.Content {
				id := aiCostDumpYAMLField(channel, "id")
				if ref := refs[id.Value]; ref != "" {
					id.Tag = tags.TagRef
					id.Value = ref + "#id"
					changed = true
				}
			}
		}
	}
	if changed {
		return yamlv3.Marshal(&document)
	}
	return data, nil
}

func aiCostDumpYAMLField(node *yamlv3.Node, path ...string) *yamlv3.Node {
	for _, key := range path {
		var child *yamlv3.Node
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				child = node.Content[i+1]
				break
			}
		}
		if child == nil {
			return &yamlv3.Node{}
		}
		node = child
	}
	return node
}
