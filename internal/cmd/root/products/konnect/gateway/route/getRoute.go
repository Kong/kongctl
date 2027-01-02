package route

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/table"
	kk "github.com/Kong/sdk-konnect-go" // kk = Kong Konnect
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/cmd"
	cmdCommon "github.com/kong/kongctl/internal/cmd/common"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/meta"
	"github.com/kong/kongctl/internal/util"
	"github.com/kong/kongctl/internal/util/i18n"
	"github.com/kong/kongctl/internal/util/normalizers"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

type textDisplayRecord struct {
	Name             string
	Methods          string
	Paths            string
	Protocols        string
	Tags             string
	LocalCreatedTime string
	LocalUpdatedTime string
	ID               string

	// Destinations          string
	// Headers               string
	// Hosts                 string
	// HTTPSRedirectStatusCode string
	// Service               string
	// PathHandling      string
	// PreserveHost      string
	// RegexPriority     string
	// RequestBuffering  string
	// ResponseBuffering string
	// Snis              string
	// Sources           string
	// StripPath         string
}

func jsonRouteToDisplayRecord(r *kkComps.RouteJSON) textDisplayRecord {
	const missing = "n/a"

	name := missing
	if r.Name != nil {
		name = *r.Name
	}

	methods := missing
	if r.Methods != nil {
		methods = strings.Join(r.Methods, ", ")
	}

	paths := missing
	if r.Paths != nil {
		paths = strings.Join(r.Paths, ", ")
	}

	protocols := missing
	if r.Protocols != nil {
		protocolsArr := make([]string, len(r.Protocols))
		for i, protocol := range r.Protocols {
			protocolsArr[i] = string(protocol)
		}
		protocols = strings.Join(protocolsArr, ", ")
	}

	tags := missing
	if r.Tags != nil {
		tags = strings.Join(r.Tags, ", ")
	}

	createdAt := missing
	if r.CreatedAt != nil {
		createdAt = time.Unix(0, *r.CreatedAt*int64(time.Millisecond)).In(time.Local).Format("2006-01-02 15:04:05")
	}

	updatedAt := missing
	if r.UpdatedAt != nil {
		updatedAt = time.Unix(0, *r.UpdatedAt*int64(time.Millisecond)).In(time.Local).Format("2006-01-02 15:04:05")
	}

	id := missing
	if r.ID != nil {
		id = *r.ID
	}

	return textDisplayRecord{
		Name:             name,
		Methods:          methods,
		Paths:            paths,
		Protocols:        protocols,
		Tags:             tags,
		LocalCreatedTime: createdAt,
		LocalUpdatedTime: updatedAt,
		ID:               id,
	}
}

func routeDetailView(route kkComps.Route) string {
	if route.RouteJSON == nil {
		return ""
	}
	r := route.RouteJSON

	const missing = "n/a"

	name := missing
	if r.Name != nil && *r.Name != "" {
		name = *r.Name
	}

	id := missing
	if r.ID != nil {
		id = *r.ID
	}

	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "id: %s\n", id)

	if len(r.Hosts) > 0 {
		fmt.Fprintf(&b, "hosts: %s\n", strings.Join(r.Hosts, ", "))
	} else {
		fmt.Fprintf(&b, "hosts: %s\n", missing)
	}

	if len(r.Paths) > 0 {
		fmt.Fprintf(&b, "paths: %s\n", strings.Join(r.Paths, ", "))
	} else {
		fmt.Fprintf(&b, "paths: %s\n", missing)
	}

	if len(r.Methods) > 0 {
		fmt.Fprintf(&b, "methods: %s\n", strings.Join(r.Methods, ", "))
	} else {
		fmt.Fprintf(&b, "methods: %s\n", missing)
	}

	if len(r.Protocols) > 0 {
		protos := make([]string, len(r.Protocols))
		for i, p := range r.Protocols {
			protos[i] = string(p)
		}
		fmt.Fprintf(&b, "protocols: %s\n", strings.Join(protos, ", "))
	} else {
		fmt.Fprintf(&b, "protocols: %s\n", missing)
	}

	if len(r.Tags) > 0 {
		fmt.Fprintf(&b, "tags: %s\n", strings.Join(r.Tags, ", "))
	} else {
		fmt.Fprintf(&b, "tags: %s\n", missing)
	}

	fmt.Fprintf(&b, "strip_path: %s\n", boolPointerString(r.StripPath, missing))
	fmt.Fprintf(&b, "preserve_host: %s\n", boolPointerString(r.PreserveHost, missing))

	if r.CreatedAt != nil {
		created := time.Unix(0, *r.CreatedAt*int64(time.Millisecond)).In(time.Local)
		fmt.Fprintf(&b, "created_at: %s\n", created.Format("2006-01-02 15:04:05"))
	}
	if r.UpdatedAt != nil {
		updated := time.Unix(0, *r.UpdatedAt*int64(time.Millisecond)).In(time.Local)
		fmt.Fprintf(&b, "updated_at: %s\n", updated.Format("2006-01-02 15:04:05"))
	}

	return b.String()
}

func boolPointerString(v *bool, missing string) string {
	if v == nil {
		return missing
	}
	return fmt.Sprintf("%t", *v)
}

type getRouteCmd struct {
	*cobra.Command
}

var (
	getRouteShort = i18n.T("root.products.konnect.gateway.route.getRouteShort",
		"List or get Konnect Kong Gateway Routes")
	getRouteLong = i18n.T("root.products.konnect.gateway.route.getRouteLong",
		`Use the get verb with the route command to query Konnect Kong Gateway Routes.`)
	getRouteExamples = normalizers.Examples(
		i18n.T("root.products.konnect.gateway.route.getRouteExamples",
			fmt.Sprintf(`
	# List all Kong Gateway Routes for a given control plane (by ID)
	%[1]s get konnect gateway control-plane routes --control-plane-id <id>
	# List all Kong Gateway Routes for a given control plane (by name)
	%[1]s get konnect gateway control-plane routes --control-plane-name <name>
	# Get a specific Kong Gateway Route located on the given control plane (by name)
	%[1]s get konnect gateway control-plane route --control-plane-name <name> <route-name>
	`, meta.CLIName)),
	)
)

func (c *getRouteCmd) validate(helper cmd.Helper) error {
	if err := common.ValidateWorkspace(helper); err != nil {
		return err
	}
	if len(helper.GetArgs()) > 1 {
		return &cmd.ConfigurationError{
			Err: fmt.Errorf("too many arguments. Listing gateway routes requires 0 or 1 arguments (name or ID)"),
		}
	}
	return nil
}

func (c *getRouteCmd) runListByName(
	cpID string,
	name string,
	kkClient *kk.SDK,
	helper cmd.Helper,
	cfg config.Hook,
	printer cli.PrintFlusher,
	outputFormat cmdCommon.OutputFormat,
) error {
	workspace, err := common.Workspace(helper)
	if err != nil {
		return err
	}
	requestPageSize := int64(cfg.GetInt(kkCommon.RequestPageSizeConfigPath))

	allData, err := helpers.GetAllGatewayRoutes(
		helper.GetContext(),
		requestPageSize,
		cpID,
		kkClient,
		workspace,
	)
	if err != nil {
		attrs := cmd.TryConvertErrorToAttrs(err)
		return cmd.PrepareExecutionError("Failed to list Gateway Routes", err, helper.GetCmd(), attrs...)
	}

	for _, route := range allData {
		if route.RouteJSON != nil && *route.RouteJSON.GetName() == name {
			return tableview.RenderForFormat(
				helper,
				false,
				outputFormat,
				printer,
				helper.GetStreams(),
				jsonRouteToDisplayRecord(route.RouteJSON),
				route,
				"Gateway Route",
				tableview.WithRootLabel(helper.GetCmd().Name()),
			)
		}
	}

	return nil
}

func (c *getRouteCmd) runGet(
	cpID string,
	id string,
	kkClient *kk.SDK,
	helper cmd.Helper,
	printer cli.PrintFlusher,
	outputFormat cmdCommon.OutputFormat,
) error {
	workspace, err := common.Workspace(helper)
	if err != nil {
		return err
	}
	res, err := kkClient.Routes.GetRoute(helper.GetContext(), operations.GetRouteRequest{
		ControlPlaneID: cpID,
		Workspace:      workspace,
		RouteID:        id,
	})
	if err != nil {
		attrs := cmd.TryConvertErrorToAttrs(err)
		return cmd.PrepareExecutionError("Failed to get Gateway Route", err, helper.GetCmd(), attrs...)
	}

	route := res.GetRoute()
	if route == nil || route.RouteJSON == nil {
		attrs := cmd.TryConvertErrorToAttrs(err)
		err = fmt.Errorf("route not set")
		return cmd.PrepareExecutionError("Failed to get Gateway Route", err, helper.GetCmd(), attrs...)
	}

	return tableview.RenderForFormat(
		helper,
		false,
		outputFormat,
		printer,
		helper.GetStreams(),
		jsonRouteToDisplayRecord(route.RouteJSON),
		route.RouteJSON,
		"",
		tableview.WithRootLabel(helper.GetCmd().Name()),
	)
}

func (c *getRouteCmd) runList(
	cpID string,
	kkClient *kk.SDK,
	helper cmd.Helper,
	cfg config.Hook,
	printer cli.PrintFlusher,
	outputFormat cmdCommon.OutputFormat,
) error {
	workspace, err := common.Workspace(helper)
	if err != nil {
		return err
	}
	requestPageSize := int64(cfg.GetInt(kkCommon.RequestPageSizeConfigPath))

	allData, err := helpers.GetAllGatewayRoutes(
		helper.GetContext(),
		requestPageSize,
		cpID,
		kkClient,
		workspace,
	)
	if err != nil {
		attrs := cmd.TryConvertErrorToAttrs(err)
		return cmd.PrepareExecutionError("Failed to list Gateway Routes", err, helper.GetCmd(), attrs...)
	}

	displayRecords := make([]textDisplayRecord, 0, len(allData))
	for _, route := range allData {
		displayRecords = append(displayRecords, jsonRouteToDisplayRecord(route.RouteJSON))
	}

	tableRows := make([]table.Row, 0, len(displayRecords))
	for _, record := range displayRecords {
		tableRows = append(tableRows, table.Row{record.ID, record.Name})
	}

	detailFn := func(index int) string {
		if index < 0 || index >= len(allData) {
			return ""
		}
		return routeDetailView(allData[index])
	}

	return tableview.RenderForFormat(
		helper,
		false,
		outputFormat,
		printer,
		helper.GetStreams(),
		displayRecords,
		allData,
		"",
		tableview.WithCustomTable([]string{"ID", "NAME"}, tableRows),
		tableview.WithDetailRenderer(detailFn),
		tableview.WithRootLabel(helper.GetCmd().Name()),
	)
}

func (c *getRouteCmd) runE(cobraCmd *cobra.Command, args []string) error {
	helper := cmd.BuildHelper(cobraCmd, args)
	if e := c.validate(helper); e != nil {
		return e
	}

	cfg, e := helper.GetConfig()
	if e != nil {
		return e
	}

	logger, e := helper.GetLogger()
	if e != nil {
		return e
	}

	outType, e := helper.GetOutputFormat()
	if e != nil {
		return e
	}

	printer, e := cli.Format(outType.String(), helper.GetStreams().Out)
	if e != nil {
		return e
	}
	defer printer.Flush()

	kkClient, err := helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return err
	}

	cpID := cfg.GetString(common.ControlPlaneIDConfigPath)
	if cpID == "" {
		cpName := cfg.GetString(common.ControlPlaneNameConfigPath)
		if cpName == "" {
			return &cmd.ConfigurationError{
				Err: fmt.Errorf("control plane ID or name is required"),
			}
		}
		var err error
		cpID, err = helpers.GetControlPlaneID(helper.GetContext(), kkClient.GetControlPlaneAPI(), cpName)
		if err != nil {
			attrs := cmd.TryConvertErrorToAttrs(err)
			return cmd.PrepareExecutionError("Failed to get Control Plane ID", err, helper.GetCmd(), attrs...)
		}
	}

	// TODO!: Fix up the below casting to Konnect SDKs, as it will fail in testing once that is written.
	//         A service API needs to be added to our internal SDK API interfaces

	// 'get konnect gateway control-plane routes' can be run in various ways:
	//	> get konnect gateway control-plane routes <id>    # Get by UUID
	//  > get konnect gateway control-plane routes <name>	# Get by name
	//  > get konnect gateway control-plane routes # List all
	if len(helper.GetArgs()) == 1 { // validate above checks that args is 0 or 1
		id := helper.GetArgs()[0]

		isUUID := util.IsValidUUID(id)
		// TODO: Is capturing the blanked error necessary?

		if !isUUID {
			// If the ID is not a UUID, then it is a name
			// search for the control plane by name
			return c.runListByName(
				cpID,
				id,
				kkClient.(*helpers.KonnectSDK).SDK,
				helper,
				cfg,
				printer,
				outType,
			)
		}

		return c.runGet(cpID, id, kkClient.(*helpers.KonnectSDK).SDK, helper, printer, outType)
	}

	return c.runList(cpID, kkClient.(*helpers.KonnectSDK).SDK, helper, cfg, printer, outType)
}

func newGetRouteCmd(verb verbs.VerbValue,
	baseCmd *cobra.Command,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) *getRouteCmd {
	rv := getRouteCmd{
		Command: baseCmd,
	}

	baseCmd.Short = getRouteShort
	baseCmd.Long = getRouteLong
	baseCmd.Example = getRouteExamples

	if addParentFlags != nil {
		addParentFlags(verb, baseCmd)
	}

	originalPreRunE := baseCmd.PreRunE
	baseCmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if parentPreRun != nil {
			if err := parentPreRun(cmd, args); err != nil {
				return err
			}
		}
		if originalPreRunE != nil {
			if err := originalPreRunE(cmd, args); err != nil {
				return err
			}
		}
		return nil
	}
	common.AddWorkspaceFlag(baseCmd)
	baseCmd.RunE = rv.runE

	return &rv
}
