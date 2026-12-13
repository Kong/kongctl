package protection

import (
	"context"
	"fmt"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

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

// IsAPIProtected uses the planner's observations or the executor's live lookup.
func IsAPIProtected(
	ctx context.Context, name string, lookup func(context.Context, string) (*state.API, error),
) (bool, error) {
	return fetchProtection(name, "API", func() (map[string]string, error) {
		api, err := lookup(ctx, name)
		if api == nil {
			return nil, err
		}
		return api.NormalizedLabels, err
	})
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
		return IsAPIProtected(ctx, resourceName, client.GetAPIByName)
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
	// AI cost resources check ownership and protection on their own writes.
	case resources.ResourceTypeAICostBudget, resources.ResourceTypeAICostChannel,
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
