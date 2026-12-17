package aigateway

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"charm.land/bubbles/v2/table"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/meta"
	"github.com/kong/kongctl/internal/util/i18n"
	"github.com/kong/kongctl/internal/util/normalizers"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

func newGetAIGatewaySettingsCmd(
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) *cobra.Command {
	var view string
	c := &cobra.Command{
		Use:   "settings",
		Short: i18n.T("root.konnect.ai-gateway.settingsShort", "Get the stored or effective settings of an AI Gateway"),
		Example: normalizers.Examples(fmt.Sprintf(`
# Read only the settings configured on this gateway
%[1]s get ai-gateway settings --gateway-name support
# Include the default values for settings that have not been configured
%[1]s get aigw settings --gateway-id <gateway-id> --view effective -o yaml
# Check if the gateway evaluates organization access policies
%[1]s get aigw settings --gateway-name support --view effective -o json --jq '.access_policy_engine.enabled'
`, meta.CLIName)),
		Args: cobra.NoArgs,
		PreRunE: func(c *cobra.Command, args []string) error {
			if parentPreRun != nil {
				if err := parentPreRun(c, args); err != nil {
					return err
				}
			}
			return bindAIGatewayChildFlags(c, args)
		},
		RunE: func(c *cobra.Command, args []string) error {
			return getAIGatewaySettings(cmd.BuildHelper(c, args), kkComps.AIGatewaySettingsView(view))
		},
	}
	addAIGatewayChildFlags(c)
	c.Flags().StringVar(&view, "view", string(kkComps.AIGatewaySettingsViewStored),
		"Return configured settings (stored) or include server defaults (effective).")
	if addParentFlags != nil {
		addParentFlags(verbs.Get, c)
	}
	return c
}

func getAIGatewaySettings(helper cmd.Helper, view kkComps.AIGatewaySettingsView) error {
	if !view.IsExact() {
		return &cmd.ConfigurationError{Err: fmt.Errorf("--view must be stored or effective")}
	}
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
	id, err := resolveRequiredAIGatewayID(cfg, sdk.GetAIGatewayAPI(), helper)
	if err != nil {
		return err
	}
	api := sdk.GetAIGatewaySettingsAPI()
	if api == nil {
		return fmt.Errorf("AI Gateway settings client is not configured")
	}
	response, err := api.GetAiGatewaySettings(helper.GetContext(), id, &view)
	if err != nil {
		return cmd.PrepareExecutionError(
			"Failed to get AI Gateway settings",
			err,
			helper.GetCmd(),
			cmd.TryConvertErrorToAttrs(err)...)
	}
	if response == nil || response.AIGatewaySettings == nil {
		return fmt.Errorf("empty settings response for AI Gateway %s", id)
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
	settings := response.AIGatewaySettings
	return tableview.RenderForFormat(helper, false, outType, printer, helper.GetStreams(),
		settings, settings, "",
		tableview.WithExactCustomTable([]string{"GROUP", "FIELD", "VALUE"}, aiGatewaySettingsRows(settings)))
}

func aiGatewaySettingsRows(settings *kkComps.AIGatewaySettings) []table.Row {
	// A missing stored value differs from a configured false.
	flag := func(value *bool) string {
		if value == nil {
			return aiGatewayMissingValue
		}
		return strconv.FormatBool(*value)
	}
	obs := settings.GetObservability()
	capture := obs.GetPayloadCapture()
	rule := aiGatewayMissingValue
	if value := capture.GetSamplingRule(); value != nil {
		rule = *value
	}
	rows := []table.Row{
		{"access_policy_engine", "enabled", flag(settings.GetAccessPolicyEngine().GetEnabled())},
		{"budget_status", "exposed", flag(settings.GetBudgetStatus().GetExposed())},
		{"observability", "access_logs.enabled", flag(obs.GetAccessLogs().GetEnabled())},
		{"observability", "payload_capture.enabled", flag(capture.GetEnabled())},
		{"observability", "payload_capture.sampling_rule", rule},
	}
	for _, key := range slices.Sorted(maps.Keys(settings.Labels)) {
		rows = append(rows, table.Row{"labels", key, settings.Labels[key]})
	}
	return rows
}
