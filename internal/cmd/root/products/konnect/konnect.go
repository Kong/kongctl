package konnect

import (
	"context"
	"fmt"
	"slices"

	cmdpkg "github.com/kong/kongctl/internal/cmd"
	commoncmd "github.com/kong/kongctl/internal/cmd/common"
	"github.com/kong/kongctl/internal/cmd/root/products"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/adopt"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/aicost"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/aigateway"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/analytics"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/api"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/auditlogs"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/authstrategy"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/cloudgateway"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/dcrprovider"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/declarative"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/eventgateway"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/identity"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/me"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/mesh"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/organization"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/policies"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/portal"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/regions"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/token"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/meta"
	"github.com/kong/kongctl/internal/util/i18n"
	"github.com/kong/kongctl/internal/util/normalizers"
	"github.com/spf13/cobra"
)

const (
	Product = products.ProductKonnect
)

var (
	konnectUse   = Product.String()
	konnectShort = i18n.T("root.products.konnect.konnectShort", "Manage Konnect resources")
	konnectLong  = normalizers.LongDesc(i18n.T("root.products.konnect.konnectLong",
		`The konnect command allows you to manage Kong Konnect resources.`))
)

func konnectExamples(verb verbs.VerbValue) string {
	return normalizers.Examples(i18n.T("root.products.konnect.konnectExamples",
		fmt.Sprintf(`# Retrieve the Konnect Kong Gateway control planes from the current organization
		 %[1]s %[2]s konnect gateway control-planes`, meta.CLIName, verb)))
}

func addFlags(verb verbs.VerbValue, cmd *cobra.Command) {
	if verb != verbs.Logout {
		cmd.Flags().String(common.BaseURLFlagName, "",
			fmt.Sprintf(`Base URL for Konnect API requests.
- Config path: [ %s ]
- Default   : [ %s ]`,
				common.BaseURLConfigPath, common.BaseURLDefault))
	}
	if verb != verbs.Login && verb != verbs.Logout {
		cmd.Flags().String(
			common.RegionFlagName, "",
			fmt.Sprintf(`Konnect region identifier (for example "eu"). Used to construct the base URL when --%s is not provided.
- Config path: [ %s ]`,
				common.BaseURLFlagName, common.RegionConfigPath),
		)
	}

	if verb != verbs.Login && verb != verbs.Logout {
		cmd.Flags().String(common.PATFlagName, "",
			fmt.Sprintf(`Konnect Personal Access Token (PAT) used to authenticate the CLI. 
Setting this value overrides tokens obtained from the login command.
- Config path: [ %s ]`,
				common.PATConfigPath))
	}

	if verb == verbs.Get || verb == verbs.List {
		pageSize := common.DefaultRequestPageSize
		pageSizeDescription := "Max number of results to include per response page for get and list operations."
		if cmd.Name() == auditlogs.CommandName {
			pageSize = auditlogs.DefaultPullPageSize
			pageSizeDescription = "Maximum audit-log records requested per API page (1..1000)."
		}
		cmd.Flags().Int(
			common.RequestPageSizeFlagName,
			pageSize,
			fmt.Sprintf(`%s
- Config path: [ %s ]`,
				pageSizeDescription, common.RequestPageSizeConfigPath),
		)
	}

	if verb == verbs.Plan || verb == verbs.Sync || verb == verbs.Diff || verb == verbs.Export || verb == verbs.Apply ||
		verb == verbs.Delete {
		cmd.Flags().Int(commoncmd.HTTPRetryMaxAttemptsFlagName, 0,
			fmt.Sprintf(`Maximum total attempts for retryable HTTP requests (0 = use default, 1 disables retries).
- Config path: [ %s ]`, common.HTTPRetryMaxAttemptsConfigPath))

		cmd.Flags().Int(commoncmd.HTTPRetryInitialIntervalFlagName, 0,
			fmt.Sprintf(`Initial retry backoff interval in milliseconds (0 = use default).
- Config path: [ %s ]`, common.HTTPRetryInitialIntervalConfigPath))

		cmd.Flags().Int(commoncmd.HTTPRetryMaxIntervalFlagName, 0,
			fmt.Sprintf(`Maximum retry backoff interval in milliseconds (0 = use default).
- Config path: [ %s ]`, common.HTTPRetryMaxIntervalConfigPath))

		cmd.Flags().Float64(commoncmd.HTTPRetryBackoffFactorFlagName, 0,
			fmt.Sprintf(`Exponential backoff growth factor for retries (for example: 2.0).
- Config path: [ %s ]`, common.HTTPRetryBackoffFactorConfigPath))

		cmd.Flags().Bool(commoncmd.HTTPRetryOnConnectionErrorsFlagName, false,
			fmt.Sprintf(`Retry selected retryable connection-level errors.
- Config path: [ %s ]`, common.HTTPRetryOnConnectionErrorsConfigPath))
	}
}

func bindFlags(c *cobra.Command, args []string) error {
	helper := cmdpkg.BuildHelper(c, args)
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}

	f := c.Flags().Lookup(common.BaseURLFlagName)
	if f != nil {
		err = cfg.BindFlag(common.BaseURLConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(common.RegionFlagName)
	if f != nil {
		err = cfg.BindFlag(common.RegionConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(common.PATFlagName)
	if f != nil { // might not be present depending on verb
		err = cfg.BindFlag(common.PATConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(common.RequestPageSizeFlagName)
	if f != nil { // might not be present depending on verb
		err = cfg.BindFlag(common.RequestPageSizeConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(commoncmd.HTTPRetryMaxAttemptsFlagName)
	if f != nil {
		err = cfg.BindFlag(common.HTTPRetryMaxAttemptsConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(commoncmd.HTTPRetryInitialIntervalFlagName)
	if f != nil {
		err = cfg.BindFlag(common.HTTPRetryInitialIntervalConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(commoncmd.HTTPRetryMaxIntervalFlagName)
	if f != nil {
		err = cfg.BindFlag(common.HTTPRetryMaxIntervalConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(commoncmd.HTTPRetryBackoffFactorFlagName)
	if f != nil {
		err = cfg.BindFlag(common.HTTPRetryBackoffFactorConfigPath, f)
		if err != nil {
			return err
		}
	}

	f = c.Flags().Lookup(commoncmd.HTTPRetryOnConnectionErrorsFlagName)
	if f != nil {
		err = cfg.BindFlag(common.HTTPRetryOnConnectionErrorsConfigPath, f)
		if err != nil {
			return err
		}
	}

	return nil
}

func preRunE(c *cobra.Command, args []string) error {
	ctx := c.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithValue(ctx, products.Product, Product)
	ctx = context.WithValue(ctx, helpers.SDKAPIFactoryKey, common.GetSDKFactory())
	c.SetContext(ctx)
	return bindFlags(c, args)
}

// meshVerbs are the verbs Kong Mesh serves under the explicit product path.
//
// Get, Inspect and Create are the reachable Mesh verbs. For Plan, Sync, Diff, Export,
// Apply and Delete, NewKonnectCmd replaces the konnect command with the
// declarative command and returns before any product is added, so mesh cannot
// be registered under `apply konnect` or `delete konnect` without
// restructuring how the declarative verbs claim that subtree. Those two are
// served by the direct `apply mesh` and `delete mesh` forms.
//
// Dump is not listed because the dump verb never builds the konnect subtree,
// which made an earlier Dump entry here inert.
var meshVerbs = []verbs.VerbValue{verbs.Get, verbs.Inspect, verbs.Create}

// addMeshCommand registers Kong Mesh under the explicit product path, giving
// `kongctl <verb> konnect mesh ...` alongside the direct `kongctl <verb> mesh
// ...` form that the root command registers.
//
// Mesh serves a subset of the verbs, so an unsupported verb registers nothing
// rather than adding a command that cannot run.
//
// Apply and delete are absent deliberately. `apply konnect` and `delete
// konnect` are replaced by the declarative commands, which take their own
// arguments, so a `mesh` subcommand there is read as one of them instead of
// dispatching. Both are served by the direct `apply mesh` and `delete mesh`
// forms.
func addMeshCommand(
	cmd *cobra.Command,
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) error {
	if !slices.Contains(meshVerbs, verb) {
		return nil
	}

	meshCmd, err := mesh.NewMeshCmd(verb, addParentFlags, parentPreRun)
	if err != nil {
		return err
	}
	cmd.AddCommand(meshCmd)
	return nil
}

func NewKonnectCmd(verb verbs.VerbValue) (*cobra.Command, error) {
	cmd := &cobra.Command{
		Use:     konnectUse,
		Short:   konnectShort,
		Long:    konnectLong,
		Aliases: []string{"k", "K"},
		PersistentPreRunE: func(c *cobra.Command, args []string) error {
			ctx := c.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			ctx = context.WithValue(ctx, verbs.Verb, verb)
			ctx = context.WithValue(ctx, products.Product, Product)
			ctx = context.WithValue(ctx, helpers.SDKAPIFactoryKey, common.GetSDKFactoryForVerb(verb))
			c.SetContext(ctx)
			return bindFlags(c, args)
		},
	}

	if verb == verbs.Get || verb == verbs.List {
		cmd.Example = konnectExamples(verb)
	}

	if verb == verbs.Inspect || verb == verbs.Import {
		identityCmd, err := identity.NewIdentityCmd(verb, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(identityCmd)
		if err := addMeshCommand(cmd, verb, addFlags, preRunE); err != nil {
			return nil, err
		}
		addFlags(verb, cmd)
		if verb == verbs.Import {
			cmdpkg.ConfigureRequiresSubcommand(cmd)
		}
		return cmd, nil
	}

	// Handle Login verb
	if verb == verbs.Login {
		return newLoginKonnectCmd(verb, cmd, addFlags, preRunE).Command, nil
	}

	// Handle Logout verb
	if verb == verbs.Logout {
		return newLogoutKonnectCmd(verb, cmd, addFlags, preRunE).Command, nil
	}

	if verb == verbs.Create {
		cmd.Example = normalizers.Examples(fmt.Sprintf(`
		# Create a Konnect personal access token
		%[1]s create konnect pat --name ci --expires-in 30d -o token
		# Create a Konnect system account access token
		%[1]s create konnect spat --system-account-name ci-bot --name ci --expires-in 30d -o env
		`, meta.CLIName))
		if err := addTokenCommands(cmd, verb, addFlags, preRunE); err != nil {
			return nil, err
		}
		if err := addMeshCommand(cmd, verb, addFlags, preRunE); err != nil {
			return nil, err
		}
		addFlags(verb, cmd)
		return cmd, nil
	}

	// Do not expose audit-logs under `create`, which is reserved for
	// resource creation flows.
	if verb == verbs.Listen {
		alc, err := auditlogs.NewAuditLogsCmd(verb, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(alc)
		addFlags(verb, cmd)
		return cmd, nil
	}

	// Handle declarative configuration verbs
	if verb == verbs.Plan || verb == verbs.Sync || verb == verbs.Diff ||
		verb == verbs.Export || verb == verbs.Apply || verb == verbs.Delete {
		c, e := declarative.NewDeclarativeCmd(verb)
		if e != nil {
			return nil, e
		}
		// Replace the konnect command with the declarative command
		cmd.Use = c.Use
		cmd.Short = c.Short
		cmd.Long = c.Long
		cmd.Example = c.Example
		cmd.RunE = c.RunE
		// Copy flags from declarative command
		cmd.Flags().AddFlagSet(c.Flags())
		addFlags(verb, cmd)
		return cmd, nil
	}

	// Handle Adopt verb with specific subcommands
	if verb == verbs.Adopt {
		identityCmd, err := identity.NewIdentityCmd(verb, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(identityCmd)
		portalCmd, err := adopt.NewPortalCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(portalCmd)

		controlPlaneCmd, err := adopt.NewControlPlaneCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(controlPlaneCmd)
		cmd.AddCommand(adopt.NewMeshControlPlaneCmd(verb, addFlags, preRunE))

		apiCmd, err := adopt.NewAPICmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(apiCmd)

		authStrategyCmd, err := adopt.NewAuthStrategyCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(authStrategyCmd)

		dcrProviderCmd, err := adopt.NewDCRProviderCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(dcrProviderCmd)

		analyticsCmd, err := adopt.NewAnalyticsCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(analyticsCmd)

		eventGatewayCmd, err := adopt.NewEventGatewayControlPlaneCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(eventGatewayCmd)

		aiGatewayCmd, err := adopt.NewAIGatewayCmd(verb, &cobra.Command{}, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(aiGatewayCmd)
		cmd.AddCommand(adopt.NewCloudGatewayCmd(verb, addFlags, preRunE))
		cmd.AddCommand(adopt.NewAICostCmd(verb, addFlags, preRunE))

		orgCmd, err := organization.NewOrganizationCmd(verb, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(orgCmd)

		addFlags(verb, cmd)
		return cmd, nil
	}

	// For all other verbs, build the standard command tree
	if verb == verbs.Get || verb == verbs.List {
		cmd.AddCommand(
			aicost.NewCmd(verb, addFlags, preRunE),
			cloudgateway.NewCmd(verb, addFlags, preRunE),
			policies.NewCmd(verb, addFlags, preRunE),
		)
		identityCmd, err := identity.NewIdentityCmd(verb, addFlags, preRunE)
		if err != nil {
			return nil, err
		}
		cmd.AddCommand(identityCmd)
	}

	c, e := gateway.NewGatewayCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(c)

	if verb == verbs.Get {
		if err := addDirectTokenCommands(cmd, verb, addFlags, preRunE); err != nil {
			return nil, err
		}
	}

	// Add portal command
	pc, e := portal.NewPortalCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(pc)

	// Add API command
	ac, e := api.NewAPICmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(ac)

	// Add analytics command
	analyticsCmd, e := analytics.NewAnalyticsCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(analyticsCmd)

	// Add AI Gateway command
	aigwCmd, e := aigateway.NewAIGatewayCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(aigwCmd)

	// Add auth strategy command
	asc, e := authstrategy.NewAuthStrategyCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(asc)

	// Add DCR provider command
	dcrpc, e := dcrprovider.NewDCRProviderCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(dcrpc)

	// Add me command (read-only)
	if verb == verbs.Get {
		mc, e := me.NewMeCmd(verb, addFlags, preRunE)
		if e != nil {
			return nil, e
		}
		cmd.AddCommand(mc)

		alc, e := auditlogs.NewAuditLogsCmd(verb, addFlags, preRunE)
		if e != nil {
			return nil, e
		}
		cmd.AddCommand(alc)
	}

	// Add organization command
	oc, e := organization.NewOrganizationCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(oc)

	rc, e := regions.NewRegionsCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(rc)

	// Add EventGateway command
	egcpc, e := eventgateway.NewEventGatewayCmd(verb, addFlags, preRunE)
	if e != nil {
		return nil, e
	}
	cmd.AddCommand(egcpc)

	if err := addMeshCommand(cmd, verb, addFlags, preRunE); err != nil {
		return nil, err
	}

	if verb == verbs.Get {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			helper := cmdpkg.BuildHelper(c, args)
			if _, err := helper.GetOutputFormat(); err != nil {
				return err
			}
			return cmdpkg.RequireSubcommand(c, args)
		}
		cmdpkg.MarkRequiresSubcommand(cmd)
	}

	return cmd, e
}

func addTokenCommands(
	cmd *cobra.Command,
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) error {
	if err := addDirectTokenCommands(cmd, verb, addParentFlags, parentPreRun); err != nil {
		return err
	}

	orgCmd, err := organization.NewOrganizationCmd(verb, addParentFlags, parentPreRun)
	if err != nil {
		return err
	}
	cmd.AddCommand(orgCmd)

	return nil
}

func addDirectTokenCommands(
	cmd *cobra.Command,
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) error {
	patCmd, err := token.NewPATCmd(verb, addParentFlags, parentPreRun)
	if err != nil {
		return err
	}
	cmd.AddCommand(patCmd)

	spatCmd, err := token.NewSPATCmd(verb, addParentFlags, parentPreRun)
	if err != nil {
		return err
	}
	cmd.AddCommand(spatCmd)

	return nil
}
