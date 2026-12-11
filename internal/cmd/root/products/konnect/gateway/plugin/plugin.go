package plugin

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/table"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/meta"
	"github.com/kong/kongctl/internal/util/normalizers"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

const missing = "n/a"

func NewPluginCmd(
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) (*cobra.Command, error) {
	c := &cobra.Command{
		Use:     "plugins",
		Aliases: []string{"plugin"},
		Short:   "List configured Konnect Kong Gateway plugin instances",
		Long: "List all configured plugin instances in a control plane workspace, " +
			"including global, service, route, consumer, and consumer group scopes.",
		Example: normalizers.Examples(fmt.Sprintf(`
	# List plugin instances by control plane name
	%[1]s get gw cp plugins --control-plane-name example-cp
	# List plugin instances as JSON by control plane ID
	%[1]s get gateway control-plane plugins --control-plane-id <id> -o json
	# List plugin instances in a workspace
	%[1]s get gw cp plugins --control-plane-name example-cp --workspace finance
	`, meta.CLIName)),
		Args: cobra.NoArgs,
	}
	if verb != verbs.Get && verb != verbs.List {
		return c, nil
	}
	common.AddControlPlaneFlags(c)
	common.AddWorkspaceFlag(c)
	if addParentFlags != nil {
		addParentFlags(verb, c)
	}
	c.PreRunE = func(c *cobra.Command, args []string) error {
		if parentPreRun != nil {
			if err := parentPreRun(c, args); err != nil {
				return err
			}
		}
		return common.BindControlPlaneFlags(c, args)
	}
	c.RunE = func(c *cobra.Command, args []string) error {
		return runListPlugins(cmd.BuildHelper(c, args))
	}
	return c, nil
}

func runListPlugins(helper cmd.Helper) error {
	workspace, err := common.Workspace(helper)
	if err != nil {
		return err
	}
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}
	cpID := cfg.GetString(common.ControlPlaneIDConfigPath)
	cpName := cfg.GetString(common.ControlPlaneNameConfigPath)
	if cpID == "" && cpName == "" {
		return &cmd.ConfigurationError{Err: fmt.Errorf("control plane ID or name is required")}
	}
	logger, err := helper.GetLogger()
	if err != nil {
		return err
	}
	sdk, err := helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return err
	}
	if cpID == "" {
		cpID, err = helpers.GetControlPlaneID(helper.GetContext(), sdk.GetControlPlaneAPI(), cpName)
		if err != nil {
			return cmd.PrepareExecutionError("Failed to get Control Plane ID", err, helper.GetCmd(),
				cmd.TryConvertErrorToAttrs(err)...)
		}
	}
	konnectSDK, ok := sdk.(*helpers.KonnectSDK)
	if !ok || konnectSDK.SDK == nil {
		return fmt.Errorf("konnect SDK is not available")
	}
	plugins, err := helpers.GetAllGatewayPlugins(helper.GetContext(),
		int64(cfg.GetInt(kkCommon.RequestPageSizeConfigPath)), cpID, konnectSDK.SDK, workspace)
	if err != nil {
		return cmd.PrepareExecutionError("Failed to list Gateway Plugins", err, helper.GetCmd(),
			cmd.TryConvertErrorToAttrs(err)...)
	}
	if plugins == nil {
		plugins = []kkComps.Plugin{}
	}
	outType, err := helper.GetOutputFormat()
	if err != nil {
		return err
	}
	printer, err := cli.Format(outType.String(), helper.GetStreams().Out)
	if err != nil {
		return err
	}
	defer printer.Flush()

	rows := make([]table.Row, 0, len(plugins))
	for i := range plugins {
		p := &plugins[i]
		enabled := missing
		if p.Enabled != nil {
			enabled = fmt.Sprintf("%t", *p.Enabled)
		}
		rows = append(rows, table.Row{nestedID(p), p.Name, enabled, pluginScope(p)})
	}
	detailFn := func(index int) string {
		if index < 0 || index >= len(plugins) {
			return ""
		}
		return pluginDetailView(&plugins[index])
	}
	return tableview.RenderForFormat(helper, false, outType, printer, helper.GetStreams(),
		plugins, plugins, "",
		tableview.WithExactCustomTable([]string{"ID", "NAME", "ENABLED", "SCOPE"}, rows),
		tableview.WithDetailRenderer(detailFn),
		tableview.WithRootLabel(helper.GetCmd().Name()))
}

func pluginScope(p *kkComps.Plugin) string {
	var scopes []string
	for _, scope := range []struct {
		name string
		id   string
	}{
		{"service", nestedID(p.GetService())},
		{"route", nestedID(p.GetRoute())},
		{"consumer", nestedID(p.GetConsumer())},
		{"consumer_group", nestedID(p.GetConsumerGroup())},
	} {
		if scope.id != missing {
			scopes = append(scopes, scope.name+"="+scope.id)
		}
	}
	if len(scopes) == 0 {
		return "global"
	}
	return strings.Join(scopes, ", ")
}
