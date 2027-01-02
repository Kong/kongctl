package mesh

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/table"
	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	konnectcommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/meta"
	"github.com/kong/kongctl/internal/util"
	"github.com/kong/kongctl/internal/util/i18n"
	"github.com/kong/kongctl/internal/util/normalizers"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

var (
	getControlPlanesShort = i18n.T("root.products.konnect.mesh.getControlPlanesShort",
		"List the Kong Mesh control planes available to you")

	getControlPlanesLong = normalizers.LongDesc(i18n.T("root.products.konnect.mesh.getControlPlanesLong",
		`List the Konnect hosted Kong Mesh control planes the authenticated identity
can see, with the identifier every other mesh command needs.

The API LINE column is the Konnect API line a control plane is reached on,
not the version it runs. A control plane on the v3 line runs Kong Mesh 3;
one on the v0 line runs the 2.14 series, which this command surface does
not support. To read the version a control plane actually runs, address it
and read its index endpoint.

Identifiers are abbreviated in text output, as they are elsewhere in
kongctl. Pass --text-id-format full to print them whole, or -o json. In
most cases the identifier is not needed at all: other mesh commands accept
--control-plane-name.`))

	getControlPlanesExample = normalizers.Examples(i18n.T("root.products.konnect.mesh.getControlPlanesExample",
		fmt.Sprintf(`
	# List the control planes available
	%[1]s get mesh control-planes

	# Use one by name, without looking up its identifier
	%[1]s get mesh dataplanes --control-plane-name my-mesh

	# Print identifiers in full, to copy one
	%[1]s get mesh control-planes --text-id-format full
	`, meta.CLIName)))
)

// controlPlaneRow is the text table projection of a control plane.
type controlPlaneRow struct {
	Name    string `json:"name" table:"NAME"`
	ID      string `json:"id" table:"ID"`
	APILine string `json:"api_line" table:"API LINE"`
}

type getControlPlanesCmd struct {
	*cobra.Command
}

func newGetControlPlanesCmd(
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) *cobra.Command {
	c := &getControlPlanesCmd{}
	cmdObj := &cobra.Command{
		Use:     "control-planes [id-or-name]",
		Aliases: []string{"control-plane", "cps", "cp"},
		Short:   getControlPlanesShort,
		Long:    getControlPlanesLong,
		Example: getControlPlanesExample,
		Args:    cobra.MaximumNArgs(1),
		RunE:    c.runE,
	}

	c.Command = cmdObj
	c.PreRunE = chainMeshPreRun(parentPreRun)
	if addParentFlags != nil {
		addParentFlags(verb, c.Command)
	}
	return c.Command
}

func (c *getControlPlanesCmd) runE(cobraCmd *cobra.Command, args []string) error {
	helper := cmd.BuildHelper(cobraCmd, args)

	outType, err := helper.GetOutputFormat()
	if err != nil {
		return err
	}

	printer, err := cli.Format(outType.String(), helper.GetStreams().Out)
	if err != nil {
		return err
	}
	defer printer.Flush()

	if len(args) == 1 {
		return getHostedControlPlaneDetail(helper, strings.TrimSpace(args[0]))
	}

	controlPlanes, err := ListControlPlanes(helper)
	if err != nil {
		return cmd.PrepareExecutionError("failed to list mesh control planes", err, helper.GetCmd())
	}

	rows := make([]controlPlaneRow, 0, len(controlPlanes))
	for _, controlPlane := range controlPlanes {
		rows = append(rows, controlPlaneRow{
			Name:    controlPlane.Name,
			ID:      controlPlane.ID,
			APILine: controlPlane.Version,
		})
	}
	slices.SortFunc(rows, func(a, b controlPlaneRow) int {
		return strings.Compare(a.Name, b.Name)
	})

	tableRows := make([]table.Row, 0, len(rows))
	for _, row := range rows {
		tableRows = append(tableRows, table.Row{row.Name, row.ID, row.APILine})
	}

	return tableview.RenderForFormat(
		helper,
		false,
		outType,
		printer,
		helper.GetStreams(),
		rows,
		controlPlanes,
		"Mesh Control Planes",
		tableview.WithExactCustomTable([]string{colName, "ID", "API LINE"}, tableRows),
		tableview.WithRootLabel(helper.GetCmd().Name()),
	)
}

func getHostedControlPlaneDetail(helper cmd.Helper, identifier string) error {
	if identifier == "" {
		return fmt.Errorf("mesh control plane identifier must not be empty")
	}
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}
	logger, err := helper.GetLogger()
	if err != nil {
		return err
	}
	sdk, err := konnectcommon.GetSDKFactory()(cfg, logger)
	if err != nil {
		return err
	}
	api := state.NewMeshControlPlaneAPI(sdk)
	ctx := helper.GetContext()
	id := identifier
	if !util.IsValidUUID(id) {
		planes, err := api.List(ctx)
		if err != nil {
			return err
		}
		match, err := state.ResolveMeshControlPlane(planes, identifier)
		if err != nil {
			return err
		}
		if match == nil {
			return fmt.Errorf("mesh control plane %q not found", identifier)
		}
		id = match.ID
	}
	plane, err := api.Get(ctx, id)
	if err != nil {
		return err
	}
	if plane == nil {
		return fmt.Errorf("mesh control plane %q not found", identifier)
	}
	if id != identifier && plane.Name != identifier {
		return fmt.Errorf("mesh control plane %q changed while resolving its name", identifier)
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
	description := ""
	if plane.Description != nil {
		description = *plane.Description
	}
	return tableview.RenderForFormat(helper, false, outType, printer, helper.GetStreams(),
		[]state.MeshControlPlane{*plane}, plane, "Mesh Control Plane",
		tableview.WithExactCustomTable([]string{colName, "ID", "VERSION", "DESCRIPTION"},
			[]table.Row{{plane.Name, plane.ID, plane.Version, description}}),
		tableview.WithRootLabel(helper.GetCmd().Name()),
	)
}
