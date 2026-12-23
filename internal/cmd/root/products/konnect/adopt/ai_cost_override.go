package adopt

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"reflect"

	"github.com/kong/kongctl/internal/build"
	adoptCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/adopt/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/util"
	"github.com/spf13/cobra"
)

type overrideAdoptionAPI interface {
	GetBudgetOverride(context.Context, string, string) (state.AICostObject, error)
	ListBudgetOverrides(context.Context, string, int64) ([]state.AICostObject, error)
	PatchBudgetOverrideOwnership(
		context.Context,
		string,
		string,
		string,
		map[string]*string,
	) (state.AICostObject, error)
}

func newAICostOverrideAdoptCmd(verb verbs.VerbValue, addFlags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error,
) *cobra.Command {
	var budgetID, overrideID, ref string
	command := &cobra.Command{
		Use:     "budget-override [id]",
		Aliases: []string{"budget-overrides"},
		Short:   "Adopt an active or scheduled AI Cost Management budget override",
		Args:    cobra.MaximumNArgs(1),
		PreRunE: preRun,
	}
	command.Flags().StringVar(&budgetID, "budget-id", "", "Parent budget UUID")
	command.Flags().StringVar(&overrideID, "filter-id", "", "Override UUID (exact match)")
	command.Flags().StringVar(&ref, "ref", "", "Declarative ref (defaults to the existing kongctl ref or override ID)")
	_ = command.MarkFlagRequired("budget-id")
	adoptCommon.AddDeclarativeExportFlags(command)
	if addFlags != nil {
		addFlags(verb, command)
	}
	command.RunE = func(cmd *cobra.Command, args []string) error {
		id := overrideID
		if len(args) != 0 {
			if cmd.Flags().Changed("filter-id") {
				return fmt.Errorf("provide either an override UUID argument or --filter-id")
			}
			id = args[0]
		}
		if !util.IsValidUUID(budgetID) || !util.IsValidUUID(id) {
			return fmt.Errorf("adoption requires a budget UUID and an override UUID")
		}
		if cmd.Flags().Changed("ref") {
			if err := resources.ValidateRef(ref); err != nil {
				return fmt.Errorf("invalid --ref: %w", err)
			}
		}
		setup, cleanup, err := adoptCommon.SetupExportRun(cmd, args)
		if err != nil {
			return err
		}
		defer cleanup()
		api := state.NewAICostAPI(setup.SDK)
		if api == nil {
			return fmt.Errorf("AI Cost Management SDK unavailable")
		}
		result, err := adoptBudgetOverride(cmd.Context(), api, budgetID, id, ref,
			setup.AdoptFlags.Namespace, setup.AdoptFlags.OverwriteNamespace)
		if err != nil {
			return err
		}
		return printChildAdoptions(setup, []*adoptCommon.AdoptResult{result})
	}
	return command
}

func adoptBudgetOverride(ctx context.Context, api overrideAdoptionAPI, budgetID, id, ref, namespace string,
	overwrite bool,
) (*adoptCommon.AdoptResult, error) {
	const kind = resources.ResourceTypeAICostOverride
	current, err := api.GetBudgetOverride(ctx, budgetID, id)
	if err != nil {
		return nil, err
	}
	if current.GetID() != id {
		return nil, fmt.Errorf("override %s does not exist on budget %s", id, budgetID)
	}
	if !current.IsLiveBudgetOverride() {
		return nil, fmt.Errorf(
			"override %s is %v; only active or scheduled overrides can be adopted",
			id,
			current["state"],
		)
	}
	ref = cmp.Or(ref, aiCostExistingRef(current), id)
	if err := resources.ValidateRef(ref); err != nil {
		return nil, err
	}
	before := current.GetManagedBy()
	after, err := adoptionManagedBy(before, namespace,
		overwrite || resources.AICostMatch(before, namespace, ref), build.Version(ctx))
	if err != nil {
		return nil, err
	}
	after[resources.ManagedByRefKey] = ref
	if err := resources.ValidateChildManagedBy(after, false); err != nil {
		return nil, err
	}
	values, err := api.ListBudgetOverrides(ctx, budgetID, aiCostAdoptPageSize)
	if err != nil {
		return nil, err
	}
	for _, value := range values {
		if value.GetID() != id && resources.AICostMatch(value.GetManagedBy(), namespace, ref) {
			return nil, fmt.Errorf("override %s already uses ref %q in namespace %q on this budget",
				value.GetID(), ref, namespace)
		}
	}
	fields := resources.AICostOverrideExportFields(current)
	var config resources.AICostOverrideConfig
	if err := mapChildAdoptionRequest(fields, &config); err != nil {
		return nil, err
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if err := adoptCommon.PrepareDeclarativeChild(ctx, kind, id, ref, namespace,
		resources.IsChildProtected(after), fields, adoptCommon.AdoptionParent{
			Kind: resources.ResourceTypeAICostBudget, ID: budgetID,
		}); err != nil {
		return nil, err
	}
	changed := !maps.Equal(withoutManagedByVersion(before), withoutManagedByVersion(after))
	if !changed {
		after = before
	}
	result, dryRun := adoptCommon.PreviewAdoption(ctx, string(kind), id, id,
		namespace, nil, resources.SchemaFieldManagedBy, before, after)
	if !dryRun {
		if changed {
			if err := writeBudgetOverrideAdoption(ctx, api, budgetID, id, current, before, after); err != nil {
				return nil, err
			}
		}
		result = &adoptCommon.AdoptResult{ResourceType: string(kind), ID: id, Name: id, Namespace: namespace}
	}
	if _, err := adoptCommon.FinishAdoptionKey(ctx, id, result); err != nil {
		return nil, err
	}
	return result, nil
}

func writeBudgetOverrideAdoption(ctx context.Context, api overrideAdoptionAPI, budgetID, id string,
	current state.AICostObject, before, after map[string]string,
) error {
	fresh, err := api.GetBudgetOverride(ctx, budgetID, id)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, fresh) {
		return fmt.Errorf("override %s changed during adoption; retry adoption", id)
	}
	patch := make(map[string]*string)
	for key := range before {
		if _, ok := after[key]; !ok {
			patch[key] = nil
		}
	}
	for key, value := range after {
		if before[key] != value {
			patch[key] = &value
		}
	}
	reason, _ := current["reason"].(string)
	updated, err := api.PatchBudgetOverrideOwnership(ctx, budgetID, id, reason, patch)
	if err != nil {
		return fmt.Errorf("override %s may have been adopted; inspect it before retrying: %w", id, err)
	}
	if updated.GetID() != id || !maps.Equal(updated.GetManagedBy(), after) {
		return fmt.Errorf("override %s did not retain the expected identity and ownership", id)
	}
	return nil
}
