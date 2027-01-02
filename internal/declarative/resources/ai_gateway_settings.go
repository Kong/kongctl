package resources

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/optionalnullable"
)

func init() {
	registerChildResourceType(
		ResourceTypeAIGatewaySettings,
		func(rs *ResourceSet) *[]AIGatewaySettingsResource { return &rs.AIGatewaySettings },
		AutoExplain[AIGatewaySettingsResource](WithExplainSchemaBuilder(aiGatewaySettingsExplainNode)),
		childLoad[AIGatewaySettingsResource, AIGatewayResource]{
			family:        ResourceTypeAIGateway,
			extractOrder:  150,
			validateOrder: 170,
			validate:      validateChildRefs[AIGatewaySettingsResource],
			extract: func(_ *ResourceSet, parent *AIGatewayResource, dst *[]AIGatewaySettingsResource) {
				if parent.Settings == nil {
					return
				}
				settings := *parent.Settings
				settings.AIGateway = parent.Ref
				*dst = append(*dst, settings)
				parent.Settings = nil
			},
		},
		WithNestedSingletonSyncScope(ResourceTypeAIGateway),
		WithManagedBy(ManagedByPolicy{MaxEntries: ChildManagedByLimit}),
	)
}

// AIGatewaySettingsResource is an update-only singleton. Its parent supplies
// the only identifier. A missing record and an explicit null have different
// PATCH semantics.
type AIGatewaySettingsResource struct {
	AIGateway          string                                                                         `json:"-" yaml:"-"`
	AccessPolicyEngine optionalnullable.OptionalNullable[kkComps.AIGatewaySettingsAccessPolicyEngine] `json:"access_policy_engine,omitempty" yaml:"access_policy_engine,omitempty"` //nolint:lll
	BudgetStatus       optionalnullable.OptionalNullable[kkComps.AIGatewaySettingsBudgetStatus]       `json:"budget_status,omitempty" yaml:"budget_status,omitempty"`               //nolint:lll
	Observability      optionalnullable.OptionalNullable[kkComps.AIGatewaySettingsObservability]      `json:"observability,omitempty" yaml:"observability,omitempty"`               //nolint:lll
	Labels             map[string]string                                                              `json:"labels,omitzero" yaml:"labels,omitempty"`                              //nolint:lll
}

func (rs *ResourceSet) GetAIGatewaySettingsForGateway(ref string) *AIGatewaySettingsResource {
	for i := range rs.AIGatewaySettings {
		if rs.AIGatewaySettings[i].AIGateway == ref {
			return &rs.AIGatewaySettings[i]
		}
	}
	return nil
}

// The colon keeps this internal plan key distinct from every legal manifest ref.
func (s AIGatewaySettingsResource) GetRef() string        { return s.AIGateway + ":settings" }
func (s AIGatewaySettingsResource) GetType() ResourceType { return ResourceTypeAIGatewaySettings }
func (s AIGatewaySettingsResource) GetParentRef() *ResourceRef {
	if s.AIGateway == "" {
		return nil
	}
	return &ResourceRef{Kind: ResourceTypeAIGateway, Ref: s.AIGateway}
}
func (s AIGatewaySettingsResource) GetMoniker() string             { return s.GetRef() }
func (AIGatewaySettingsResource) GetDependencies() []ResourceRef   { return nil }
func (AIGatewaySettingsResource) GetKonnectID() string             { return "" }
func (AIGatewaySettingsResource) GetKonnectMonikerFilter() string  { return "" }
func (AIGatewaySettingsResource) TryMatchKonnectResource(any) bool { return false }
func (*AIGatewaySettingsResource) SetDefaults()                    {}

func (s AIGatewaySettingsResource) empty() bool {
	return !s.AccessPolicyEngine.IsSet() && !s.BudgetStatus.IsSet() && !s.Observability.IsSet() && s.Labels == nil
}

func (s AIGatewaySettingsResource) Validate() error {
	if s.empty() {
		return fmt.Errorf("settings must include at least one settings group or labels")
	}
	obs, _ := s.Observability.Get()
	if rule := obs.GetPayloadCapture().GetSamplingRule(); rule != nil {
		if n := utf8.RuneCountInString(*rule); n < 1 || n > 1024 {
			return fmt.Errorf("observability.payload_capture.sampling_rule must be between 1 and 1024 characters")
		}
	}
	return nil
}

func decodeAIGatewaySettings(fields map[string]any) (*AIGatewaySettingsResource, error) {
	value, present := fields[SchemaFieldSettings]
	if !present {
		return nil, nil
	}
	payload, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("settings must be an object. To reset a group, set that group to null")
	}
	if labels, ok := payload[SchemaFieldLabels]; ok && labels == nil {
		return nil, fmt.Errorf("settings.labels must be a map. Use {} to clear labels")
	}
	// Do this before decoding. Otherwise a null boolean becomes the SDK's
	// literal false default and a null label value becomes an empty string.
	for group, record := range payload {
		if nested, ok := record.(map[string]any); ok {
			if err := rejectNullSettingsFields(nested, group); err != nil {
				return nil, err
			}
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var s AIGatewaySettingsResource
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&s); err != nil {
		return nil, fmt.Errorf("invalid AI Gateway settings: %w", err)
	}
	return &s, s.Validate()
}

func rejectNullSettingsFields(fields map[string]any, path string) error {
	for key, value := range fields {
		if value == nil {
			return fmt.Errorf("settings.%s.%s cannot be null. Only a settings group can be reset", path, key)
		}
		if child, ok := value.(map[string]any); ok {
			if err := rejectNullSettingsFields(child, path+"."+key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s AIGatewaySettingsResource) MutablePayloadMap() (map[string]any, error) {
	return marshalObjectToMap(s, "AI Gateway settings")
}

// ValidateAIGatewaySettingsWrite checks stored metadata before planning or
// applying a PATCH. Settings inherit ownership and protection from the gateway.
func ValidateAIGatewaySettingsWrite(gateway string, metadata map[string]string) error {
	if err := ValidateForeignChildOwnership("AI Gateway settings", metadata); err != nil {
		return err
	}
	if metadata[ChildNamespaceKey] != "" {
		return fmt.Errorf("AI Gateway %q settings have separate namespace ownership", gateway)
	}
	if IsChildProtected(metadata) {
		return fmt.Errorf("AI Gateway %q settings are protected", gateway)
	}
	if value, ok := metadata[ChildProtectedKey]; ok && value != "false" {
		return fmt.Errorf("AI Gateway %q settings have invalid %s metadata", gateway, ChildProtectedKey)
	}
	return nil
}

// AIGatewaySettingsFromResponse exports only the records actually configured.
func AIGatewaySettingsFromResponse(current *kkComps.AIGatewaySettings) *AIGatewaySettingsResource {
	if current == nil {
		return nil
	}
	var s AIGatewaySettingsResource
	if current.AccessPolicyEngine != nil {
		s.AccessPolicyEngine = optionalnullable.From(current.AccessPolicyEngine)
	}
	if current.BudgetStatus != nil {
		s.BudgetStatus = optionalnullable.From(current.BudgetStatus)
	}
	if current.Observability != nil {
		s.Observability = optionalnullable.From(current.Observability)
	}
	if len(current.Labels) > 0 {
		s.Labels = current.Labels
	}
	if s.empty() {
		return nil
	}
	return &s
}

func aiGatewaySettingsExplainNode(_ ExplainBuildContext) (*ExplainNode, error) {
	record := func(fields ...*ExplainField) *ExplainNode {
		node := explainObject(fields...)
		node.Nullable = true
		return node
	}
	enabled := func() *ExplainField { return explainField("enabled", explainBoolNode("false"), false, true) }
	return explainObject(
		explainField(SchemaFieldAccessPolicyEngine, record(enabled()), false, true),
		explainField(
			SchemaFieldBudgetStatus,
			record(explainField("exposed", explainBoolNode("false"), false, true)),
			false,
			false,
		),
		explainField(SchemaFieldObservability, record(
			explainField("access_logs", explainObject(enabled()), false, false),
			explainField("payload_capture", explainObject(enabled(),
				explainField("sampling_rule", explainStringNode("consumer.username == 'support-bot'"), false, false),
			), false, false),
		), false, false),
		explainField(
			SchemaFieldLabels,
			&ExplainNode{Kind: explainKindObject, Additional: explainStringNode("value")},
			false,
			false,
		),
	), nil
}
