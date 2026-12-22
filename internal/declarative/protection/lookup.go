package protection

import (
	"context"
	"fmt"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

// ValidateAIGatewaySettingsParent checks the gateway targeted by the PATCH.
// External references can have only an ID. A managed gateway must still
// belong to the namespace that produced the plan.
func ValidateAIGatewaySettingsParent(ctx context.Context, client *state.Client, id, namespace string) error {
	gateway, err := client.GetAIGatewayByID(ctx, id)
	if err != nil {
		return fmt.Errorf("check AI Gateway %q before changing settings: %w", id, err)
	}
	if gateway == nil {
		return fmt.Errorf("AI Gateway %q no longer exists", id)
	}
	if labels.IsProtectedResource(gateway.NormalizedLabels) {
		return fmt.Errorf("AI Gateway %q is protected and its settings cannot be changed", id)
	}
	if namespace != resources.NamespaceExternal && gateway.NormalizedLabels[labels.NamespaceKey] != namespace {
		return fmt.Errorf("AI Gateway %q no longer belongs to namespace %q", id, namespace)
	}
	return nil
}

// fetchProtection calls fetch to retrieve normalized labels for the named
// resource and returns whether the resource is protected.
func fetchProtection(
	resourceName, kind string,
	fetch func() (map[string]string, error),
) (bool, error) {
	normalizedLabels, err := fetch()
	if err != nil {
		if state.IsAPIClientError(err) {
			return false, nil
		}
		return false, fmt.Errorf("fetch %s %q for inherited protection: %w", kind, resourceName, err)
	}
	return labels.IsProtectedResource(normalizedLabels), nil
}

// IsManagedResourceProtected returns whether a top-level managed resource is
// currently protected in Konnect.
func IsManagedResourceProtected(
	ctx context.Context,
	client *state.Client,
	resourceType resources.ResourceType,
	resourceName string,
) (bool, error) {
	if client == nil || resourceName == "" {
		return false, nil
	}

	switch resourceType {
	case resources.ResourceTypeIdentityAuthServer:
		return fetchProtection(resourceName, "auth server", func() (map[string]string, error) {
			value, err := client.GetIdentityAuthServerByName(ctx, resourceName)
			if value == nil {
				return nil, err
			}
			return value.NormalizedLabels, err
		})
	case resources.ResourceTypeIdentityDirectory:
		return fetchProtection(resourceName, "directory", func() (map[string]string, error) {
			r, err := client.GetIdentityDirectoryByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypePortal:
		return fetchProtection(resourceName, "portal", func() (map[string]string, error) {
			r, err := client.GetPortalByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeAPI:
		return fetchProtection(resourceName, "API", func() (map[string]string, error) {
			r, err := client.GetAPIByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeMeshControlPlane:
		return fetchProtection(resourceName, "mesh control plane", func() (map[string]string, error) {
			api := client.MeshControlPlaneAPI()
			planes, err := api.List(ctx)
			if err != nil {
				return nil, err
			}
			match, err := state.ResolveMeshControlPlane(planes, resourceName)
			if err != nil || match == nil {
				return nil, err
			}
			plane, err := api.Get(ctx, match.ID)
			if err != nil || plane == nil {
				return nil, err
			}
			return plane.Labels, nil
		})
	case resources.ResourceTypeControlPlane:
		return fetchProtection(resourceName, "control plane", func() (map[string]string, error) {
			r, err := client.GetControlPlaneByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeCatalogService:
		return fetchProtection(resourceName, "catalog service", func() (map[string]string, error) {
			r, err := client.GetCatalogServiceByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeAIGateway:
		return fetchProtection(resourceName, "AI Gateway", func() (map[string]string, error) {
			r, err := client.GetAIGatewayByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeApplicationAuthStrategy:
		return fetchProtection(resourceName, "auth strategy", func() (map[string]string, error) {
			r, err := client.GetAuthStrategyByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeDCRProvider:
		return fetchProtection(resourceName, "DCR provider", func() (map[string]string, error) {
			r, err := client.GetDCRProviderByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeEventGatewayControlPlane:
		return fetchProtection(resourceName, "event gateway", func() (map[string]string, error) {
			r, err := client.GetEventGatewayControlPlaneByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeOrganizationTeam:
		return fetchProtection(resourceName, "organization team", func() (map[string]string, error) {
			r, err := client.GetOrganizationTeamByName(ctx, resourceName)
			if r == nil {
				return nil, err
			}
			return r.NormalizedLabels, err
		})
	case resources.ResourceTypeCloudGateway, resources.ResourceTypeCloudGatewayNetwork:
		return false, nil
	// These resources check ownership and protection on their own writes.
	case resources.ResourceTypePolicyACL, resources.ResourceTypeAICostBudget, resources.ResourceTypeAICostChannel,
		resources.ResourceTypeAICostSchedule, resources.ResourceTypeAICostRule,
		resources.ResourceTypeIdentityPrincipal, resources.ResourceTypeIdentityPrincipalIdentity,
		resources.ResourceTypeIdentityPrincipalAPIKey, resources.ResourceTypeIdentityGroupAPIKey,
		resources.ResourceTypeIdentityGroup, resources.ResourceTypeIdentityGroupMembership,
		resources.ResourceTypeIdentityBasicAuth,
		resources.ResourceTypeIdentityVaultKey,
		resources.ResourceTypeIdentityVaultProvider,
		resources.ResourceTypeIdentityVaultProviderCredential,
		resources.ResourceTypeIdentityTrustedIDP,
		resources.ResourceTypeAPIVersion,
		resources.ResourceTypeAPIPublication,
		resources.ResourceTypeAPIImplementation,
		resources.ResourceTypeAPIDocument,
		resources.ResourceTypeDashboard,
		resources.ResourceTypeGatewayService,
		resources.ResourceTypeControlPlaneDataPlaneCertificate,
		resources.ResourceTypeControlPlaneGroup,
		resources.ResourceTypePortalCustomization,
		resources.ResourceTypePortalCustomDomain,
		resources.ResourceTypePortalAuthSettings,
		resources.ResourceTypePortalIPAllowList,
		resources.ResourceTypePortalIntegration,
		resources.ResourceTypePortalIdentityProvider,
		resources.ResourceTypePortalNavigation,
		resources.ResourceTypePortalTeamGroupMapping,
		resources.ResourceTypePortalPage,
		resources.ResourceTypePortalSnippet,
		resources.ResourceTypePortalTeam,
		resources.ResourceTypePortalTeamRole,
		resources.ResourceTypePortalAssetLogo,
		resources.ResourceTypePortalAssetFavicon,
		resources.ResourceTypePortalEmailConfig,
		resources.ResourceTypePortalEmailTemplate,
		resources.ResourceTypePortalAuditLogWebhook,
		resources.ResourceTypeAuditLogWebhookDestination,
		resources.ResourceTypeOrganizationTeamRole,
		resources.ResourceTypeOrganizationUser,
		resources.ResourceTypeOrganizationUserTeamMembership,
		resources.ResourceTypeOrganizationUserRole,
		resources.ResourceTypeOrganizationSystemAccount,
		resources.ResourceTypeOrganizationSystemAccountTeamMembership,
		resources.ResourceTypeOrganizationSystemAccountRole,
		resources.ResourceTypeTeam,
		resources.ResourceTypeEventGatewayBackendCluster,
		resources.ResourceTypeEventGatewayVirtualCluster,
		resources.ResourceTypeEventGatewayClusterPolicy,
		resources.ResourceTypeEventGatewayConsumePolicy,
		resources.ResourceTypeEventGatewayListener,
		resources.ResourceTypeEventGatewayListenerPolicy,
		resources.ResourceTypeEventGatewayDataPlaneCertificate,
		resources.ResourceTypeEventGatewayProducePolicy,
		resources.ResourceTypeEventGatewaySchemaRegistry,
		resources.ResourceTypeEventGatewayStaticKey,
		resources.ResourceTypeEventGatewayTLSTrustBundle,
		resources.ResourceTypeAIGatewayProvider,
		resources.ResourceTypeAIGatewayAuthStrategy,
		resources.ResourceTypeAIGatewayCustomPolicy,
		resources.ResourceTypeAIGatewayPolicy,
		resources.ResourceTypeAIGatewayAgent,
		resources.ResourceTypeAIGatewayConsumer,
		resources.ResourceTypeAIGatewayConsumerCredential,
		resources.ResourceTypeAIGatewayConsumerGroup,
		resources.ResourceTypeAIGatewayModel,
		resources.ResourceTypeAIGatewayMCPServer,
		resources.ResourceTypeAIGatewayConfigStore,
		resources.ResourceTypeAIGatewayConfigStoreSecret,
		resources.ResourceTypeAIGatewayVault,
		resources.ResourceTypeAIGatewaySettings,
		resources.ResourceTypeAIGatewayDatastore,
		resources.ResourceTypeAIGatewayDataPlaneCertificate,
		resources.ResourceTypeAIGatewayCertificate,
		resources.ResourceTypeAIGatewayCACertificate,
		resources.ResourceTypeAIGatewaySNI,
		resources.ResourceTypeIdentityAuthServerScope,
		resources.ResourceTypeIdentityAuthServerClient,
		resources.ResourceTypeIdentityAuthServerClaim:
		return false, nil
	}

	return false, nil
}
