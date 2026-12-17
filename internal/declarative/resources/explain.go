package resources

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kong/sdk-konnect-go/optionalnullable"

	capmaturity "github.com/kong/kongctl/internal/maturity"
)

const (
	jsonSchemaDraft202012 = "https://json-schema.org/draft/2020-12/schema"
	explainKindArray      = "array"
	explainKindObject     = "object"
	explainKindString     = "string"
	explainKindInteger    = "integer"
	yamlTagRef            = "!ref"
	yamlTagExternal       = "!external"
	yamlTagLookup         = "!lookup"
	explainKindBoolean    = "boolean"

	explainResourceClassTopLevel = "top-level"
	explainResourceClassChild    = "child"
	explainResourceClassGrouped  = "grouped"
)

type ExplainRegistration struct {
	typ           reflect.Type
	aliases       []string
	fieldHints    map[string]ExplainFieldHint
	schemaBuilder func(ExplainBuildContext) (*ExplainNode, error)
}

type ExplainOption func(*ExplainRegistration)

type ExplainFieldHint struct {
	Description  string
	Default      any
	DefaultFrom  string
	Enum         []any
	FileSample   string
	Literal      string
	Recommended  *bool
	PreferredTag string
	RefKind      string
	Notes        []string
	LoadOpaque   bool
}

type ExplainBuildContext struct {
	ResourceType ResourceType
	Registration ExplainRegistration
}

type ExplainRelation struct {
	ParentAlias   string `json:"parent_alias"    yaml:"parent_alias"`
	ParentType    string `json:"parent_type"     yaml:"parent_type"`
	FieldName     string `json:"field_name"      yaml:"field_name"`
	FieldArray    bool   `json:"field_array"     yaml:"field_array"`
	ChildAlias    string `json:"child_alias"     yaml:"child_alias"`
	ParentRootKey string `json:"parent_root_key" yaml:"parent_root_key"`
}

type ExplainDoc struct {
	ResourceType              ResourceType      `json:"resource_type"               yaml:"resource_type"`
	CanonicalAlias            string            `json:"canonical_alias"             yaml:"canonical_alias"`
	Aliases                   []string          `json:"aliases,omitempty"           yaml:"aliases,omitempty"`
	ResourceClass             string            `json:"resource_class"              yaml:"resource_class"`
	RootKey                   string            `json:"root_key,omitempty"          yaml:"root_key,omitempty"`
	SupportsRoot              bool              `json:"supports_root"               yaml:"supports_root"`
	SupportsNestedDeclaration bool              `json:"supports_nested_declaration" yaml:"supports_nested_declaration"`
	NestedRelations           []ExplainRelation `json:"nested_relations,omitempty"  yaml:"nested_relations,omitempty"`
	ParentRelations           []ExplainRelation `json:"parent_relations,omitempty"  yaml:"parent_relations,omitempty"`
	SupportsKongctl           bool              `json:"supports_kongctl"            yaml:"supports_kongctl"`
	Maturity                  ExplainMaturity   `json:"maturity"                    yaml:"maturity"`
	Schema                    *ExplainNode      `json:"-"                           yaml:"-"`
	nestedFields              map[string]ResourceType
}

type ExplainSubject struct {
	Doc               *ExplainDoc
	Node              *ExplainNode
	DisplayPath       string
	FieldPath         []string
	FieldRelativePath []string
	FieldRequired     bool
	FieldRecommended  bool
	ScaffoldSteps     []ExplainScaffoldStep
	ScaffoldOmit      []string
	ScaffoldTrail     []ExplainScaffoldNode
	AncestorTypes     []ResourceType
	ResourceTarget    bool
}

type ExplainScaffoldStep struct {
	Name  string
	Array bool
}

type ExplainScaffoldNode struct {
	Step ExplainScaffoldStep
	Node *ExplainNode
	Omit []string
}

type ExplainNode struct {
	Kind           string
	Description    string
	Default        any
	DefaultFrom    string
	Enum           []any
	Const          any
	Nullable       bool
	Recommended    bool
	PreferredTag   string
	RefKind        string
	Relationship   *ExplainRelationship
	Notes          []string
	Literal        string
	Properties     []*ExplainField
	propIndex      map[string]*ExplainField
	Items          *ExplainNode
	Additional     *ExplainNode
	OneOf          []*ExplainNode
	inclusiveUnion bool
	truncated      bool
	loadOpaque     bool
	loadRejected   map[string]string
}

type ExplainField struct {
	Name        string
	Node        *ExplainNode
	Required    bool
	Recommended bool
}

type JSONSchema struct {
	Schema        string                  `json:"$schema,omitempty"                               yaml:"$schema,omitempty"` //nolint:lll
	ID            string                  `json:"$id,omitempty"                                   yaml:"$id,omitempty"`
	Ref           string                  `json:"$ref,omitempty"                                  yaml:"$ref,omitempty"`
	Defs          map[string]*JSONSchema  `json:"$defs,omitempty"                                 yaml:"$defs,omitempty"`       //nolint:lll
	Title         string                  `json:"title,omitempty"                                 yaml:"title,omitempty"`       //nolint:lll
	Description   string                  `json:"description,omitempty"                           yaml:"description,omitempty"` //nolint:lll
	Type          any                     `json:"type,omitempty"                                  yaml:"type,omitempty"`
	Properties    map[string]*JSONSchema  `json:"properties,omitempty"                            yaml:"properties,omitempty"`           //nolint:lll
	Required      []string                `json:"required,omitempty"                              yaml:"required,omitempty"`             //nolint:lll
	Items         *JSONSchema             `json:"items,omitempty"                                 yaml:"items,omitempty"`                //nolint:lll
	Additional    any                     `json:"additionalProperties,omitempty"                  yaml:"additionalProperties,omitempty"` //nolint:lll
	OneOf         []*JSONSchema           `json:"oneOf,omitempty"                                 yaml:"oneOf,omitempty"`                //nolint:lll
	AnyOf         []*JSONSchema           `json:"anyOf,omitempty"                                 yaml:"anyOf,omitempty"`                //nolint:lll
	Const         any                     `json:"const,omitempty"                                 yaml:"const,omitempty"`                //nolint:lll
	Enum          []any                   `json:"enum,omitempty"                                  yaml:"enum,omitempty"`
	Default       any                     `json:"default,omitempty"                               yaml:"default,omitempty"`                               //nolint:lll
	XResource     any                     `json:"x-kongctl-resource,omitempty"                    yaml:"x-kongctl-resource,omitempty"`                    //nolint:lll
	XPath         string                  `json:"x-kongctl-path,omitempty"                        yaml:"x-kongctl-path,omitempty"`                        //nolint:lll
	XRootKey      string                  `json:"x-kongctl-root-key,omitempty"                    yaml:"x-kongctl-root-key,omitempty"`                    //nolint:lll
	XClass        string                  `json:"x-kongctl-resource-class,omitempty"              yaml:"x-kongctl-resource-class,omitempty"`              //nolint:lll
	XRefKind      string                  `json:"x-kongctl-ref-kind,omitempty"                    yaml:"x-kongctl-ref-kind,omitempty"`                    //nolint:lll
	XRelationship *ExplainRelationship    `json:"x-kongctl-relationship,omitempty"                yaml:"x-kongctl-relationship,omitempty"`                //nolint:lll
	XTag          string                  `json:"x-kongctl-preferred-tag,omitempty"               yaml:"x-kongctl-preferred-tag,omitempty"`               //nolint:lll
	XDefault      string                  `json:"x-kongctl-default-from,omitempty"                yaml:"x-kongctl-default-from,omitempty"`                //nolint:lll
	XNotes        []string                `json:"x-kongctl-notes,omitempty"                       yaml:"x-kongctl-notes,omitempty"`                       //nolint:lll
	XSubject      *ExplainSchemaSubject   `json:"x-kongctl-subject,omitempty"                     yaml:"x-kongctl-subject,omitempty"`                     //nolint:lll
	XPlacement    *ExplainSchemaPlacement `json:"x-kongctl-placement,omitempty"                   yaml:"x-kongctl-placement,omitempty"`                   //nolint:lll
	XRoot         *bool                   `json:"x-kongctl-supports-root,omitempty"               yaml:"x-kongctl-supports-root,omitempty"`               //nolint:lll
	XNestedDecl   *bool                   `json:"x-kongctl-supports-nested-declaration,omitempty" yaml:"x-kongctl-supports-nested-declaration,omitempty"` //nolint:lll
	XMaturity     *ExplainMaturity        `json:"x-kongctl-maturity,omitempty"                    yaml:"x-kongctl-maturity,omitempty"`                    //nolint:lll
	loadRejected  map[string]string
}

// LoadRejectedFieldMessage returns load-only guidance for a recognized field
// that is intentionally excluded from the accepted schema.
func (s *JSONSchema) LoadRejectedFieldMessage(name string) string {
	if s == nil {
		return ""
	}
	return s.loadRejected[name]
}

// ExplainRelationship describes the user-visible contract of a resource relationship field.
type ExplainRelationship struct {
	Target              ResourceType            `json:"target,omitempty"               yaml:"target,omitempty"`
	Targets             []ResourceType          `json:"targets,omitempty"              yaml:"targets,omitempty"`
	TargetDiscriminator string                  `json:"target_discriminator,omitempty" yaml:"target_discriminator,omitempty"` //nolint:lll
	Kind                RelationshipKind        `json:"kind"                           yaml:"kind"`
	Cardinality         RelationshipCardinality `json:"cardinality"                    yaml:"cardinality"`
	ResultField         RelationshipResultField `json:"result_field"                   yaml:"result_field"`
	AcceptedTags        []string                `json:"accepted_tags,omitempty"        yaml:"accepted_tags,omitempty"`
	Selectors           []string                `json:"selectors,omitempty"            yaml:"selectors,omitempty"`
	ScopeField          string                  `json:"scope_field,omitempty"          yaml:"scope_field,omitempty"`
	RootOnly            bool                    `json:"root_only,omitempty"            yaml:"root_only,omitempty"`
}

type ExplainSchemaSubject struct {
	Kind        string `json:"kind"                  yaml:"kind"`
	Path        string `json:"path"                  yaml:"path"`
	Required    *bool  `json:"required,omitempty"    yaml:"required,omitempty"`
	Recommended *bool  `json:"recommended,omitempty" yaml:"recommended,omitempty"`
}

type ExplainSchemaPlacement struct {
	YAMLPath        string   `json:"yaml_path,omitempty"         yaml:"yaml_path,omitempty"`
	RootYAMLPath    string   `json:"root_yaml_path,omitempty"    yaml:"root_yaml_path,omitempty"`
	NestedYAMLPath  string   `json:"nested_yaml_path,omitempty"  yaml:"nested_yaml_path,omitempty"`
	NestedYAMLPaths []string `json:"nested_yaml_paths,omitempty" yaml:"nested_yaml_paths,omitempty"`
}

type ExplainSchemaResource struct {
	Name          string `json:"name"           yaml:"name"`
	ResourceClass string `json:"resource_class" yaml:"resource_class"`
}

var (
	explainDocCache   = make(map[ResourceType]*ExplainDoc)
	explainDocCacheMu sync.RWMutex

	recommendedFieldNames = map[string]struct{}{
		SchemaFieldRef:  {},
		SchemaFieldName: {},
		"display_name":  {},
		"description":   {},
		"version":       {},
		"slug":          {},
		"spec":          {},
	}
	fileFieldSamples = map[string]string{
		"content":            "./content.txt",
		"css":                "./custom.css",
		"robots":             "./robots.txt",
		"custom_certificate": "./certs/cert.pem",
		"custom_private_key": "./certs/key.pem",
	}
)

func AutoExplain[R any](opts ...ExplainOption) ExplainRegistration {
	reg := ExplainRegistration{
		typ:        reflect.TypeFor[R](),
		fieldHints: make(map[string]ExplainFieldHint),
	}
	for _, opt := range opts {
		opt(&reg)
	}
	return reg
}

func WithExplainAliases(aliases ...string) ExplainOption {
	return func(reg *ExplainRegistration) {
		reg.aliases = append(reg.aliases, aliases...)
	}
}

func WithExplainFieldHint(path string, hint ExplainFieldHint) ExplainOption {
	return func(reg *ExplainRegistration) {
		if reg.fieldHints == nil {
			reg.fieldHints = make(map[string]ExplainFieldHint)
		}
		reg.fieldHints[path] = mergeExplainFieldHint(reg.fieldHints[path], hint)
	}
}

func WithExplainRecommendedFields(paths ...string) ExplainOption {
	return func(reg *ExplainRegistration) {
		for _, path := range paths {
			hint := reg.fieldHints[path]
			recommended := true
			hint.Recommended = &recommended
			reg.fieldHints[path] = hint
		}
	}
}

func WithExplainSchemaBuilder(fn func(ExplainBuildContext) (*ExplainNode, error)) ExplainOption {
	return func(reg *ExplainRegistration) {
		reg.schemaBuilder = fn
	}
}

func mergeExplainFieldHint(base ExplainFieldHint, override ExplainFieldHint) ExplainFieldHint {
	result := base
	if override.Description != "" {
		result.Description = override.Description
	}
	if override.Default != nil {
		result.Default = override.Default
	}
	if override.DefaultFrom != "" {
		result.DefaultFrom = override.DefaultFrom
	}
	if len(override.Enum) > 0 {
		result.Enum = append([]any(nil), override.Enum...)
	}
	if override.FileSample != "" {
		result.FileSample = override.FileSample
	}
	if override.Literal != "" {
		result.Literal = override.Literal
	}
	if override.Recommended != nil {
		value := *override.Recommended
		result.Recommended = &value
	}
	if override.PreferredTag != "" {
		result.PreferredTag = override.PreferredTag
	}
	if override.RefKind != "" {
		result.RefKind = override.RefKind
	}
	if len(override.Notes) > 0 {
		result.Notes = append([]string(nil), override.Notes...)
	}
	result.LoadOpaque = result.LoadOpaque || override.LoadOpaque
	return result
}

func ResolveExplainSubject(path string) (*ExplainSubject, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("resource path is required")
	}

	segments := strings.Split(path, ".")
	if segments[0] == "policies" {
		if len(segments) == 1 {
			subject, err := ResolveExplainSubject(PolicyACLCollection)
			if err != nil {
				return nil, err
			}
			// The group is an object. Keep its ACL collection in the starter YAML.
			subject.DisplayPath = path
			subject.Node = subject.ScaffoldTrail[0].Node
			subject.Doc = &ExplainDoc{
				CanonicalAlias: path,
				RootKey:        path,
				ResourceClass:  explainResourceClassGrouped,
				SupportsRoot:   true,
				Schema:         subject.Node,
				Maturity:       subject.Doc.Maturity,
			}
			return subject, nil
		}
		if segments[1] != "acls" {
			return nil, fmt.Errorf("unsupported resource path %q", path)
		}
		subject, err := ResolveExplainSubject(
			strings.Join(append([]string{string(ResourceTypePolicyACL)}, segments[2:]...), "."),
		)
		if err != nil {
			return nil, err
		}
		subject.DisplayPath = path
		return subject, nil
	}
	if len(segments) >= 3 && segments[0] == "ai" && segments[1] == "cost_management" {
		kind, ok := aiCostExplainKind(segments[2])
		if !ok {
			return nil, fmt.Errorf("unsupported resource path %q", path)
		}
		subject, err := ResolveExplainSubject(strings.Join(append([]string{string(kind)}, segments[3:]...), "."))
		if err != nil {
			return nil, err
		}
		subject.DisplayPath = path
		return subject, nil
	}
	if strings.TrimSpace(segments[0]) == "identity" {
		if len(segments) < 2 {
			return nil, fmt.Errorf("unsupported resource path %q", path)
		}
		kind := ResourceTypeIdentityDirectory
		resourceStart := 2
		switch segments[1] {
		case "directory", "directories":
		case "vault":
			if len(segments) < 3 {
				return nil, fmt.Errorf("use identity.vault.keys, providers or provider_credentials")
			}
			resourceStart = 3
			switch segments[2] {
			case "key", "keys":
				kind = ResourceTypeIdentityVaultKey
			case "provider", "providers":
				kind = ResourceTypeIdentityVaultProvider
			case "provider_credential", "provider_credentials":
				kind = ResourceTypeIdentityVaultProviderCredential
			default:
				return nil, fmt.Errorf("unsupported resource path %q", path)
			}
		case "trusted_idp", "trusted_idps", "trusted-idp", "trusted-idps":
			kind = ResourceTypeIdentityTrustedIDP
		case "vault_provider", "vault_providers", "vault-provider", "vault-providers":
			kind = ResourceTypeIdentityVaultProvider
		case "vault_provider_credential", "vault_provider_credentials",
			"vault-provider-credential", "vault-provider-credentials":
			kind = ResourceTypeIdentityVaultProviderCredential
		case "vault_key", "vault_keys", "vault-key", "vault-keys":
			kind = ResourceTypeIdentityVaultKey
		case "membership", "memberships":
			kind = ResourceTypeIdentityGroupMembership
		case "principal_api_key", "principal_api_keys", "principal-api-key", "principal-api-keys":
			kind = ResourceTypeIdentityPrincipalAPIKey
		case "group_api_key", "group_api_keys", "group-api-key", "group-api-keys":
			kind = ResourceTypeIdentityGroupAPIKey
		case "basic_auth", "basic_auths", "basic-auth", "basic-auths":
			kind = ResourceTypeIdentityBasicAuth
		case "group", "groups":
			kind = ResourceTypeIdentityGroup
		case "principal", "principals":
			kind = ResourceTypeIdentityPrincipal
		case "identities", "principal_identity", "principal_identities":
			kind = ResourceTypeIdentityPrincipalIdentity
		case "scopes", "scope":
			kind = ResourceTypeIdentityAuthServerScope
		case "claims", "claim":
			kind = ResourceTypeIdentityAuthServerClaim
		case "clients", "client":
			kind = ResourceTypeIdentityAuthServerClient
		case "auth_servers", "auth_server", "auth-servers", "auth-server":
			kind = ResourceTypeIdentityAuthServer
		default:
			return nil, fmt.Errorf("unsupported resource path %q", path)
		}
		canonical := append([]string{string(kind)}, segments[resourceStart:]...)
		subject, err := ResolveExplainSubject(strings.Join(canonical, "."))
		if err != nil {
			return nil, err
		}
		subject.DisplayPath = path
		return subject, nil
	}
	if strings.TrimSpace(segments[0]) == SchemaFieldOrganization {
		return resolveOrganizationExplainSubject(path, segments)
	}
	if strings.TrimSpace(segments[0]) == "analytics" {
		return resolveAnalyticsExplainSubject(path, segments)
	}

	doc, ok := explainDocByAlias(strings.TrimSpace(segments[0]))
	if !ok {
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}

	subject := &ExplainSubject{
		Doc:            doc,
		Node:           doc.Schema.clone(),
		DisplayPath:    path,
		ResourceTarget: true,
	}

	if doc.ResourceType == ResourceTypeDashboard {
		if err := applyAnalyticsDashboardScaffold(subject); err != nil {
			return nil, err
		}
	}

	if doc.SupportsRoot {
		subject.ScaffoldSteps = []ExplainScaffoldStep{{Name: doc.RootKey, Array: true}}
		subject.ScaffoldTrail = []ExplainScaffoldNode{{
			Step: ExplainScaffoldStep{Name: doc.RootKey, Array: true},
			Node: doc.Schema.clone(),
		}}
	}
	if doc.ResourceType == ResourceTypePolicyACL {
		root, err := policyACLExplainRoot()
		if err != nil {
			return nil, err
		}
		subject.ScaffoldSteps = []ExplainScaffoldStep{{Name: "policies"}, {Name: "acls", Array: true}}
		subject.ScaffoldTrail = []ExplainScaffoldNode{
			{Step: subject.ScaffoldSteps[0], Node: root},
			{Step: subject.ScaffoldSteps[1], Node: doc.Schema.clone()},
		}
	}
	if collection := aiCostExplainCollection(doc.ResourceType); collection != "" {
		if err := applyAICostScaffold(subject, collection); err != nil {
			return nil, err
		}
	}

	if doc.ResourceType == ResourceTypeIdentityTrustedIDP ||
		doc.ResourceType == ResourceTypeIdentityVaultProviderCredential ||
		doc.ResourceType == ResourceTypeIdentityVaultProvider || doc.ResourceType == ResourceTypeIdentityVaultKey ||
		doc.ResourceType == ResourceTypeIdentityDirectory ||
		doc.ResourceType == ResourceTypeIdentityPrincipal ||
		doc.ResourceType == ResourceTypeIdentityPrincipalIdentity || doc.ResourceType == ResourceTypeIdentityGroup ||
		doc.ResourceType == ResourceTypeIdentityGroupMembership ||
		doc.ResourceType == ResourceTypeIdentityPrincipalAPIKey || doc.ResourceType == ResourceTypeIdentityGroupAPIKey ||
		doc.ResourceType == ResourceTypeIdentityBasicAuth ||
		doc.ResourceType == ResourceTypeIdentityAuthServer ||
		doc.ResourceType == ResourceTypeIdentityAuthServerScope ||
		doc.ResourceType == ResourceTypeIdentityAuthServerClaim ||
		doc.ResourceType == ResourceTypeIdentityAuthServerClient {
		groupNode, err := autoExplainNode(reflect.TypeFor[IdentityResource](), nil, defaultExplainHints(""), nil)
		if err != nil {
			return nil, err
		}
		collection := "directories"
		if doc.ResourceType == ResourceTypeIdentityVaultProviderCredential {
			collection = "vault.provider_credentials"
		}
		if doc.ResourceType == ResourceTypeIdentityTrustedIDP {
			collection = "trusted_idps"
		}
		if doc.ResourceType == ResourceTypeIdentityVaultProvider {
			collection = "vault.providers"
		}
		if doc.ResourceType == ResourceTypeIdentityVaultKey {
			collection = "vault.keys"
		}
		if doc.ResourceType == ResourceTypeIdentityBasicAuth {
			collection = "basic_auths"
		}
		if doc.ResourceType == ResourceTypeIdentityPrincipalAPIKey {
			collection = "principal_api_keys"
		}
		if doc.ResourceType == ResourceTypeIdentityGroupAPIKey {
			collection = "group_api_keys"
		}
		if doc.ResourceType == ResourceTypeIdentityGroupMembership {
			collection = "memberships"
		}
		if doc.ResourceType == ResourceTypeIdentityGroup {
			collection = "groups"
		}
		if doc.ResourceType == ResourceTypeIdentityPrincipal {
			collection = "principals"
		}
		if doc.ResourceType == ResourceTypeIdentityPrincipalIdentity {
			collection = "identities"
		}
		if doc.ResourceType == ResourceTypeIdentityAuthServer {
			collection = "auth_servers"
		}
		if doc.ResourceType == ResourceTypeIdentityAuthServerScope {
			collection = "scopes"
		}
		if doc.ResourceType == ResourceTypeIdentityAuthServerClaim {
			collection = "claims"
		}
		if doc.ResourceType == ResourceTypeIdentityAuthServerClient {
			collection = "clients"
		}
		subject.ScaffoldSteps = []ExplainScaffoldStep{{Name: "identity"}}
		subject.ScaffoldTrail = []ExplainScaffoldNode{{Step: subject.ScaffoldSteps[0], Node: groupNode}}
		parts := strings.Split(collection, ".")
		for i, part := range parts {
			step := ExplainScaffoldStep{Name: part, Array: i == len(parts)-1}
			node := doc.Schema.clone()
			if !step.Array {
				field, _ := groupNode.property(part)
				groupNode = field.Node
				node = groupNode.clone()
			}
			subject.ScaffoldSteps = append(subject.ScaffoldSteps, step)
			subject.ScaffoldTrail = append(subject.ScaffoldTrail, ExplainScaffoldNode{Step: step, Node: node})
		}
	}

	if len(segments) == 1 {
		if doc.ResourceType == ResourceTypeOrganizationTeam {
			if err := applyOrganizationTeamScaffold(subject); err != nil {
				return nil, err
			}
		}
		if !doc.SupportsRoot && len(doc.ParentRelations) > 0 {
			relation := doc.ParentRelations[0]
			subject.ScaffoldSteps = append(
				subject.ScaffoldSteps,
				ExplainScaffoldStep{Name: relation.ParentRootKey, Array: true},
				ExplainScaffoldStep{Name: relation.FieldName, Array: relation.FieldArray},
			)
			if parentDoc, ok := explainDocByType(ResourceType(relation.ParentType)); ok {
				subject.ScaffoldTrail = []ExplainScaffoldNode{
					{
						Step: ExplainScaffoldStep{Name: relation.ParentRootKey, Array: true},
						Node: parentDoc.Schema.clone(),
					},
					{
						Step: ExplainScaffoldStep{Name: relation.FieldName, Array: relation.FieldArray},
						Node: doc.Schema.clone(),
						Omit: scaffoldOmitFields([]ResourceType{ResourceType(relation.ParentType)}),
					},
				}
			}
			subject.AncestorTypes = append(subject.AncestorTypes, ResourceType(relation.ParentType))
		}
		subject.ScaffoldOmit = scaffoldOmitFields(subject.AncestorTypes)
		return subject, nil
	}

	currentDoc := doc
	currentNode := subject.Node
	if len(subject.ScaffoldSteps) == 0 {
		subject.ScaffoldSteps = nil
	}

	var ancestors []ResourceType
	var relativePath []string
	for i, segment := range segments[1:] {
		segment = strings.TrimSpace(segment)
		field, ok := currentNode.property(segment)
		if !ok {
			return nil, fmt.Errorf("field %q not found in %q", segment, strings.Join(segments[:i+1], "."))
		}

		nextNode := field.Node
		resourceTarget := false
		if nextNode.Kind == explainKindArray && nextNode.Items != nil && nextNode.Items.Kind == explainKindObject {
			nextNode = nextNode.Items.clone()
			resourceTarget = true
		} else {
			nextNode = nextNode.clone()
		}

		subject.FieldPath = append(subject.FieldPath, segment)
		relativePath = append(relativePath, segment)
		subject.FieldRelativePath = append([]string(nil), relativePath...)
		subject.FieldRequired = field.Required
		subject.FieldRecommended = field.Recommended
		currentNode = nextNode

		if childType, ok := currentDoc.nestedFields[strings.Join(relativePath, ".")]; ok {
			if childDoc, ok := explainDocByType(childType); ok {
				if len(subject.ScaffoldSteps) == 0 {
					subject.ScaffoldSteps = []ExplainScaffoldStep{{Name: currentDoc.RootKey, Array: true}}
				}
				isArray := field.Node.Kind == explainKindArray
				groupNode := currentDoc.Schema
				for _, part := range relativePath[:len(relativePath)-1] {
					groupField, _ := groupNode.property(part)
					groupNode = groupField.Node
					step := ExplainScaffoldStep{Name: part}
					subject.ScaffoldSteps = append(subject.ScaffoldSteps, step)
					subject.ScaffoldTrail = append(subject.ScaffoldTrail,
						ExplainScaffoldNode{Step: step, Node: groupNode.clone()})
				}
				subject.ScaffoldSteps = append(
					subject.ScaffoldSteps,
					ExplainScaffoldStep{Name: segment, Array: isArray},
				)
				ancestors = append(ancestors, currentDoc.ResourceType)
				subject.ScaffoldTrail = append(subject.ScaffoldTrail, ExplainScaffoldNode{
					Step: ExplainScaffoldStep{Name: segment, Array: isArray},
					Node: childDoc.Schema.clone(),
					Omit: scaffoldOmitFields(ancestors),
				})
				currentDoc = childDoc
				currentNode = childDoc.Schema.clone()
				resourceTarget = true
				relativePath = nil
				subject.FieldRelativePath = nil
			}
		}

		subject.Node = currentNode
		subject.ResourceTarget = resourceTarget
	}

	subject.Doc = currentDoc
	subject.AncestorTypes = ancestors
	subject.ScaffoldOmit = scaffoldOmitFields(ancestors)

	return subject, nil
}

func resolveOrganizationExplainSubject(path string, segments []string) (*ExplainSubject, error) {
	if len(segments) < 2 {
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}

	organizationNode, err := organizationExplainNode()
	if err != nil {
		return nil, err
	}

	switch strings.TrimSpace(segments[1]) {
	case SchemaFieldTeams:
		teamDoc, ok := explainDocByType(ResourceTypeOrganizationTeam)
		if !ok {
			return nil, fmt.Errorf(
				"resource type %q does not have explain registration",
				ResourceTypeOrganizationTeam,
			)
		}
		subject := &ExplainSubject{
			Doc:            teamDoc,
			Node:           teamDoc.Schema.clone(),
			DisplayPath:    path,
			ResourceTarget: true,
			FieldPath:      []string{SchemaFieldTeams},
			ScaffoldSteps: []ExplainScaffoldStep{
				{Name: SchemaFieldOrganization},
				{Name: SchemaFieldTeams, Array: true},
			},
			ScaffoldTrail: []ExplainScaffoldNode{
				{
					Step: ExplainScaffoldStep{Name: SchemaFieldOrganization},
					Node: organizationNode,
				},
				{
					Step: ExplainScaffoldStep{Name: SchemaFieldTeams, Array: true},
					Node: teamDoc.Schema.clone(),
				},
			},
		}
		return resolveOrganizationExplainSegments(subject, path, segments[2:])
	case "users":
		return resolveOrganizationAssignmentExplainSubject(
			path,
			segments,
			organizationNode,
			ResourceTypeOrganizationUser,
		)
	case "system-accounts":
		return resolveOrganizationAssignmentExplainSubject(
			path,
			segments,
			organizationNode,
			ResourceTypeOrganizationSystemAccount,
		)
	default:
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}
}

func resolveOrganizationAssignmentExplainSubject(
	path string,
	segments []string,
	organizationNode *ExplainNode,
	parentType ResourceType,
) (*ExplainSubject, error) {
	if len(segments) < 3 {
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}

	parentField := strings.TrimSpace(segments[1])
	assignmentField := strings.TrimSpace(segments[2])
	var assignmentType ResourceType
	var parentNode *ExplainNode
	var err error
	// Only virtual organization selector parents are supported here.
	//exhaustive:ignore
	switch parentType {
	case ResourceTypeOrganizationUser:
		parentNode, err = organizationUserExplainNode()
		switch assignmentField {
		case SchemaFieldTeams:
			assignmentType = ResourceTypeOrganizationUserTeamMembership
		case SchemaFieldRoles:
			assignmentType = ResourceTypeOrganizationUserRole
		}
	case ResourceTypeOrganizationSystemAccount:
		parentNode, err = organizationSystemAccountExplainNode()
		switch assignmentField {
		case SchemaFieldTeams:
			assignmentType = ResourceTypeOrganizationSystemAccountTeamMembership
		case SchemaFieldRoles:
			assignmentType = ResourceTypeOrganizationSystemAccountRole
		}
	default:
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}
	if err != nil {
		return nil, err
	}
	if assignmentType == "" {
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}

	assignmentDoc, ok := explainDocByType(assignmentType)
	if !ok {
		return nil, fmt.Errorf("resource type %q does not have explain registration", assignmentType)
	}

	parentOmit := SchemaFieldRoles
	if assignmentField == SchemaFieldRoles {
		parentOmit = SchemaFieldTeams
	}
	parentRefField := SchemaFieldUser
	if parentType == ResourceTypeOrganizationSystemAccount {
		parentRefField = SchemaFieldSystemAccount
	}
	subject := &ExplainSubject{
		Doc:            assignmentDoc,
		Node:           assignmentDoc.Schema.clone(),
		DisplayPath:    path,
		ResourceTarget: true,
		FieldPath:      []string{parentField, assignmentField},
		ScaffoldSteps: []ExplainScaffoldStep{
			{Name: SchemaFieldOrganization},
			{Name: parentField, Array: true},
			{Name: assignmentField, Array: true},
		},
		ScaffoldTrail: []ExplainScaffoldNode{
			{
				Step: ExplainScaffoldStep{Name: SchemaFieldOrganization},
				Node: organizationNode,
			},
			{
				Step: ExplainScaffoldStep{Name: parentField, Array: true},
				Node: parentNode,
				Omit: []string{parentOmit},
			},
			{
				Step: ExplainScaffoldStep{Name: assignmentField, Array: true},
				Node: assignmentDoc.Schema.clone(),
				Omit: []string{parentRefField},
			},
		},
		ScaffoldOmit:  []string{parentRefField},
		AncestorTypes: []ResourceType{parentType},
	}
	return resolveOrganizationExplainSegments(subject, path, segments[3:])
}

func resolveOrganizationExplainSegments(
	subject *ExplainSubject,
	path string,
	segments []string,
) (*ExplainSubject, error) {
	currentDoc := subject.Doc
	currentNode := subject.Node
	ancestors := append([]ResourceType(nil), subject.AncestorTypes...)
	var relativePath []string
	for _, rawSegment := range segments {
		segment := strings.TrimSpace(rawSegment)
		field, ok := currentNode.property(segment)
		if !ok {
			return nil, fmt.Errorf("field %q not found in %q", segment, path)
		}

		nextNode := field.Node
		resourceTarget := false
		if nextNode.Kind == explainKindArray && nextNode.Items != nil && nextNode.Items.Kind == explainKindObject {
			nextNode = nextNode.Items.clone()
			resourceTarget = true
		} else {
			nextNode = nextNode.clone()
		}

		subject.FieldPath = append(subject.FieldPath, segment)
		relativePath = append(relativePath, segment)
		subject.FieldRelativePath = append([]string(nil), relativePath...)
		subject.FieldRequired = field.Required
		subject.FieldRecommended = field.Recommended
		currentNode = nextNode

		if childType, ok := currentDoc.nestedFields[segment]; ok {
			if childDoc, ok := explainDocByType(childType); ok {
				subject.ScaffoldSteps = append(subject.ScaffoldSteps, ExplainScaffoldStep{Name: segment, Array: true})
				ancestors = append(ancestors, currentDoc.ResourceType)
				subject.ScaffoldTrail = append(subject.ScaffoldTrail, ExplainScaffoldNode{
					Step: ExplainScaffoldStep{Name: segment, Array: true},
					Node: childDoc.Schema.clone(),
					Omit: scaffoldOmitFields(ancestors),
				})
				currentDoc = childDoc
				currentNode = childDoc.Schema.clone()
				resourceTarget = true
				relativePath = nil
				subject.FieldRelativePath = nil
			}
		}

		subject.Node = currentNode
		subject.ResourceTarget = resourceTarget
	}

	subject.Doc = currentDoc
	subject.AncestorTypes = ancestors
	subject.ScaffoldOmit = scaffoldOmitFields(ancestors)

	return subject, nil
}

func resolveAnalyticsExplainSubject(path string, segments []string) (*ExplainSubject, error) {
	if len(segments) < 2 || strings.TrimSpace(segments[1]) != "dashboards" {
		return nil, fmt.Errorf("unsupported resource path %q", path)
	}

	dashboardDoc, ok := explainDocByType(ResourceTypeDashboard)
	if !ok {
		return nil, fmt.Errorf("resource type %q does not have explain registration", ResourceTypeDashboard)
	}

	analyticsNode, err := analyticsExplainNode()
	if err != nil {
		return nil, err
	}

	subject := &ExplainSubject{
		Doc:            dashboardDoc,
		Node:           dashboardDoc.Schema.clone(),
		DisplayPath:    path,
		ResourceTarget: true,
		FieldPath:      []string{"dashboards"},
		ScaffoldSteps: []ExplainScaffoldStep{
			{Name: "analytics"},
			{Name: "dashboards", Array: true},
		},
		ScaffoldTrail: []ExplainScaffoldNode{
			{
				Step: ExplainScaffoldStep{Name: "analytics"},
				Node: analyticsNode,
			},
			{
				Step: ExplainScaffoldStep{Name: "dashboards", Array: true},
				Node: dashboardDoc.Schema.clone(),
			},
		},
	}

	if len(segments) == 2 {
		subject.ScaffoldOmit = scaffoldOmitFields(nil)
		return subject, nil
	}

	currentNode := subject.Node
	var relativePath []string
	for _, rawSegment := range segments[2:] {
		segment := strings.TrimSpace(rawSegment)
		field, ok := currentNode.property(segment)
		if !ok {
			return nil, fmt.Errorf("field %q not found in %q", segment, path)
		}

		nextNode := field.Node
		resourceTarget := false
		if nextNode.Kind == explainKindArray && nextNode.Items != nil && nextNode.Items.Kind == explainKindObject {
			nextNode = nextNode.Items.clone()
			resourceTarget = true
		} else {
			nextNode = nextNode.clone()
		}

		subject.FieldPath = append(subject.FieldPath, segment)
		relativePath = append(relativePath, segment)
		subject.FieldRelativePath = append([]string(nil), relativePath...)
		subject.FieldRequired = field.Required
		subject.FieldRecommended = field.Recommended
		currentNode = nextNode
		subject.Node = currentNode
		subject.ResourceTarget = resourceTarget
	}

	subject.ScaffoldOmit = scaffoldOmitFields(nil)

	return subject, nil
}

func applyOrganizationTeamScaffold(subject *ExplainSubject) error {
	organizationNode, err := organizationExplainNode()
	if err != nil {
		return err
	}

	subject.ScaffoldSteps = []ExplainScaffoldStep{
		{Name: SchemaFieldOrganization},
		{Name: SchemaFieldTeams, Array: true},
	}
	subject.ScaffoldTrail = []ExplainScaffoldNode{
		{
			Step: ExplainScaffoldStep{Name: SchemaFieldOrganization},
			Node: organizationNode,
		},
		{
			Step: ExplainScaffoldStep{Name: SchemaFieldTeams, Array: true},
			Node: subject.Doc.Schema.clone(),
		},
	}
	return nil
}

func applyAnalyticsDashboardScaffold(subject *ExplainSubject) error {
	analyticsNode, err := analyticsExplainNode()
	if err != nil {
		return err
	}

	subject.ScaffoldSteps = []ExplainScaffoldStep{
		{Name: "analytics"},
		{Name: "dashboards", Array: true},
	}
	subject.ScaffoldTrail = []ExplainScaffoldNode{
		{
			Step: ExplainScaffoldStep{Name: "analytics"},
			Node: analyticsNode,
		},
		{
			Step: ExplainScaffoldStep{Name: "dashboards", Array: true},
			Node: subject.Doc.Schema.clone(),
		},
	}
	return nil
}

func organizationExplainNode() (*ExplainNode, error) {
	return autoExplainNode(reflect.TypeFor[OrganizationResource](), nil, defaultExplainHints(""), nil)
}

func organizationUserExplainNode() (*ExplainNode, error) {
	hints := defaultExplainHints("")
	hints["email"] = ExplainFieldHint{Recommended: new(true)}
	return autoExplainNode(reflect.TypeFor[OrganizationUserResource](), nil, hints, nil)
}

func organizationSystemAccountExplainNode() (*ExplainNode, error) {
	hints := defaultExplainHints("")
	hints["name"] = ExplainFieldHint{Recommended: new(true)}
	return autoExplainNode(reflect.TypeFor[OrganizationSystemAccountResource](), nil, hints, nil)
}

func policyACLExplainRoot() (*ExplainNode, error) {
	root, err := autoExplainNode(reflect.TypeFor[PoliciesResource](), nil, defaultExplainHints(""), nil)
	if err != nil {
		return nil, err
	}
	doc, ok := explainDocByType(ResourceTypePolicyACL)
	if !ok {
		return nil, fmt.Errorf("missing policy ACL registration")
	}
	collection, _ := root.property("acls")
	collection.Node.Items = doc.Schema.clone()
	return root, nil
}

func analyticsExplainNode() (*ExplainNode, error) {
	return autoExplainNode(reflect.TypeFor[AnalyticsResource](), nil, defaultExplainHints(""), nil)
}

// ExplainResourcePaths returns the preferred resource paths that explain and
// scaffold accept, sorted. Child resources use their nested path when one is
// available.
func ExplainResourcePaths() []string {
	types := RegisteredTypes()
	paths := make([]string, 0, len(types))
	for _, rt := range types {
		doc, ok := explainDocByType(rt)
		if !ok {
			continue
		}
		paths = append(paths, preferredExplainResourcePath(doc, make(map[ResourceType]struct{})))
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func preferredExplainResourcePath(doc *ExplainDoc, visiting map[ResourceType]struct{}) string {
	// Only resources with virtual grouping roots need an explicit path.
	//exhaustive:ignore
	switch doc.ResourceType {
	case ResourceTypeOrganizationTeam:
		return "organization." + SchemaFieldTeams
	case ResourceTypeOrganizationUserTeamMembership:
		return "organization.users." + SchemaFieldTeams
	case ResourceTypeOrganizationUserRole:
		return "organization.users." + SchemaFieldRoles
	case ResourceTypeOrganizationSystemAccountTeamMembership:
		return "organization.system-accounts." + SchemaFieldTeams
	case ResourceTypeOrganizationSystemAccountRole:
		return "organization.system-accounts." + SchemaFieldRoles
	case ResourceTypePolicyACL:
		return PolicyACLCollection
	case ResourceTypeDashboard:
		return "analytics.dashboards"
	case ResourceTypeIdentityAuthServer:
		return "identity.auth_servers"
	case ResourceTypeIdentityAuthServerScope:
		return "identity.scopes"
	case ResourceTypeIdentityAuthServerClaim:
		return "identity.claims"
	case ResourceTypeIdentityAuthServerClient:
		return "identity.clients"
	case ResourceTypeIdentityDirectory:
		return "identity.directories"
	case ResourceTypeIdentityVaultProvider:
		return "identity.vault.providers"
	case ResourceTypeIdentityVaultProviderCredential:
		return "identity.vault.provider_credentials"
	case ResourceTypeIdentityTrustedIDP:
		return "identity.trusted_idps"
	case ResourceTypeIdentityVaultKey:
		return "identity.vault.keys"
	case ResourceTypeIdentityGroupMembership:
		return "identity.memberships"
	case ResourceTypeIdentityPrincipalAPIKey:
		return "identity.principal_api_keys"
	case ResourceTypeIdentityGroupAPIKey:
		return "identity.group_api_keys"
	case ResourceTypeIdentityBasicAuth:
		return "identity.basic_auths"
	case ResourceTypeIdentityGroup:
		return "identity.groups"
	case ResourceTypeIdentityPrincipal:
		return "identity.principals"
	case ResourceTypeIdentityPrincipalIdentity:
		return "identity.identities"
	}

	if collection := aiCostExplainCollection(doc.ResourceType); collection != "" {
		return "ai.cost_management." + collection
	}

	if _, ok := visiting[doc.ResourceType]; ok {
		return ""
	}
	visiting[doc.ResourceType] = struct{}{}
	defer delete(visiting, doc.ResourceType)

	var paths []string
	for _, relation := range doc.ParentRelations {
		parentDoc, ok := explainDocByType(ResourceType(relation.ParentType))
		if !ok {
			continue
		}
		parentPath := preferredExplainResourcePath(parentDoc, visiting)
		if parentPath != "" {
			paths = append(paths, parentPath+"."+relation.FieldName)
		}
	}
	if len(paths) == 0 {
		return doc.CanonicalAlias
	}

	slices.Sort(paths)
	return paths[0]
}

func explainDocByAlias(alias string) (*ExplainDoc, bool) {
	types := RegisteredTypes()
	slices.SortFunc(types, func(a, b ResourceType) int {
		return strings.Compare(string(a), string(b))
	})
	for _, rt := range types {
		doc, err := buildExplainDoc(rt)
		if err != nil {
			continue
		}
		if slices.Contains(doc.Aliases, alias) {
			return doc, true
		}
	}
	return nil, false
}

func explainDocByType(rt ResourceType) (*ExplainDoc, bool) {
	doc, err := buildExplainDoc(rt)
	if err != nil {
		return nil, false
	}
	return doc, true
}

func buildExplainDoc(rt ResourceType) (*ExplainDoc, error) {
	explainDocCacheMu.RLock()
	if doc, ok := explainDocCache[rt]; ok {
		explainDocCacheMu.RUnlock()
		return doc, nil
	}
	explainDocCacheMu.RUnlock()

	ops, ok := registry[rt]
	if !ok {
		return nil, fmt.Errorf("resource type %q is not registered", rt)
	}
	reg := ops.explain
	if reg.typ == nil {
		return nil, fmt.Errorf("resource type %q does not have explain registration", rt)
	}

	node, err := buildExplainSchema(rt, reg)
	if err != nil {
		return nil, err
	}

	applyManagedByInputPolicy(node, rt)

	rootKey := resourceSetRootKey(reg.typ)
	if rt == ResourceTypePolicyACL {
		rootKey = PolicyACLCollection
	}
	if collection := aiCostExplainCollection(rt); collection != "" {
		rootKey = "ai.cost_management." + collection
	}
	if rt == ResourceTypeIdentityAuthServer {
		rootKey = "identity.auth_servers"
	}
	if rt == ResourceTypeIdentityAuthServerScope {
		rootKey = "identity.scopes"
	}
	if rt == ResourceTypeIdentityAuthServerClaim {
		rootKey = "identity.claims"
	}
	if rt == ResourceTypeIdentityAuthServerClient {
		rootKey = "identity.clients"
	}
	if rt == ResourceTypeIdentityDirectory {
		rootKey = "identity.directories"
	}
	if rt == ResourceTypeIdentityVaultProvider {
		rootKey = "identity.vault.providers"
	}
	if rt == ResourceTypeIdentityVaultProviderCredential {
		rootKey = "identity.vault.provider_credentials"
	}
	if rt == ResourceTypeIdentityTrustedIDP {
		rootKey = "identity.trusted_idps"
	}
	if rt == ResourceTypeIdentityVaultKey {
		rootKey = "identity.vault.keys"
	}
	if rt == ResourceTypeIdentityGroupMembership {
		rootKey = "identity.memberships"
	}
	if rt == ResourceTypeIdentityPrincipalAPIKey {
		rootKey = "identity.principal_api_keys"
	}
	if rt == ResourceTypeIdentityGroupAPIKey {
		rootKey = "identity.group_api_keys"
	}
	if rt == ResourceTypeIdentityBasicAuth {
		rootKey = "identity.basic_auths"
	}
	if rt == ResourceTypeIdentityGroup {
		rootKey = "identity.groups"
	}
	if rt == ResourceTypeIdentityPrincipal {
		rootKey = "identity.principals"
	}
	if rt == ResourceTypeIdentityPrincipalIdentity {
		rootKey = "identity.identities"
	}
	aliases := []string{string(rt)}
	if hyphenAlias := strings.ReplaceAll(string(rt), "_", "-"); hyphenAlias != string(rt) {
		aliases = append(aliases, hyphenAlias)
	}
	if rootKey != "" {
		aliases = append(aliases, rootKey)
		if hyphenRootKey := strings.ReplaceAll(rootKey, "_", "-"); hyphenRootKey != rootKey {
			aliases = append(aliases, hyphenRootKey)
		}
	}
	aliases = append(aliases, reg.aliases...)
	aliases = slices.Compact(aliases)

	childRelations := explainNestedRelations(rt, reg.typ)
	parentRelations := append(nestedRelationsFor(rt), organizationAssignmentParentRelations(rt)...)

	resourceClass := explainResourceClass(reg.typ, rootKey, parentRelations, childRelations)
	maturityMetadata, err := explainMaturityFor(rt)
	if err != nil {
		return nil, err
	}

	doc := &ExplainDoc{
		ResourceType:              rt,
		CanonicalAlias:            string(rt),
		Aliases:                   aliases,
		ResourceClass:             resourceClass,
		RootKey:                   rootKey,
		SupportsRoot:              rootKey != "",
		SupportsNestedDeclaration: len(parentRelations) > 0,
		NestedRelations:           childRelations,
		ParentRelations:           parentRelations,
		SupportsKongctl:           node.propertyExists("kongctl"),
		Maturity:                  maturityMetadata,
		Schema:                    node,
		nestedFields:              nestedFieldMap(childRelations),
	}

	explainDocCacheMu.Lock()
	explainDocCache[rt] = doc
	explainDocCacheMu.Unlock()

	return doc, nil
}

func explainResourceClass(
	typ reflect.Type,
	rootKey string,
	parentRelations []ExplainRelation,
	childRelations []ExplainRelation,
) string {
	if len(parentRelations) > 0 {
		return explainResourceClassChild
	}

	var childProbe any
	if typ.Kind() == reflect.Struct {
		childProbe = reflect.New(typ).Interface()
	}
	if _, ok := childProbe.(ResourceWithParent); ok {
		return explainResourceClassChild
	}

	if rootKey == "" && len(childRelations) > 0 {
		return explainResourceClassGrouped
	}

	return explainResourceClassTopLevel
}

func nestedFieldMap(relations []ExplainRelation) map[string]ResourceType {
	result := make(map[string]ResourceType)
	for _, relation := range relations {
		result[relation.FieldName] = ResourceType(relation.ChildAlias)
	}
	return result
}

func buildExplainSchema(rt ResourceType, reg ExplainRegistration) (*ExplainNode, error) {
	ctx := ExplainBuildContext{ResourceType: rt, Registration: reg}
	if reg.schemaBuilder != nil {
		node, err := reg.schemaBuilder(ctx)
		if err != nil {
			return nil, err
		}
		if node != nil {
			applyReferenceHints(rt, node)
			applyRelationshipHints(rt, node)
			return node, nil
		}
	}

	pathHints := defaultExplainHints(rt)
	maps.Copy(pathHints, reg.fieldHints)

	node, err := autoExplainNode(reg.typ, nil, pathHints, nil)
	if err != nil {
		return nil, err
	}

	applyReferenceHints(rt, node)
	applyRelationshipHints(rt, node)

	return node, nil
}

func applyRelationshipHints(rt ResourceType, node *ExplainNode) {
	for _, relationship := range RelationshipDescriptorsForType(rt) {
		fieldNode, ok := node.lookup(strings.Split(relationship.FieldPath, "."))
		if !ok {
			continue
		}
		metadata := &ExplainRelationship{
			Target:              relationship.TargetType,
			Targets:             append([]ResourceType(nil), relationship.TargetTypes...),
			TargetDiscriminator: relationship.TargetDiscriminatorFieldPath,
			Kind:                relationship.Kind,
			Cardinality:         relationship.Cardinality,
			ResultField:         relationship.ResultField,
			ScopeField:          relationship.ScopeFieldPath,
			RootOnly:            relationship.RootOnly,
		}
		capability, supportsExternal := relationshipExternalCapability(relationship)
		if supportsExternal {
			metadata.AcceptedTags = []string{yamlTagRef, yamlTagExternal, yamlTagLookup}
			metadata.Selectors = append([]string(nil), capability.Selectors...)
			if capability.AllowAnyStringSelector {
				metadata.Selectors = []string{"<string field>"}
			}
		} else {
			metadata.AcceptedTags = []string{yamlTagRef}
		}
		fieldNode.Relationship = metadata
		fieldNode.RefKind = string(relationship.TargetType)
		if fieldNode.PreferredTag == "" {
			fieldNode.PreferredTag = yamlTagRef
		}
		fieldNode.Notes = append(
			fieldNode.Notes,
			relationshipExplainNote(relationship.Kind, supportsExternal),
		)
	}
}

func relationshipExternalCapability(relationship RelationshipDescriptor) (ExternalResolutionRegistration, bool) {
	if relationship.TargetType != "" {
		return ExternalResolutionFor(relationship.TargetType)
	}
	if len(relationship.TargetTypes) == 0 {
		return ExternalResolutionRegistration{}, false
	}
	var common []string
	for i, targetType := range relationship.TargetTypes {
		capability, ok := ExternalResolutionFor(targetType)
		if !ok || capability.AllowAnyStringSelector {
			return ExternalResolutionRegistration{}, false
		}
		if i == 0 {
			common = append([]string(nil), capability.Selectors...)
			continue
		}
		common = slices.DeleteFunc(common, func(selector string) bool {
			return !slices.Contains(capability.Selectors, selector)
		})
	}
	return ExternalResolutionRegistration{Selectors: common}, true
}

func relationshipExplainNote(kind RelationshipKind, supportsExternal bool) string {
	if supportsExternal {
		return fmt.Sprintf(
			"Relationship field (%s); use !lookup or its !external alias for an existing remote resource.",
			kind,
		)
	}
	return fmt.Sprintf("Relationship field (%s); use !ref to reference a declarative resource.", kind)
}

func defaultExplainHints(rt ResourceType) map[string]ExplainFieldHint {
	hints := make(map[string]ExplainFieldHint)
	hints[SchemaFieldRef] = ExplainFieldHint{Recommended: new(true)}

	if hasBaseResource(rt) {
		hints["name"] = ExplainFieldHint{
			DefaultFrom: SchemaFieldRef,
			Recommended: new(true),
		}
	}

	for path, sample := range fileFieldSamples {
		hints[path] = mergeExplainFieldHint(hints[path], ExplainFieldHint{
			FileSample:   sample,
			PreferredTag: "!file",
		})
	}

	return hints
}

func applyReferenceHints(rt ResourceType, node *ExplainNode) {
	doc, ok := registry[rt]
	if !ok {
		return
	}
	instance := reflect.New(doc.explain.typ).Interface()
	if mappings, ok := instance.(ReferenceMapping); ok {
		for path, kind := range mappings.GetReferenceFieldMappings() {
			if fieldNode, ok := node.lookup(strings.Split(path, ".")); ok {
				fieldNode.RefKind = kind
				if fieldNode.PreferredTag == "" {
					fieldNode.PreferredTag = yamlTagRef
				}
				if fieldNode.Literal == "" {
					fieldNode.Literal = fmt.Sprintf("!ref my-%s", strings.ReplaceAll(kind, "_", "-"))
				}
			}
		}
	}
}

func autoExplainNode(
	typ reflect.Type,
	path []string,
	hints map[string]ExplainFieldHint,
	stack []reflect.Type,
) (*ExplainNode, error) {
	typ = derefExplainType(typ)
	stack = append(stack, typ)

	if typ.Kind() == reflect.Struct {
		node := &ExplainNode{
			Kind:       explainKindObject,
			Properties: []*ExplainField{},
			propIndex:  make(map[string]*ExplainField),
		}
		inlineUnions := []*ExplainNode{}

		for field := range typ.Fields() {
			if !field.IsExported() {
				continue
			}
			if field.Tag.Get("additionalProperties") == "true" {
				additionalType := derefExplainType(field.Type)
				if additionalType.Kind() == reflect.Map {
					additional, err := autoExplainValueNode(additionalType.Elem(), path, hints, stack)
					if err != nil {
						return nil, err
					}
					node.Additional = additional
				}
				continue
			}

			yamlName, yamlInline, yamlOmit, skip := explainFieldName(field, "yaml")
			if skip {
				continue
			}
			jsonName, _, jsonOmit, _ := explainFieldName(field, "json")
			if field.Anonymous && (yamlInline || jsonName == ",inline" || (yamlName == "" && jsonName == "")) {
				if union, ok, err := autoExplainSDKUnionNode(field.Type, path, hints, stack); err != nil {
					return nil, err
				} else if ok {
					for _, embeddedField := range union.Properties {
						node.addField(embeddedField)
					}
					inlineUnions = append(inlineUnions, union)
					continue
				}

				embedded, err := autoExplainNode(field.Type, path, hints, stack)
				if err != nil {
					return nil, err
				}
				for _, embeddedField := range embedded.Properties {
					node.addField(embeddedField)
				}
				continue
			}

			name := yamlName
			if name == "" {
				name = jsonName
			}
			if name == "" {
				name = snakeCase(field.Name)
			}

			fieldPath := append(path, name)
			child, err := autoExplainValueNode(field.Type, fieldPath, hints, stack)
			if err != nil {
				return nil, err
			}

			required := !yamlOmit && !jsonOmit && field.Type.Kind() != reflect.Pointer &&
				field.Type.Kind() != reflect.Slice && field.Type.Kind() != reflect.Map
			if child.Default != nil || child.DefaultFrom != "" {
				required = false
			}
			recommended := required || shouldRecommendField(name, hints, strings.Join(fieldPath, "."))

			fieldNode := &ExplainField{
				Name:        name,
				Node:        child,
				Required:    required,
				Recommended: recommended,
			}
			node.addField(fieldNode)
		}
		applyInlineUnionBranches(node, inlineUnions)

		return node, nil
	}

	return autoExplainValueNode(typ, path, hints, stack)
}

func applyInlineUnionBranches(node *ExplainNode, inlineUnions []*ExplainNode) {
	if node == nil || len(inlineUnions) == 0 {
		return
	}

	for _, union := range inlineUnions {
		if union == nil || len(union.OneOf) == 0 {
			continue
		}
		unionFieldNames := explainFieldNameSet(union.Properties)
		for _, branch := range union.OneOf {
			if branch == nil {
				continue
			}
			composed := branch.clone()
			for _, field := range node.Properties {
				if _, ok := unionFieldNames[field.Name]; ok {
					continue
				}
				if composed.propertyExists(field.Name) {
					continue
				}
				composed.addField(field.clone())
			}
			node.OneOf = append(node.OneOf, composed)
		}
	}
}

func explainFieldNameSet(fields []*ExplainField) map[string]struct{} {
	names := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if field == nil {
			continue
		}
		names[field.Name] = struct{}{}
	}
	return names
}

func autoExplainValueNode(
	typ reflect.Type,
	path []string,
	hints map[string]ExplainFieldHint,
	stack []reflect.Type,
) (*ExplainNode, error) {
	nullable := typ.Kind() == reflect.Pointer
	typ = derefExplainType(typ)
	if optionalnullable.IsOptionalNullableType(typ) {
		nullable = true
		// IsOptionalNullableType verifies map[bool]*T before we unwrap T.
		typ = typ.Elem().Elem()
	}

	node := &ExplainNode{
		Nullable: nullable,
	}

	fieldPath := strings.Join(path, ".")
	name := ""
	if len(path) > 0 {
		name = path[len(path)-1]
	}

	switch typ.Kind() {
	case reflect.Struct:
		if typ == reflect.TypeFor[time.Time]() {
			node.Kind = explainKindString
			break
		}
		if union, ok, err := autoExplainSDKUnionNode(typ, path, hints, stack); err != nil {
			return nil, err
		} else if ok {
			union.Nullable = union.Nullable || nullable
			node = union
		} else if slices.Contains(stack, typ) {
			child := recursiveExplainNode(typ)
			child.Nullable = child.Nullable || nullable
			node = child
		} else if resourceType, ok := registeredResourceType(typ); ok {
			if doc, ok := explainDocByType(resourceType); ok {
				child := doc.Schema.clone()
				child.Nullable = child.Nullable || nullable
				node = child
			} else {
				child, err := autoExplainNode(typ, path, hints, stack)
				if err != nil {
					return nil, err
				}
				child.Nullable = child.Nullable || nullable
				node = child
			}
		} else {
			child, err := autoExplainNode(typ, path, hints, stack)
			if err != nil {
				return nil, err
			}
			child.Nullable = child.Nullable || nullable
			node = child
		}
	case reflect.Slice, reflect.Array:
		child, err := autoExplainValueNode(typ.Elem(), path, hints, stack)
		if err != nil {
			return nil, err
		}
		node.Kind = "array"
		node.Items = child
	case reflect.Map:
		child, err := autoExplainValueNode(typ.Elem(), path, hints, stack)
		if err != nil {
			return nil, err
		}
		node.Kind = explainKindObject
		node.Additional = child
	case reflect.String:
		node.Kind = explainKindString
	case reflect.Bool:
		node.Kind = explainKindBoolean
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		node.Kind = explainKindInteger
	case reflect.Float32, reflect.Float64:
		node.Kind = "number"
	case reflect.Interface:
		node.Kind = "any"
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Chan, reflect.Func,
		reflect.Pointer, reflect.UnsafePointer:
		node.Kind = "any"
	}

	if hint, ok := hints[fieldPath]; ok {
		applyExplainFieldHint(node, hint)
	} else if hint, ok := hints[name]; ok {
		applyExplainFieldHint(node, hint)
	}

	if node.Literal == "" {
		node.Literal = explainLiteralFor(node, name)
	}

	return node, nil
}

func recursiveExplainNode(typ reflect.Type) *ExplainNode {
	return &ExplainNode{
		Kind:        explainKindObject,
		Description: fmt.Sprintf("Recursive %s object", snakeCase(typ.Name())),
		truncated:   true,
		Notes: []string{
			"schema recursion truncated after the first expansion",
		},
	}
}

func applyExplainFieldHint(node *ExplainNode, hint ExplainFieldHint) {
	if hint.Description != "" {
		node.Description = hint.Description
	}
	if hint.Default != nil {
		node.Default = hint.Default
	}
	if hint.DefaultFrom != "" {
		node.DefaultFrom = hint.DefaultFrom
	}
	if len(hint.Enum) > 0 {
		node.Enum = append([]any(nil), hint.Enum...)
	}
	if hint.FileSample != "" && node.Kind != explainKindObject {
		node.Literal = fmt.Sprintf("!file %s", hint.FileSample)
	}
	if hint.Literal != "" {
		node.Literal = hint.Literal
	}
	if hint.Recommended != nil {
		node.Recommended = *hint.Recommended
	}
	if hint.PreferredTag != "" {
		node.PreferredTag = hint.PreferredTag
	}
	if hint.RefKind != "" {
		node.RefKind = hint.RefKind
	}
	if len(hint.Notes) > 0 {
		node.Notes = append([]string(nil), hint.Notes...)
	}
	node.loadOpaque = node.loadOpaque || hint.LoadOpaque
}

func explainLiteralFor(node *ExplainNode, name string) string {
	if len(node.Enum) > 0 {
		if text, ok := node.Enum[0].(string); ok {
			return text
		}
	}
	if node.RefKind != "" {
		return fmt.Sprintf("!ref my-%s", strings.ReplaceAll(node.RefKind, "_", "-"))
	}
	switch node.Kind {
	case explainKindString:
		switch name {
		case SchemaFieldRef:
			return "my-resource"
		case SchemaFieldName:
			return "my-resource"
		case "display_name":
			return "My Resource"
		case "description":
			return "Example description"
		case "version":
			return "v1.0.0"
		case "slug":
			return "my-resource"
		case "host":
			return "example.com"
		case "role_name":
			return "viewer"
		case "entity_type_name":
			return "api"
		case "entity_region":
			return "us"
		case "namespace":
			return "default"
		default:
			return "value"
		}
	case explainKindInteger:
		switch name {
		case "port":
			return "80"
		default:
			return "1"
		}
	case "number":
		return "1"
	case explainKindBoolean:
		return "false"
	default:
		return ""
	}
}

func RenderExplainText(subject *ExplainSubject, extended bool) string {
	var b strings.Builder

	if subject.isFieldTarget() {
		renderExplainFieldText(&b, subject)
	} else {
		renderExplainResourceBlock(&b, subject.Doc)
		if !extended {
			fmt.Fprintln(&b)
			fmt.Fprintln(&b, "FIELD DETAILS: use --extended")
			return strings.TrimRight(b.String(), "\n")
		}
	}

	if subject.Node != nil && subject.Node.Kind == explainKindObject && (!subject.isFieldTarget() || extended) {
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "FIELDS")
		renderExplainFields(&b, subject.Node, "", 0)
	}

	return strings.TrimRight(b.String(), "\n")
}

func renderExplainFieldText(b *strings.Builder, subject *ExplainSubject) {
	fmt.Fprintln(b, "FIELD")
	fmt.Fprintf(b, "PATH: %s\n", subject.DisplayPath)
	fmt.Fprintf(b, "TYPE: %s\n", explainTypeLabel(subject.Node))
	if values := explainAllowedValues(subject.Node); len(values) > 0 {
		fmt.Fprintf(b, "ALLOWED: %s\n", strings.Join(values, "|"))
	}
	fmt.Fprintf(b, "OPTIONAL: %t\n", !subject.FieldRequired)
	if subject.FieldRecommended {
		fmt.Fprintln(b, "RECOMMENDED: yes")
	}
	if subject.Node != nil && subject.Node.DefaultFrom != "" {
		fmt.Fprintf(b, "DEFAULT FROM: %s\n", subject.Node.DefaultFrom)
	}
	if subject.Node != nil && subject.Node.RefKind != "" {
		fmt.Fprintf(b, "REF TARGET: %s\n", subject.Node.RefKind)
	}
	if subject.Node != nil && subject.Node.PreferredTag != "" {
		fmt.Fprintf(b, "PREFERRED TAG: %s\n", subject.Node.PreferredTag)
	}

	if placement := explainFieldPlacement(subject); placement != nil {
		if placement.RootYAMLPath != "" || len(placement.NestedYAMLPaths) > 0 || placement.NestedYAMLPath != "" {
			switch {
			case placement.YAMLPath != "":
				fmt.Fprintf(b, "ROOT YAML PATH: %s\n", placement.YAMLPath)
			case placement.RootYAMLPath != "":
				fmt.Fprintf(b, "ROOT YAML PATH: %s\n", placement.RootYAMLPath)
			}
			if placement.NestedYAMLPath != "" {
				fmt.Fprintf(b, "NESTED YAML PATH: %s\n", placement.NestedYAMLPath)
			}
			for _, path := range placement.NestedYAMLPaths {
				fmt.Fprintf(b, "NESTED YAML PATH: %s\n", path)
			}
		}
	}

	fmt.Fprintln(b)
	renderExplainResourceBlock(b, subject.Doc)
}

func renderExplainFields(b *strings.Builder, node *ExplainNode, path string, depth int) {
	if node == nil {
		return
	}
	if node.Kind == explainKindArray {
		renderExplainFields(b, node.Items, path+"[]", depth)
		return
	}
	if node.Kind == explainKindObject && len(node.OneOf) > 0 {
		for _, branch := range node.OneOf {
			fmt.Fprintf(
				b, "%s%s option: %s\n",
				strings.Repeat("  ", depth), explainUnionKeyword(node), scaffoldOneOfOptionLabel(branch),
			)
			renderExplainFields(b, branch, path, depth+1)
		}
		return
	}
	if node.Kind == explainKindObject && node.Additional != nil {
		renderExplainFields(b, node.Additional, path+"{}", depth)
	}
	if node.Kind != explainKindObject {
		return
	}
	prefix := strings.Repeat("  ", depth)
	for _, field := range node.Properties {
		fieldPath := field.Name
		if path != "" {
			fieldPath = path + "." + field.Name
		}
		req := "optional"
		if field.Required {
			req = "required"
		}
		fmt.Fprintf(b, "%s- %s: %s %s%s\n", prefix, field.Name, explainTypeLabel(field.Node), req,
			explainAllowedValuesLabel(field.Node))
		renderExplainFields(b, field.Node, fieldPath, depth+1)
	}
}

func renderExplainResourceBlock(b *strings.Builder, doc *ExplainDoc) {
	if doc == nil {
		return
	}
	fmt.Fprintln(b, "RESOURCE")
	fmt.Fprintf(b, "MATURITY: %s\n", doc.Maturity.Level.DisplayName())
	fmt.Fprintf(b, "RESOURCE CLASS: %s\n", doc.ResourceClass)
	if doc.RootKey != "" {
		root := doc.RootKey
		if doc.ResourceType != "" {
			root += "[]"
		}
		fmt.Fprintf(b, "ROOT KEY: %s\n", root)
	}
	fmt.Fprintf(b, "SUPPORTS ROOT: %t\n", doc.SupportsRoot)
	fmt.Fprintf(b, "SUPPORTS NESTED DECLARATION: %t\n", doc.SupportsNestedDeclaration)
	if doc.SupportsKongctl {
		fmt.Fprintln(b, "ACCEPTS kongctl metadata: yes")
	} else {
		fmt.Fprintln(b, "ACCEPTS kongctl metadata: no")
	}
	childResources := explainChildResourceNames(doc)
	if len(childResources) > 0 {
		fmt.Fprintf(b, "CHILD RESOURCES: %s\n", strings.Join(childResources, ", "))
	}
	if len(doc.Maturity.Operations) > 0 {
		fmt.Fprintln(b, "OPERATION MATURITY:")
		for _, operation := range Operations() {
			metadata, ok := doc.Maturity.Operations[string(operation)]
			if ok {
				fmt.Fprintf(b, "  %s: %s\n", operation, metadata.Level.DisplayName())
			}
		}
	}
}

func explainChildResourceNames(doc *ExplainDoc) []string {
	if doc == nil || len(doc.NestedRelations) == 0 {
		return nil
	}
	names := make([]string, 0, len(doc.NestedRelations))
	for _, relation := range doc.NestedRelations {
		names = append(names, relation.FieldName)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func RenderExplainSchema(subject *ExplainSubject) *JSONSchema {
	schema := subject.Node.toJSONSchema()
	schema.Schema = jsonSchemaDraft202012
	schema.ID = fmt.Sprintf("kongctl://declarative/%s", strings.ReplaceAll(subject.DisplayPath, ".", "/"))
	schema.Title = fmt.Sprintf("kongctl declarative schema: %s", subject.DisplayPath)
	maturityMetadata := subject.Doc.Maturity
	schema.XMaturity = &maturityMetadata
	if subject.isFieldTarget() {
		schema.XSubject = &ExplainSchemaSubject{
			Kind:        "field",
			Path:        subject.DisplayPath,
			Required:    new(subject.FieldRequired),
			Recommended: new(subject.FieldRecommended),
		}
		schema.XPlacement = explainFieldPlacement(subject)
		schema.XResource = &ExplainSchemaResource{
			Name:          subject.Doc.CanonicalAlias,
			ResourceClass: subject.Doc.ResourceClass,
		}
		return schema
	}
	schema.XResource = subject.Doc.CanonicalAlias
	schema.XPath = subject.DisplayPath
	if subject.Doc.RootKey != "" {
		schema.XRootKey = subject.Doc.RootKey
	}
	schema.XClass = subject.Doc.ResourceClass
	schema.XRoot = new(subject.Doc.SupportsRoot)
	schema.XNestedDecl = new(subject.Doc.SupportsNestedDeclaration)
	return schema
}

func explainFieldPlacement(subject *ExplainSubject) *ExplainSchemaPlacement {
	if subject == nil || !subject.isFieldTarget() || len(subject.FieldRelativePath) == 0 {
		return nil
	}

	requestedPath := explainPlacementPath(subject.ScaffoldSteps, subject.FieldRelativePath)
	rootPath := explainRootFieldPath(subject.Doc, subject.FieldRelativePath)
	nestedPaths := explainNestedFieldPaths(subject.Doc, subject.FieldRelativePath)

	placement := &ExplainSchemaPlacement{}
	if len(subject.AncestorTypes) > 0 {
		placement.NestedYAMLPath = requestedPath
		if rootPath != "" && rootPath != requestedPath {
			placement.RootYAMLPath = rootPath
		}
		placement.NestedYAMLPaths = filterExplainPaths(nestedPaths, requestedPath)
	} else {
		placement.YAMLPath = requestedPath
		placement.NestedYAMLPaths = filterExplainPaths(nestedPaths, requestedPath)
	}

	if !placement.hasAnyPath() {
		return nil
	}

	return placement
}

func (s *ExplainSubject) isFieldTarget() bool {
	return s != nil && !s.ResourceTarget
}

func (p *ExplainSchemaPlacement) hasAnyPath() bool {
	return p != nil && (p.YAMLPath != "" || p.RootYAMLPath != "" || p.NestedYAMLPath != "" ||
		len(p.NestedYAMLPaths) > 0)
}

func explainPlacementPath(steps []ExplainScaffoldStep, relativePath []string) string {
	parts := make([]string, 0, len(steps)+len(relativePath))
	for _, step := range steps {
		name := step.Name
		if step.Array {
			name += "[]"
		}
		parts = append(parts, name)
	}
	parts = append(parts, relativePath...)
	return strings.Join(parts, ".")
}

func explainRootFieldPath(doc *ExplainDoc, relativePath []string) string {
	if doc == nil || !doc.SupportsRoot || doc.RootKey == "" {
		return ""
	}
	parts := []string{doc.RootKey + "[]"}
	parts = append(parts, relativePath...)
	return strings.Join(parts, ".")
}

func explainNestedFieldPaths(doc *ExplainDoc, relativePath []string) []string {
	if doc == nil || len(doc.ParentRelations) == 0 {
		return nil
	}
	paths := make([]string, 0, len(doc.ParentRelations))
	for _, relation := range doc.ParentRelations {
		fieldSegment := relation.FieldName
		if relation.FieldArray {
			fieldSegment += "[]"
		}
		parts := []string{explainRelationParentPath(relation), fieldSegment}
		parts = append(parts, relativePath...)
		paths = append(paths, strings.Join(parts, "."))
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func explainRelationParentPath(relation ExplainRelation) string {
	if relation.ParentRootKey != "" {
		return relation.ParentRootKey + "[]"
	}
	return relation.ParentAlias
}

func filterExplainPaths(paths []string, current string) []string {
	var filtered []string
	for _, path := range paths {
		if path != "" && path != current {
			filtered = append(filtered, path)
		}
	}
	return filtered
}

func RenderScaffoldYAML(subject *ExplainSubject) (string, error) {
	if !subject.ResourceTarget || subject.Node == nil || subject.Node.Kind != "object" {
		return "", fmt.Errorf("scaffold supports resource objects only")
	}

	trail := append([]ExplainScaffoldNode(nil), subject.ScaffoldTrail...)
	if len(trail) == 0 {
		if subject.Doc.RootKey != "" {
			trail = append(trail, ExplainScaffoldNode{
				Step: ExplainScaffoldStep{Name: subject.Doc.RootKey, Array: true},
				Node: subject.Doc.Schema.clone(),
			})
		} else if len(subject.Doc.NestedRelations) > 0 {
			relation := subject.Doc.NestedRelations[0]
			if parentDoc, ok := explainDocByType(ResourceType(relation.ParentType)); ok {
				trail = append(
					trail,
					ExplainScaffoldNode{
						Step: ExplainScaffoldStep{Name: relation.ParentRootKey, Array: true},
						Node: parentDoc.Schema.clone(),
					},
					ExplainScaffoldNode{
						Step: ExplainScaffoldStep{Name: relation.FieldName, Array: relation.FieldArray},
						Node: subject.Doc.Schema.clone(),
						Omit: scaffoldOmitFields([]ResourceType{ResourceType(relation.ParentType)}),
					},
				)
			}
		}
	}

	var lines []string
	if subject.Doc.Maturity.Level != capmaturity.LevelGA {
		lines = append(lines, "# Maturity: "+subject.Doc.Maturity.Level.DisplayName())
		for line := range strings.Lines(strings.TrimSpace(subject.Doc.Maturity.Message)) {
			line = strings.TrimSpace(line)
			if line != "" {
				lines = append(lines, "# "+line)
			}
		}
		lines = append(lines, "")
	}
	renderScaffoldTrail(linesAppender(&lines), trail, 0)
	return strings.Join(lines, "\n") + "\n", nil
}

type scaffoldWriter func(string)

func linesAppender(lines *[]string) scaffoldWriter {
	return func(line string) {
		*lines = append(*lines, line)
	}
}

func renderScaffoldTrail(write scaffoldWriter, trail []ExplainScaffoldNode, depth int) {
	if len(trail) == 0 {
		return
	}

	current := trail[0]
	indent := strings.Repeat("  ", depth)
	write(indent + current.Step.Name + ":")
	omit := scaffoldOmitSet(current.Omit)
	if len(trail) > 1 {
		for field := range scaffoldFocusedOmitFields(current.Node, SchemaFieldRef, trail[1].Step.Name) {
			omit[field] = struct{}{}
		}
		omit[trail[1].Step.Name] = struct{}{}
	}
	if current.Step.Array {
		write(indent + "  - " + firstScaffoldLine(current.Node, omit))
		renderScaffoldObject(write, current.Node, depth+2, omit, true)
	} else {
		renderScaffoldObject(write, current.Node, depth+1, omit, false)
	}
	if len(trail) > 1 {
		nextDepth := depth + 2
		if !current.Step.Array {
			nextDepth = depth + 1
		}
		renderNestedTrail(write, trail[1:], nextDepth)
	}
}

func renderNestedTrail(write scaffoldWriter, trail []ExplainScaffoldNode, depth int) {
	if len(trail) == 0 {
		return
	}

	current := trail[0]
	indent := strings.Repeat("  ", depth)
	omit := scaffoldOmitSet(current.Omit)
	if len(trail) > 1 {
		omit[trail[1].Step.Name] = struct{}{}
	}
	write(indent + current.Step.Name + ":")
	if current.Step.Array {
		write(indent + "  - " + firstScaffoldLine(current.Node, omit))
		renderScaffoldObject(write, current.Node, depth+2, omit, true)
	} else {
		renderScaffoldObject(write, current.Node, depth+1, omit, false)
	}
	if len(trail) > 1 {
		nextDepth := depth + 2
		if !current.Step.Array {
			nextDepth = depth + 1
		}
		renderNestedTrail(write, trail[1:], nextDepth)
	}
}

func firstScaffoldLine(node *ExplainNode, omit map[string]struct{}) string {
	node = scaffoldActiveNode(node)
	if field := firstScaffoldField(node, omit); field != nil {
		return fmt.Sprintf("%s: %s", field.Name, scaffoldLiteral(field.Node))
	}
	if node.Kind != "object" {
		return scaffoldLiteral(node)
	}
	return "{}"
}

func firstScaffoldField(node *ExplainNode, omit map[string]struct{}) *ExplainField {
	node = scaffoldActiveNode(node)
	if node.Kind != "object" {
		return nil
	}
	fields := node.Properties
	for _, field := range fields {
		if _, ok := omit[field.Name]; ok {
			continue
		}
		if field.Required || field.Recommended {
			return field
		}
	}
	return nil
}

func renderScaffoldObject(
	write scaffoldWriter,
	node *ExplainNode,
	depth int,
	omit map[string]struct{},
	skipFirst bool,
) {
	if node == nil {
		return
	}
	if len(node.OneOf) > 0 {
		renderScaffoldOneOfObject(write, node, depth, omit, false, scaffoldSkippedField(node, omit, skipFirst))
		return
	}
	active := scaffoldActiveNode(node)
	skipped := ""
	if skipFirst {
		skipped = scaffoldSkippedField(active, omit, true)
	}
	for _, field := range active.Properties {
		if _, ok := omit[field.Name]; ok {
			continue
		}
		if skipped != "" && field.Name == skipped {
			continue
		}

		required := field.Required || field.Recommended
		renderScaffoldField(write, depth, field, omit, !required)
	}
}

func renderScaffoldField(write scaffoldWriter, depth int, field *ExplainField, omit map[string]struct{}, comment bool) {
	indent := strings.Repeat("  ", depth)
	commentPrefix := ""
	if comment {
		commentPrefix = "# "
	}

	node := scaffoldActiveNode(field.Node)
	if node.Kind == explainKindObject && (node.Additional == nil || len(node.Properties) > 0) && node.Literal == "" {
		write(indent + commentPrefix + field.Name + ":")
		renderCommentedBlock(write, depth+1, field.Node, omit, comment)
		return
	}

	if node.Kind == explainKindArray {
		write(indent + commentPrefix + field.Name + ":")
		itemLine := scaffoldLiteral(node.Items)
		if node.Items != nil && node.Items.Kind == explainKindObject {
			write(strings.Repeat("  ", depth+1) + commentPrefix + "- " + firstScaffoldLine(node.Items, omit))
			renderCommentedBlockSkippingFirst(write, depth+2, node.Items, omit, comment)
		} else {
			write(strings.Repeat("  ", depth+1) + commentPrefix + "- " + itemLine)
		}
		return
	}

	write(indent + commentPrefix + field.Name + ": " + scaffoldLiteral(field.Node))
}

func renderScaffoldOneOfObject(
	write scaffoldWriter,
	node *ExplainNode,
	depth int,
	omit map[string]struct{},
	comment bool,
	skipped string,
) {
	common := scaffoldOneOfCommonFieldNames(node)
	for _, field := range node.OneOf[0].Properties {
		if _, ok := common[field.Name]; !ok {
			continue
		}
		if _, ok := omit[field.Name]; ok {
			continue
		}
		if skipped != "" && field.Name == skipped {
			continue
		}
		required := field.Required || field.Recommended
		renderScaffoldField(write, depth, field, omit, comment || !required)
	}

	for i, branch := range node.OneOf {
		if branch == nil || branch.Kind != explainKindObject {
			continue
		}
		fields := scaffoldRenderableBranchFields(branch, common, omit, skipped)
		if len(fields) == 0 {
			continue
		}
		branchComment := comment || i > 0
		renderScaffoldOneOfOptionLabel(write, depth, branch, explainUnionKeyword(node))
		for _, field := range fields {
			required := field.Required || field.Recommended
			renderScaffoldField(write, depth, field, omit, branchComment || !required)
		}
	}
}

func scaffoldRenderableBranchFields(
	branch *ExplainNode,
	common map[string]struct{},
	omit map[string]struct{},
	skipped string,
) []*ExplainField {
	var fields []*ExplainField
	for _, field := range branch.Properties {
		if _, ok := common[field.Name]; ok {
			continue
		}
		if _, ok := omit[field.Name]; ok {
			continue
		}
		if skipped != "" && field.Name == skipped {
			continue
		}
		fields = append(fields, field)
	}
	return fields
}

func explainUnionKeyword(node *ExplainNode) string {
	if node.inclusiveUnion {
		return "anyOf"
	}
	return "oneOf"
}

func renderScaffoldOneOfOptionLabel(write scaffoldWriter, depth int, branch *ExplainNode, keyword string) {
	indent := strings.Repeat("  ", depth)
	if label := scaffoldOneOfOptionLabel(branch); label != "" {
		write(indent + "# " + keyword + " option: " + label)
		return
	}
	write(indent + "# " + keyword + " option")
}

func scaffoldOneOfOptionLabel(branch *ExplainNode) string {
	for _, field := range branch.Properties {
		if field.Node != nil && field.Node.Const != nil {
			return fmt.Sprintf("%s=%v", field.Name, field.Node.Const)
		}
	}
	for _, field := range branch.Properties {
		if field.Required || field.Recommended {
			return field.Name
		}
	}
	return ""
}

func scaffoldOneOfCommonFieldNames(node *ExplainNode) map[string]struct{} {
	common := make(map[string]struct{})
	if node == nil || len(node.OneOf) < 2 || node.OneOf[0] == nil {
		return common
	}
	for _, field := range node.OneOf[0].Properties {
		signature := scaffoldFieldSignature(field)
		foundInAll := true
		for _, branch := range node.OneOf[1:] {
			other, ok := branch.property(field.Name)
			if !ok || scaffoldFieldSignature(other) != signature {
				foundInAll = false
				break
			}
		}
		if foundInAll {
			common[field.Name] = struct{}{}
		}
	}
	return common
}

func scaffoldFieldSignature(field *ExplainField) string {
	if field == nil {
		return ""
	}
	payload := struct {
		Required    bool        `json:"required"`
		Recommended bool        `json:"recommended"`
		Schema      *JSONSchema `json:"schema"`
	}{
		Required:    field.Required,
		Recommended: field.Recommended,
		Schema:      field.Node.toJSONSchema(),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(data)
}

func scaffoldActiveNode(node *ExplainNode) *ExplainNode {
	if node != nil && len(node.OneOf) > 0 {
		return node.OneOf[0]
	}
	return node
}

func renderCommentedBlock(write scaffoldWriter, depth int, node *ExplainNode, omit map[string]struct{}, comment bool) {
	renderCommentedBlockWithSkip(write, depth, node, omit, comment, "")
}

func renderCommentedBlockSkippingFirst(
	write scaffoldWriter,
	depth int,
	node *ExplainNode,
	omit map[string]struct{},
	comment bool,
) {
	skipped := ""
	if field := firstScaffoldField(node, omit); field != nil {
		skipped = field.Name
	}
	renderCommentedBlockWithSkip(write, depth, node, omit, comment, skipped)
}

func renderCommentedBlockWithSkip(
	write scaffoldWriter,
	depth int,
	node *ExplainNode,
	omit map[string]struct{},
	comment bool,
	skipped string,
) {
	if node == nil || node.Kind != "object" {
		return
	}
	if len(node.OneOf) > 0 {
		renderScaffoldOneOfObject(write, node, depth, omit, comment, skipped)
		return
	}
	node = scaffoldActiveNode(node)
	for _, child := range node.Properties {
		if _, ok := omit[child.Name]; ok {
			continue
		}
		if skipped != "" && child.Name == skipped {
			continue
		}
		renderScaffoldField(write, depth, child, omit, comment || !child.Required && !child.Recommended)
	}
}

func scaffoldSkippedField(node *ExplainNode, omit map[string]struct{}, skipFirst bool) string {
	if !skipFirst {
		return ""
	}
	if field := firstScaffoldField(node, omit); field != nil {
		return field.Name
	}
	return ""
}

func scaffoldLiteral(node *ExplainNode) string {
	if node == nil {
		return jsonNullLiteral
	}
	node = scaffoldActiveNode(node)
	if node.Const != nil {
		return fmt.Sprint(node.Const)
	}
	if node.Literal != "" {
		return node.Literal
	}
	switch node.Kind {
	case explainKindString, explainKindInteger, "number", explainKindBoolean:
		return ""
	case "array":
		if node.Items != nil {
			return scaffoldLiteral(node.Items)
		}
		return "[]"
	case "object":
		if node.Additional != nil {
			return "{}"
		}
		return "{}"
	default:
		return "value"
	}
}

func (n *ExplainNode) property(name string) (*ExplainField, bool) {
	if n == nil || n.propIndex == nil {
		return nil, false
	}
	field, ok := n.propIndex[name]
	return field, ok
}

func (n *ExplainNode) propertyExists(name string) bool {
	_, ok := n.property(name)
	return ok
}

func (n *ExplainNode) propertyAtPath(path string) (*ExplainField, bool) {
	var field *ExplainField
	for segment := range strings.SplitSeq(path, ".") {
		var ok bool
		field, ok = n.property(segment)
		if !ok {
			return nil, false
		}
		n = field.Node
	}
	return field, true
}

func (n *ExplainNode) addField(field *ExplainField) {
	if field == nil {
		return
	}
	if n.propIndex == nil {
		n.propIndex = make(map[string]*ExplainField)
	}
	n.Properties = append(n.Properties, field)
	n.propIndex[field.Name] = field
}

func (n *ExplainNode) rejectLoadField(name, message string) {
	if n == nil || name == "" || message == "" {
		return
	}
	if n.loadRejected == nil {
		n.loadRejected = make(map[string]string)
	}
	n.loadRejected[name] = message
}

func (n *ExplainNode) lookup(path []string) (*ExplainNode, bool) {
	current := n
	for _, segment := range path {
		field, ok := current.property(segment)
		if !ok {
			for _, branch := range current.OneOf {
				if branchField, branchOK := branch.lookup([]string{segment}); branchOK {
					field = &ExplainField{Node: branchField}
					ok = true
					break
				}
			}
			if !ok {
				return nil, false
			}
		}
		current = field.Node
		if current.Kind == explainKindArray && current.Items != nil {
			current = current.Items
		}
	}
	return current, true
}

func (f *ExplainField) clone() *ExplainField {
	if f == nil {
		return nil
	}
	return &ExplainField{
		Name:        f.Name,
		Node:        f.Node.clone(),
		Required:    f.Required,
		Recommended: f.Recommended,
	}
}

func (n *ExplainNode) clone() *ExplainNode {
	if n == nil {
		return nil
	}
	cloned := &ExplainNode{
		Kind:           n.Kind,
		Description:    n.Description,
		Default:        n.Default,
		DefaultFrom:    n.DefaultFrom,
		Enum:           append([]any(nil), n.Enum...),
		Const:          n.Const,
		Nullable:       n.Nullable,
		Recommended:    n.Recommended,
		PreferredTag:   n.PreferredTag,
		RefKind:        n.RefKind,
		Notes:          append([]string(nil), n.Notes...),
		Literal:        n.Literal,
		Items:          n.Items.clone(),
		Additional:     n.Additional.clone(),
		inclusiveUnion: n.inclusiveUnion,
		truncated:      n.truncated,
		loadOpaque:     n.loadOpaque,
		loadRejected:   maps.Clone(n.loadRejected),
		propIndex:      make(map[string]*ExplainField),
	}
	if n.Relationship != nil {
		relationship := *n.Relationship
		relationship.AcceptedTags = append([]string(nil), n.Relationship.AcceptedTags...)
		relationship.Selectors = append([]string(nil), n.Relationship.Selectors...)
		cloned.Relationship = &relationship
	}
	for _, child := range n.Properties {
		cloned.addField(child.clone())
	}
	for _, branch := range n.OneOf {
		cloned.OneOf = append(cloned.OneOf, branch.clone())
	}
	return cloned
}

func (n *ExplainNode) toJSONSchema() *JSONSchema {
	if n == nil {
		return nil
	}

	schema := &JSONSchema{
		Description:   n.Description,
		Default:       n.Default,
		Const:         n.Const,
		Enum:          append([]any(nil), n.Enum...),
		XRefKind:      n.RefKind,
		XRelationship: n.Relationship,
		XTag:          n.PreferredTag,
		XDefault:      n.DefaultFrom,
		XNotes:        append([]string(nil), n.Notes...),
	}

	schema.Type = schemaTypeValue(n.Kind, n.Nullable)
	if len(n.OneOf) > 0 && !explainOneOfBranchesShareKind(n.OneOf) {
		schema.Type = nil
	}

	switch n.Kind {
	case "object":
		if len(n.OneOf) == 0 {
			if n.Additional != nil {
				schema.Additional = n.Additional.toJSONSchema()
			} else {
				schema.Additional = false
			}
			if len(n.Properties) > 0 {
				schema.Properties = make(map[string]*JSONSchema, len(n.Properties))
			}
			for _, field := range n.Properties {
				schema.Properties[field.Name] = field.Node.toJSONSchema()
				if field.Required {
					schema.Required = append(schema.Required, field.Name)
				}
			}
		}
	case "array":
		schema.Items = n.Items.toJSONSchema()
	case "any":
		schema.Type = nil
	}

	for _, branch := range n.OneOf {
		if n.inclusiveUnion {
			schema.AnyOf = append(schema.AnyOf, branch.toJSONSchema())
		} else {
			schema.OneOf = append(schema.OneOf, branch.toJSONSchema())
		}
	}

	return schema
}

func explainOneOfBranchesShareKind(branches []*ExplainNode) bool {
	if len(branches) == 0 || branches[0] == nil {
		return true
	}
	kind := branches[0].Kind
	for _, branch := range branches[1:] {
		if branch == nil || branch.Kind != kind {
			return false
		}
	}
	return true
}

func schemaTypeValue(kind string, nullable bool) any {
	if kind == "any" || kind == "" {
		if nullable {
			return []string{jsonNullLiteral}
		}
		return nil
	}
	if !nullable {
		return kind
	}
	return []string{kind, jsonNullLiteral}
}

func nestedRelationsFor(target ResourceType) []ExplainRelation {
	var relations []ExplainRelation
	for _, parentType := range RegisteredTypes() {
		parentOps, ok := registry[parentType]
		if !ok || parentOps.explain.typ == nil {
			continue
		}
		for _, relation := range explainNestedRelations(parentType, parentOps.explain.typ) {
			if relation.ChildAlias == string(target) {
				relations = append(relations, relation)
			}
		}
	}
	return relations
}

func organizationAssignmentParentRelations(target ResourceType) []ExplainRelation {
	var parentAlias, fieldName string
	var parentType ResourceType
	// Only assignment resources have virtual organization selector parents.
	//exhaustive:ignore
	switch target {
	case ResourceTypeOrganizationUserTeamMembership:
		parentAlias = "organization.users"
		parentType = ResourceTypeOrganizationUser
		fieldName = SchemaFieldTeams
	case ResourceTypeOrganizationUserRole:
		parentAlias = "organization.users"
		parentType = ResourceTypeOrganizationUser
		fieldName = SchemaFieldRoles
	case ResourceTypeOrganizationSystemAccountTeamMembership:
		parentAlias = "organization.system-accounts"
		parentType = ResourceTypeOrganizationSystemAccount
		fieldName = SchemaFieldTeams
	case ResourceTypeOrganizationSystemAccountRole:
		parentAlias = "organization.system-accounts"
		parentType = ResourceTypeOrganizationSystemAccount
		fieldName = SchemaFieldRoles
	default:
		return nil
	}

	return []ExplainRelation{{
		ParentAlias: parentAlias,
		ParentType:  string(parentType),
		FieldName:   fieldName,
		FieldArray:  true,
		ChildAlias:  string(target),
	}}
}

func explainNestedRelations(parentType ResourceType, parent reflect.Type) []ExplainRelation {
	var relations []ExplainRelation
	for _, field := range nestedResourceFields(parent) {
		relations = append(relations, ExplainRelation{
			ParentAlias:   string(parentType),
			ParentType:    string(parentType),
			FieldName:     field.name,
			FieldArray:    field.array,
			ChildAlias:    string(field.resourceType),
			ParentRootKey: resourceSetRootKey(parent),
		})
	}
	return relations
}

func explainFieldName(field reflect.StructField, tagName string) (name string, inline bool, omitempty bool, skip bool) {
	tag := field.Tag.Get(tagName)
	if tag == "-" {
		return "", false, false, true
	}
	if field.Anonymous && strings.Contains(tag, "inline") {
		return "", true, false, false
	}
	if tag == "" {
		return "", false, false, false
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	for _, part := range parts[1:] {
		switch part {
		case "inline":
			inline = true
		case "omitempty":
			omitempty = true
		}
	}
	return name, inline, omitempty, false
}

func derefExplainType(typ reflect.Type) reflect.Type {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ
}

func hasBaseResource(rt ResourceType) bool {
	ops, ok := registry[rt]
	if !ok || ops.explain.typ == nil {
		return false
	}
	typ := derefExplainType(ops.explain.typ)
	for field := range typ.Fields() {
		if field.Anonymous && derefExplainType(field.Type) == reflect.TypeFor[BaseResource]() {
			return true
		}
	}
	return false
}

func shouldRecommendField(name string, hints map[string]ExplainFieldHint, path string) bool {
	if hint, ok := hints[path]; ok && hint.Recommended != nil {
		return *hint.Recommended
	}
	if hint, ok := hints[name]; ok && hint.Recommended != nil {
		return *hint.Recommended
	}
	_, ok := recommendedFieldNames[name]
	return ok
}

func explainTypeLabel(node *ExplainNode) string {
	if node == nil {
		return "any"
	}
	switch node.Kind {
	case "array":
		if node.Items == nil {
			return "array"
		}
		return fmt.Sprintf("array[%s]", explainTypeLabel(node.Items))
	case "object":
		if node.Additional != nil {
			return fmt.Sprintf("map[string]%s", explainTypeLabel(node.Additional))
		}
		return "object"
	default:
		if node.Nullable {
			return node.Kind + "|null"
		}
		return node.Kind
	}
}

func explainAllowedValuesLabel(node *ExplainNode) string {
	values := explainAllowedValues(node)
	if len(values) == 0 {
		return ""
	}
	return " allowed: " + strings.Join(values, "|")
}

func explainAllowedValues(node *ExplainNode) []string {
	if node == nil {
		return nil
	}
	if node.Const != nil {
		return []string{fmt.Sprint(node.Const)}
	}
	if len(node.OneOf) > 0 {
		values := make([]string, 0, len(node.OneOf))
		seen := make(map[string]struct{})
		for _, branch := range node.OneOf {
			branchValues := explainAllowedValues(branch)
			if len(branchValues) == 0 {
				values = nil
				break
			}
			for _, value := range branchValues {
				if _, ok := seen[value]; ok {
					continue
				}
				seen[value] = struct{}{}
				values = append(values, value)
			}
		}
		if len(values) > 0 {
			return values
		}
	}
	if len(node.Enum) > 0 {
		values := make([]string, 0, len(node.Enum))
		for _, value := range node.Enum {
			values = append(values, fmt.Sprint(value))
		}
		return values
	}
	return nil
}

func scaffoldOmitFields(ancestors []ResourceType) []string {
	var fields []string
	for _, ancestor := range ancestors {
		name := string(ancestor)
		fields = append(fields, name)
		if _, suffix, ok := strings.CutLast(name, "_"); ok {
			fields = append(fields, suffix)
		}
	}
	return slices.Compact(fields)
}

func scaffoldOmitSet(fields []string) map[string]struct{} {
	set := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		set[field] = struct{}{}
	}
	return set
}

func scaffoldFocusedOmitFields(node *ExplainNode, keep ...string) map[string]struct{} {
	if node == nil || node.Kind != "object" {
		return nil
	}
	keepSet := make(map[string]struct{}, len(keep))
	for _, field := range keep {
		if field == "" {
			continue
		}
		keepSet[field] = struct{}{}
	}
	if _, ok := keepSet[SchemaFieldRef]; !ok && node.propertyExists(SchemaFieldRef) {
		keepSet[SchemaFieldRef] = struct{}{}
	}

	omit := make(map[string]struct{}, len(node.Properties))
	for _, field := range node.Properties {
		if _, ok := keepSet[field.Name]; ok {
			continue
		}
		omit[field.Name] = struct{}{}
	}
	return omit
}

func snakeCase(input string) string {
	var b strings.Builder
	for i, r := range input {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}
