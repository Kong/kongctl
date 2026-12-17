package resources

import (
	"encoding/json"
	"fmt"
	"maps"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

const (
	aiGatewayModelProvidersField  = "model_providers"
	aiGatewayLegacyProvidersField = "providers"
)

func init() {
	registerExternalResourceType(
		ResourceTypeAIGateway,
		func(rs *ResourceSet) *[]AIGatewayResource { return &rs.AIGateways },
		AutoExplain[AIGatewayResource](
			WithExplainAliases("ai_gateways", "ai-gateway", "ai-gateways", "aigw"),
			WithExplainRecommendedFields("ref", "name", "display_name"),
			WithExplainSchemaBuilder(aiGatewayExplainNode),
		),
		ExternalResolutionRegistration{Selectors: []string{SchemaFieldName, "display_name"}},
		WithNamespace(40, func(r *AIGatewayResource) NamespaceParticipant {
			return NamespaceParticipant{
				Ref:               r.Ref,
				Label:             "ai_gateway",
				SupportsProtected: true,
				Meta:              &r.Kongctl,
				External:          r.IsExternal(),
			}
		}),
		WithRootSyncScope(),
		withCollectionValidation(60, aiGatewayCollectionValidation),
		withChildValidationPhase(70),
	)
}

func (a *AIGatewayResource) GetExternalBlock() *ExternalBlock { return a.External }

func aiGatewayCollectionValidation(rs *ResourceSet) func(*AIGatewayResource) error {
	namesByNamespace := make(map[string]string)
	return func(gateway *AIGatewayResource) error {
		if err := validateCollectionResource(rs, gateway); err != nil {
			return err
		}
		if gateway.IsExternal() {
			return nil
		}
		namespace := GetNamespace(gateway.Kongctl)
		nameKey := namespace + "\x00" + gateway.Name
		if existingRef, exists := namesByNamespace[nameKey]; exists {
			return fmt.Errorf(
				"duplicate ai_gateway name '%s' in namespace '%s' (ref: %s conflicts with ref: %s)",
				gateway.Name, namespace, gateway.GetRef(), existingRef,
			)
		}
		namesByNamespace[nameKey] = gateway.GetRef()
		return nil
	}
}

// AIGatewayResource represents a Konnect AI Gateway in declarative configuration.
type AIGatewayResource struct {
	BaseResource `yaml:",inline" json:",inline"`
	kkComps.CreateAIGatewayRequest
	External              *ExternalBlock                          `yaml:"_external,omitempty" json:"_external,omitempty"`
	Settings              *AIGatewaySettingsResource              `json:"settings,omitempty" yaml:"settings,omitempty"`
	Providers             []AIGatewayProviderResource             `yaml:"model_providers,omitempty" json:"model_providers,omitempty"`         //nolint:lll
	AuthStrategies        []AIGatewayAuthStrategyResource         `yaml:"auth_strategies,omitempty" json:"auth_strategies,omitempty"`         //nolint:lll
	CustomPolicies        []AIGatewayCustomPolicyResource         `yaml:"custom_policies,omitempty"         json:"custom_policies,omitempty"` //nolint:lll
	Policies              []AIGatewayPolicyResource               `yaml:"policies,omitempty" json:"policies,omitempty"`
	Agents                []AIGatewayAgentResource                `yaml:"agents,omitempty" json:"agents,omitempty"`
	Consumers             []AIGatewayConsumerResource             `yaml:"consumers,omitempty" json:"consumers,omitempty"`
	ConsumerGroups        []AIGatewayConsumerGroupResource        `yaml:"consumer_groups,omitempty" json:"consumer_groups,omitempty"` //nolint:lll
	Models                []AIGatewayModelResource                `yaml:"models,omitempty"    json:"models,omitempty"`
	MCPServers            []AIGatewayMCPServerResource            `yaml:"mcp_servers,omitempty" json:"mcp_servers,omitempty"`     //nolint:lll
	ConfigStores          []AIGatewayConfigStoreResource          `yaml:"config_stores,omitempty" json:"config_stores,omitempty"` //nolint:lll
	Vaults                []AIGatewayVaultResource                `yaml:"vaults,omitempty" json:"vaults,omitempty"`
	Datastores            []AIGatewayDatastoreResource            `yaml:"datastores,omitempty" json:"datastores,omitempty"`
	DataPlaneCertificates []AIGatewayDataPlaneCertificateResource `yaml:"data_plane_certificates,omitempty" json:"data_plane_certificates,omitempty"` //nolint:lll
	Certificates          []AIGatewayCertificateResource          `yaml:"certificates,omitempty" json:"certificates,omitempty"`                       //nolint:lll
	CACertificates        []AIGatewayCACertificateResource        `yaml:"ca_certificates,omitempty" json:"ca_certificates,omitempty"`                 //nolint:lll
	SNIs                  []AIGatewaySNIResource                  `yaml:"snis,omitempty" json:"snis,omitempty"`
}

func (a AIGatewayResource) MarshalJSON() ([]byte, error) {
	payload, err := a.aiGatewayDeclarativePayload()
	if err != nil {
		return nil, err
	}
	return json.Marshal(payload)
}

// MarshalYAML ensures YAML output mirrors the custom JSON encoding.
func (a AIGatewayResource) MarshalYAML() (any, error) {
	return a.aiGatewayDeclarativePayload()
}

type aiGatewayAlias struct {
	MinRuntimeVersion  *string `json:"min_runtime_version,omitempty" yaml:"min_runtime_version,omitempty"`
	RuntimeAutoUpgrade *bool   `json:"runtime_auto_upgrade,omitempty" yaml:"runtime_auto_upgrade,omitempty"`

	Ref         string                      `json:"ref"                   yaml:"ref"`
	Kongctl     *KongctlMeta                `json:"kongctl,omitempty"     yaml:"kongctl,omitempty"`
	External    *ExternalBlock              `json:"_external,omitempty"   yaml:"_external,omitempty"`
	Name        string                      `json:"name,omitempty"        yaml:"name,omitempty"`
	DisplayName string                      `json:"display_name"          yaml:"display_name"`
	Description *string                     `json:"description,omitempty" yaml:"description,omitempty"`
	ProxyURLs   []kkComps.AIGatewayProxyURL `json:"proxy_urls,omitempty"  yaml:"proxy_urls,omitempty"`
	Labels      map[string]string           `json:"labels,omitempty"      yaml:"labels,omitempty"`

	DeploymentType *kkComps.CreateAIGatewayRequestDeploymentType `json:"deployment_type,omitempty" yaml:"deployment_type,omitempty"` //nolint:lll

	Settings              *AIGatewaySettingsResource              `json:"settings,omitempty" yaml:"settings,omitempty"`
	Providers             []AIGatewayProviderResource             `json:"model_providers,omitempty" yaml:"model_providers,omitempty"`         //nolint:lll
	AuthStrategies        []AIGatewayAuthStrategyResource         `json:"auth_strategies,omitempty" yaml:"auth_strategies,omitempty"`         //nolint:lll
	CustomPolicies        []AIGatewayCustomPolicyResource         `json:"custom_policies,omitempty"         yaml:"custom_policies,omitempty"` //nolint:lll
	Policies              []AIGatewayPolicyResource               `json:"policies,omitempty"    yaml:"policies,omitempty"`
	Agents                []AIGatewayAgentResource                `json:"agents,omitempty"      yaml:"agents,omitempty"`
	Consumers             []AIGatewayConsumerResource             `json:"consumers,omitempty"   yaml:"consumers,omitempty"`
	ConsumerGroups        []AIGatewayConsumerGroupResource        `json:"consumer_groups,omitempty" yaml:"consumer_groups,omitempty"` //nolint:lll
	Models                []AIGatewayModelResource                `json:"models,omitempty"      yaml:"models,omitempty"`
	MCPServers            []AIGatewayMCPServerResource            `json:"mcp_servers,omitempty" yaml:"mcp_servers,omitempty"`     //nolint:lll
	ConfigStores          []AIGatewayConfigStoreResource          `json:"config_stores,omitempty" yaml:"config_stores,omitempty"` //nolint:lll
	Vaults                []AIGatewayVaultResource                `json:"vaults,omitempty"      yaml:"vaults,omitempty"`
	Datastores            []AIGatewayDatastoreResource            `json:"datastores,omitempty" yaml:"datastores,omitempty"`
	DataPlaneCertificates []AIGatewayDataPlaneCertificateResource `json:"data_plane_certificates,omitempty" yaml:"data_plane_certificates,omitempty"` //nolint:lll
	Certificates          []AIGatewayCertificateResource          `json:"certificates,omitempty" yaml:"certificates,omitempty"`                       //nolint:lll
	CACertificates        []AIGatewayCACertificateResource        `json:"ca_certificates,omitempty" yaml:"ca_certificates,omitempty"`                 //nolint:lll
	SNIs                  []AIGatewaySNIResource                  `json:"snis,omitempty" yaml:"snis,omitempty"`
}

func (a AIGatewayResource) aiGatewayAlias() aiGatewayAlias {
	return aiGatewayAlias{
		MinRuntimeVersion:     a.MinRuntimeVersion,
		RuntimeAutoUpgrade:    a.RuntimeAutoUpgrade,
		Ref:                   a.Ref,
		Kongctl:               a.Kongctl,
		External:              a.External,
		Name:                  a.Name,
		DisplayName:           a.DisplayName,
		DeploymentType:        a.DeploymentType,
		Description:           a.Description,
		ProxyURLs:             a.ProxyUrls,
		Labels:                a.Labels,
		Settings:              a.Settings,
		Providers:             a.Providers,
		AuthStrategies:        a.AuthStrategies,
		CustomPolicies:        a.CustomPolicies,
		Policies:              a.Policies,
		Agents:                a.Agents,
		Consumers:             a.Consumers,
		ConsumerGroups:        a.ConsumerGroups,
		Models:                a.Models,
		MCPServers:            a.MCPServers,
		ConfigStores:          a.ConfigStores,
		Vaults:                a.Vaults,
		Datastores:            a.Datastores,
		DataPlaneCertificates: a.DataPlaneCertificates,
		Certificates:          a.Certificates,
		CACertificates:        a.CACertificates,
		SNIs:                  a.SNIs,
	}
}

func (a AIGatewayResource) aiGatewayDeclarativePayload() (map[string]any, error) {
	return marshalObjectToMap(a.aiGatewayAlias(), "AI Gateway declarative payload")
}

// UnmarshalYAML decodes AI Gateway fields explicitly because the SDK request
// type only carries JSON tags.
func (a *AIGatewayResource) UnmarshalYAML(unmarshal func(any) error) error {
	var fields map[string]any
	if err := unmarshal(&fields); err != nil {
		return err
	}
	if _, ok := fields[aiGatewayLegacyProvidersField]; ok {
		return fmt.Errorf(
			"ai_gateways.%s is not supported; use ai_gateways.%s",
			aiGatewayLegacyProvidersField,
			aiGatewayModelProvidersField,
		)
	}
	request, err := aiGatewayRequestFromDeclarativeFields(fields)
	if err != nil {
		return err
	}

	var raw struct {
		Ref                   string                                  `yaml:"ref"`
		Kongctl               *KongctlMeta                            `yaml:"kongctl,omitempty"`
		External              *ExternalBlock                          `yaml:"_external,omitempty"`
		Name                  string                                  `yaml:"name,omitempty"`
		DisplayName           string                                  `yaml:"display_name"`
		Description           *string                                 `yaml:"description,omitempty"`
		ProxyURLs             []kkComps.AIGatewayProxyURL             `yaml:"proxy_urls,omitempty"`
		Labels                map[string]string                       `yaml:"labels,omitempty"`
		Providers             []AIGatewayProviderResource             `yaml:"model_providers,omitempty"`
		AuthStrategies        []AIGatewayAuthStrategyResource         `yaml:"auth_strategies,omitempty"`
		CustomPolicies        []AIGatewayCustomPolicyResource         `yaml:"custom_policies,omitempty"`
		Policies              []AIGatewayPolicyResource               `yaml:"policies,omitempty"`
		Agents                []AIGatewayAgentResource                `yaml:"agents,omitempty"`
		Consumers             []AIGatewayConsumerResource             `yaml:"consumers,omitempty"`
		ConsumerGroups        []AIGatewayConsumerGroupResource        `yaml:"consumer_groups,omitempty"`
		Models                []AIGatewayModelResource                `yaml:"models,omitempty"`
		MCPServers            []AIGatewayMCPServerResource            `yaml:"mcp_servers,omitempty"`
		ConfigStores          []AIGatewayConfigStoreResource          `yaml:"config_stores,omitempty"`
		Vaults                []AIGatewayVaultResource                `yaml:"vaults,omitempty"`
		Datastores            []AIGatewayDatastoreResource            `yaml:"datastores,omitempty"`
		DataPlaneCertificates []AIGatewayDataPlaneCertificateResource `yaml:"data_plane_certificates,omitempty"`
		Certificates          []AIGatewayCertificateResource          `yaml:"certificates,omitempty"`
		CACertificates        []AIGatewayCACertificateResource        `yaml:"ca_certificates,omitempty"`
		SNIs                  []AIGatewaySNIResource                  `yaml:"snis,omitempty"`
	}
	if err := unmarshal(&raw); err != nil {
		return err
	}

	a.BaseResource = BaseResource{
		Ref:     raw.Ref,
		Kongctl: raw.Kongctl,
	}
	a.External = raw.External
	a.CreateAIGatewayRequest = request
	a.Settings, err = decodeAIGatewaySettings(fields)
	if err != nil {
		return err
	}
	a.Providers = raw.Providers
	a.AuthStrategies = raw.AuthStrategies
	a.CustomPolicies = raw.CustomPolicies
	a.Policies = raw.Policies
	a.Agents = raw.Agents
	a.Consumers = raw.Consumers
	a.ConsumerGroups = raw.ConsumerGroups
	a.Models = raw.Models
	a.MCPServers = raw.MCPServers
	a.ConfigStores = raw.ConfigStores
	a.Vaults = raw.Vaults
	a.Datastores = raw.Datastores
	a.DataPlaneCertificates = raw.DataPlaneCertificates
	a.Certificates = raw.Certificates
	a.CACertificates = raw.CACertificates
	a.SNIs = raw.SNIs

	return nil
}

// UnmarshalJSON decodes AI Gateways explicitly because YAML loading goes
// through JSON tags and the embedded SDK request type has a custom unmarshaler.
func (a *AIGatewayResource) UnmarshalJSON(data []byte) error {
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if _, ok := fields[aiGatewayLegacyProvidersField]; ok {
		return fmt.Errorf(
			"ai_gateways.%s is not supported; use ai_gateways.%s",
			aiGatewayLegacyProvidersField,
			aiGatewayModelProvidersField,
		)
	}
	request, err := aiGatewayRequestFromDeclarativeFields(fields)
	if err != nil {
		return err
	}

	var raw struct {
		Ref                   string                                  `json:"ref"`
		Kongctl               *KongctlMeta                            `json:"kongctl,omitempty"`
		External              *ExternalBlock                          `json:"_external,omitempty"`
		Name                  string                                  `json:"name,omitempty"`
		DisplayName           string                                  `json:"display_name"`
		Description           *string                                 `json:"description,omitempty"`
		ProxyURLs             []kkComps.AIGatewayProxyURL             `json:"proxy_urls,omitempty"`
		Labels                map[string]string                       `json:"labels,omitempty"`
		Providers             []AIGatewayProviderResource             `json:"model_providers,omitempty"`
		AuthStrategies        []AIGatewayAuthStrategyResource         `json:"auth_strategies,omitempty"`
		CustomPolicies        []AIGatewayCustomPolicyResource         `json:"custom_policies,omitempty"`
		Policies              []AIGatewayPolicyResource               `json:"policies,omitempty"`
		Agents                []AIGatewayAgentResource                `json:"agents,omitempty"`
		Consumers             []AIGatewayConsumerResource             `json:"consumers,omitempty"`
		ConsumerGroups        []AIGatewayConsumerGroupResource        `json:"consumer_groups,omitempty"`
		Models                []AIGatewayModelResource                `json:"models,omitempty"`
		MCPServers            []AIGatewayMCPServerResource            `json:"mcp_servers,omitempty"`
		ConfigStores          []AIGatewayConfigStoreResource          `json:"config_stores,omitempty"`
		Vaults                []AIGatewayVaultResource                `json:"vaults,omitempty"`
		Datastores            []AIGatewayDatastoreResource            `json:"datastores,omitempty"`
		DataPlaneCertificates []AIGatewayDataPlaneCertificateResource `json:"data_plane_certificates,omitempty"`
		Certificates          []AIGatewayCertificateResource          `json:"certificates,omitempty"`
		CACertificates        []AIGatewayCACertificateResource        `json:"ca_certificates,omitempty"`
		SNIs                  []AIGatewaySNIResource                  `json:"snis,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	a.BaseResource = BaseResource{
		Ref:     raw.Ref,
		Kongctl: raw.Kongctl,
	}
	a.External = raw.External
	a.CreateAIGatewayRequest = request
	a.Settings, err = decodeAIGatewaySettings(fields)
	if err != nil {
		return err
	}
	a.Providers = raw.Providers
	a.AuthStrategies = raw.AuthStrategies
	a.CustomPolicies = raw.CustomPolicies
	a.Policies = raw.Policies
	a.Agents = raw.Agents
	a.Consumers = raw.Consumers
	a.ConsumerGroups = raw.ConsumerGroups
	a.Models = raw.Models
	a.MCPServers = raw.MCPServers
	a.ConfigStores = raw.ConfigStores
	a.Vaults = raw.Vaults
	a.Datastores = raw.Datastores
	a.DataPlaneCertificates = raw.DataPlaneCertificates
	a.Certificates = raw.Certificates
	a.CACertificates = raw.CACertificates
	a.SNIs = raw.SNIs

	return nil
}

func aiGatewayRequestFromDeclarativeFields(
	fields map[string]any,
) (kkComps.CreateAIGatewayRequest, error) {
	payload := maps.Clone(fields)
	for _, field := range []string{
		SchemaFieldRef,
		SchemaFieldKongctl,
		"_external",
		SchemaFieldSettings,
		aiGatewayModelProvidersField,
		SchemaFieldAuthStrategies,
		"custom_policies",
		"policies",
		"agents",
		"consumers",
		"consumer_groups",
		"models",
		"mcp_servers",
		"config_stores",
		"vaults",
		"data_plane_certificates",
		"certificates",
		"ca_certificates",
		"snis",
	} {
		delete(payload, field)
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return kkComps.CreateAIGatewayRequest{}, fmt.Errorf(
			"failed to encode AI Gateway request fields: %w",
			err,
		)
	}
	var request kkComps.CreateAIGatewayRequest
	if err := json.Unmarshal(data, &request); err != nil {
		return kkComps.CreateAIGatewayRequest{}, fmt.Errorf(
			"failed to decode AI Gateway request fields: %w",
			err,
		)
	}
	if _, present := fields["runtime_auto_upgrade"]; !present {
		request.RuntimeAutoUpgrade = nil
	}
	return request, nil
}

// GetType returns the resource type.
func (a AIGatewayResource) GetType() ResourceType {
	return ResourceTypeAIGateway
}

// GetMoniker returns the resource moniker.
func (a AIGatewayResource) GetMoniker() string {
	return a.Name
}

// GetDependencies returns references to other resources this gateway depends on.
func (a AIGatewayResource) GetDependencies() []ResourceRef {
	return []ResourceRef{}
}

// IsExternal returns true if this AI Gateway is externally managed.
func (a AIGatewayResource) IsExternal() bool {
	return a.External != nil && a.External.IsExternal()
}

// GetLabels returns the labels for this resource.
func (a AIGatewayResource) GetLabels() map[string]string {
	return a.Labels
}

// SetLabels sets the labels for this resource.
func (a *AIGatewayResource) SetLabels(labels map[string]string) {
	a.Labels = labels
}

// Validate ensures the AI Gateway resource is valid.
func (a AIGatewayResource) Validate() error {
	if err := ValidateRef(a.Ref); err != nil {
		return fmt.Errorf("invalid AI Gateway ref: %w", err)
	}
	if a.External != nil {
		if err := a.External.Validate(); err != nil {
			return fmt.Errorf("invalid _external block: %w", err)
		}
		return nil
	}
	if a.Name == "" {
		return fmt.Errorf("name is required for AI Gateway %s", a.Ref)
	}
	if a.DisplayName == "" {
		return fmt.Errorf("display_name is required for AI Gateway %s", a.Ref)
	}
	return nil
}

// SetDefaults applies default values to AI Gateway resource.
func (a *AIGatewayResource) SetDefaults() {
	if a.DisplayName == "" {
		a.DisplayName = a.Name
	}
	for i := range a.Providers {
		a.Providers[i].SetDefaults()
	}
	for i := range a.CustomPolicies {
		a.CustomPolicies[i].SetDefaults()
	}
	for i := range a.Policies {
		a.Policies[i].SetDefaults()
	}
	for i := range a.Agents {
		a.Agents[i].SetDefaults()
	}
	for i := range a.Consumers {
		a.Consumers[i].SetDefaults()
	}
	for i := range a.ConsumerGroups {
		a.ConsumerGroups[i].SetDefaults()
	}
	for i := range a.Models {
		a.Models[i].SetDefaults()
	}
	for i := range a.MCPServers {
		a.MCPServers[i].SetDefaults()
	}
	for i := range a.ConfigStores {
		a.ConfigStores[i].SetDefaults()
	}
	for i := range a.Vaults {
		a.Vaults[i].SetDefaults()
	}
	for i := range a.Datastores {
		a.Datastores[i].SetDefaults()
	}
	for i := range a.DataPlaneCertificates {
		a.DataPlaneCertificates[i].SetDefaults()
	}
	for i := range a.Certificates {
		a.Certificates[i].SetDefaults()
	}
	for i := range a.CACertificates {
		a.CACertificates[i].SetDefaults()
	}
	for i := range a.SNIs {
		a.SNIs[i].SetDefaults()
	}
}

// GetKonnectMonikerFilter returns the filter string for Konnect API lookup.
func (a AIGatewayResource) GetKonnectMonikerFilter() string {
	if a.IsExternal() {
		return ""
	}
	return a.BaseResource.GetKonnectMonikerFilter(a.Name)
}

// TryMatchKonnectResource attempts to match this resource with a Konnect resource.
func (a *AIGatewayResource) TryMatchKonnectResource(konnectResource any) bool {
	if a.IsExternal() {
		if id, ok := tryMatchByNameWithExternal(a.Name, konnectResource, matchOptions{}, a.External); ok {
			a.SetKonnectID(id)
			return true
		}
	}
	if id := tryMatchByField(konnectResource, "Name", a.Name); id != "" {
		a.SetKonnectID(id)
		return true
	}
	return false
}

func aiGatewayExplainNode(_ ExplainBuildContext) (*ExplainNode, error) {
	return explainObject(
		explainResourceRefField(),
		explainKongctlField(),
		explainExternalField(),
		explainField("name", explainStringNode("my-ai-gateway"), true, true),
		explainField("display_name", explainStringNode("My AI Gateway"), true, true),
		explainField(
			"description",
			&ExplainNode{Kind: explainKindString, Nullable: true},
			false,
			false,
		),
		explainField("deployment_type", explainStringNode("hybrid"), false, false),
		explainField("min_runtime_version", explainStringNode("2.1"), false, false),
		explainField("runtime_auto_upgrade", explainBoolNode("true"), false, false),
		explainField("proxy_urls", explainArrayOf(explainObject(
			explainField("host", explainStringNode("proxy.example.com"), true, true),
			explainField(
				"port",
				&ExplainNode{Kind: explainKindInteger, Literal: "443"},
				true,
				true,
			),
			explainField("protocol", explainStringNode("https"), true, true),
		)), false, false),
		explainField("labels", &ExplainNode{
			Kind:       explainKindObject,
			Additional: explainStringNode("value"),
		}, false, false),
		explainField(SchemaFieldSettings, inlineExplainNode(aiGatewaySettingsExplainNode), false, false),
		explainField(
			"model_providers",
			explainArrayOf(inlineExplainNode(aiGatewayProviderExplainNode)),
			false,
			false,
		),
		explainField(
			SchemaFieldAuthStrategies,
			explainArrayOf(aiGatewayAuthStrategyInlineExplainNode()),
			false,
			false,
		),
		explainField(
			"custom_policies",
			explainArrayOf(inlineExplainNode(aiGatewayCustomPolicyExplainNode)),
			false,
			false,
		),
		explainField(
			"policies",
			explainArrayOf(inlineExplainNode(aiGatewayPolicyExplainNode)),
			false,
			false,
		),
		explainField(
			"agents",
			explainArrayOf(inlineExplainNode(aiGatewayAgentExplainNode)),
			false,
			false,
		),
		explainField(
			"consumers",
			explainArrayOf(inlineExplainNode(aiGatewayConsumerExplainNode)),
			false,
			false,
		),
		explainField(
			"consumer_groups",
			explainArrayOf(inlineExplainNode(aiGatewayConsumerGroupExplainNode)),
			false,
			false,
		),
		explainField("models", explainArrayOf(&ExplainNode{Kind: explainKindObject}), false, false),
		explainField(
			"mcp_servers",
			explainArrayOf(inlineExplainNode(aiGatewayMCPServerExplainNode)),
			false,
			false,
		),
		explainField(
			"config_stores",
			explainArrayOf(inlineExplainNode(aiGatewayConfigStoreExplainNode)),
			false,
			false,
		),
		explainField(
			"vaults",
			explainArrayOf(inlineExplainNode(aiGatewayVaultExplainNode)),
			false,
			false,
		),
		explainField(
			"datastores",
			explainArrayOf(inlineExplainNode(aiGatewayDatastoreExplainNode)),
			false,
			false,
		),
		explainField(
			"data_plane_certificates",
			explainArrayOf(inlineExplainNode(aiGatewayDataPlaneCertificateExplainNode)),
			false,
			false,
		),
		explainField(
			"certificates",
			explainArrayOf(&ExplainNode{Kind: explainKindObject}),
			false,
			false,
		),
		explainField(
			"ca_certificates",
			explainArrayOf(&ExplainNode{Kind: explainKindObject}),
			false,
			false,
		),
		explainField("snis", explainArrayOf(&ExplainNode{Kind: explainKindObject}), false, false),
	), nil
}

func explainExternalField() *ExplainField {
	return explainField("_external", explainObject(
		explainField("id", explainStringNode("00000000-0000-0000-0000-000000000000"), false, false),
		explainField("selector", explainObject(
			explainField("matchFields", &ExplainNode{
				Kind:       explainKindObject,
				Additional: explainStringNode("value"),
			}, true, true),
		), false, false),
	), false, false)
}

func inlineExplainNode(builder func(ExplainBuildContext) (*ExplainNode, error)) *ExplainNode {
	node, err := builder(ExplainBuildContext{})
	if err != nil {
		return explainObject()
	}
	return node
}
