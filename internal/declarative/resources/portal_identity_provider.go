package resources

import (
	"encoding/json"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

func init() {
	registerChildResourceType(
		ResourceTypePortalIdentityProvider,
		func(rs *ResourceSet) *[]PortalIdentityProviderResource { return &rs.PortalIdentityProviders },
		AutoExplain[PortalIdentityProviderResource](
			WithExplainSchemaBuilder(portalIdentityProviderExplainNode),
		),
		childLoad[PortalIdentityProviderResource, PortalResource]{
			family:        ResourceTypePortal,
			extractOrder:  50,
			validateOrder: 70,
			validate:      validatePortalIdentityProviderChildren,
			nested:        func(p *PortalResource) *[]PortalIdentityProviderResource { return &p.IdentityProviders },
			setParent:     func(r *PortalIdentityProviderResource, ref string) { r.Portal = ref },
		},
		WithChildSyncScope(ResourceTypePortal),
	)
}

// PortalIdentityProviderResource represents a portal identity provider child resource.
type PortalIdentityProviderResource struct {
	kkComps.CreateIdentityProvider `       yaml:",inline"          json:",inline"`
	Ref                            string `yaml:"ref"              json:"ref"`
	Portal                         string `yaml:"portal,omitempty" json:"portal,omitempty"`

	// BackchannelLogoutEnabled preserves config.backchannel_logout.enabled, absent from the generic SDK config.
	BackchannelLogoutEnabled *bool `yaml:"-" json:"-"`

	konnectID string `yaml:"-" json:"-"`
}

// MarshalJSON ensures the embedded SDK request and kongctl fields are preserved when serializing.
func (p PortalIdentityProviderResource) MarshalJSON() ([]byte, error) {
	encoded, err := json.Marshal(p.portalIdentityProviderAlias())
	if err != nil || p.BackchannelLogoutEnabled == nil {
		return encoded, err
	}
	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		return nil, err
	}
	config, ok := body["config"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("oidc config is required for backchannel_logout")
	}
	config["backchannel_logout"] = map[string]any{"enabled": *p.BackchannelLogoutEnabled}
	return json.Marshal(body)
}

// MarshalYAML ensures YAML output mirrors the custom JSON encoding.
func (p PortalIdentityProviderResource) MarshalYAML() (any, error) {
	encoded, err := p.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		return nil, err
	}
	return body, nil
}

type portalIdentityProviderAlias struct {
	portalIdentityProviderCreateAlias `       yaml:",inline"`
	Ref                               string `yaml:"ref"              json:"ref"`
	Portal                            string `yaml:"portal,omitempty" json:"portal,omitempty"`
}

type portalIdentityProviderCreateAlias kkComps.CreateIdentityProvider

func (p PortalIdentityProviderResource) portalIdentityProviderAlias() portalIdentityProviderAlias {
	return portalIdentityProviderAlias{
		portalIdentityProviderCreateAlias: portalIdentityProviderCreateAlias(p.CreateIdentityProvider),
		Ref:                               p.Ref,
		Portal:                            p.Portal,
	}
}

// GetType returns the resource type.
func (p PortalIdentityProviderResource) GetType() ResourceType {
	return ResourceTypePortalIdentityProvider
}

// GetRef returns the reference identifier.
func (p PortalIdentityProviderResource) GetRef() string {
	return p.Ref
}

// GetMoniker returns the resource moniker.
func (p PortalIdentityProviderResource) GetMoniker() string {
	if p.Type == nil {
		return p.Ref
	}
	return string(*p.Type)
}

// GetDependencies returns references to other resources this provider depends on.
func (p PortalIdentityProviderResource) GetDependencies() []ResourceRef {
	var deps []ResourceRef
	if p.Portal != "" {
		deps = append(deps, ResourceRef{Kind: ResourceTypePortal, Ref: p.Portal})
	}
	return deps
}

// Validate ensures the portal identity provider resource is valid.
func (p PortalIdentityProviderResource) Validate() error {
	if err := ValidateRef(p.Ref); err != nil {
		return fmt.Errorf("invalid portal identity provider ref: %w", err)
	}

	if p.Type == nil || !p.Type.IsExact() {
		return fmt.Errorf("identity provider type is required")
	}

	if p.Config == nil {
		return fmt.Errorf("identity provider config is required")
	}

	if p.BackchannelLogoutEnabled != nil && *p.Type != kkComps.IdentityProviderTypeOidc {
		return fmt.Errorf("backchannel_logout is only supported for oidc config")
	}
	switch p.Config.Type {
	case kkComps.CreateIdentityProviderConfigTypeOIDCIdentityProviderConfig:
		if *p.Type != kkComps.IdentityProviderTypeOidc {
			return fmt.Errorf("identity provider type %q does not match oidc config", *p.Type)
		}
		if p.Config.OIDCIdentityProviderConfig == nil {
			return fmt.Errorf("oidc identity provider config is required")
		}
	case kkComps.CreateIdentityProviderConfigTypeSAMLIdentityProviderConfigInput:
		if *p.Type != kkComps.IdentityProviderTypeSaml {
			return fmt.Errorf("identity provider type %q does not match saml config", *p.Type)
		}
		if p.Config.SAMLIdentityProviderConfigInput == nil {
			return fmt.Errorf("saml identity provider config is required")
		}
	default:
		return fmt.Errorf("identity provider config type is required")
	}

	return nil
}

// SetDefaults applies default values to the resource.
func (p *PortalIdentityProviderResource) SetDefaults() {}

// GetKonnectID returns the resolved Konnect ID if available.
func (p PortalIdentityProviderResource) GetKonnectID() string {
	return p.konnectID
}

// GetKonnectMonikerFilter returns the filter string for Konnect API lookup.
func (p PortalIdentityProviderResource) GetKonnectMonikerFilter() string {
	return ""
}

// TryMatchKonnectResource attempts to match this resource with a Konnect resource.
func (p *PortalIdentityProviderResource) TryMatchKonnectResource(_ any) bool {
	return false
}

// GetParentRef implements ResourceWithParent for inheritance of namespace and protection.
func (p PortalIdentityProviderResource) GetParentRef() *ResourceRef {
	if p.Portal == "" {
		return nil
	}
	return &ResourceRef{Kind: ResourceTypePortal, Ref: p.Portal}
}

// UnmarshalJSON rejects kongctl metadata on child resources.
func (p *PortalIdentityProviderResource) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	allowedKeys := map[string]struct{}{
		SchemaFieldRef:    {},
		SchemaFieldPortal: {},
		"kongctl":         {},
		"type":            {},
		"enabled":         {},
		"login_path":      {},
		"config":          {},
	}
	for key := range raw {
		if _, ok := allowedKeys[key]; !ok {
			return fmt.Errorf("json: unknown field %q", key)
		}
	}

	p.CreateIdentityProvider = kkComps.CreateIdentityProvider{}
	p.BackchannelLogoutEnabled = nil

	if v, ok := raw[SchemaFieldRef]; ok {
		if err := json.Unmarshal(v, &p.Ref); err != nil {
			return err
		}
	}

	if v, ok := raw[SchemaFieldPortal]; ok {
		if err := json.Unmarshal(v, &p.Portal); err != nil {
			return err
		}
	}

	if v, ok := raw["kongctl"]; ok {
		var kongctl any
		if err := json.Unmarshal(v, &kongctl); err != nil {
			return err
		}
		if kongctl != nil {
			return fmt.Errorf("kongctl metadata not supported on portal identity providers")
		}
	}

	if v, ok := raw["type"]; ok {
		var providerType kkComps.IdentityProviderType
		if err := json.Unmarshal(v, &providerType); err != nil {
			return err
		}
		p.Type = &providerType
	}

	if v, ok := raw["enabled"]; ok {
		var enabled bool
		if err := json.Unmarshal(v, &enabled); err != nil {
			return err
		}
		p.Enabled = &enabled
	}

	if v, ok := raw["login_path"]; ok {
		var loginPath string
		if err := json.Unmarshal(v, &loginPath); err != nil {
			return err
		}
		p.LoginPath = &loginPath
	}

	if v, ok := raw["config"]; ok {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(v, &fields); err != nil {
			return err
		}
		if logout, ok := fields["backchannel_logout"]; ok {
			if p.Type == nil || *p.Type != kkComps.IdentityProviderTypeOidc {
				return fmt.Errorf("backchannel_logout is only supported for oidc config")
			}
			var settings map[string]json.RawMessage
			if err := json.Unmarshal(logout, &settings); err != nil {
				return err
			}
			for key := range settings {
				if key != "enabled" {
					return fmt.Errorf("json: unknown field %q in backchannel_logout", key)
				}
			}
			if enabled, ok := settings["enabled"]; ok {
				if err := json.Unmarshal(enabled, &p.BackchannelLogoutEnabled); err != nil {
					return err
				}
			}
			delete(fields, "backchannel_logout")
			var err error
			v, err = json.Marshal(fields)
			if err != nil {
				return err
			}
		}
		var config kkComps.CreateIdentityProviderConfig
		if err := json.Unmarshal(v, &config); err != nil {
			return err
		}
		p.Config = &config
	}

	return nil
}

func validatePortalIdentityProviderChildren(_ *ResourceSet, children []PortalIdentityProviderResource) error {
	portalProviderRefs := make(map[string]bool)
	portalProviderTypes := make(map[string]map[kkComps.IdentityProviderType]string)
	for i := range children {
		provider := &children[i]
		if err := provider.Validate(); err != nil {
			return fmt.Errorf("invalid portal_identity_provider %q: %w", provider.GetRef(), err)
		}
		if provider.Portal == "" {
			return fmt.Errorf("portal_identity_provider %q must specify portal", provider.GetRef())
		}
		if portalProviderRefs[provider.GetRef()] {
			return fmt.Errorf("duplicate ref %s (already defined as portal_identity_provider)", provider.GetRef())
		}
		portalProviderRefs[provider.GetRef()] = true

		if _, ok := portalProviderTypes[provider.Portal]; !ok {
			portalProviderTypes[provider.Portal] = make(map[kkComps.IdentityProviderType]string)
		}
		providerType := *provider.Type
		if existingRef, ok := portalProviderTypes[provider.Portal][providerType]; ok {
			return fmt.Errorf(
				"multiple portal_identity_provider entries target portal %q and type %q (%s and %s)",
				provider.Portal,
				string(providerType),
				existingRef,
				provider.GetRef(),
			)
		}
		portalProviderTypes[provider.Portal][providerType] = provider.GetRef()
	}
	return nil
}
