package policies

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Kong/sdk-konnect-go/models/components"
	cmdpkg "github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	"github.com/kong/kongctl/internal/cmd/root/products"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/util"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

func NewDirectCmd(verb verbs.VerbValue) *cobra.Command {
	return NewCmd(verb, nil, func(cmd *cobra.Command, _ []string) error {
		ctx := context.WithValue(cmd.Context(), products.Product, products.ProductKonnect)
		cmd.SetContext(context.WithValue(ctx, helpers.SDKAPIFactoryKey, common.GetSDKFactoryForVerb(verb)))
		return nil
	})
}

type listOptions struct {
	name, effect, anchorType, anchorID string
	labels                             []string
}

func NewCmd(
	verb verbs.VerbValue,
	flags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error,
) *cobra.Command {
	root := &cobra.Command{Use: "policies", Short: "Inspect Konnect access policies"}
	cmdpkg.ConfigureRequiresSubcommand(root)
	cmd := &cobra.Command{
		Use: "acl", Aliases: []string{"acls"}, Short: "List organization access control lists (ACLs)",
		Example: "  kongctl list policies acls --effect deny", Args: cobra.NoArgs, PreRunE: preRun,
	}
	if verb == verbs.Get {
		cmd.Use += " [id]"
		cmd.Short = "List organization access control lists (ACLs) or get one by UUID"
		cmd.Example = `  kongctl get policies acls
  kongctl get policies acl <uuid> -o yaml
  kongctl get policies acls --display-name "Developer model access"
  kongctl get policies acls --anchor-type group --effect allow`
		cmd.Args = cobra.MaximumNArgs(1)
	}
	if flags != nil {
		flags(verb, cmd)
	}
	var opts listOptions
	f := cmd.Flags()
	f.StringVar(&opts.name, "display-name", "", "List all ACLs with this exact display name")
	f.StringVar(&opts.effect, "effect", "", "Filter definitions by effect (allow or deny)")
	f.StringVar(
		&opts.anchorType,
		"anchor-type",
		"",
		"Filter by subject type (group, user, agent, project or principal)",
	)
	f.StringVar(&opts.anchorID, "anchor-id", "", "Filter by subject UUID")
	f.StringArrayVar(&opts.labels, "label", nil, "Match an exact key=value label (repeat for multiple labels)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		for _, key := range []string{"display-name", "effect", "anchor-type", "anchor-id", "label"} {
			if f.Changed(key) {
				if len(args) > 0 {
					return fmt.Errorf("--%s is a list filter and cannot be combined with an ACL UUID", key)
				}
				if f.Lookup(key).Value.String() == "" {
					return fmt.Errorf("--%s must not be empty", key)
				}
			}
		}
		if len(args) > 0 && !util.IsValidUUID(args[0]) {
			return fmt.Errorf("ACL identifier must be a UUID. Use --display-name to list matching ACLs")
		}
		return opts.run(cmd, args)
	}
	root.AddCommand(cmd)
	return root
}

func (opts listOptions) filters() (*components.KongACLFilterParameters, map[string]string, error) {
	var filter components.KongACLFilterParameters
	if opts.name != "" {
		filter.DisplayName = &components.LegacyStringFieldFilter{Eq: &opts.name}
	}
	if opts.effect != "" {
		if opts.effect != "allow" && opts.effect != "deny" {
			return nil, nil, fmt.Errorf("--effect must be allow or deny")
		}
		filter.Effect = &components.StringFieldEqualsFilter{Eq: &opts.effect}
	}
	if opts.anchorType != "" {
		if !slices.Contains([]string{"group", "user", "agent", "project", "principal"}, opts.anchorType) {
			return nil, nil, fmt.Errorf("--anchor-type must be group, user, agent, project or principal")
		}
		filter.AnchorType = &components.AnchorType{Eq: &opts.anchorType}
	}
	if opts.anchorID != "" {
		if !util.IsValidUUID(opts.anchorID) {
			return nil, nil, fmt.Errorf("--anchor-id requires a UUID")
		}
		filter.AnchorID = &components.AnchorID{Eq: &opts.anchorID}
	}
	// The service requires filter[labels.key]. The SDK encodes a nested
	// filter[labels][key], so match labels locally after cursor pagination.
	labels := make(map[string]string)
	for _, entry := range opts.labels {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || k == "" || v == "" {
			return nil, nil, fmt.Errorf("--label requires key=value")
		}
		if _, ok := labels[k]; ok {
			return nil, nil, fmt.Errorf("duplicate --label key %q", k)
		}
		labels[k] = v
	}
	if filter.DisplayName == nil && filter.Effect == nil && filter.AnchorID == nil && filter.AnchorType == nil {
		return nil, labels, nil
	}
	return &filter, labels, nil
}

func (opts listOptions) run(cmd *cobra.Command, args []string) error {
	filter, labels, err := opts.filters()
	if err != nil {
		return err
	}
	helper := cmdpkg.BuildHelper(cmd, args)
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}
	logger, err := helper.GetLogger()
	if err != nil {
		return err
	}
	sdk, err := helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return err
	}
	format, err := helper.GetOutputFormat()
	if err != nil {
		return err
	}
	printer, err := cli.Format(format.String(), helper.GetStreams().Out)
	if err != nil {
		return err
	}
	defer printer.Flush()
	api := state.NewPolicyACLAPI(sdk)
	if len(args) != 0 {
		item, err := api.Get(helper.GetContext(), args[0])
		if err != nil {
			return err
		}
		if item == nil {
			return fmt.Errorf("policy ACL %q not found", args[0])
		}
		return tableview.RenderForFormat(
			helper,
			false,
			format,
			printer,
			helper.GetStreams(),
			display(*item),
			item.Response,
			"",
		)
	}
	items, err := api.List(helper.GetContext(), common.ResolveRequestPageSize(cfg), filter)
	if err != nil {
		return err
	}
	rows := make([]record, 0, len(items))
	raw := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if !matchesLabels(item.Labels, labels) {
			continue
		}
		rows = append(rows, display(item))
		raw = append(raw, item.Response)
	}
	return tableview.RenderForFormat(helper, false, format, printer, helper.GetStreams(), rows, raw, "")
}

func matchesLabels(labels, filter map[string]string) bool {
	for k, v := range filter {
		if labels[k] != v {
			return false
		}
	}
	return true
}

type record struct{ ID, DisplayName, Effect, Anchor, Type string }

func display(item state.PolicyACL) record {
	row := record{ID: item.ID, DisplayName: item.DisplayName, Type: item.Type, Effect: "-", Anchor: "-"}
	if item.Type == "definition" {
		row.Anchor = "organization"
		if item.Effect != nil {
			row.Effect = *item.Effect
		}
		if a := item.Anchor; a != nil {
			row.Anchor = a.Type + ":*"
			if a.ID != nil {
				anchor, _ := item.Response["anchor"].(map[string]any)
				name, _ := anchor["display_name"].(string)
				if name == "" {
					name = *a.ID
				}
				row.Anchor = a.Type + ":" + name
			}
		}
	}
	return row
}
