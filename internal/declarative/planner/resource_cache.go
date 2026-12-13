package planner

import (
	"context"
	"maps"
	"slices"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
)

type planningResourceCache struct {
	aiCostRules                    map[string]state.AICostObject
	aiCost                         map[resources.ResourceType][]state.AICostObject
	identityBasicAuths             map[string][]state.IdentityBasicAuth
	identityGroups                 map[string][]state.IdentityGroup
	identityPrincipalIdentities    map[string][]helpers.PrincipalIdentity
	identityAuthScopes             map[string][]state.IdentityAuthServerScope
	identityAuthClaims             map[string][]state.IdentityAuthServerClaim
	identityAuthClients            map[string][]kkComps.Client
	identityAuthServers            observationCache[state.IdentityAuthServer]
	identityPrincipals             map[string][]state.IdentityPrincipal
	identityDirectories            observationCache[state.IdentityDirectory]
	ownedChildrenPlanned           map[string]bool
	aiGatewaySNIs                  map[string][]state.AIGatewaySNI
	aiGatewayCACertificates        map[string][]state.AIGatewayCACertificate
	aiGatewayCertificates          map[string][]state.AIGatewayCertificate
	aiGatewayVaults                map[string][]state.AIGatewayVault
	aiGatewayCustomPolicies        map[string][]state.AIGatewayCustomPolicy
	aiGatewayAuthStrategies        map[string][]state.AIGatewayAuthStrategy
	aiGatewayProviders             map[string][]state.AIGatewayProvider
	aiGatewayAgents                map[string][]state.AIGatewayAgent
	aiGatewayConsumers             map[string][]state.AIGatewayConsumer
	aiGatewayConsumerGroups        map[string][]state.AIGatewayConsumerGroup
	aiGatewayPolicies              map[string][]state.AIGatewayPolicy
	aiGatewayModels                map[string][]state.AIGatewayModel
	aiGatewayModelsPlanned         map[string]bool
	aiGatewayProvidersPlanned      map[string]bool
	aiGatewayAuthStrategiesPlanned map[string]bool
	aiGatewayPoliciesPlanned       map[string]bool
	aiGatewayAgentsPlanned         map[string]bool
	aiGatewayCustomPoliciesPlanned map[string]bool
	aiGatewayMCPServers            map[string][]state.AIGatewayMCPServer

	managedControlPlanes             observationCache[state.ControlPlane]
	managedEventGatewayControlPlanes observationCache[state.EventGatewayControlPlane]
	managedPortals                   observationCache[state.Portal]
	managedAuthStrategies            observationCache[state.ApplicationAuthStrategy]
	managedDCRProviders              observationCache[state.DCRProvider]
	managedAPIs                      observationCache[state.API]
	managedAPIsByName                map[string]*state.API
	fallbackAPIsByName               map[string]*state.API
	managedCatalogServices           observationCache[state.CatalogService]
	managedAIGateways                observationCache[state.AIGateway]
	managedDashboards                observationCache[state.Dashboard]
	managedOrganizationTeams         observationCache[state.OrganizationTeam]

	portalTeamsByPortalID             map[string][]state.PortalTeam
	portalIdentityProvidersByPortalID map[string][]state.PortalIdentityProvider
	portalTeamGroupMappingsByPortalID map[string][]state.PortalTeamGroupMapping
}

func newPlanningResourceCache() *planningResourceCache {
	return &planningResourceCache{
		aiCostRules:                    make(map[string]state.AICostObject),
		aiCost:                         make(map[resources.ResourceType][]state.AICostObject),
		identityBasicAuths:             make(map[string][]state.IdentityBasicAuth),
		identityGroups:                 make(map[string][]state.IdentityGroup),
		identityPrincipalIdentities:    make(map[string][]helpers.PrincipalIdentity),
		identityAuthScopes:             make(map[string][]state.IdentityAuthServerScope),
		identityAuthClaims:             make(map[string][]state.IdentityAuthServerClaim),
		identityAuthClients:            make(map[string][]kkComps.Client),
		identityAuthServers:            newObservationCache[state.IdentityAuthServer](),
		identityPrincipals:             make(map[string][]state.IdentityPrincipal),
		identityDirectories:            newObservationCache[state.IdentityDirectory](),
		ownedChildrenPlanned:           make(map[string]bool),
		aiGatewaySNIs:                  make(map[string][]state.AIGatewaySNI),
		aiGatewayCACertificates:        make(map[string][]state.AIGatewayCACertificate),
		aiGatewayCertificates:          make(map[string][]state.AIGatewayCertificate),
		aiGatewayVaults:                make(map[string][]state.AIGatewayVault),
		aiGatewayCustomPolicies:        make(map[string][]state.AIGatewayCustomPolicy),
		aiGatewayAuthStrategies:        make(map[string][]state.AIGatewayAuthStrategy),
		aiGatewayProviders:             make(map[string][]state.AIGatewayProvider),
		aiGatewayAgents:                make(map[string][]state.AIGatewayAgent),
		aiGatewayConsumers:             make(map[string][]state.AIGatewayConsumer),
		aiGatewayConsumerGroups:        make(map[string][]state.AIGatewayConsumerGroup),
		aiGatewayPolicies:              make(map[string][]state.AIGatewayPolicy),
		aiGatewayModels:                make(map[string][]state.AIGatewayModel),
		aiGatewayModelsPlanned:         make(map[string]bool),
		aiGatewayProvidersPlanned:      make(map[string]bool),
		aiGatewayAuthStrategiesPlanned: make(map[string]bool),
		aiGatewayPoliciesPlanned:       make(map[string]bool),
		aiGatewayAgentsPlanned:         make(map[string]bool),
		aiGatewayCustomPoliciesPlanned: make(map[string]bool),
		aiGatewayMCPServers:            make(map[string][]state.AIGatewayMCPServer),

		managedControlPlanes:              newObservationCache[state.ControlPlane](),
		managedEventGatewayControlPlanes:  newObservationCache[state.EventGatewayControlPlane](),
		managedPortals:                    newObservationCache[state.Portal](),
		managedAuthStrategies:             newObservationCache[state.ApplicationAuthStrategy](),
		managedDCRProviders:               newObservationCache[state.DCRProvider](),
		managedAPIs:                       newObservationCache[state.API](),
		managedCatalogServices:            newObservationCache[state.CatalogService](),
		managedAIGateways:                 newObservationCache[state.AIGateway](),
		managedDashboards:                 newObservationCache[state.Dashboard](),
		managedOrganizationTeams:          newObservationCache[state.OrganizationTeam](),
		portalTeamsByPortalID:             make(map[string][]state.PortalTeam),
		portalIdentityProvidersByPortalID: make(map[string][]state.PortalIdentityProvider),
		portalTeamGroupMappingsByPortalID: make(map[string][]state.PortalTeamGroupMapping),
	}
}

func (p *Planner) listIdentityDirectories(ctx context.Context) ([]state.IdentityDirectory, error) {
	var cache *observationCache[state.IdentityDirectory]
	if p.resourceCache != nil {
		cache = &p.resourceCache.identityDirectories
	}
	return cache.list(ctx, []string{"*"}, false,
		func(ctx context.Context, _ []string) ([]state.IdentityDirectory, error) {
			return p.client.ListIdentityDirectories(ctx)
		},
		func(d state.IdentityDirectory) string { return d.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listManagedControlPlanes(ctx context.Context, namespaces []string) ([]state.ControlPlane, error) {
	var cache *observationCache[state.ControlPlane]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedControlPlanes
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedControlPlanes,
		func(controlPlane state.ControlPlane) string {
			return controlPlane.NormalizedLabels[labels.NamespaceKey]
		})
}

func (p *Planner) listManagedPortals(ctx context.Context, namespaces []string) ([]state.Portal, error) {
	var cache *observationCache[state.Portal]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedPortals
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedPortals,
		func(portal state.Portal) string { return portal.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listManagedAuthStrategies(
	ctx context.Context,
	namespaces []string,
) ([]state.ApplicationAuthStrategy, error) {
	var cache *observationCache[state.ApplicationAuthStrategy]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedAuthStrategies
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedAuthStrategies,
		func(strategy state.ApplicationAuthStrategy) string {
			return strategy.NormalizedLabels[labels.NamespaceKey]
		})
}

func (p *Planner) listManagedDCRProviders(ctx context.Context, namespaces []string) ([]state.DCRProvider, error) {
	var cache *observationCache[state.DCRProvider]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedDCRProviders
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedDCRProviders,
		func(provider state.DCRProvider) string { return provider.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listManagedAPIs(ctx context.Context, namespaces []string) ([]state.API, error) {
	var cache *observationCache[state.API]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedAPIs
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedAPIs,
		func(api state.API) string { return api.NormalizedLabels[labels.NamespaceKey] })
}

// Identity and protection lookups use the first match across all namespaces.
// An empty index records a successful read. A failed read is never cached.
func indexAPIsByName(apis []state.API) map[string]*state.API {
	byName := make(map[string]*state.API, len(apis))
	for i := range apis {
		name := apis[i].Name
		if name != "" && byName[name] == nil {
			byName[name] = &apis[i]
		}
	}
	return byName
}

func (p *Planner) managedAPIsByName(ctx context.Context) (map[string]*state.API, error) {
	cache := p.resourceCache
	if cache != nil && cache.managedAPIsByName != nil {
		return cache.managedAPIsByName, nil
	}
	apis, err := p.listManagedAPIs(ctx, []string{"*"})
	if err != nil {
		return nil, err
	}
	byName := indexAPIsByName(apis)
	if cache != nil {
		cache.managedAPIsByName = byName
	}
	return byName, nil
}

// Only protection checks can fall back to APIs without a namespace label.
func (p *Planner) apiForProtection(ctx context.Context, name string) (*state.API, error) {
	cache := p.resourceCache
	if cache == nil {
		return p.client.GetAPIByName(ctx, name)
	}
	managed, err := p.managedAPIsByName(ctx)
	if err != nil {
		return nil, err
	}
	if api := managed[name]; api != nil {
		return api, nil
	}
	if cache.fallbackAPIsByName == nil {
		apis, err := p.client.ListFallbackAPIs(ctx)
		if err != nil {
			return nil, err
		}
		cache.fallbackAPIsByName = indexAPIsByName(apis)
	}
	return cache.fallbackAPIsByName[name], nil
}

func (p *Planner) listManagedCatalogServices(
	ctx context.Context,
	namespaces []string,
) ([]state.CatalogService, error) {
	var cache *observationCache[state.CatalogService]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedCatalogServices
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedCatalogServices,
		func(service state.CatalogService) string { return service.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listManagedAIGateways(
	ctx context.Context,
	namespaces []string,
) ([]state.AIGateway, error) {
	var cache *observationCache[state.AIGateway]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedAIGateways
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedAIGateways,
		func(gateway state.AIGateway) string { return gateway.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listManagedDashboards(
	ctx context.Context,
	namespaces []string,
) ([]state.Dashboard, error) {
	var cache *observationCache[state.Dashboard]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedDashboards
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedDashboards,
		func(dashboard state.Dashboard) string { return dashboard.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listManagedEventGatewayControlPlanes(
	ctx context.Context,
	namespaces []string,
) ([]state.EventGatewayControlPlane, error) {
	var cache *observationCache[state.EventGatewayControlPlane]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedEventGatewayControlPlanes
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedEventGatewayControlPlanes,
		func(gateway state.EventGatewayControlPlane) string {
			return gateway.NormalizedLabels[labels.NamespaceKey]
		})
}

func (p *Planner) listManagedOrganizationTeams(
	ctx context.Context,
	namespaces []string,
) ([]state.OrganizationTeam, error) {
	var cache *observationCache[state.OrganizationTeam]
	if p.resourceCache != nil {
		cache = &p.resourceCache.managedOrganizationTeams
	}
	return cache.list(ctx, namespaces, p.namespaceFanout, p.client.ListManagedOrganizationTeams,
		func(team state.OrganizationTeam) string { return team.NormalizedLabels[labels.NamespaceKey] })
}

func (p *Planner) listPortalTeams(ctx context.Context, portalID string) ([]state.PortalTeam, error) {
	if portalID == "" {
		return []state.PortalTeam{}, nil
	}

	cache := p.resourceCache
	if cache != nil {
		if cached, ok := cache.portalTeamsByPortalID[portalID]; ok {
			return cached, nil
		}
	}

	teams, err := p.client.ListPortalTeams(ctx, portalID)
	if err != nil {
		return nil, err
	}

	if cache != nil {
		cache.portalTeamsByPortalID[portalID] = teams
	}

	return teams, nil
}

func (p *Planner) listPortalIdentityProviders(
	ctx context.Context,
	portalID string,
) ([]state.PortalIdentityProvider, error) {
	if portalID == "" {
		return []state.PortalIdentityProvider{}, nil
	}

	cache := p.resourceCache
	if cache != nil {
		if cached, ok := cache.portalIdentityProvidersByPortalID[portalID]; ok {
			return cached, nil
		}
	}

	providers, err := p.client.ListPortalIdentityProviders(ctx, portalID)
	if err != nil {
		return nil, err
	}

	if cache != nil {
		cache.portalIdentityProvidersByPortalID[portalID] = providers
	}

	return providers, nil
}

func (p *Planner) listPortalTeamGroupMappings(
	ctx context.Context,
	portalID string,
) ([]state.PortalTeamGroupMapping, error) {
	if portalID == "" {
		return []state.PortalTeamGroupMapping{}, nil
	}

	cache := p.resourceCache
	if cache != nil {
		if cached, ok := cache.portalTeamGroupMappingsByPortalID[portalID]; ok {
			return cached, nil
		}
	}

	mappings, err := p.client.ListPortalTeamGroupMappings(ctx, portalID)
	if err != nil {
		return nil, err
	}

	if cache != nil {
		cache.portalTeamGroupMappingsByPortalID[portalID] = mappings
	}

	return mappings, nil
}

func normalizeNamespaces(namespaces []string) []string {
	if len(namespaces) == 0 {
		return nil
	}

	normalizedSet := make(map[string]struct{}, len(namespaces))
	for _, ns := range namespaces {
		trimmed := strings.TrimSpace(ns)
		if trimmed == "" {
			continue
		}
		if trimmed == "*" {
			return []string{"*"}
		}
		normalizedSet[trimmed] = struct{}{}
	}

	if len(normalizedSet) == 0 {
		return nil
	}

	return slices.Sorted(maps.Keys(normalizedSet))
}

func namespaceCacheKey(normalizedNamespaces []string) string {
	if len(normalizedNamespaces) == 0 {
		return ""
	}
	return strings.Join(normalizedNamespaces, ",")
}

func (p *Planner) listIdentityAuthServers(ctx context.Context) ([]state.IdentityAuthServer, error) {
	var cache *observationCache[state.IdentityAuthServer]
	if p.resourceCache != nil {
		cache = &p.resourceCache.identityAuthServers
	}
	return cache.list(ctx, []string{"*"}, false,
		func(ctx context.Context, _ []string) ([]state.IdentityAuthServer, error) {
			return p.client.ListIdentityAuthServers(ctx)
		},
		func(a state.IdentityAuthServer) string { return a.NormalizedLabels[labels.NamespaceKey] })
}
