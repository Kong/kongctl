package resources

import (
	"fmt"
	"slices"

	"github.com/Kong/sdk-konnect-go/models/components"

	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/kong/kongctl/internal/maturity"
)

const (
	ResourceTypeCloudGateway         ResourceType = "cloud_gateway"
	ResourceTypeCloudGatewayNetwork  ResourceType = "cloud_gateway_network"
	SchemaFieldCloudGatewayNetworkID              = "cloud_gateway_network_id"
	SchemaFieldDataplaneGroups                    = "dataplane_groups"
	SchemaFieldControlPlaneID                     = "control_plane_id"
)

type CloudGatewayNetwork struct {
	BaseResource `yaml:",inline"`
	External     *ExternalBlock `yaml:"_external" json:"_external"`
}

func (r CloudGatewayNetwork) GetType() ResourceType            { return ResourceTypeCloudGatewayNetwork }
func (r CloudGatewayNetwork) GetExternalBlock() *ExternalBlock { return r.External }
func (r CloudGatewayNetwork) IsExternal() bool                 { return r.External != nil }
func (r CloudGatewayNetwork) GetMoniker() string               { return r.Ref }
func (CloudGatewayNetwork) GetKonnectMonikerFilter() string    { return "" }
func (CloudGatewayNetwork) TryMatchKonnectResource(any) bool   { return false }
func (CloudGatewayNetwork) GetDependencies() []ResourceRef     { return nil }
func (CloudGatewayNetwork) SetDefaults()                       {}
func (r CloudGatewayNetwork) Validate() error {
	if err := ValidateRef(r.Ref); err != nil {
		return err
	}
	if r.External == nil || r.Kongctl != nil {
		return fmt.Errorf("cloud gateway networks require _external and do not accept kongctl metadata")
	}
	return r.External.Validate()
}

type CloudGatewayGroup struct {
	Provider  string `yaml:"provider" json:"provider"`
	Region    string `yaml:"region" json:"region"`
	NetworkID string `yaml:"cloud_gateway_network_id,omitempty" json:"cloud_gateway_network_id,omitempty"`
}

type CloudGatewayResource struct {
	BaseResource    `yaml:",inline"`
	ControlPlaneID  string              `yaml:"control_plane_id" json:"control_plane_id"`
	ControlPlaneGeo string              `yaml:"control_plane_geo" json:"control_plane_geo"`
	Kind            string              `yaml:"kind" json:"kind"`
	Type            string              `yaml:"type" json:"type"`
	APIAccess       string              `yaml:"api_access,omitempty" json:"api_access,omitempty"`
	Groups          []CloudGatewayGroup `yaml:"dataplane_groups" json:"dataplane_groups"`
}

func (r CloudGatewayResource) GetType() ResourceType {
	return ResourceTypeCloudGateway
}
func (r CloudGatewayResource) GetMoniker() string             { return r.Ref }
func (CloudGatewayResource) GetKonnectMonikerFilter() string  { return "" }
func (CloudGatewayResource) TryMatchKonnectResource(any) bool { return false }
func (CloudGatewayResource) SetDefaults()                     {}
func (r CloudGatewayResource) GetDependencies() []ResourceRef {
	var dependencies []ResourceRef
	if ref, _, ok := tags.ParseRefPlaceholder(r.ControlPlaneID); ok {
		dependencies = append(dependencies, ResourceRef{Kind: ResourceTypeAIGateway, Ref: ref})
	}
	for _, g := range r.Groups {
		if ref, _, ok := tags.ParseRefPlaceholder(g.NetworkID); ok {
			dependencies = append(dependencies, ResourceRef{Kind: ResourceTypeCloudGatewayNetwork, Ref: ref})
		}
	}
	return dependencies
}

func (r CloudGatewayResource) Validate() error {
	if err := ValidateRef(r.Ref); err != nil {
		return err
	}
	if r.ControlPlaneID == "" || r.Groups == nil || r.Type != string(components.ConfigurationTypeAi) {
		return fmt.Errorf("control_plane_id, type: ai, and dataplane_groups are required")
	}
	if !slices.Contains([]string{"us", "eu", "au", "me", "in", "sg", "uk"}, r.ControlPlaneGeo) {
		return fmt.Errorf("unsupported control_plane_geo %q", r.ControlPlaneGeo)
	}
	if r.Kind != "dedicated.v0" && r.Kind != "serverless.v1" {
		return fmt.Errorf("unsupported cloud gateway kind %q", r.Kind)
	}
	if r.Kind == "serverless.v1" && r.APIAccess != "" {
		return fmt.Errorf("api_access must be omitted for serverless.v1")
	}
	if r.Kind == "dedicated.v0" && r.APIAccess != "public" && r.APIAccess != "private" {
		return fmt.Errorf("api_access must be public or private for dedicated.v0")
	}
	seen := make(map[CloudGatewayGroup]bool)
	for _, g := range r.Groups {
		if !slices.Contains([]string{"aws", "azure", "gcp"}, g.Provider) || g.Region == "" ||
			(g.NetworkID != "") != (r.Kind == "dedicated.v0") {
			return fmt.Errorf(
				"each group requires provider and region; cloud_gateway_network_id is required only for Dedicated",
			)
		}
		if seen[g] {
			return fmt.Errorf("duplicate cloud gateway data plane group")
		}
		seen[g] = true
	}
	return nil
}

func init() {
	registerResourceType(ResourceTypeCloudGateway,
		func(rs *ResourceSet) *[]CloudGatewayResource { return &rs.CloudGateways },
		AutoExplain[CloudGatewayResource](
			WithExplainRecommendedFields(SchemaFieldDataplaneGroups),
			WithExplainFieldHint("control_plane_geo", ExplainFieldHint{Literal: "us"}),
			WithExplainFieldHint(
				"kind",
				ExplainFieldHint{Enum: []any{"dedicated.v0", "serverless.v1"}, Literal: "serverless.v1"},
			),
			WithExplainFieldHint(
				"type",
				ExplainFieldHint{
					Enum:    []any{string(components.ConfigurationTypeAi)},
					Literal: string(components.ConfigurationTypeAi),
				},
			),
			WithExplainFieldHint("api_access", ExplainFieldHint{
				Enum: []any{"private", "public"}, Literal: "public",
				Description: "Exposure of a Dedicated Cloud Gateway. Omit for Serverless.",
			}),
			WithExplainFieldHint("dataplane_groups[].provider", ExplainFieldHint{Literal: "aws"}),
			WithExplainFieldHint("dataplane_groups[].region", ExplainFieldHint{Literal: "us"}),
			WithExplainFieldHint("dataplane_groups[].cloud_gateway_network_id", ExplainFieldHint{
				RefKind: string(ResourceTypeCloudGatewayNetwork),
				Notes: []string{
					"Dedicated requires a network. Use an ID, a !ref to an external network, or !lookup.",
				},
			}),
		),
		WithMaturity(maturity.Metadata{Level: maturity.LevelBeta}),
		WithNamespace(280, func(r *CloudGatewayResource) NamespaceParticipant {
			return NamespaceParticipant{
				Ref:               r.Ref,
				Label:             string(r.GetType()),
				Meta:              &r.Kongctl,
				SupportsProtected: true,
			}
		}),
		WithManagedBy(ManagedByPolicy{MaxEntries: 5, OwnsLifecycle: true, PersistsRef: true}),
		WithRootSyncScope(),
		withCollectionValidation(280, func(rs *ResourceSet) func(*CloudGatewayResource) error {
			return func(r *CloudGatewayResource) error { return validateCollectionResource(rs, r) }
		}),
	)
	registerExternalResourceType(ResourceTypeCloudGatewayNetwork,
		func(rs *ResourceSet) *[]CloudGatewayNetwork { return &rs.CloudGatewayNetworks },
		AutoExplain[CloudGatewayNetwork](),
		ExternalResolutionRegistration{Selectors: []string{"name", "region", "cloud_gateway_provider_account_id"}},
		withCollectionValidation(281, func(rs *ResourceSet) func(*CloudGatewayNetwork) error {
			return func(r *CloudGatewayNetwork) error { return validateCollectionResource(rs, r) }
		}),
	)
}

func (s *SyncScope) addCloudGatewayNamespace(namespace string) {
	if s.CloudGatewayNamespaces == nil {
		s.CloudGatewayNamespaces = make(map[string]struct{})
	}
	s.CloudGatewayNamespaces[namespace] = struct{}{}
}

func (rs *ResourceSet) CaptureCloudGatewayNamespaces(defaultNamespace string) {
	if rs.SyncScope == nil || !rs.SyncScope.RootInScope(ResourceTypeCloudGateway) {
		return
	}
	if len(rs.CloudGateways) == 0 {
		rs.SyncScope.addCloudGatewayNamespace(defaultNamespace)
	}
	for _, cfg := range rs.CloudGateways {
		rs.SyncScope.addCloudGatewayNamespace(GetNamespace(cfg.Kongctl))
	}
}
