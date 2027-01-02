package cloudgateway

import (
	"cmp"
	"context"
	"fmt"
	"maps"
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
	return NewCmd(verb, nil, directPreRun(verb))
}

func directPreRun(verb verbs.VerbValue) func(*cobra.Command, []string) error {
	return func(c *cobra.Command, _ []string) error {
		ctx := context.WithValue(c.Context(), products.Product, products.ProductKonnect)
		c.SetContext(context.WithValue(ctx, helpers.SDKAPIFactoryKey, common.GetSDKFactoryForVerb(verb)))
		return nil
	}
}

func NewCmd(
	verb verbs.VerbValue,
	addFlags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error,
) *cobra.Command {
	c := &cobra.Command{
		Use:     "cloud-gateways",
		Aliases: []string{"cloud-gateway"},
		Short:   "List Konnect Cloud Gateways",
		Args:    cobra.NoArgs,
		PreRunE: preRun,
		RunE:    run,
	}
	if verb == verbs.Get {
		c.Aliases = append(c.Aliases, "dcgw", "dcgws", "cgw", "cgws")
		c.Use += " [id]"
		c.Short = "List or get Konnect Cloud Gateways"
		c.Args = cobra.MaximumNArgs(1)
		c.AddCommand(newNetworksCmd(addFlags, preRun))
		c.Example = "  kongctl get cloud-gateways\n  kongctl get cloud-gateway <configuration-id> -o json"
	}
	if addFlags != nil {
		addFlags(verb, c)
	}
	return c
}

func run(c *cobra.Command, args []string) error {
	return runRead(c, args, "cloud gateway configuration", read)
}

type readFunc func(context.Context, *state.Client, []string, int64) (any, any, error)

func runRead(c *cobra.Command, args []string, resource string, read readFunc) error {
	if len(args) == 1 && !util.IsValidUUID(args[0]) {
		return fmt.Errorf("%s ID must be a UUID", resource)
	}
	helper := cmdpkg.BuildHelper(c, args)
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}
	format, err := helper.GetOutputFormat()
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
	client := state.NewClient(state.ClientConfig{CloudGatewaysAPI: sdk.GetCloudGatewaysAPI()})
	display, raw, err := read(c.Context(), client, args, int64(cfg.GetInt(common.RequestPageSizeConfigPath)))
	if err != nil {
		return err
	}
	streams := helper.GetStreams()
	printer, err := cli.Format(format.String(), streams.Out)
	if err != nil {
		return err
	}
	defer printer.Flush()
	return tableview.RenderForFormat(helper, false, format, printer, streams, display, raw, "")
}

func read(ctx context.Context, client *state.Client, args []string, pageSize int64) (any, any, error) {
	if len(args) == 1 {
		gateway, err := client.GetCloudGatewayConfiguration(ctx, args[0])
		if err != nil {
			return nil, nil, err
		}
		return toDisplayRecord(*gateway), gateway, nil
	}
	rows, err := client.ListCloudGatewayConfigurations(ctx, pageSize)
	if err != nil {
		return nil, nil, err
	}
	current, err := state.ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
		return row.ID != "" && row.ControlPlaneID != "" && row.ControlPlaneGeo != ""
	})
	if err != nil {
		return nil, nil, err
	}
	gateways := slices.SortedFunc(maps.Values(current), func(a, b components.ConfigurationManifest) int {
		return cmp.Or(
			cmp.Compare(a.ControlPlaneID, b.ControlPlaneID),
			cmp.Compare(a.ControlPlaneGeo, b.ControlPlaneGeo),
		)
	})
	display := make([]displayRecord, 0, len(gateways))
	for _, gateway := range gateways {
		display = append(display, toDisplayRecord(gateway))
	}
	if gateways == nil {
		gateways = []components.ConfigurationManifest{}
	}
	return display, gateways, nil
}

type displayRecord struct {
	ID              string
	ControlPlaneID  string
	Geo             string
	Kind            string
	Type            string
	DataPlaneGroups int
	ProxyHostnames  string
}

func toDisplayRecord(gateway components.ConfigurationManifest) displayRecord {
	var hosts []string
	for _, group := range gateway.DataplaneGroups {
		if group.State == components.ConfigurationDataPlaneGroupStateReady {
			hosts = append(hosts, group.Hostnames...)
		}
	}
	slices.Sort(hosts)
	return displayRecord{
		ID: gateway.ID, ControlPlaneID: gateway.ControlPlaneID, Geo: string(gateway.ControlPlaneGeo),
		Kind: enumString(gateway.Kind), Type: enumString(gateway.Type),
		DataPlaneGroups: len(gateway.DataplaneGroupConfig), ProxyHostnames: strings.Join(slices.Compact(hosts), ", "),
	}
}

func enumString[T ~string](value *T) string {
	if value == nil {
		return ""
	}
	return string(*value)
}
