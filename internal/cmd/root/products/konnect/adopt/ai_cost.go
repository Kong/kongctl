package adopt

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	o "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/build"
	cmdpkg "github.com/kong/kongctl/internal/cmd"
	adoptCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/adopt/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/spf13/cobra"
)

// API payload keys that kongctl reads during AI Cost Management adoption.
const (
	aiCostActionsKey     = "actions"
	aiCostRecipientsKey  = "recipients"
	aiCostThresholdsKey  = "thresholds"
	aiCostChannelsKey    = "channels"
	aiCostSubjectKey     = "subject"
	aiCostTeamManagerKey = "team_manager"
	aiCostAdoptPageSize  = 100
)

// Read-only response fields. Anything else that kongctl cannot write blocks
// adoption, because the ownership update is a full replacement.
var aiCostReadOnlyFields = map[string]bool{
	"id": true, "created_at": true, "updated_at": true, "created_by": true, "enforcement": true, "budget": true,
}

// Channel types that the declarative notification_channels resource manages.
var aiCostDeclarativeChannelTypes = []string{"email", "slack"}

// aiCostAdoptionAPI is the subset of state.AICostAPI used by adoption.
type aiCostAdoptionAPI interface {
	List(context.Context, resources.ResourceType, int64) ([]state.AICostObject, error)
	Get(context.Context, resources.ResourceType, string) (state.AICostObject, error)
	Write(context.Context, resources.ResourceType, string, map[string]any) (state.AICostObject, error)
}

type aiCostAdoptCommand struct {
	use, short, long, example string
	aliases                   []string
	kind                      resources.ResourceType
}

// NewAICostCmd builds `adopt ai cost-management ...`.
func NewAICostCmd(verb verbs.VerbValue, addFlags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error,
) *cobra.Command {
	ai := &cobra.Command{Use: "ai", Short: "Adopt existing Konnect AI resources into namespace management"}
	cost := &cobra.Command{
		Use:   "cost-management",
		Short: "Adopt existing AI Cost Management resources into namespace management",
	}
	cmdpkg.ConfigureRequiresSubcommand(ai)
	cmdpkg.ConfigureRequiresSubcommand(cost)
	ai.AddCommand(cost)
	for _, spec := range []aiCostAdoptCommand{
		{
			use:     "budget <name|id>",
			aliases: []string{"budgets"},
			short:   "Adopt an AI Cost Management budget and its notification rule",
			long: "Adopt an existing budget into a namespace by writing kongctl ownership to its managed_by " +
				"metadata. A limit budget's notification rule is adopted with it. Both ownership records " +
				"are validated before either write, and all other settings are preserved. If the rule write " +
				"fails after the budget is adopted, rerun the same command to finish.",
			example: "  kongctl adopt ai cost-management budget 'Monthly AI spend' --namespace finance\n" +
				"  kongctl adopt ai cost-management budget 22cd8a0b-72e7-4212-9099-0764f8e9c5ac " +
				"--namespace finance --ref monthly",
			kind: resources.ResourceTypeAICostBudget,
		},
		{
			use:     "notification-channel <name|id>",
			aliases: []string{"notification-channels", "channel", "channels"},
			short:   "Adopt an AI Cost Management notification channel",
			long: "Adopt an existing email or Slack notification channel into a namespace by writing kongctl " +
				"ownership to its managed_by metadata. All other settings are preserved, and the stored " +
				"Slack webhook URL is retained without being read or rewritten.",
			example: "  kongctl adopt ai cost-management notification-channel 'Cost alerts' --namespace finance " +
				"--ref alerts",
			kind: resources.ResourceTypeAICostChannel,
		},
	} {
		cost.AddCommand(newAICostAdoptCmd(verb, addFlags, preRun, spec))
	}
	return ai
}

func newAICostAdoptCmd(verb verbs.VerbValue, addFlags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error, spec aiCostAdoptCommand,
) *cobra.Command {
	command := &cobra.Command{
		Use: spec.use, Aliases: spec.aliases, Short: spec.short, Long: spec.long, Example: spec.example,
		Args: cobra.ExactArgs(1), PreRunE: preRun,
	}
	command.Flags().String("ref", "",
		"Declarative ref to persist (default: the existing kongctl ref, otherwise the resource ID)")
	adoptCommon.AddDeclarativeRootExportFlag(command)
	if addFlags != nil {
		addFlags(verb, command)
	}
	command.RunE = func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(args[0]) == "" {
			return fmt.Errorf("resource identifier cannot be empty")
		}
		ref, err := cmd.Flags().GetString("ref")
		if err != nil {
			return err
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
		results, err := adoptAICost(adoptCommon.EnsureContext(setup.Helper.GetContext()), api, spec.kind,
			args[0], ref, setup.AdoptFlags.Namespace, setup.AdoptFlags.OverwriteNamespace)
		return errors.Join(err, printChildAdoptions(setup, results))
	}
	return command
}

// aiCostAdoption is one validated, not-yet-written ownership change.
type aiCostAdoption struct {
	kind          resources.ResourceType
	id, name, ref string
	writeID       string
	exportKey     string
	observed      state.AICostObject
	payload       map[string]any
	before, after map[string]string
	write         bool
}

func (a aiCostAdoption) result(namespace string) *adoptCommon.AdoptResult {
	return &adoptCommon.AdoptResult{ResourceType: string(a.kind), ID: a.id, Name: a.name, Namespace: namespace}
}

func adoptAICost(ctx context.Context, api aiCostAdoptionAPI, kind resources.ResourceType,
	identifier, ref, namespace string, overwrite bool,
) ([]*adoptCommon.AdoptResult, error) {
	values, err := api.List(ctx, kind, aiCostAdoptPageSize)
	if err != nil {
		return nil, err
	}
	selected, err := selectAICost(values, kind, identifier)
	if err != nil {
		return nil, err
	}
	current, err := api.Get(ctx, kind, selected.GetID())
	if err != nil {
		return nil, err
	}
	if current == nil || current.GetID() != selected.GetID() {
		return nil, fmt.Errorf("%s %s no longer exists", kind, selected.GetID())
	}
	ref = cmp.Or(ref, aiCostExistingRef(current), current.GetID())
	if err := resources.ValidateRef(ref); err != nil {
		return nil, fmt.Errorf("cannot use ref %q: %w", ref, err)
	}
	for _, value := range values {
		if value.GetID() != current.GetID() && resources.AICostMatch(value.GetManagedBy(), namespace, ref) {
			return nil, fmt.Errorf("another %s (%s) already has namespace %q and ref %q; choose another --ref",
				kind, value.GetID(), namespace, ref)
		}
	}
	version := build.Version(ctx)
	root, err := prepareAICostAdoption(kind, current, current.GetID(), current.GetName(), ref, namespace,
		overwrite, version)
	if err != nil {
		return nil, fmt.Errorf("cannot adopt %s %q (%s): %w", kind, current.GetName(), current.GetID(), err)
	}
	adoptions := []aiCostAdoption{root}
	if kind == resources.ResourceTypeAICostBudget && resources.AICostRuleApplies(current[planner.FieldAICostEffect]) {
		rule, err := api.Get(ctx, resources.ResourceTypeAICostRule, current.GetID())
		if err != nil {
			return nil, err
		}
		if rule != nil {
			prepared, err := prepareAICostAdoption(resources.ResourceTypeAICostRule, rule, current.GetID(),
				current.GetName(), resources.NormalizeResourceRef(ref), namespace, overwrite, version)
			if err != nil {
				return nil, fmt.Errorf("cannot adopt the notification rule of budget %q (%s): %w",
					current.GetName(), current.GetID(), err)
			}
			adoptions = append(adoptions, prepared)
		}
	}
	if err := prepareAICostExport(ctx, adoptions, namespace); err != nil {
		return nil, err
	}
	return writeAICostAdoptions(ctx, api, adoptions, namespace)
}

// prepareAICostExport stages --declarative-output declarations before any
// write. A co-adopted rule shares its budget's ID, so it uses its own key and
// references the budget declared in the same file.
func prepareAICostExport(ctx context.Context, adoptions []aiCostAdoption, namespace string) error {
	if adoptCommon.AdoptionExportFromContext(ctx) == nil {
		return nil
	}
	for i := range adoptions {
		adoption := &adoptions[i]
		ref, parent := adoption.ref, adoptCommon.AdoptionParent{}
		if adoption.kind == resources.ResourceTypeAICostRule {
			budget := adoptions[0]
			adoption.exportKey = adoption.id + "/" + string(adoption.kind)
			ref = resources.AICostRuleRef(budget.ref)
			parent = adoptCommon.AdoptionParent{Kind: budget.kind, ID: budget.id, Ref: budget.ref}
		}
		// Export the declarative shape: the rule's single action is declared
		// through thresholds and channels, and the Slack webhook is omitted.
		fields := resources.AICostWriteFields(adoption.kind, adoption.observed)
		if err := adoptCommon.PrepareDeclarativeChild(ctx, adoption.kind, adoption.exportKey, ref, namespace,
			resources.IsChildProtected(adoption.after), fields, parent); err != nil {
			return fmt.Errorf("cannot export %s %q (%s): %w", adoption.kind, adoption.name, adoption.id, err)
		}
	}
	return nil
}

func aiCostExistingRef(current state.AICostObject) string {
	metadata := current.GetManagedBy()
	if metadata[resources.ManagedByToolKey] != resources.ManagedByTool {
		return ""
	}
	return metadata[resources.ManagedByRefKey]
}

func selectAICost(values []state.AICostObject, kind resources.ResourceType,
	identifier string,
) (state.AICostObject, error) {
	var matches []state.AICostObject
	for _, value := range values {
		if value.GetID() == identifier || value.GetName() == identifier {
			matches = append(matches, value)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no %s matches %q", kind, identifier)
	case 1:
		if matches[0].GetID() == "" {
			return nil, fmt.Errorf("%s %q has no ID", kind, identifier)
		}
		return matches[0], nil
	}
	for _, match := range matches {
		if match.GetID() == identifier {
			return match, nil
		}
	}
	return nil, fmt.Errorf("%d %s resources are named %q; adopt one by ID", len(matches), kind, identifier)
}

// prepareAICostAdoption validates ownership and round-tripping and builds the
// full replacement payload without writing anything.
func prepareAICostAdoption(kind resources.ResourceType, observed state.AICostObject, id, name, ref,
	namespace string, overwrite bool, version string,
) (aiCostAdoption, error) {
	current := observed.GetManagedBy()
	// Retrying an interrupted adoption into the same namespace and ref is not a transfer.
	if current[resources.ChildNamespaceKey] == namespace &&
		(kind == resources.ResourceTypeAICostRule || current[resources.ManagedByRefKey] == ref) {
		overwrite = true
	}
	metadata, err := adoptionManagedBy(current, namespace, overwrite, version)
	if err != nil {
		return aiCostAdoption{}, err
	}
	if kind != resources.ResourceTypeAICostRule {
		metadata[resources.ManagedByRefKey] = ref
	}
	if err := resources.ValidateChildManagedBy(metadata, false); err != nil {
		return aiCostAdoption{}, err
	}
	payload, err := aiCostAdoptionPayload(kind, observed, ref)
	if err != nil {
		return aiCostAdoption{}, err
	}
	adoption := aiCostAdoption{
		kind: kind, id: id, name: name, ref: ref, writeID: id, exportKey: id, observed: observed, payload: payload,
		before: current, after: metadata,
		write: !maps.Equal(withoutManagedByVersion(current), withoutManagedByVersion(metadata)),
	}
	if !adoption.write {
		adoption.after = current
	}
	payload[planner.FieldManagedBy] = maps.Clone(adoption.after)
	if err := mapChildAdoptionRequest(payload, aiCostRequestTarget(kind)); err != nil {
		return aiCostAdoption{}, err
	}
	return adoption, nil
}

func withoutManagedByVersion(metadata map[string]string) map[string]string {
	result := maps.Clone(metadata)
	delete(result, resources.ManagedByVersionKey)
	return result
}

func aiCostRequestTarget(kind resources.ResourceType) any {
	//exhaustive:ignore
	switch kind {
	case resources.ResourceTypeAICostBudget:
		return &o.UpsertCostBudgetRequestBody{}
	case resources.ResourceTypeAICostChannel:
		return &o.UpsertCostNotificationChannelRequestBody{}
	}
	return &o.UpsertCostNotificationRuleRequestBody{}
}

// aiCostAdoptionPayload builds the replacement from observed writable fields
// and proves the declarative resource can represent the same configuration.
func aiCostAdoptionPayload(kind resources.ResourceType, observed state.AICostObject,
	ref string,
) (map[string]any, error) {
	if channelType, _ := observed[planner.FieldType].(string); kind == resources.ResourceTypeAICostChannel &&
		!slices.Contains(aiCostDeclarativeChannelTypes, channelType) {
		return nil, fmt.Errorf("kongctl cannot manage %q notification channels declaratively yet", channelType)
	}
	for key, value := range observed {
		if value == nil || aiCostReadOnlyFields[key] || resources.AICostWriteField(kind, key) {
			continue
		}
		// The service computes this count from the budget's active and scheduled overrides.
		if kind == resources.ResourceTypeAICostBudget && key == "live_override_count" {
			continue
		}
		if kind == resources.ResourceTypeAICostRule && (key == aiCostActionsKey || key == aiCostRecipientsKey) {
			continue
		}
		return nil, fmt.Errorf("kongctl cannot manage field %q declaratively", key)
	}
	fields := resources.AICostWriteFields(kind, observed)
	delete(fields, planner.FieldManagedBy)
	var declaration interface{ Validate() error }
	var config any
	//exhaustive:ignore
	switch kind {
	case resources.ResourceTypeAICostBudget:
		budget := &resources.AICostBudget{Ref: ref}
		declaration, config = budget, &budget.AICostBudgetConfig
	case resources.ResourceTypeAICostChannel:
		channel := &resources.AICostChannel{Ref: ref}
		declaration, config = channel, &channel.AICostChannelConfig
	case resources.ResourceTypeAICostRule:
		if err := validateAICostRuleRoundTrip(observed); err != nil {
			return nil, err
		}
		rule := &resources.AICostRule{Budget: ref}
		declaration, config = rule, &rule.AICostRuleConfig
	default:
		return nil, fmt.Errorf("unsupported AI Cost Management resource %q", kind)
	}
	if err := mapChildAdoptionRequest(fields, config); err != nil {
		return nil, fmt.Errorf("kongctl cannot represent the existing configuration: %w", err)
	}
	if err := declaration.Validate(); err != nil {
		return nil, fmt.Errorf("existing configuration is not valid declarative configuration: %w", err)
	}
	if kind == resources.ResourceTypeAICostRule {
		// Preserve the rule's actions, including recipients, exactly as stored.
		if actions, ok := observed[aiCostActionsKey]; ok && actions != nil {
			delete(fields, aiCostThresholdsKey)
			delete(fields, aiCostChannelsKey)
			fields[aiCostActionsKey] = actions
		} else if recipients, ok := observed[aiCostRecipientsKey]; ok && recipients != nil {
			fields[aiCostRecipientsKey] = recipients
		}
	}
	return fields, nil
}

// Declarative rules describe one action without recipients. Refuse rules that
// a later plan would rewrite or that a manifest could not reproduce.
func validateAICostRuleRoundTrip(rule state.AICostObject) error {
	if !aiCostRecipientsOff(rule[aiCostRecipientsKey]) {
		return fmt.Errorf("kongctl cannot manage notification rule recipients declaratively yet")
	}
	actions, _ := rule[aiCostActionsKey].([]any)
	if len(actions) > 1 {
		return fmt.Errorf("kongctl cannot manage notification rules with %d actions declaratively yet", len(actions))
	}
	if len(actions) == 0 {
		return nil
	}
	action, _ := actions[0].(map[string]any)
	if !aiCostRecipientsOff(action[aiCostRecipientsKey]) {
		return fmt.Errorf("kongctl cannot manage notification rule recipients declaratively yet")
	}
	for _, key := range []string{aiCostThresholdsKey, aiCostChannelsKey} {
		if !aiCostEquivalentList(action[key], rule[key]) {
			return fmt.Errorf("notification rule action %s differ from the rule's %s", key, key)
		}
	}
	for key := range action {
		if key != aiCostThresholdsKey && key != aiCostChannelsKey && key != aiCostRecipientsKey {
			return fmt.Errorf("kongctl cannot manage notification rule action field %q declaratively", key)
		}
	}
	return nil
}

func aiCostRecipientsOff(value any) bool {
	if value == nil {
		return true
	}
	recipients, ok := value.(map[string]any)
	if !ok {
		return false
	}
	for key, setting := range recipients {
		switch key {
		case aiCostSubjectKey:
			if setting != nil && setting != false {
				return false
			}
		case aiCostTeamManagerKey:
			if setting != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func aiCostEquivalentList(left, right any) bool {
	normalize := func(value any) []string {
		list, _ := value.([]any)
		result := make([]string, 0, len(list))
		for _, item := range list {
			data, _ := json.Marshal(item)
			result = append(result, string(data))
		}
		slices.Sort(result)
		return result
	}
	return slices.Equal(normalize(left), normalize(right))
}

// aiCostSnapshot is the state that adoption must not change.
func aiCostSnapshot(kind resources.ResourceType, value state.AICostObject) map[string]any {
	snapshot := resources.AICostWriteFields(kind, value)
	if kind == resources.ResourceTypeAICostRule {
		snapshot[aiCostActionsKey] = value[aiCostActionsKey]
		snapshot[aiCostRecipientsKey] = value[aiCostRecipientsKey]
	}
	return snapshot
}

func writeAICostAdoptions(ctx context.Context, api aiCostAdoptionAPI, adoptions []aiCostAdoption,
	namespace string,
) ([]*adoptCommon.AdoptResult, error) {
	results := make([]*adoptCommon.AdoptResult, 0, len(adoptions))
	for _, adoption := range adoptions {
		if result, dryRun := adoptCommon.PreviewAdoption(ctx, string(adoption.kind), adoption.id, adoption.name,
			namespace, nil, resources.SchemaFieldManagedBy, adoption.before, adoption.after); dryRun {
			results = append(results, result)
			if _, err := adoptCommon.FinishAdoptionKey(ctx, adoption.exportKey, result); err != nil {
				return results, err
			}
			continue
		}
		if attempted, err := writeAICostAdoption(ctx, api, adoption); err != nil {
			outcome := "was not changed"
			if attempted {
				outcome = "may have been adopted; inspect it before retrying"
			}
			if len(results) == 0 {
				return nil, fmt.Errorf("cannot adopt %s %q (%s); it %s: %w",
					adoption.kind, adoption.name, adoption.id, outcome, err)
			}
			adopted := results[len(results)-1]
			return results, fmt.Errorf("%s %q (%s) was adopted into namespace %q, but adopting its %s failed "+
				"(it %s); rerun the same command to finish: %w",
				adopted.ResourceType, adopted.Name, adopted.ID, namespace, adoption.kind, outcome, err)
		}
		result := adoption.result(namespace)
		results = append(results, result)
		if _, err := adoptCommon.FinishAdoptionKey(ctx, adoption.exportKey, result); err != nil {
			return results, err
		}
	}
	return results, nil
}

// writeAICostAdoption reports whether the replacement was attempted, so
// callers do not claim an unchanged resource when the PUT may have applied.
func writeAICostAdoption(ctx context.Context, api aiCostAdoptionAPI, adoption aiCostAdoption) (bool, error) {
	fresh, err := api.Get(ctx, adoption.kind, adoption.writeID)
	if err != nil {
		return false, err
	}
	if fresh == nil {
		return false, fmt.Errorf("%s no longer exists", adoption.kind)
	}
	expected := aiCostSnapshot(adoption.kind, adoption.observed)
	if !reflect.DeepEqual(aiCostSnapshot(adoption.kind, fresh), expected) {
		return false, fmt.Errorf("%s changed after adoption validation; retry adoption", adoption.kind)
	}
	// Replacements re-evaluate alert thresholds; never write unchanged ownership.
	if !adoption.write {
		return false, nil
	}
	return true, replaceAICostOwnership(ctx, api, adoption, expected)
}

func replaceAICostOwnership(ctx context.Context, api aiCostAdoptionAPI, adoption aiCostAdoption,
	expected map[string]any,
) error {
	updated, err := api.Write(state.WithAdoptionMetadata(ctx), adoption.kind, adoption.writeID,
		maps.Clone(adoption.payload))
	if err != nil {
		return err
	}
	if updated == nil || !maps.Equal(updated.GetManagedBy(), adoption.after) {
		return fmt.Errorf("%s did not retain kongctl ownership metadata", adoption.kind)
	}
	if adoption.kind != resources.ResourceTypeAICostRule && updated.GetID() != adoption.id {
		return fmt.Errorf("%s adoption returned a different ID", adoption.kind)
	}
	retained := aiCostSnapshot(adoption.kind, updated)
	delete(retained, planner.FieldManagedBy)
	delete(expected, planner.FieldManagedBy)
	if !reflect.DeepEqual(retained, expected) {
		return fmt.Errorf("%s settings changed during adoption; inspect the resource", adoption.kind)
	}
	return nil
}
