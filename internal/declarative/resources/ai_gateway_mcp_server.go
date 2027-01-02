package resources

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

const aiGatewayMCPServerConversionOnlyAccessMessage = `AI Gateway MCP Server field "access" is not supported ` +
	`when type is "conversion-only"`

const aiGatewayMCPServerUpstreamServerAccessMessage = `AI Gateway MCP Server field "access" is not supported ` +
	`when type is "upstream-server"; configure access on individual tools instead`

const (
	aiGatewayMCPServerFieldID          = "id"
	aiGatewayMCPServerFieldName        = "name"
	aiGatewayMCPServerFieldType        = "type"
	aiGatewayMCPServerFieldDisplayName = "display_name"
	aiGatewayMCPServerFieldEnabled     = "enabled"
	aiGatewayMCPServerFieldLabels      = "labels"
	aiGatewayMCPServerFieldUpdatedAt   = "updated_at"
)

func init() {
	registerAIGatewayChildResource(
		ResourceTypeAIGatewayMCPServer,
		func(rs *ResourceSet) *[]AIGatewayMCPServerResource { return &rs.AIGatewayMCPServers },
		AutoExplain[AIGatewayMCPServerResource](
			WithExplainAliases(
				"ai_gateway_mcp_servers",
				"ai-gateway-mcp-server",
				"ai-gateway-mcp-servers",
				"ai_gateway.mcp_servers",
				"aigw-mcp-server",
			),
			WithExplainRecommendedFields(
				"ref",
				SchemaFieldAIGateway,
				"type",
				"name",
				"display_name",
				"config",
				"tools",
			),
			WithExplainSchemaBuilder(aiGatewayMCPServerExplainNode),
		),
		aiGatewayChildLoad[AIGatewayMCPServerResource]{
			extractOrder:  80,
			validateOrder: 90,
			nested:        func(gateway *AIGatewayResource) *[]AIGatewayMCPServerResource { return &gateway.MCPServers },
			setParent:     func(child *AIGatewayMCPServerResource, ref string) { child.AIGateway = ref },
		},
		WithAIGatewayOwnedChildNamespace(47, ResourceTypeAIGatewayMCPServer,
			func(g *AIGatewayResource) *[]AIGatewayMCPServerResource { return &g.MCPServers },
			func(r *AIGatewayMCPServerResource) *BaseResource { return &r.BaseResource },
			func(r *AIGatewayMCPServerResource) string { return r.AIGateway }),
		WithManagedBy(ManagedByPolicy{MaxEntries: 5}),
		WithChildSyncScope(
			ResourceTypeAIGateway,
			WithEmptyRootCollectionError(90, "each MCP Server must declare an ai_gateway parent"),
		),
	)
}

// AIGatewayMCPServerResource represents an MCP Server nested under a Konnect AI Gateway.
type AIGatewayMCPServerResource struct {
	BaseResource `       yaml:",inline"              json:",inline"`
	// Parent AI Gateway reference for root-level declarations.
	AIGateway string `yaml:"ai_gateway,omitempty" json:"ai_gateway,omitempty"`

	kkComps.CreateAIGatewayMCPServerRequest `yaml:",inline" json:",inline"`
}

func (a AIGatewayMCPServerResource) GetType() ResourceType {
	return ResourceTypeAIGatewayMCPServer
}

func (a AIGatewayMCPServerResource) GetMoniker() string {
	return a.Name()
}

func (a AIGatewayMCPServerResource) GetDependencies() []ResourceRef {
	if a.AIGateway == "" {
		return nil
	}
	return []ResourceRef{{Kind: ResourceTypeAIGateway, Ref: NormalizeResourceRef(a.AIGateway)}}
}

func (a AIGatewayMCPServerResource) GetParentRef() *ResourceRef {
	if a.AIGateway == "" {
		return nil
	}
	return &ResourceRef{Kind: ResourceTypeAIGateway, Ref: NormalizeResourceRef(a.AIGateway)}
}

func (a AIGatewayMCPServerResource) GetReferenceFieldMappings() map[string]string {
	if a.AIGateway == "" {
		return nil
	}
	return map[string]string{SchemaFieldAIGateway: string(ResourceTypeAIGateway)}
}

func (a AIGatewayMCPServerResource) Validate() error {
	if err := ValidateRef(a.Ref); err != nil {
		return fmt.Errorf("invalid AI Gateway MCP Server ref: %w", err)
	}
	if err := validateChildDeclarationManagedBy(
		aiGatewayPolicyStringMapField(a.CreateRequest(), "managed_by"), a.Kongctl,
	); err != nil {
		return err
	}
	if a.AIGateway == "" {
		return fmt.Errorf("ai_gateway is required for AI Gateway MCP Server %s", a.Ref)
	}
	if a.Name() == "" {
		return fmt.Errorf("name is required for AI Gateway MCP Server %s", a.Ref)
	}
	if a.DisplayName() == "" {
		return fmt.Errorf("display_name is required for AI Gateway MCP Server %s", a.Ref)
	}
	if a.MCPServerType() == "" {
		return fmt.Errorf("type is required for AI Gateway MCP Server %s", a.Ref)
	}
	if !a.hasPayload() {
		return fmt.Errorf("AI Gateway MCP Server %s must specify a valid MCP Server payload", a.Ref)
	}
	switch a.MCPServerType() {
	case "conversion-only":
		if len(a.AIGatewayMCPServerConversionOnly.Tools) == 0 {
			return fmt.Errorf(
				"tools must contain at least one entry for conversion-only AI Gateway MCP Server %s",
				a.Ref,
			)
		}
	case "conversion-listener":
		if len(a.AIGatewayMCPServerConversionListener.Tools) == 0 {
			return fmt.Errorf(
				"tools must contain at least one entry for conversion-listener AI Gateway MCP Server %s",
				a.Ref,
			)
		}
	}
	switch a.MCPServerType() {
	case "conversion-only":
		cfg := a.AIGatewayMCPServerConversionOnly.Config
		if err := ValidateAIGatewayUpstreamTargetsConfig(
			"AI Gateway MCP Server", a.Ref,
			cfg.URL != nil && *cfg.URL != "", len(cfg.Targets) > 0,
			cfg.Balancer != nil, cfg.Protocol != nil, cfg.Path != nil,
		); err != nil {
			return err
		}
	case "conversion-listener":
		cfg := a.AIGatewayMCPServerConversionListener.Config
		if err := ValidateAIGatewayUpstreamTargetsConfig(
			"AI Gateway MCP Server", a.Ref,
			cfg.URL != nil && *cfg.URL != "", len(cfg.Targets) > 0,
			cfg.Balancer != nil, cfg.Protocol != nil, cfg.Path != nil,
		); err != nil {
			return err
		}
	case "passthrough-listener":
		cfg := a.AIGatewayMCPServerPassthroughListener.Config
		if err := ValidateAIGatewayUpstreamTargetsConfig(
			"AI Gateway MCP Server", a.Ref,
			cfg.URL != nil && *cfg.URL != "", len(cfg.Targets) > 0,
			cfg.Balancer != nil, cfg.Protocol != nil, cfg.Path != nil,
		); err != nil {
			return err
		}
	case "upstream-server":
		cfg := a.AIGatewayMCPServerUpstreamServer.Config
		if err := ValidateAIGatewayUpstreamTargetsConfig(
			"AI Gateway MCP Server", a.Ref,
			cfg.URL != nil && *cfg.URL != "", len(cfg.Targets) > 0,
			cfg.Balancer != nil, cfg.Protocol != nil, cfg.Path != nil,
		); err != nil {
			return err
		}
	}
	payload, err := a.PayloadMap()
	if err != nil {
		return err
	}
	rawStores, hasStores := payload["datastores"]
	var stores []kkComps.AIGatewayDatastoreRef
	if hasStores {
		data, err := json.Marshal(rawStores)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &stores); err != nil {
			return err
		}
		if stores == nil {
			stores = []kkComps.AIGatewayDatastoreRef{}
		}
	}
	if err := validateAIGatewayTokenVault(stores, payload["token_vault"] != nil); err != nil {
		return err
	}
	if vault, ok := payload["token_vault"].(map[string]any); ok && vault["provider"] == "" {
		return fmt.Errorf("token_vault.provider is required")
	}

	if raw := payload["rate_limiting"]; raw != nil {
		data, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		var rate kkComps.AIGatewayMCPServerRateLimiting
		if err := json.Unmarshal(data, &rate); err != nil {
			return err
		}
		if err := validateAIGatewayMCPRateLimiting(rate); err != nil {
			return err
		}
	}

	return nil
}

func (a *AIGatewayMCPServerResource) SetDefaults() {
	if a == nil || !a.hasPayload() {
		return
	}

	// Defaults are best-effort; validation and planning surface malformed payloads through PayloadMap.
	payload, err := a.PayloadMap()
	if err != nil {
		return
	}
	if a.Ref == "" {
		if name, _ := payload[aiGatewayMCPServerFieldName].(string); name != "" {
			a.Ref = name
		}
	}
	if displayName, _ := payload[aiGatewayMCPServerFieldDisplayName].(string); displayName == "" {
		if name, _ := payload[aiGatewayMCPServerFieldName].(string); name != "" {
			payload[aiGatewayMCPServerFieldDisplayName] = name
		}
	}
	if _, ok := payload[aiGatewayMCPServerFieldEnabled]; !ok {
		payload[aiGatewayMCPServerFieldEnabled] = true
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	var req kkComps.CreateAIGatewayMCPServerRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return
	}
	a.CreateAIGatewayMCPServerRequest = req
}

func (a AIGatewayMCPServerResource) GetKonnectMonikerFilter() string {
	return a.BaseResource.GetKonnectMonikerFilter(a.Name())
}

func (a *AIGatewayMCPServerResource) TryMatchKonnectResource(konnectResource any) bool {
	name := a.Name()
	if name == "" {
		return false
	}
	id := AIGatewayMCPServerID(konnectResource)
	if id != "" && AIGatewayMCPServerName(konnectResource) == name {
		a.SetKonnectID(id)
		return true
	}
	return false
}

func (a AIGatewayMCPServerResource) Name() string {
	return aiGatewayStringField(a.CreateAIGatewayMCPServerRequest, aiGatewayMCPServerFieldName)
}

func (a AIGatewayMCPServerResource) DisplayName() string {
	return aiGatewayStringField(a.CreateAIGatewayMCPServerRequest, aiGatewayMCPServerFieldDisplayName)
}

func (a AIGatewayMCPServerResource) MCPServerType() string {
	if a.Type != "" {
		return string(a.Type)
	}
	return aiGatewayStringField(a.CreateAIGatewayMCPServerRequest, aiGatewayMCPServerFieldType)
}

func (a AIGatewayMCPServerResource) CreateRequest() kkComps.CreateAIGatewayMCPServerRequest {
	return a.CreateAIGatewayMCPServerRequest
}

func (a AIGatewayMCPServerResource) UpdateRequest() kkComps.UpdateAIGatewayMCPServerRequest {
	// UpdateRequest is best-effort for legacy callers; MutablePayloadMap surfaces payload errors to planners.
	payload, err := a.PayloadMap()
	if err != nil || len(payload) == 0 {
		return kkComps.UpdateAIGatewayMCPServerRequest{}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return kkComps.UpdateAIGatewayMCPServerRequest{}
	}
	var req kkComps.UpdateAIGatewayMCPServerRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return kkComps.UpdateAIGatewayMCPServerRequest{}
	}
	return req
}

func (a AIGatewayMCPServerResource) PayloadMap() (map[string]any, error) {
	if !a.hasPayload() {
		return map[string]any{}, nil
	}
	return marshalObjectToMap(a.CreateRequest(), "AI Gateway MCP Server payload")
}

func (a AIGatewayMCPServerResource) MutablePayloadMap() (map[string]any, error) {
	payload, err := a.PayloadMap()
	if err != nil {
		return nil, err
	}
	stripAIGatewayMCPServerServerFields(payload)
	normalizeAIGatewayAuthStrategyAccess(payload)
	return payload, nil
}

func (a AIGatewayMCPServerResource) hasPayload() bool {
	return a.AIGatewayMCPServerConversionOnly != nil ||
		a.AIGatewayMCPServerConversionListener != nil ||
		a.AIGatewayMCPServerListener != nil ||
		a.AIGatewayMCPServerPassthroughListener != nil ||
		a.AIGatewayMCPServerUpstreamServer != nil
}

func (a AIGatewayMCPServerResource) MarshalJSON() ([]byte, error) {
	payload, err := a.PayloadMap()
	if err != nil {
		return nil, err
	}
	payload[SchemaFieldRef] = a.Ref
	if a.Kongctl != nil {
		payload[SchemaFieldKongctl] = a.Kongctl
	}
	if a.AIGateway != "" {
		payload[SchemaFieldAIGateway] = a.AIGateway
	}
	return json.Marshal(payload)
}

func (a AIGatewayMCPServerResource) MarshalYAML() (any, error) {
	payload, err := a.PayloadMap()
	if err != nil {
		return nil, err
	}
	payload[SchemaFieldRef] = a.Ref
	if a.Kongctl != nil {
		payload[SchemaFieldKongctl] = a.Kongctl
	}
	if a.AIGateway != "" {
		payload[SchemaFieldAIGateway] = a.AIGateway
	}
	return payload, nil
}

func (a *AIGatewayMCPServerResource) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	var meta struct {
		Ref       string       `json:"ref"`
		AIGateway string       `json:"ai_gateway,omitempty"`
		Kongctl   *KongctlMeta `json:"kongctl,omitempty"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return err
	}

	delete(raw, SchemaFieldRef)
	delete(raw, SchemaFieldAIGateway)
	delete(raw, SchemaFieldKongctl)
	if err := rejectLegacyAIGatewayMCPServerAccessFields(raw); err != nil {
		return err
	}
	if err := rejectUnsupportedAIGatewayMCPServerAccess(raw); err != nil {
		return err
	}
	if err := validateAIGatewayMCPServerACLs(raw); err != nil {
		return err
	}

	payload, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	var req kkComps.CreateAIGatewayMCPServerRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return err
	}

	a.BaseResource = BaseResource{Ref: meta.Ref, Kongctl: meta.Kongctl}
	a.AIGateway = meta.AIGateway
	a.CreateAIGatewayMCPServerRequest = req
	return nil
}

// ValidateAIGatewayMCPServerACLs checks server-level ACL exclusivity before SDK union decoding.
func ValidateAIGatewayMCPServerACLs(payload map[string]any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("invalid MCP Server payload: %w", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("invalid MCP Server payload: %w", err)
	}
	return validateAIGatewayMCPServerACLs(raw)
}

func validateAIGatewayMCPServerACLs(raw map[string]json.RawMessage) error {
	data := raw["access"]
	if len(data) == 0 {
		return nil
	}
	var access map[string]json.RawMessage
	if err := json.Unmarshal(data, &access); err != nil {
		return fmt.Errorf("invalid access: %w", err)
	}
	data, ok := access["acls"]
	if !ok || string(data) == "null" {
		return nil
	}
	var acls map[string]json.RawMessage
	if err := json.Unmarshal(data, &acls); err != nil {
		return fmt.Errorf("invalid access.acls: %w", err)
	}
	// Check the original input before SDK union decoding can discard another ACL branch.
	for field := range acls {
		if len(acls) == 1 && slices.Contains([]string{"allow", "deny", "allow_when", "deny_when"}, field) {
			return nil
		}
	}
	return fmt.Errorf("access.acls must specify exactly one of allow, deny, allow_when, or deny_when")
}

func rejectLegacyAIGatewayMCPServerAccessFields(raw map[string]json.RawMessage) error {
	legacyFields := []string{
		"acl_attribute_type",
		"access_token_claim_field",
		"acls",
		"default_tool_acls",
	}
	for _, field := range legacyFields {
		if _, ok := raw[field]; ok {
			return fmt.Errorf("AI Gateway MCP Server field %q must be nested under access", field)
		}
	}
	return nil
}

func rejectUnsupportedAIGatewayMCPServerAccess(raw map[string]json.RawMessage) error {
	if _, hasAccess := raw["access"]; !hasAccess {
		return nil
	}

	var serverType string
	if err := json.Unmarshal(raw[aiGatewayMCPServerFieldType], &serverType); err != nil {
		return fmt.Errorf("invalid AI Gateway MCP Server type: %w", err)
	}
	if serverType == "conversion-only" {
		return errors.New(aiGatewayMCPServerConversionOnlyAccessMessage)
	}
	if serverType == "upstream-server" {
		return errors.New(aiGatewayMCPServerUpstreamServerAccessMessage)
	}
	return nil
}

func AIGatewayMCPServerID(server any) string {
	return aiGatewayStringField(server, aiGatewayMCPServerFieldID)
}

func AIGatewayMCPServerName(server any) string {
	return aiGatewayStringField(server, aiGatewayMCPServerFieldName)
}

func AIGatewayMCPServerDisplayName(server any) string {
	return aiGatewayStringField(server, aiGatewayMCPServerFieldDisplayName)
}

func AIGatewayMCPServerType(server any) string {
	return aiGatewayStringField(server, aiGatewayMCPServerFieldType)
}

func AIGatewayMCPServerEnabled(server any) *bool {
	payload, err := marshalObjectToMap(server, "AI Gateway MCP Server")
	if err != nil {
		return nil
	}
	value, ok := payload[aiGatewayMCPServerFieldEnabled].(bool)
	if !ok {
		return nil
	}
	return &value
}

func AIGatewayMCPServerLabels(server any) map[string]string {
	payload, err := marshalObjectToMap(server, "AI Gateway MCP Server")
	if err != nil {
		return nil
	}
	raw, ok := payload[aiGatewayMCPServerFieldLabels].(map[string]any)
	if !ok {
		return nil
	}
	labels := make(map[string]string, len(raw))
	for key, value := range raw {
		if stringValue, ok := value.(string); ok {
			labels[key] = stringValue
		}
	}
	return labels
}

func AIGatewayMCPServerUpdatedAt(server any) time.Time {
	payload, err := marshalObjectToMap(server, "AI Gateway MCP Server")
	if err != nil {
		return time.Time{}
	}
	if value, ok := payload[aiGatewayMCPServerFieldUpdatedAt].(string); ok {
		if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func AIGatewayMCPServerMutablePayloadMap(
	server kkComps.AIGatewayMCPServer,
) (map[string]any, error) {
	payload, err := marshalObjectToMap(server, "AI Gateway MCP Server response")
	if err != nil {
		return nil, err
	}
	stripAIGatewayMCPServerServerFields(payload)
	normalizeAIGatewayAuthStrategyAccess(payload)
	return payload, nil
}

func AIGatewayMCPServerResourceFromResponse(
	gatewayRef string,
	server kkComps.AIGatewayMCPServer,
) (AIGatewayMCPServerResource, error) {
	payload, err := AIGatewayMCPServerMutablePayloadMap(server)
	if err != nil {
		return AIGatewayMCPServerResource{}, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return AIGatewayMCPServerResource{}, err
	}
	var req kkComps.CreateAIGatewayMCPServerRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return AIGatewayMCPServerResource{}, err
	}

	ref := AIGatewayMCPServerID(server)
	if ref == "" {
		ref = AIGatewayMCPServerName(server)
	}
	return AIGatewayMCPServerResource{
		Ref:                             ref,
		AIGateway:                       gatewayRef,
		CreateAIGatewayMCPServerRequest: req,
	}, nil
}

func stripAIGatewayMCPServerServerFields(payload map[string]any) {
	stripAIGatewayServerFields(payload)
	if vault, ok := payload["token_vault"].(map[string]any); ok {
		delete(vault, "storage")
	}
}

func aiGatewayMCPServerExplainNode(_ ExplainBuildContext) (*ExplainNode, error) {
	cache, err := autoExplainConcreteNode[kkComps.AIGatewayMCPServerListenerCache](nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build MCP server cache schema: %w", err)
	}
	upstreamServerConfig, err := autoExplainConcreteNode[kkComps.AIGatewayMCPServerUpstreamServerServerConfig](
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to build upstream MCP server schema: %w", err)
	}
	commonFields := []*ExplainField{
		explainResourceRefField(), explainKongctlField(),
		explainRefField(SchemaFieldAIGateway, ResourceTypeAIGateway, true),
		explainField("name", explainStringNode("customer-support-tools"), true, true),
		explainField("display_name", explainStringNode("Customer Support Tools"), true, true),
		explainField("enabled", explainBoolNode("true"), false, true),
		explainField("config", aiGatewayMCPServerConfigExplainNode(), true, true),
		explainField("policies", explainArrayOf(explainStringNode("policy-name")), false, false),
		explainField(
			"labels",
			&ExplainNode{Kind: explainKindObject, Additional: explainStringNode("value")},
			false,
			false,
		),
		explainField(
			"managed_by",
			&ExplainNode{Kind: explainKindObject, Additional: explainStringNode("kongctl")},
			false,
			false,
		),
	}
	conversionOnly := explainObject(append(
		slices.Clone(commonFields),
		aiGatewayMCPConversionToolsExplainField(),
		explainField("type", explainConstStringNode("conversion-only"), true, true),
	)...)
	conversionOnly.rejectLoadField("access", aiGatewayMCPServerConversionOnlyAccessMessage)
	accessFields := append(
		slices.Clone(commonFields),
		explainField("access", aiGatewayMCPServerAccessExplainNode(), false, false),
	)
	listenerConfig := aiGatewayMCPServerConfigExplainNode()
	listenerConfig.addField(explainField(
		"allowed_versions", explainArrayOf(explainStringNode("2026-07-28")), false, false,
	))
	listenerConfig.addField(explainField("cache", cache, false, false))
	listenerAccess := explainObject(slices.Clone(accessFields)...)
	explainReplaceField(listenerAccess, explainField("config", listenerConfig, true, true))
	listenerAccessFields := listenerAccess.Properties
	listenerFields := slices.Clone(listenerAccessFields)
	listenerFields = append(
		listenerFields,
		explainField(
			"sources",
			explainArrayOf(explainStringNode("source-server-name")),
			true,
			true,
		),
	)
	upstreamServer := explainObject(append(
		slices.Clone(commonFields),
		aiGatewayMCPUpstreamToolsExplainField(),
		explainField("type", explainConstStringNode("upstream-server"), true, true),
	)...)
	upstreamConfig := aiGatewayMCPServerConfigExplainNode()
	explainReplaceField(upstreamConfig, explainField("server", upstreamServerConfig, false, false))
	explainReplaceField(upstreamServer, explainField("config", upstreamConfig, true, true))
	upstreamServer.rejectLoadField("access", aiGatewayMCPServerUpstreamServerAccessMessage)
	custom := explainUnionNode(
		conversionOnly,
		explainObject(append(
			slices.Clone(listenerAccessFields),
			aiGatewayMCPConversionToolsExplainField(),
			explainField("type", explainConstStringNode("conversion-listener"), true, true),
		)...),
		explainObject(append(
			listenerFields,
			explainField("type", explainConstStringNode("listener"), true, true),
		)...),
		explainObject(append(
			slices.Clone(accessFields),
			aiGatewayMCPPassthroughToolsExplainField(),
			explainField("type", explainConstStringNode("passthrough-listener"), true, true),
		)...),
		upstreamServer,
	)
	sdk, ok, err := autoExplainSDKUnionNode(
		reflect.TypeFor[kkComps.CreateAIGatewayMCPServerRequest](),
		nil,
		defaultExplainHints(""),
		nil,
	)
	if err != nil {
		return nil, err
	}
	if !ok || len(sdk.OneOf) != len(custom.OneOf) {
		return nil, fmt.Errorf("SDK MCP server variants changed")
	}
	for i, branch := range custom.OneOf {
		for _, name := range []string{SchemaFieldConfig, "datastores", "token_vault", "rate_limiting"} {
			if field, ok := sdk.OneOf[i].property(name); ok {
				explainReplaceField(branch, field)
			}
		}
		serverType, _ := branch.property("type")
		switch serverType.Node.Const {
		case "conversion-only", "conversion-listener", "upstream-server":
			if upstream, ok := branch.lookup([]string{SchemaFieldConfig, "upstream"}); ok {
				upstream.Description = "Upstream authentication requires gateway runtime 2.4 or later. " +
					"Konnect validates runtime support; kongctl does not infer it from min_runtime_version."
			}
		}
	}
	for _, branch := range custom.OneOf {
		configureAIGatewayTokenVaultExplain(branch)
	}
	for _, field := range []string{"secret_access_key", "session_token"} {
		explainReplaceUnionPath(
			custom,
			[]string{SchemaFieldConfig, "upstream", "auth", field},
			explainSecretEnvNode("MCP_"+strings.ToUpper(field)),
		)
	}
	explainReplaceUnionPath(
		custom,
		[]string{SchemaFieldConfig, "proxy", "auth", "password"},
		explainSecretEnvNode("MCP_PROXY_PASSWORD"),
	)
	explainReplaceUnionPath(
		custom,
		[]string{SchemaFieldConfig, "server", "tools_list_auth", "client_secret"},
		explainSecretEnvNode("MCP_TOOLS_CLIENT_SECRET"),
	)
	explainRefreshUnionAggregate(custom)
	return custom, nil
}

func aiGatewayMCPToolAccessExplainNode() *ExplainNode {
	return explainObject(explainField("acls", aiGatewayMCPACLsExplainNode(), false, false))
}

func aiGatewayMCPToolAnnotationsExplainNode() *ExplainNode {
	return explainObject(
		explainField("destructive_hint", explainBoolNode("false"), false, false),
		explainField("idempotent_hint", explainBoolNode("true"), false, false),
		explainField("open_world_hint", explainBoolNode("false"), false, false),
		explainField("read_only_hint", explainBoolNode("true"), false, false),
		explainField("title", explainStringNode("Lookup customer"), false, false),
	)
}

func aiGatewayMCPConversionToolsExplainField() *ExplainField {
	tool := explainObject(
		explainField("access", aiGatewayMCPToolAccessExplainNode(), false, false),
		explainField("annotations", aiGatewayMCPToolAnnotationsExplainNode(), false, false),
		explainField("name", explainStringNode("lookup-customer"), true, true),
		explainField("description", explainStringNode("Look up a customer profile"), true, true),
		explainField(
			"headers",
			&ExplainNode{Kind: explainKindObject, Additional: &ExplainNode{}},
			false,
			false,
		),
		explainField("host", explainStringNode("api.example.com"), false, false),
		explainField("method", explainStringNode("GET"), true, true),
		explainField("path", explainStringNode("/customers/{customer_id}"), false, true),
		explainField(
			"query",
			&ExplainNode{Kind: explainKindObject, Additional: &ExplainNode{}},
			false,
			false,
		),
		explainField(
			"request_body",
			&ExplainNode{Kind: explainKindObject, Additional: &ExplainNode{}},
			false,
			false,
		),
		explainField(
			"responses",
			&ExplainNode{Kind: explainKindObject, Additional: &ExplainNode{}},
			false,
			false,
		),
		explainField("scheme", explainStringNode("https"), false, false),
		explainField("parameters", explainArrayOf(explainObject(
			explainField("name", explainStringNode("customer_id"), true, true),
			explainField("in", explainStringNode("path"), true, true),
			explainField("description", explainStringNode("Customer identifier"), false, false),
			explainField("required", explainBoolNode("true"), false, false),
			explainField(
				"schema",
				&ExplainNode{Kind: explainKindObject, Additional: &ExplainNode{}},
				false,
				false,
			),
		)), false, false),
	)
	return explainField("tools", explainArrayOf(tool), true, true)
}

func aiGatewayMCPPassthroughToolsExplainField() *ExplainField {
	return explainField("tools", explainArrayOf(explainObject(
		explainField("name", explainStringNode("remote-tool-name"), true, true),
		explainField("access", aiGatewayMCPToolAccessExplainNode(), true, true),
	)), false, false)
}

func aiGatewayMCPUpstreamToolsExplainField() *ExplainField {
	return explainField("tools", explainArrayOf(explainObject(
		explainField("name", explainStringNode("remote-tool-name"), true, true),
		explainField(
			"description",
			explainStringNode("Override the remote tool description"),
			false,
			false,
		),
		explainField("annotations", aiGatewayMCPToolAnnotationsExplainNode(), false, false),
		explainField("access", aiGatewayMCPToolAccessExplainNode(), false, false),
		explainField("input_schema", &ExplainNode{}, false, false),
		explainField("output_schema", &ExplainNode{}, false, false),
	)), false, false)
}

func aiGatewayMCPServerAccessExplainNode() *ExplainNode {
	return explainObject(
		explainField("acl_attribute_type", explainStringNode("consumer"), true, true),
		explainField("access_token_claim_field", explainStringNode("sub"), false, false),
		explainField("acls", aiGatewayMCPServerACLsExplainNode(), false, false),
		explainField("default_tool_acls", aiGatewayMCPACLsExplainNode(), false, false),
		explainField(
			SchemaFieldAuthStrategies,
			explainArrayOf(explainStringNode("auth-strategy-name")),
			false,
			false,
		),
		explainField("metadata", explainObject(
			explainField(
				"discovery_endpoint",
				explainStringNode("/.well-known/oauth-protected-resource"),
				false,
				false,
			),
			explainField("endpoint", explainStringNode("https://mcp.example.com"), false, false),
			explainField(
				"authorization_servers",
				explainArrayOf(explainStringNode("https://idp.example.com")),
				false,
				false,
			),
			explainField("resource", explainStringNode("https://mcp.example.com"), false, false),
			explainField(
				"scopes_supported",
				explainArrayOf(explainStringNode("mcp:read")),
				false,
				false,
			),
		), false, false),
	)
}

func aiGatewayMCPServerConfigExplainNode() *ExplainNode {
	return explainObject(
		explainField("route", aiGatewayRouteExplainNode(), false, false),
		explainField("logging", explainObject(
			explainField("payloads", explainBoolNode("false"), false, false),
			explainField("audits", explainBoolNode("false"), false, false),
		), false, false),
		explainField(
			"max_request_body_size",
			&ExplainNode{Kind: explainKindInteger, Literal: "8388608"},
			false,
			false,
		),
		explainField(
			"server",
			&ExplainNode{Kind: explainKindObject, Additional: &ExplainNode{}},
			false,
			false,
		),
		explainField("url", explainStringNode("https://support-tools.example.com"), false, true),
		explainField("upstream", aiGatewayUpstreamExplainNode(), false, false),
		explainField("proxy", aiGatewayProxyExplainNode(), false, false),
		explainField(
			"tools_cache_ttl_seconds",
			&ExplainNode{Kind: explainKindInteger, Literal: "60"},
			false,
			false,
		),
	)
}

func aiGatewayMCPServerACLsExplainNode() *ExplainNode {
	node := aiGatewayMCPACLsExplainNode()
	node.Description = "Specify exactly one of allow, deny, allow_when, or deny_when."
	return node
}

func aiGatewayMCPACLsExplainNode() *ExplainNode {
	node := explainObject(
		explainField("allow", explainArrayOf(explainStringNode("consumer-group")), false, false),
		explainField("deny", explainArrayOf(explainStringNode("consumer-group")), false, false),
		explainField(
			"allow_when",
			explainArrayOf(explainStringNode("http.headers.x_end_user_id != null")),
			false,
			false,
		),
		explainField(
			"deny_when",
			explainArrayOf(explainStringNode("http.headers.x_end_user_id == null")),
			false,
			false,
		),
	)
	node.Description = "Configure allow, deny, allow_when, or deny_when, including combinations."
	return node
}

func (a AIGatewayMCPServerResource) Protected() bool {
	return a.Kongctl.IsProtected()
}

func (a AIGatewayMCPServerResource) PublicLabels() map[string]string {
	if a.AIGatewayMCPServerConversionOnly != nil {
		return a.AIGatewayMCPServerConversionOnly.Labels
	}
	if a.AIGatewayMCPServerConversionListener != nil {
		return a.AIGatewayMCPServerConversionListener.Labels
	}
	if a.AIGatewayMCPServerListener != nil {
		return a.AIGatewayMCPServerListener.Labels
	}
	if a.AIGatewayMCPServerPassthroughListener != nil {
		return a.AIGatewayMCPServerPassthroughListener.Labels
	}
	if a.AIGatewayMCPServerUpstreamServer != nil {
		return a.AIGatewayMCPServerUpstreamServer.Labels
	}
	return nil
}

func AIGatewayMCPServerManagedBy(value any) map[string]string {
	return aiGatewayPolicyStringMapField(value, "managed_by")
}

func (a *AIGatewayMCPServerResource) SetChildManagedBy(metadata map[string]string) {
	if a.AIGatewayMCPServerConversionOnly != nil {
		a.AIGatewayMCPServerConversionOnly.ManagedBy = metadata
		return
	}
	if a.AIGatewayMCPServerConversionListener != nil {
		a.AIGatewayMCPServerConversionListener.ManagedBy = metadata
		return
	}
	if a.AIGatewayMCPServerListener != nil {
		a.AIGatewayMCPServerListener.ManagedBy = metadata
		return
	}
	if a.AIGatewayMCPServerPassthroughListener != nil {
		a.AIGatewayMCPServerPassthroughListener.ManagedBy = metadata
		return
	}
	if a.AIGatewayMCPServerUpstreamServer != nil {
		a.AIGatewayMCPServerUpstreamServer.ManagedBy = metadata
		return
	}
}
