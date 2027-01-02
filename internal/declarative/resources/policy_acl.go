package resources

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/kong/kongctl/internal/util"
)

const (
	ResourceTypePolicyACL ResourceType = "policy_acl"
	PolicyACLCollection   string       = "policies.acls"
)

type PoliciesResource struct {
	ACLs []PolicyACLResource `yaml:"acls,omitempty" json:"acls,omitempty"`
}

type PolicyACLResource struct {
	BaseResource    `yaml:",inline" json:",inline"`
	PolicyACLConfig `yaml:",inline" json:",inline"`
}

// PolicyACLConfig is the writable portion of both ACL forms. A definition's
// generated Cedar and the resolved anchor display name are response-only.
type PolicyACLConfig struct {
	DisplayName string            `yaml:"display_name" json:"display_name"`
	Type        string            `yaml:"type" json:"type"`
	Anchor      *PolicyACLAnchor  `yaml:"anchor,omitempty" json:"anchor,omitempty"`
	Effect      *string           `yaml:"effect,omitempty" json:"effect,omitempty"`
	Resources   []PolicyACLTarget `yaml:"resources,omitempty" json:"resources,omitempty"`
	CedarPolicy *string           `yaml:"cedar_policy,omitempty" json:"cedar_policy,omitempty"`
	Labels      map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`
}

type PolicyACLAnchor struct {
	Type        string  `yaml:"type" json:"type"`
	ID          *string `yaml:"id,omitempty" json:"id,omitempty"`
	DirectoryID *string `yaml:"directory_id,omitempty" json:"directory_id,omitempty"`
}

type PolicyACLTarget struct {
	Type     string   `yaml:"type" json:"type"`
	ModelID  *string  `yaml:"model_id,omitempty" json:"model_id,omitempty"`
	Provider *string  `yaml:"provider,omitempty" json:"provider,omitempty"`
	Name     *string  `yaml:"name,omitempty" json:"name,omitempty"`
	Tools    []string `yaml:"tools,omitempty" json:"tools,omitempty"`
}

// A null subject or provider must not silently broaden access by decoding
// to an omitted pointer. Apply the same check to saved plan payloads.
func ValidatePolicyACLInput(data []byte) error {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	if anchor, present := doc["anchor"]; present {
		if anchor == nil {
			return fmt.Errorf("anchor cannot be null; omit it for organization-wide scope")
		}
		subject, _ := anchor.(map[string]any)
		for _, key := range []string{"id", "directory_id"} {
			if value, found := subject[key]; found && value == nil {
				return fmt.Errorf("anchor.%s cannot be null", key)
			}
		}
	}
	targets, _ := doc["resources"].([]any)
	for i, value := range targets {
		target, _ := value.(map[string]any)
		for _, key := range []string{"provider", "tools"} {
			if value, found := target[key]; found && value == nil {
				return fmt.Errorf("resources[%d].%s cannot be null", i, key)
			}
		}
	}
	return nil
}

func (r *PolicyACLResource) UnmarshalJSON(data []byte) error {
	if err := ValidatePolicyACLInput(data); err != nil {
		return err
	}
	type plain PolicyACLResource
	return json.Unmarshal(data, (*plain)(r))
}

func init() {
	registerResourceTypeWithSliceAccessors(ResourceTypePolicyACL,
		func(rs *ResourceSet) *[]PolicyACLResource {
			if rs.Policies == nil {
				return nil
			}
			return &rs.Policies.ACLs
		},
		func(rs *ResourceSet) *[]PolicyACLResource {
			if rs.Policies == nil {
				rs.Policies = &PoliciesResource{}
			}
			return &rs.Policies.ACLs
		},
		AutoExplain[PolicyACLResource](
			WithExplainAliases(PolicyACLCollection),
			WithExplainSchemaBuilder(policyACLExplainNode),
		),
		WithNamespace(290, func(r *PolicyACLResource) NamespaceParticipant {
			return NamespaceParticipant{
				Ref:               r.Ref,
				Label:             string(ResourceTypePolicyACL),
				Meta:              &r.Kongctl,
				SupportsProtected: true,
			}
		}),
		WithManagedBy(ManagedByPolicy{MaxEntries: 5, OwnsLifecycle: true, PersistsRef: true}),
		WithRootSyncScope(),
		withCollectionValidation(290, policyACLValidation),
	)
}

func (PolicyACLResource) GetType() ResourceType            { return ResourceTypePolicyACL }
func (r PolicyACLResource) GetMoniker() string             { return r.DisplayName }
func (PolicyACLResource) GetKonnectMonikerFilter() string  { return "" }
func (PolicyACLResource) TryMatchKonnectResource(any) bool { return false }
func (PolicyACLResource) SetDefaults()                     {}
func (r PolicyACLResource) Protected() bool                { return r.Kongctl.IsProtected() }

func (r PolicyACLResource) GetDependencies() []ResourceRef {
	a := r.Anchor
	if a == nil || a.ID == nil || a.DirectoryID == nil {
		return nil
	}
	var deps []ResourceRef
	if ref, _, ok := tags.ParseRefPlaceholder(*a.DirectoryID); ok {
		deps = append(deps, ResourceRef{Kind: ResourceTypeIdentityDirectory, Ref: ref})
	}
	if ref, _, ok := tags.ParseRefPlaceholder(*a.ID); ok {
		kind := ResourceTypeIdentityPrincipal
		if a.Type == SchemaFieldGroup {
			kind = ResourceTypeIdentityGroup
		}
		deps = append(deps, ResourceRef{Kind: kind, Ref: ref})
	}
	return deps
}

func policyACLValidation(rs *ResourceSet) func(*PolicyACLResource) error {
	return func(r *PolicyACLResource) error {
		if err := validateCollectionResource(rs, r); err != nil {
			return err
		}
		for _, dep := range r.GetDependencies() {
			target, ok := rs.GetResourceByRef(dep.Ref)
			if !ok || target.GetType() != dep.Kind {
				return fmt.Errorf("policy ACL %q anchor requires %s reference %q", r.Ref, dep.Kind, dep.Ref)
			}
			if child, ok := target.(interface{ GetParentRef() *ResourceRef }); ok {
				parent := child.GetParentRef()
				dir, _, byRef := tags.ParseRefPlaceholder(*r.Anchor.DirectoryID)
				if byRef && parent != nil && parent.Ref != dir {
					return fmt.Errorf("policy ACL %q anchor references a different directory than %q", r.Ref, dep.Ref)
				}
			}
			if p, ok := target.(*IdentityPrincipalResource); ok && p.TypeDeclared() {
				kind := SchemaFieldPrincipal
				if p.Type != nil {
					kind = *p.Type
				}
				if kind != r.Anchor.Type {
					return fmt.Errorf("policy ACL %q anchor.type does not match principal %q", r.Ref, dep.Ref)
				}
			}
		}
		return nil
	}
}

func (r PolicyACLResource) Validate() error {
	if err := ValidateRef(r.Ref); err != nil {
		return err
	}
	return r.PolicyACLConfig.Validate()
}

func (a PolicyACLAnchor) validate() error {
	switch a.Type {
	case SchemaFieldGroup, "user", "agent", "project", SchemaFieldPrincipal:
	default:
		return fmt.Errorf("anchor.type must be group, user, agent, project or principal")
	}
	if a.ID == nil && a.DirectoryID == nil {
		return nil
	}
	if a.ID == nil || a.DirectoryID == nil {
		return fmt.Errorf("anchor.id and anchor.directory_id must be supplied together")
	}
	for _, v := range []string{*a.ID, *a.DirectoryID} {
		if util.IsValidUUID(v) {
			continue
		}
		if _, field, ok := tags.ParseRefPlaceholder(v); !ok || field != "id" {
			return fmt.Errorf("anchor.id and anchor.directory_id require UUIDs or !ref <ref>#id")
		}
	}
	return nil
}

func (c PolicyACLConfig) Validate() error {
	if strings.TrimSpace(c.DisplayName) == "" || utf8.RuneCountInString(c.DisplayName) > 255 {
		return fmt.Errorf("display_name must be 1–255 characters")
	}
	if len(c.Labels) > 50 {
		return fmt.Errorf("labels may contain at most 50 entries")
	}
	for k, value := range c.Labels {
		if err := labels.ValidateLabel(k); err != nil {
			return err
		}
		if !aclLabelValue.MatchString(value) {
			return fmt.Errorf("invalid policy ACL label value for %q", k)
		}
		if strings.HasPrefix(k, "kong") {
			return fmt.Errorf("policy ACL label keys must not start with kong")
		}
	}
	switch c.Type {
	case "raw":
		if c.Effect != nil || c.Anchor != nil || c.Resources != nil {
			return fmt.Errorf("raw ACLs cannot specify effect, anchor or resources")
		}
		if c.CedarPolicy == nil || strings.TrimSpace(*c.CedarPolicy) == "" ||
			utf8.RuneCountInString(*c.CedarPolicy) > 65536 {
			return fmt.Errorf("raw ACLs require cedar_policy of 1–65536 characters")
		}
		return nil
	case "definition":
		if c.CedarPolicy != nil {
			return fmt.Errorf("definition ACLs cannot specify cedar_policy")
		}
		if c.Effect == nil || (*c.Effect != "allow" && *c.Effect != "deny") {
			return fmt.Errorf("definition ACLs require effect: allow or deny")
		}
	default:
		return fmt.Errorf("type must be definition or raw")
	}
	if c.Anchor != nil {
		if err := c.Anchor.validate(); err != nil {
			return err
		}
	}
	if len(c.Resources) < 1 || len(c.Resources) > 64 {
		return fmt.Errorf("definition ACLs require 1–64 resources")
	}
	for i, r := range c.Resources {
		if r.Type != c.Resources[0].Type {
			return fmt.Errorf("all ACL resources must have the same type")
		}
		if err := r.validate(); err != nil {
			return fmt.Errorf("resources[%d]: %w", i, err)
		}
	}
	return nil
}

var (
	aclLabelValue = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9._-]{0,61}[a-zA-Z0-9])?$`)
	aclDimension  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,254}$`)
	aclPattern    = regexp.MustCompile(`^([A-Za-z0-9]|\\\*)([A-Za-z0-9._:/*-]|\\\*)*$`)
)

func (r PolicyACLTarget) validate() error {
	switch r.Type {
	case "Model":
		if r.ModelID == nil || len(*r.ModelID) > 255 || (*r.ModelID != "*" && !aclPattern.MatchString(*r.ModelID)) {
			return fmt.Errorf("a Model target requires a valid model_id")
		}
		if r.Name != nil || r.Tools != nil {
			return fmt.Errorf("a Model target cannot specify name or tools")
		}
		if r.Provider != nil && !aclDimension.MatchString(*r.Provider) {
			return fmt.Errorf("invalid provider")
		}
	case "McpServer":
		if r.Name == nil || (*r.Name != "*" && !aclDimension.MatchString(*r.Name)) {
			return fmt.Errorf("an McpServer target requires a valid name")
		}
		if r.ModelID != nil || r.Provider != nil {
			return fmt.Errorf("an McpServer target cannot specify model_id or provider")
		}
		if r.Tools != nil && (len(r.Tools) == 0 || len(r.Tools) > 64) {
			return fmt.Errorf("tools must contain 1–64 names when supplied")
		}
		for _, tool := range r.Tools {
			if len(tool) > 255 || !aclPattern.MatchString(tool) {
				return fmt.Errorf("invalid tool name")
			}
		}
	default:
		return fmt.Errorf("type must be Model or McpServer")
	}
	return nil
}

func (s *SyncScope) addPolicyACLNamespace(ns string) {
	if s.PolicyACLNamespaces == nil {
		s.PolicyACLNamespaces = make(map[string]struct{})
	}
	s.PolicyACLNamespaces[ns] = struct{}{}
}

// Capture before merging files so an empty list selects only its source namespace.
func (rs *ResourceSet) CapturePolicyACLNamespaces(defaultNamespace string) {
	if rs.Policies == nil || !rs.SyncScope.RootInScope(ResourceTypePolicyACL) {
		return
	}
	if len(rs.Policies.ACLs) == 0 {
		rs.SyncScope.addPolicyACLNamespace(defaultNamespace)
	}
	for _, acl := range rs.Policies.ACLs {
		rs.SyncScope.addPolicyACLNamespace(GetNamespace(acl.Kongctl))
	}
}

func (c PolicyACLConfig) PayloadMap() (map[string]any, error) {
	return marshalObjectToMap(c, "policy ACL")
}

func PolicyACLMatch(metadata map[string]string, namespace, ref string) bool {
	return namespace != "" && ref != "" && metadata[ManagedByToolKey] == ManagedByTool &&
		metadata[ChildNamespaceKey] == namespace && metadata[ManagedByRefKey] == ref
}

// Describe the two API unions explicitly so that explain, scaffold and the
// loader agree on which fields belong to each form.
func policyACLExplainNode(_ ExplainBuildContext) (*ExplainNode, error) {
	common := []*ExplainField{
		explainResourceRefField(),
		explainKongctlField(),
		explainField("display_name", explainStringNode("Example model policy"), true, true),
		explainField(
			"labels",
			&ExplainNode{Kind: explainKindObject, Additional: explainStringNode("value")},
			false,
			false,
		),
	}
	anchor := explainObject(
		explainField("type", &ExplainNode{
			Kind:    explainKindString,
			Literal: SchemaFieldGroup,
			Enum:    []any{SchemaFieldGroup, "user", "agent", "project", SchemaFieldPrincipal},
		}, true, true),
		explainField("id", explainStringNode("!ref my-group#id"), false, false),
		explainField("directory_id", explainStringNode("!ref my-directory#id"), false, false),
	)
	anchor.Description = "Omit for organization-wide scope. Use type alone or supply both id and directory_id."
	model := explainObject(
		explainField("type", explainConstStringNode("Model"), true, true),
		explainField("model_id", &ExplainNode{
			Kind: explainKindString, Literal: "example-model",
			Description: "Client-facing model alias or name. Use * to select all models.",
		}, true, true),
		explainField("provider", explainStringNode("example-provider"), false, false),
	)
	server := explainObject(
		explainField("type", explainConstStringNode("McpServer"), true, true),
		explainField("name", explainStringNode("example-server"), true, true),
		explainField("tools", explainArrayOf(explainStringNode("example-tool")), false, false),
	)
	targets := explainArrayOf(explainUnionNode(model, server))
	targets.Description = "Select 1–64 resources of the same type."
	definition := explainObject(append(
		common,
		explainField("type", explainConstStringNode("definition"), true, true),
		explainField(
			"effect",
			&ExplainNode{Kind: explainKindString, Literal: "deny", Enum: []any{"allow", "deny"}},
			true,
			true,
		),
		explainField("anchor", anchor, false, false),
		explainField("resources", targets, true, true),
	)...)
	raw := explainObject(append(common,
		explainField("type", explainConstStringNode("raw"), true, true),
		explainField("cedar_policy", &ExplainNode{
			Kind: explainKindString, Literal: "!file ./policy.cedar", Description: "Cedar text, inline or from !file.",
		}, true, true),
		explainField("resources", &ExplainNode{Kind: jsonNullLiteral, Literal: "null"}, false, false),
	)...)
	return explainUnionNode(definition, raw), nil
}
