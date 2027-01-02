package resources

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/fieldcontracts"
)

func init() {
	registerExternalResourceType(
		ResourceTypePortal,
		func(rs *ResourceSet) *[]PortalResource { return &rs.Portals },
		AutoExplain[PortalResource](WithExplainSchemaBuilder(portalExplainNode)),
		ExternalResolutionRegistration{Selectors: []string{SchemaFieldName}},
		WithNamespace(10, func(r *PortalResource) NamespaceParticipant {
			return NamespaceParticipant{
				Ref:               r.Ref,
				Label:             "portal",
				SupportsProtected: true,
				Meta:              &r.Kongctl,
				External:          r.IsExternal(),
			}
		}),
		withReferenceValidation(10),
		WithRootSyncScope(),
		WithDumpDefaultExclusion(
			"identity_providers.config.backchannel_logout.enabled",
			"Omission leaves the setting unchanged on updates",
		),
		WithDumpDefaultExclusion("ai.enabled", "Required AI fields must remain explicit in dumps"),
		WithDumpDefaultExclusion("ai.features.ai_search.enabled", "Required AI fields must remain explicit in dumps"),
		withCollectionValidation(10, namedCollectionValidation(func(r *PortalResource) string { return r.Name })),
		withChildValidationPhase(140),
		WithNestedSyncScopeCapture(capturePortalNestedSyncScope),
	)
}

func (p *PortalResource) GetExternalBlock() *ExternalBlock { return p.External }

// PortalResource represents a portal in declarative configuration
type PortalResource struct {
	BaseResource
	kkComps.CreatePortal `yaml:",inline" json:",inline"`

	// Child resources that match API endpoints
	Customization     *PortalCustomizationResource           `yaml:"customization,omitempty"      json:"customization,omitempty"`      //nolint:lll
	AuthSettings      *PortalAuthSettingsResource            `yaml:"auth_settings,omitempty"      json:"auth_settings,omitempty"`      //nolint:lll
	IPAllowList       *PortalIPAllowListResource             `yaml:"ip_allow_list,omitempty"      json:"ip_allow_list,omitempty"`      //nolint:lll
	Integrations      *PortalIntegrationResource             `yaml:"integrations,omitempty"       json:"integrations,omitempty"`       //nolint:lll
	IdentityProviders []PortalIdentityProviderResource       `yaml:"identity_providers,omitempty" json:"identity_providers,omitempty"` //nolint:lll
	Navigations       []PortalNavigationResource             `yaml:"navigations,omitempty"        json:"navigations,omitempty"`        //nolint:lll
	CustomDomain      *PortalCustomDomainResource            `yaml:"custom_domain,omitempty"      json:"custom_domain,omitempty"`      //nolint:lll
	Pages             []PortalPageResource                   `yaml:"pages,omitempty"              json:"pages,omitempty"`
	Snippets          []PortalSnippetResource                `yaml:"snippets,omitempty"           json:"snippets,omitempty"` //nolint:lll
	Teams             []PortalTeamResource                   `yaml:"teams,omitempty"              json:"teams,omitempty"`
	EmailConfig       *PortalEmailConfigResource             `yaml:"email_config,omitempty"       json:"email_config,omitempty"`      //nolint:lll
	EmailTemplates    map[string]PortalEmailTemplateResource `yaml:"email_templates,omitempty"    json:"email_templates,omitempty"`   //nolint:lll
	AuditLogWebhook   *PortalAuditLogWebhookResource         `yaml:"audit_log_webhook,omitempty"  json:"audit_log_webhook,omitempty"` //nolint:lll

	// Assets object containing logo and favicon (data URLs from !file tag)
	Assets *PortalAssetsResource `yaml:"assets,omitempty" json:"assets,omitempty"`

	// External resource marker
	External *ExternalBlock `yaml:"_external,omitempty" json:"_external,omitempty"`
}

// GetType returns the resource type
func (p PortalResource) GetType() ResourceType {
	return ResourceTypePortal
}

// GetMoniker returns the resource moniker (for portals, this is the name)
func (p PortalResource) GetMoniker() string {
	return p.Name
}

// GetDependencies returns references to other resources this portal depends on
func (p PortalResource) GetDependencies() []ResourceRef {
	deps := []ResourceRef{}

	// Portal may depend on an auth strategy
	if p.DefaultApplicationAuthStrategyID != nil && *p.DefaultApplicationAuthStrategyID != "" {
		deps = append(deps, ResourceRef{
			Kind: ResourceTypeApplicationAuthStrategy,
			Ref:  *p.DefaultApplicationAuthStrategyID,
		})
	}

	return deps
}

// GetLabels returns the labels for this resource
func (p PortalResource) GetLabels() map[string]string {
	if p.Labels == nil {
		return nil
	}

	// Convert from SDK's map[string]*string to map[string]string
	result := make(map[string]string)
	for k, v := range p.Labels {
		if v != nil {
			result[k] = *v
		}
	}
	return result
}

// SetLabels sets the labels for this resource
func (p *PortalResource) SetLabels(labels map[string]string) {
	if labels == nil {
		p.Labels = nil
		return
	}

	// Convert from map[string]string to SDK's map[string]*string
	result := make(map[string]*string)
	for k, v := range labels {
		result[k] = &v
	}
	p.Labels = result
}

// GetReferenceFieldMappings returns the field mappings for reference validation
func (p PortalResource) GetReferenceFieldMappings() map[string]string {
	return map[string]string{
		"default_application_auth_strategy_id": "application_auth_strategy",
	}
}

// Validate ensures the portal resource is valid
func (p PortalResource) Validate() error {
	if err := ValidateRef(p.Ref); err != nil {
		return fmt.Errorf("invalid portal ref: %w", err)
	}

	if err := fieldcontracts.ValidatePortalAIDeclaration(p.Ai); err != nil {
		return err
	}

	// Validate child resources
	if p.Customization != nil {
		if err := p.Customization.Validate(); err != nil {
			return fmt.Errorf("invalid portal customization: %w", err)
		}
	}
	if p.AuthSettings != nil {
		if err := p.AuthSettings.Validate(); err != nil {
			return fmt.Errorf("invalid portal auth settings: %w", err)
		}
	}
	if p.IPAllowList != nil {
		if err := p.IPAllowList.Validate(); err != nil {
			return fmt.Errorf("invalid portal IP allow list: %w", err)
		}
	}
	if p.Integrations != nil {
		if err := p.Integrations.Validate(); err != nil {
			return fmt.Errorf("invalid portal integrations: %w", err)
		}
	}

	if err := validateNestedSlice(p.IdentityProviders, "identity provider"); err != nil {
		return err
	}

	if p.CustomDomain != nil {
		if err := p.CustomDomain.Validate(); err != nil {
			return fmt.Errorf("invalid custom domain: %w", err)
		}
	}

	// Validate pages
	if err := validateNestedSlice(p.Pages, "page"); err != nil {
		return err
	}

	// Validate snippets
	if err := validateNestedSlice(p.Snippets, "snippet"); err != nil {
		return err
	}

	// Validate teams
	if err := validateNestedSlice(p.Teams, "team"); err != nil {
		return err
	}

	if p.EmailConfig != nil {
		if err := p.EmailConfig.Validate(); err != nil {
			return fmt.Errorf("invalid email config: %w", err)
		}
	}

	if p.AuditLogWebhook != nil {
		if err := p.AuditLogWebhook.Validate(); err != nil {
			return fmt.Errorf("invalid audit log webhook: %w", err)
		}
	}

	for key, tpl := range p.EmailTemplates {
		if tpl.Name == "" {
			tpl.Name = kkComps.EmailTemplateName(key)
		}
		if tpl.Ref == "" {
			tpl.Ref = key
		}
		if err := tpl.Validate(); err != nil {
			return fmt.Errorf("invalid email template %q: %w", tpl.GetRef(), err)
		}
		p.EmailTemplates[key] = tpl
	}

	// Validate external block if present
	if p.External != nil {
		if err := p.External.Validate(); err != nil {
			return fmt.Errorf("invalid _external block: %w", err)
		}
	}

	return nil
}

// SetDefaults applies default values to portal resource
func (p *PortalResource) SetDefaults() {
	// If Name is not set, use ref as default
	if p.Name == "" {
		p.Name = p.Ref
	}

	// Apply defaults to child resources
	if p.Customization != nil {
		p.Customization.SetDefaults()
	}

	if p.AuthSettings != nil {
		p.AuthSettings.SetDefaults()
	}

	if p.IPAllowList != nil {
		p.IPAllowList.SetDefaults()
	}

	if p.Integrations != nil {
		p.Integrations.SetDefaults()
	}

	for i := range p.IdentityProviders {
		p.IdentityProviders[i].SetDefaults()
	}

	if p.CustomDomain != nil {
		p.CustomDomain.SetDefaults()
	}

	// Apply defaults to pages
	for i := range p.Pages {
		p.Pages[i].SetDefaults()
	}

	// Apply defaults to snippets
	for i := range p.Snippets {
		p.Snippets[i].SetDefaults()
	}

	// Apply defaults to email config
	if p.EmailConfig != nil {
		p.EmailConfig.SetDefaults()
	}

	if p.AuditLogWebhook != nil {
		p.AuditLogWebhook.SetDefaults()
	}

	// Apply defaults to teams
	for i := range p.Teams {
		p.Teams[i].SetDefaults()
	}

	for key := range p.EmailTemplates {
		tpl := p.EmailTemplates[key]
		tpl.SetDefaults()
		p.EmailTemplates[key] = tpl
	}
}

// GetKonnectMonikerFilter returns the filter string for Konnect API lookup
func (p PortalResource) GetKonnectMonikerFilter() string {
	return p.BaseResource.GetKonnectMonikerFilter(p.Name)
}

// TryMatchKonnectResource attempts to match this resource with a Konnect resource
func (p *PortalResource) TryMatchKonnectResource(konnectResource any) bool {
	id, ok := tryMatchByNameWithExternal(p.Name, konnectResource, matchOptions{
		sdkType: "Portal",
	}, p.External)

	if ok {
		p.SetKonnectID(id)
	}
	return ok
}

// UnmarshalJSON ensures both the embedded SDK model and portal-specific fields
// (like ref and kongctl metadata) are populated when decoding from JSON/YAML
// while still surfacing unknown field errors (used for typo detection).
func (p *PortalResource) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	allowedKeys := make(map[string]struct{})
	sdkKeys := make(map[string]struct{})

	// Gather JSON field names from the embedded SDK struct
	sdkType := reflect.TypeFor[kkComps.CreatePortal]()
	for field := range sdkType.Fields() {
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			continue
		}
		allowedKeys[name] = struct{}{}
		sdkKeys[name] = struct{}{}
	}

	// Add kongctl-specific fields
	extraKeys := []string{
		SchemaFieldRef,
		"kongctl",
		"customization",
		"auth_settings",
		"ip_allow_list",
		"integrations",
		"identity_providers",
		"navigations",
		"custom_domain",
		"pages",
		"snippets",
		SchemaFieldTeams,
		"email_config",
		"email_templates",
		"audit_log_webhook",
		"assets",
		"_external",
	}
	for _, k := range extraKeys {
		allowedKeys[k] = struct{}{}
	}

	// Detect unknown fields early so parseYAML can provide suggestions.
	for key := range raw {
		if _, ok := allowedKeys[key]; !ok {
			return fmt.Errorf("json: unknown field %q", key)
		}
	}

	// Extract kongctl-specific fields
	if v, ok := raw[SchemaFieldRef]; ok {
		if err := json.Unmarshal(v, &p.Ref); err != nil {
			return err
		}
		delete(raw, SchemaFieldRef)
	}

	if v, ok := raw["kongctl"]; ok {
		if err := json.Unmarshal(v, &p.Kongctl); err != nil {
			return err
		}
		delete(raw, "kongctl")
	}

	if v, ok := raw["customization"]; ok {
		if err := json.Unmarshal(v, &p.Customization); err != nil {
			return err
		}
		delete(raw, "customization")
	}

	if v, ok := raw["auth_settings"]; ok {
		if err := json.Unmarshal(v, &p.AuthSettings); err != nil {
			return err
		}
		delete(raw, "auth_settings")
	}

	if v, ok := raw["ip_allow_list"]; ok {
		if err := json.Unmarshal(v, &p.IPAllowList); err != nil {
			return err
		}
		delete(raw, "ip_allow_list")
	}

	if v, ok := raw["integrations"]; ok {
		if err := json.Unmarshal(v, &p.Integrations); err != nil {
			return err
		}
		delete(raw, "integrations")
	}

	if v, ok := raw["navigations"]; ok {
		if err := json.Unmarshal(v, &p.Navigations); err != nil {
			return err
		}
		delete(raw, "navigations")
	}

	if v, ok := raw["identity_providers"]; ok {
		if err := json.Unmarshal(v, &p.IdentityProviders); err != nil {
			return err
		}
		delete(raw, "identity_providers")
	}

	if v, ok := raw["custom_domain"]; ok {
		if isEmptyJSONObject(v) {
			delete(raw, "custom_domain")
		} else if err := json.Unmarshal(v, &p.CustomDomain); err != nil {
			return err
		} else {
			delete(raw, "custom_domain")
		}
	}

	if v, ok := raw["pages"]; ok {
		if err := json.Unmarshal(v, &p.Pages); err != nil {
			return err
		}
		delete(raw, "pages")
	}

	if v, ok := raw["snippets"]; ok {
		if err := json.Unmarshal(v, &p.Snippets); err != nil {
			return err
		}
		delete(raw, "snippets")
	}

	if v, ok := raw[SchemaFieldTeams]; ok {
		if err := json.Unmarshal(v, &p.Teams); err != nil {
			return err
		}
		delete(raw, SchemaFieldTeams)
	}

	if v, ok := raw["email_config"]; ok {
		if isEmptyJSONObject(v) {
			delete(raw, "email_config")
		} else if err := json.Unmarshal(v, &p.EmailConfig); err != nil {
			return err
		} else {
			delete(raw, "email_config")
		}
	}

	if v, ok := raw["email_templates"]; ok {
		if err := json.Unmarshal(v, &p.EmailTemplates); err != nil {
			return err
		}
		for key, tpl := range p.EmailTemplates {
			if tpl.Name == "" {
				tpl.Name = kkComps.EmailTemplateName(key)
			}
			if tpl.Ref == "" {
				tpl.Ref = key
			}
			p.EmailTemplates[key] = tpl
		}
		delete(raw, "email_templates")
	}

	if v, ok := raw["audit_log_webhook"]; ok {
		if isEmptyJSONObject(v) {
			delete(raw, "audit_log_webhook")
		} else if err := json.Unmarshal(v, &p.AuditLogWebhook); err != nil {
			return err
		} else {
			delete(raw, "audit_log_webhook")
		}
	}

	if v, ok := raw["assets"]; ok {
		if err := json.Unmarshal(v, &p.Assets); err != nil {
			return err
		}
		delete(raw, "assets")
	}

	if v, ok := raw["_external"]; ok {
		if err := json.Unmarshal(v, &p.External); err != nil {
			return err
		}
		delete(raw, "_external")
	}

	// Remaining fields belong to the embedded SDK struct.
	sdkPayload := make(map[string]json.RawMessage)
	for key, value := range raw {
		if _, ok := sdkKeys[key]; ok {
			sdkPayload[key] = value
		}
	}

	var declaredAI *kkComps.AISettings
	if rawAI, present := sdkPayload[fieldcontracts.FieldAI]; present {
		var err error
		declaredAI, err = fieldcontracts.DecodePortalAI(rawAI)
		if err != nil {
			return err
		}
		delete(sdkPayload, fieldcontracts.FieldAI)
	}
	// Marshal back and unmarshal into the embedded CreatePortal struct.
	if len(sdkPayload) > 0 {
		encoded, err := json.Marshal(sdkPayload)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(encoded, &p.CreatePortal); err != nil {
			return err
		}
		// The SDK applies its false default while decoding even when this field is
		// absent. Restore nil so the planner can preserve sparse-update semantics.
		if _, ok := sdkPayload["sipr_enabled"]; !ok {
			p.SiprEnabled = nil
		}
	} else {
		// Ensure embedded struct is zeroed if no fields were provided.
		p.CreatePortal = kkComps.CreatePortal{}
	}

	p.Ai = declaredAI
	return nil
}

func isEmptyJSONObject(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false
	}
	return len(obj) == 0
}

// MarshalJSON ensures the embedded SDK model and Kongctl fields are preserved when serializing.
func (p PortalResource) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(p.portalAlias())
	if err != nil || p.Ai == nil {
		return data, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	ai, err := json.Marshal(fieldcontracts.PortalAIFields(p.Ai))
	if err != nil {
		return nil, err
	}
	fields[fieldcontracts.FieldAI] = ai
	return json.Marshal(fields)
}

// MarshalYAML shares the restricted AI representation with JSON serialization.
func (p PortalResource) MarshalYAML() (any, error) {
	if p.Ai == nil {
		return p.portalAlias(), nil
	}
	data, err := p.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

type portalAlias struct {
	portalCreateAlias `                                       json:",inline"                      yaml:",inline"`
	Ref               string                                 `json:"ref"                          yaml:"ref"`
	Kongctl           *KongctlMeta                           `json:"kongctl,omitempty"            yaml:"kongctl,omitempty"`
	Customization     *PortalCustomizationResource           `json:"customization,omitempty"      yaml:"customization,omitempty"`      //nolint:lll
	AuthSettings      *PortalAuthSettingsResource            `json:"auth_settings,omitempty"      yaml:"auth_settings,omitempty"`      //nolint:lll
	IPAllowList       *PortalIPAllowListResource             `json:"ip_allow_list,omitempty"      yaml:"ip_allow_list,omitempty"`      //nolint:lll
	Integrations      *PortalIntegrationResource             `json:"integrations,omitempty"       yaml:"integrations,omitempty"`       //nolint:lll
	Navigations       []PortalNavigationResource             `json:"navigations,omitempty"        yaml:"navigations,omitempty"`        //nolint:lll
	IdentityProviders []PortalIdentityProviderResource       `json:"identity_providers,omitempty" yaml:"identity_providers,omitempty"` //nolint:lll
	CustomDomain      *PortalCustomDomainResource            `json:"custom_domain,omitempty"      yaml:"custom_domain,omitempty"`      //nolint:lll
	Pages             []PortalPageResource                   `json:"pages,omitempty"              yaml:"pages,omitempty"`
	Snippets          []PortalSnippetResource                `json:"snippets,omitempty"           yaml:"snippets,omitempty"` //nolint:lll
	Teams             []PortalTeamResource                   `json:"teams,omitempty"              yaml:"teams,omitempty"`
	EmailConfig       *PortalEmailConfigResource             `json:"email_config,omitempty"       yaml:"email_config,omitempty"`      //nolint:lll
	EmailTemplates    map[string]PortalEmailTemplateResource `json:"email_templates,omitempty"    yaml:"email_templates,omitempty"`   //nolint:lll
	AuditLogWebhook   *PortalAuditLogWebhookResource         `json:"audit_log_webhook,omitempty"  yaml:"audit_log_webhook,omitempty"` //nolint:lll
	Assets            *PortalAssetsResource                  `json:"assets,omitempty"             yaml:"assets,omitempty"`
	External          *ExternalBlock                         `json:"_external,omitempty"          yaml:"_external,omitempty"` //nolint:lll
}

type portalCreateAlias kkComps.CreatePortal

func (p PortalResource) portalAlias() portalAlias {
	return portalAlias{
		portalCreateAlias: portalCreateAlias(p.CreatePortal),
		Ref:               p.Ref,
		Kongctl:           p.Kongctl,
		Customization:     p.Customization,
		AuthSettings:      p.AuthSettings,
		IPAllowList:       p.IPAllowList,
		Integrations:      p.Integrations,
		IdentityProviders: p.IdentityProviders,
		Navigations:       p.Navigations,
		CustomDomain:      p.CustomDomain,
		Pages:             p.Pages,
		Snippets:          p.Snippets,
		Teams:             p.Teams,
		EmailConfig:       p.EmailConfig,
		EmailTemplates:    p.EmailTemplates,
		AuditLogWebhook:   p.AuditLogWebhook,
		Assets:            p.Assets,
		External:          p.External,
	}
}

// IsExternal returns true if this portal is externally managed
func (p *PortalResource) IsExternal() bool {
	return p.External != nil && p.External.IsExternal()
}

// PortalAssetsResource represents portal assets (logo, favicon) in nested definition
type PortalAssetsResource struct {
	Logo    *string `yaml:"logo,omitempty"    json:"logo,omitempty"`
	Favicon *string `yaml:"favicon,omitempty" json:"favicon,omitempty"`
}
