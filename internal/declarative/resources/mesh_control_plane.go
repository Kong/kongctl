package resources

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/util"
)

func init() {
	registerExternalResourceType(
		ResourceTypeMeshControlPlane,
		func(rs *ResourceSet) *[]MeshControlPlaneResource { return &rs.MeshControlPlanes },
		AutoExplain[MeshControlPlaneResource](WithExplainSchemaBuilder(meshControlPlaneExplainNode)),
		ExternalResolutionRegistration{Selectors: []string{SchemaFieldName}},
		WithNamespace(95, func(r *MeshControlPlaneResource) NamespaceParticipant {
			return NamespaceParticipant{
				Ref: r.Ref, Label: string(ResourceTypeMeshControlPlane), SupportsProtected: true,
				Meta: &r.Kongctl, External: r.IsExternal(),
			}
		}),
		WithRootSyncScope(),
		withCollectionValidation(45, meshControlPlaneCollectionValidation),
	)
}

const MeshControlPlaneCollection = "mesh_control_planes"

type MeshControlPlaneFeature struct {
	Type                      string                         `yaml:"type" json:"type"`
	MeshCreation              *MeshControlPlaneFeatureConfig `yaml:"mesh_creation,omitempty" json:"meshCreation,omitempty"`
	HostnameGeneratorCreation *MeshControlPlaneFeatureConfig `yaml:"hostname_generator_creation,omitempty" json:"hostnameGeneratorCreation,omitempty"` //nolint:lll
}

type MeshControlPlaneFeatureConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

type MeshControlPlaneResource struct {
	BaseResource
	ID          string                    `yaml:"id,omitempty" json:"id,omitempty"`
	External    *ExternalBlock            `yaml:"_external,omitempty" json:"_external,omitempty"`
	Features    []MeshControlPlaneFeature `yaml:"features,omitempty" json:"features,omitempty"`
	Name        string                    `yaml:"name" json:"name"`
	Description *string                   `yaml:"description,omitempty" json:"description,omitempty"`
	Version     string                    `yaml:"version" json:"version"`
	Labels      map[string]string         `yaml:"labels,omitempty" json:"labels,omitempty"`
}

func (r MeshControlPlaneResource) GetType() ResourceType              { return ResourceTypeMeshControlPlane }
func (r MeshControlPlaneResource) GetMoniker() string                 { return r.Name }
func (r MeshControlPlaneResource) GetDependencies() []ResourceRef     { return nil }
func (r MeshControlPlaneResource) GetLabels() map[string]string       { return r.Labels }
func (r *MeshControlPlaneResource) SetLabels(value map[string]string) { r.Labels = value }
func (r *MeshControlPlaneResource) SetDefaults()                      {}
func (r MeshControlPlaneResource) GetKonnectMonikerFilter() string {
	return r.BaseResource.GetKonnectMonikerFilter(r.Name)
}

func (r *MeshControlPlaneResource) TryMatchKonnectResource(value any) bool {
	id, ok := tryMatchByNameWithExternal(r.Name, value, matchOptions{sdkType: "MeshControlPlane"}, r.External)
	if ok {
		r.SetKonnectID(id)
	}
	return ok
}

func (r *MeshControlPlaneResource) GetExternalBlock() *ExternalBlock { return r.External }
func (r MeshControlPlaneResource) IsExternal() bool                  { return r.External != nil }

func (r MeshControlPlaneResource) Validate() error {
	if err := ValidateRef(r.Ref); err != nil {
		return err
	}
	if r.IsExternal() {
		if r.ID != "" || r.Name != "" || r.Version != "" || r.Description != nil || r.Labels != nil ||
			r.Features != nil ||
			r.Kongctl != nil {
			return fmt.Errorf("external Mesh control planes accept only ref and _external")
		}
		return r.External.Validate()
	}
	if err := ValidateMeshControlPlaneName(r.Name); err != nil {
		return err
	}
	if err := ValidateMeshControlPlaneDescription(r.Description); err != nil {
		return err
	}
	if r.ID != "" && !util.IsValidUUID(r.ID) {
		return fmt.Errorf("mesh control plane id must be a Konnect UUID")
	}
	if !IsMeshControlPlaneVersion(r.Version) {
		return fmt.Errorf("mesh control plane version must be v2 or v3")
	}
	if err := ValidateMeshControlPlaneFeatures(r.Features); err != nil {
		return err
	}
	for key := range r.Labels {
		if err := ValidateMeshControlPlaneLabelKey(key); err != nil {
			return err
		}
	}
	count := len(r.Labels) + 1
	if r.Kongctl.IsProtected() {
		count++
	}
	if count > 10 {
		return fmt.Errorf("mesh control planes support at most 10 labels including kongctl labels")
	}
	return nil
}

func IsMeshControlPlaneVersion(version string) bool {
	return version == "v2" || version == "v3"
}

func meshControlPlaneCollectionValidation(rs *ResourceSet) func(*MeshControlPlaneResource) error {
	checkName := namedCollectionValidation(func(r *MeshControlPlaneResource) string { return r.Name })(rs)
	refs := make(map[string]bool)
	return func(r *MeshControlPlaneResource) error {
		if refs[r.Ref] {
			return fmt.Errorf("duplicate Mesh control plane ref %q", r.Ref)
		}
		refs[r.Ref] = true
		if r.IsExternal() {
			return validateCollectionResource(rs, r)
		}
		return checkName(r)
	}
}

func ValidateMeshControlPlaneFeatures(features []MeshControlPlaneFeature) error {
	seen := make(map[string]bool, len(features))
	for _, feature := range features {
		if seen[feature.Type] {
			return fmt.Errorf("duplicate Mesh control plane feature %q", feature.Type)
		}
		seen[feature.Type] = true
		mesh := feature.MeshCreation
		host := feature.HostnameGeneratorCreation
		switch {
		case feature.Type == "MeshCreation" && mesh != nil && mesh.Enabled != nil && host == nil:
		case feature.Type == "HostnameGeneratorCreation" && host != nil && host.Enabled != nil && mesh == nil:
		default:
			return fmt.Errorf("invalid Mesh control plane feature %q", feature.Type)
		}
	}
	return nil
}

func (s *SyncScope) addMeshControlPlaneNamespace(namespace string) {
	if s.MeshControlPlaneNamespaces == nil {
		s.MeshControlPlaneNamespaces = make(map[string]struct{})
	}
	s.MeshControlPlaneNamespaces[namespace] = struct{}{}
}

// CaptureMeshControlPlaneNamespaces records the namespace of the declarations
// in this file. Explicit empty collections use only the file's default.
func (rs *ResourceSet) CaptureMeshControlPlaneNamespaces(defaultNamespace string) {
	if rs.SyncScope == nil || !rs.SyncScope.RootInScope(ResourceTypeMeshControlPlane) {
		return
	}
	if len(rs.MeshControlPlanes) == 0 {
		rs.SyncScope.addMeshControlPlaneNamespace(defaultNamespace)
	}
	for _, plane := range rs.MeshControlPlanes {
		if !plane.IsExternal() {
			rs.SyncScope.addMeshControlPlaneNamespace(GetNamespace(plane.Kongctl))
		}
	}
}

var (
	meshLabelKeyPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_.-]*[A-Za-z0-9])?$`)
	meshNamePattern     = regexp.MustCompile(`^[A-Za-z0-9].*$`)
)

func ValidateMeshControlPlaneName(name string) error {
	if strings.TrimSpace(name) != name || !meshNamePattern.MatchString(name) || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf(
			"mesh control plane name must be 1–100 characters, start with an ASCII letter or digit, " +
				"and have no surrounding whitespace",
		)
	}
	return nil
}

func ValidateMeshControlPlaneDescription(description *string) error {
	if description != nil && utf8.RuneCountInString(*description) > 250 {
		return fmt.Errorf("mesh control plane description must be at most 250 characters")
	}
	return nil
}

func ValidateMeshControlPlaneLabelKey(key string) error {
	if len(key) > 63 || !meshLabelKeyPattern.MatchString(key) || labels.IsKongctlLabel(key) {
		return fmt.Errorf("invalid or reserved Mesh control plane label key %q", key)
	}
	return nil
}

func meshControlPlaneExplainNode(_ ExplainBuildContext) (*ExplainNode, error) {
	hints := defaultExplainHints(ResourceTypeMeshControlPlane)
	hints[SchemaFieldName] = ExplainFieldHint{Literal: "my-mesh-control-plane"}
	hints["version"] = ExplainFieldHint{
		Literal: "v3", Enum: []any{"v2", "v3"},
		Description: "Provisioning version returned by Konnect Mesh Manager.",
	}
	managed, err := autoExplainConcreteNode[MeshControlPlaneResource](hints)
	if err != nil {
		return nil, err
	}
	external, _ := managed.lookup([]string{"_external"})
	explainRemoveField(managed, "_external")
	reference := explainObject(explainResourceRefField(), explainField("_external", external, true, true))
	return explainUnionNode(managed, reference), nil
}
