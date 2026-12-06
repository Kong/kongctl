package controlplane

import (
	"fmt"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	gatewaycommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

func newWorkspacesCmd(verb verbs.VerbValue, addFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) *cobra.Command {
	c := &cobra.Command{
		Use: "workspaces", Aliases: []string{"workspace"},
		Short: "List workspaces in a Konnect Gateway control plane", Args: cobra.NoArgs,
	}
	if addFlags != nil {
		addFlags(verb, c)
	}
	gatewaycommon.AddControlPlaneFlags(c)
	c.PreRunE = func(c *cobra.Command, args []string) error {
		if parentPreRun != nil {
			if err := parentPreRun(c, args); err != nil {
				return err
			}
		}
		return gatewaycommon.BindControlPlaneFlags(c, args)
	}
	c.RunE = func(c *cobra.Command, args []string) error {
		helper := cmd.BuildHelper(c, args)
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
		cpID := cfg.GetString(gatewaycommon.ControlPlaneIDConfigPath)
		if cpID == "" {
			name := cfg.GetString(gatewaycommon.ControlPlaneNameConfigPath)
			if name == "" {
				return fmt.Errorf("control plane ID or name is required")
			}
			cpID, err = helpers.GetControlPlaneID(helper.GetContext(), sdk.GetControlPlaneAPI(), name)
			if err != nil {
				return err
			}
		}
		client, ok := sdk.(*helpers.KonnectSDK)
		if !ok || client.SDK == nil {
			return fmt.Errorf("konnect SDK is not available")
		}
		pageSize := cfg.GetInt(kkCommon.RequestPageSizeConfigPath)
		if pageSize < 1 {
			return fmt.Errorf("page size must be greater than zero")
		}
		workspaces, err := helpers.GetAllGatewayWorkspaces(
			helper.GetContext(),
			client.SDK.Workspaces,
			cpID,
			int64(pageSize),
		)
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
		type record struct {
			Name string
			ID   string
		}
		records := make([]record, 0, len(workspaces))
		for _, workspace := range workspaces {
			id := ""
			if workspace.ID != nil {
				id = *workspace.ID
			}
			records = append(records, record{Name: workspace.Name, ID: id})
		}
		return tableview.RenderForFormat(helper, false, format, printer, helper.GetStreams(), records, workspaces, "")
	}
	return c
}
