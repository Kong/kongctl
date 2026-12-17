package aigateway

import (
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/maturity"
	"github.com/kong/kongctl/internal/util/i18n"
	"github.com/kong/kongctl/internal/util/normalizers"
	"github.com/spf13/cobra"
)

var (
	aiGatewayUse   = "ai-gateway"
	aiGatewayShort = i18n.T("root.konnect.ai-gateway.gatewayShort", "Manage Konnect AI Gateway resources")
	aiGatewayLong  = normalizers.LongDesc(i18n.T("root.konnect.ai-gateway.gatewayLong",
		`The ai-gateway command allows you to manage Konnect AI Gateway resources.`))
)

// NewAIGatewayCmd creates the AI Gateway command for supported verbs.
func NewAIGatewayCmd(
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) (*cobra.Command, error) {
	baseCmd := cobra.Command{
		Use:     aiGatewayUse,
		Short:   aiGatewayShort,
		Long:    aiGatewayLong,
		Aliases: []string{"ai-gateways", "aigw", "AIGW"},
	}
	if verb == verbs.Get {
		baseCmd.Aliases = append(baseCmd.Aliases, "aigws")
	}

	if verb == verbs.Get || verb == verbs.List {
		root := newGetAIGatewayCmd(verb, &baseCmd, addParentFlags, parentPreRun).Command
		if verb == verbs.Get {
			root.AddCommand(newGetAIGatewaySettingsCmd(addParentFlags, parentPreRun))
		}
		root.AddCommand(newGetAIGatewayProvidersCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayAuthStrategiesCmd(verb, addParentFlags, parentPreRun))
		customPolicies := newGetAIGatewayCustomPoliciesCmd(verb, addParentFlags, parentPreRun)
		metadata := maturity.Metadata{
			Level:   maturity.LevelBeta,
			Message: "Requires an AI Gateway backend with custom-policy support enabled.",
		}
		if err := maturity.AnnotateCommand(customPolicies, metadata); err != nil {
			return nil, err
		}
		root.AddCommand(customPolicies)
		root.AddCommand(newGetAIGatewayPoliciesCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayAgentsCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayConsumersCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayConsumerCredentialsCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayConsumerGroupsCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayModelsCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayMCPServersCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayConfigStoresCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayVaultsCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayDatastoresCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayNodesCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayDataPlaneCertificatesCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayCertificatesCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewayCACertificatesCmd(verb, addParentFlags, parentPreRun))
		root.AddCommand(newGetAIGatewaySNIsCmd(verb, addParentFlags, parentPreRun))
		return root, nil
	}

	return &baseCmd, nil
}
