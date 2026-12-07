package dump

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkErrors "github.com/Kong/sdk-konnect-go/models/sdkerrors"

	declexport "github.com/kong/kongctl/internal/declarative/export"
	"github.com/kong/kongctl/internal/declarative/frontmatter"
	declresources "github.com/kong/kongctl/internal/declarative/resources"
	declstate "github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
)

func populatePortalChildren(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	portals []declresources.PortalResource,
) error {
	if client == nil {
		return nil
	}

	for i := range portals {
		portal := &portals[i]
		portalID := strings.TrimSpace(portal.Ref)
		if portalID == "" {
			continue
		}

		d := &childDumpContext{
			logger: logger, client: client, parentID: portalID, parentName: portal.Name,
		}
		for _, collector := range portalChildCollectors {
			if err := collector.collect(ctx, d, portal); err != nil {
				if collector.fatal {
					return fmt.Errorf("portal %q (%s): %w", portal.Name, portalID, err)
				}
				logWarn(logger, collector.warning, portalID, portal.Name, err)
			}
		}
	}

	return nil
}

func populateAPIChildren(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	apis []declresources.APIResource,
) {
	if client == nil {
		return
	}

	for i := range apis {
		api := &apis[i]
		apiID := strings.TrimSpace(api.Ref)
		if apiID == "" {
			continue
		}

		d := &childDumpContext{
			logger: logger, client: client, parentID: apiID, parentName: api.Name,
		}
		for _, collector := range apiChildCollectors {
			if err := collector.collect(ctx, d, api); err != nil {
				logWarn(logger, collector.warning, apiID, api.Name, err)
			}
		}
	}
}

func populateControlPlaneChildren(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	controlPlanes []declresources.ControlPlaneResource,
	workspace string,
) error {
	if client == nil {
		return nil
	}

	for i := range controlPlanes {
		cp := &controlPlanes[i]
		controlPlaneID := strings.TrimSpace(cp.Ref)
		if controlPlaneID == "" {
			continue
		}

		// Services are exported before managed children but do not have managed sync scope.
		if gatewayServices, err := buildGatewayServices(ctx, client, controlPlaneID, workspace); err != nil {
			return fmt.Errorf(
				"export Gateway service references for control plane %s workspace %s: %w",
				cp.Name,
				workspace,
				err,
			)
		} else if len(gatewayServices) > 0 {
			cp.GatewayServices = gatewayServices
		}

		d := &childDumpContext{
			logger: logger, client: client, parentID: controlPlaneID, parentName: cp.Name,
		}
		for _, collector := range controlPlaneChildCollectors {
			if err := collector.collect(ctx, d, cp); err != nil {
				logWarn(logger, collector.warning, controlPlaneID, cp.Name, err)
			}
		}
	}
	return nil
}

func populateEventGatewayChildren(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gateways []declresources.EventGatewayControlPlaneResource,
) {
	if client == nil {
		return
	}

	for i := range gateways {
		gateway := &gateways[i]
		gatewayID := strings.TrimSpace(gateway.Ref)
		if gatewayID == "" {
			continue
		}

		d := &childDumpContext{
			logger: logger, client: client, parentID: gatewayID, parentName: gateway.Name,
		}
		for _, collector := range eventGatewayChildCollectors {
			if err := collector.collect(ctx, d, gateway); err != nil {
				logWarn(logger, collector.warning, gatewayID, gateway.Name, err)
			}
		}
	}
}

func populateAIGatewayChildren(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gateways []declresources.AIGatewayResource,
) {
	if client == nil {
		return
	}

	for i := range gateways {
		gateway := &gateways[i]
		gatewayID := strings.TrimSpace(gateway.Ref)
		if gatewayID == "" {
			continue
		}

		d := &childDumpContext{
			logger: logger, client: client, parentID: gatewayID, parentName: gateway.DisplayName,
		}
		for _, collector := range aiGatewayChildCollectors {
			if err := collector.collect(ctx, d, gateway); err != nil {
				logWarn(logger, collector.warning, gatewayID, gateway.DisplayName, err)
			}
		}
	}
}

func buildAIGatewayProviders(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayDisplayName string,
) ([]declresources.AIGatewayProviderResource, error) {
	providers, err := client.ListAIGatewayProviders(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(providers) == 0 {
		return nil, nil
	}

	results := make([]declresources.AIGatewayProviderResource, 0, len(providers))
	for _, provider := range providers {
		if strings.TrimSpace(provider.Name) == "" {
			logWarn(logger, "AI Gateway Model Provider missing name", gatewayID, gatewayDisplayName, nil)
			continue
		}
		if strings.TrimSpace(provider.Type) == "" {
			logWarn(logger, "AI Gateway Model Provider missing type", gatewayID, gatewayDisplayName, nil)
			continue
		}
		if strings.TrimSpace(provider.DisplayName) == "" {
			logWarn(logger, "AI Gateway Model Provider missing display_name", gatewayID, gatewayDisplayName, nil)
			continue
		}
		if provider.Config == nil {
			logWarn(logger, "AI Gateway Model Provider missing config", gatewayID, gatewayDisplayName, nil)
			continue
		}

		ref := strings.TrimSpace(provider.ID)
		if ref == "" {
			ref = provider.Name
		}

		kongctl, err := buildAIGatewayChildOwnership(logger, "AI Gateway Model Provider",
			provider.ID, provider.Name, provider.ManagedBy)
		if err != nil {
			continue
		}

		resource, err := declexport.ProjectAs[declresources.AIGatewayProviderResource](provider.Raw)
		if err != nil {
			logWarn(logger, "AI Gateway Model Provider cannot be projected", gatewayID, gatewayDisplayName, nil)
			continue
		}
		resource.Ref, resource.Kongctl = ref, kongctl
		results = append(results, resource)
	}

	slices.SortFunc(results, func(a, b declresources.AIGatewayProviderResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return results, nil
}

func buildAIGatewayAuthStrategies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayDisplayName string,
) ([]declresources.AIGatewayAuthStrategyResource, error) {
	providers, err := client.ListAIGatewayAuthStrategies(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(providers) == 0 {
		return nil, nil
	}

	results := make([]declresources.AIGatewayAuthStrategyResource, 0, len(providers))
	for _, provider := range providers {
		if strings.TrimSpace(provider.Name) == "" {
			logWarn(logger, "AI Gateway Auth Strategy missing name", gatewayID, gatewayDisplayName, nil)
			continue
		}
		if strings.TrimSpace(provider.Type) == "" {
			logWarn(logger, "AI Gateway Auth Strategy missing type", gatewayID, gatewayDisplayName, nil)
			continue
		}
		if strings.TrimSpace(provider.DisplayName) == "" {
			logWarn(logger, "AI Gateway Auth Strategy missing display_name", gatewayID, gatewayDisplayName, nil)
			continue
		}
		if provider.Config == nil {
			logWarn(logger, "AI Gateway Auth Strategy missing config", gatewayID, gatewayDisplayName, nil)
			continue
		}

		ref := strings.TrimSpace(provider.ID)
		if ref == "" {
			ref = provider.Name
		}

		kongctl, err := buildAIGatewayChildOwnership(logger, "AI Gateway Auth Strategy",
			provider.ID, provider.Name, provider.ManagedBy)
		if err != nil {
			continue
		}
		resource, err := declexport.ProjectAs[declresources.AIGatewayAuthStrategyResource](provider.Raw)
		if err != nil {
			logWarn(logger, "AI Gateway Auth Strategy cannot be projected", gatewayID, gatewayDisplayName, nil)
			continue
		}
		resource.Ref, resource.Kongctl = ref, kongctl
		if resource.Type == "key-auth" {
			// "anonymous" is a response-only echo (SDK v0.88.0); it is not
			// accepted on create/update, so re-applying this dump must not
			// include it.
			delete(resource.Config, "anonymous")
		}
		results = append(results, resource)
	}

	slices.SortFunc(results, func(a, b declresources.AIGatewayAuthStrategyResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return results, nil
}

func buildAIGatewayPolicies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayPolicyResource, error) {
	policies, err := client.ListAIGatewayPolicies(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayPolicyResource, 0, len(policies))
	for _, policy := range policies {
		resource, err := declresources.AIGatewayPolicyResourceFromResponse(gatewayRef, policy.AIGatewayPolicy)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Policy for gateway %s: %w", gatewayName, err)
		}
		owner, err := buildAIGatewayChildOwnership(logger, "AI Gateway Policy",
			policy.ID, policy.Name, policy.ManagedBy)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayPolicyResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return result, nil
}

func buildAIGatewayAgents(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayAgentResource, error) {
	agents, err := client.ListAIGatewayAgents(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayAgentResource, 0, len(agents))
	for _, agent := range agents {
		resource, err := declresources.AIGatewayAgentResourceFromResponse(
			gatewayRef,
			agent.AIGatewayAgent,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Agent for gateway %s: %w", gatewayName, err)
		}
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway Agent",
			agent.ID,
			agent.Name,
			agent.ManagedBy,
		)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayAgentResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return result, nil
}

func buildAIGatewayConsumers(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
	includeCredentials bool,
) ([]declresources.AIGatewayConsumerResource, error) {
	consumers, err := client.ListAIGatewayConsumers(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayConsumerResource, 0, len(consumers))
	for _, consumer := range consumers {
		resource, err := declresources.AIGatewayConsumerResourceFromResponse(
			gatewayRef,
			consumer.AIGatewayConsumer,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Consumer for gateway %s: %w", gatewayName, err)
		}
		if includeCredentials {
			credentials, err := buildAIGatewayConsumerCredentials(
				ctx,
				client,
				gatewayID,
				gatewayName,
				resource.Ref,
				resource.Name,
				"",
			)
			if err != nil {
				return nil, err
			}
			if len(credentials) > 0 {
				resource.Credentials = credentials
			}
		}
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway Consumer",
			consumer.ID,
			consumer.Name,
			consumer.ManagedBy,
		)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayConsumerResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return result, nil
}

func buildAIGatewayConsumerCredentials(
	ctx context.Context,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	consumerID string,
	consumerName string,
	consumerRef string,
) ([]declresources.AIGatewayConsumerCredentialResource, error) {
	credentials, err := client.ListAIGatewayConsumerCredentials(ctx, gatewayID, consumerID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayConsumerCredentialResource, 0, len(credentials))
	for _, credential := range credentials {
		resource, err := declresources.AIGatewayConsumerCredentialResourceFromResponse(
			consumerRef,
			credential.AIGatewayConsumerCredential,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"failed to map AI Gateway Consumer Credential for gateway %s consumer %s: %w",
				gatewayName,
				consumerName,
				err,
			)
		}
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayConsumerCredentialResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return result, nil
}

func buildAIGatewayConsumerGroups(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayConsumerGroupResource, error) {
	groups, err := client.ListAIGatewayConsumerGroups(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayConsumerGroupResource, 0, len(groups))
	for _, group := range groups {
		resource, err := declresources.AIGatewayConsumerGroupResourceFromResponse(
			gatewayRef,
			group.AIGatewayConsumerGroup,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Consumer Group for gateway %s: %w", gatewayName, err)
		}
		groupID := declresources.AIGatewayConsumerGroupID(group.AIGatewayConsumerGroup)
		if groupID != "" {
			consumers, err := client.ListAIGatewayConsumersInConsumerGroup(ctx, gatewayID, groupID)
			if err != nil {
				return nil, fmt.Errorf(
					"failed to list AI Gateway Consumers in Consumer Group %s for gateway %s: %w",
					groupID,
					gatewayName,
					err,
				)
			}
			consumerNames := make([]string, 0, len(consumers))
			for _, consumer := range consumers {
				name := declresources.AIGatewayConsumerName(consumer.AIGatewayConsumer)
				if name != "" {
					consumerNames = append(consumerNames, name)
				}
			}
			slices.Sort(consumerNames)
			if len(consumerNames) > 0 {
				resource.Consumers = consumerNames
			}
		}
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway ConsumerGroup",
			group.ID,
			group.Name,
			group.ManagedBy,
		)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayConsumerGroupResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return result, nil
}

func buildAIGatewayModels(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayModelResource, error) {
	models, err := client.ListAIGatewayModels(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayModelResource, 0, len(models))
	for _, model := range models {
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway Model",
			declresources.AIGatewayModelID(
				model.AIGatewayModel,
			),
			declresources.AIGatewayModelName(model.AIGatewayModel),
			declresources.AIGatewayModelManagedBy(model.AIGatewayModel),
		)
		if err != nil {
			continue
		}
		resource, err := declresources.AIGatewayModelResourceFromResponse(gatewayRef, model.AIGatewayModel)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway model for gateway %s: %w", gatewayName, err)
		}
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayModelResource) int {
		if a.Name() == b.Name() {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name(), b.Name())
	})

	return result, nil
}

func buildAIGatewayMCPServers(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayMCPServerResource, error) {
	servers, err := client.ListAIGatewayMCPServers(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayMCPServerResource, 0, len(servers))
	for _, server := range servers {
		resource, err := declresources.AIGatewayMCPServerResourceFromResponse(gatewayRef, server.AIGatewayMCPServer)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway MCP Server for gateway %s: %w", gatewayName, err)
		}
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway MCPServer",
			declresources.AIGatewayMCPServerID(server.AIGatewayMCPServer),
			declresources.AIGatewayMCPServerName(server.AIGatewayMCPServer),
			declresources.AIGatewayMCPServerManagedBy(server.AIGatewayMCPServer),
		)
		if err != nil {
			continue
		}
		resource.SetChildManagedBy(nil)
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayMCPServerResource) int {
		if a.Name() == b.Name() {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name(), b.Name())
	})

	return result, nil
}

func buildAIGatewayDatastores(
	ctx context.Context,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayDatastoreResource, error) {
	datastores, err := client.ListAIGatewayDatastores(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayDatastoreResource, 0, len(datastores))
	for _, datastore := range datastores {
		if datastore.KonnectManaged {
			continue
		}
		resource, err := declresources.AIGatewayDatastoreResourceFromResponse(gatewayRef, datastore.AIGatewayDatastore)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Datastore for gateway %s: %w", gatewayName, err)
		}
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayDatastoreResource) int {
		if a.Name() == b.Name() {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name(), b.Name())
	})

	return result, nil
}

func buildAIGatewayVaults(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayVaultResource, error) {
	vaults, err := client.ListAIGatewayVaults(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayVaultResource, 0, len(vaults))
	for _, vault := range vaults {
		resource, err := declresources.AIGatewayVaultResourceFromResponse(gatewayRef, vault.AIGatewayVault)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Vault for gateway %s: %w", gatewayName, err)
		}
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway Vault",
			declresources.AIGatewayVaultID(vault.AIGatewayVault),
			declresources.AIGatewayVaultName(vault.AIGatewayVault),
			declresources.AIGatewayVaultManagedBy(vault.AIGatewayVault),
		)
		if err != nil {
			continue
		}
		resource.SetChildManagedBy(nil)
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayVaultResource) int {
		if a.Name() == b.Name() {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name(), b.Name())
	})

	return result, nil
}

func buildAIGatewayConfigStores(
	ctx context.Context,
	client *declstate.Client,
	gatewayID string,
	gatewayRef string,
) ([]declresources.AIGatewayConfigStoreResource, error) {
	stores, err := client.ListAIGatewayConfigStores(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayConfigStoreResource, 0, len(stores))
	for _, store := range stores {
		resource := declresources.AIGatewayConfigStoreResourceFromResponse(gatewayRef, store.AIGatewayConfigStore)
		secrets, err := client.ListAIGatewayConfigStoreSecrets(ctx, gatewayID, store.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to list secrets for AI Gateway Config Store %s: %w", store.Name, err)
		}
		resource.Secrets = make([]declresources.AIGatewayConfigStoreSecretResource, 0, len(secrets))
		for _, secret := range secrets {
			resource.Secrets = append(
				resource.Secrets,
				declresources.AIGatewayConfigStoreSecretResourceFromResponse(
					resource.Ref,
					secret.AIGatewayConfigStoreSecret,
				),
			)
		}
		slices.SortFunc(resource.Secrets, func(a, b declresources.AIGatewayConfigStoreSecretResource) int {
			return cmp.Compare(a.Key, b.Key)
		})
		result = append(result, resource)
	}
	slices.SortFunc(result, func(a, b declresources.AIGatewayConfigStoreResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}

func buildAIGatewayDataPlaneCertificates(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayDataPlaneCertificateResource, error) {
	certs, err := client.ListAIGatewayDataPlaneCertificates(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayDataPlaneCertificateResource, 0, len(certs))
	for _, cert := range certs {
		if strings.TrimSpace(cert.ID) == "" {
			logWarn(logger, "AI Gateway data plane certificate missing ID", gatewayID, gatewayName, nil)
			continue
		}
		if strings.TrimSpace(cert.Cert) == "" {
			logWarn(
				logger,
				"AI Gateway data plane certificate missing certificate content",
				gatewayID,
				gatewayName,
				nil,
			)
			continue
		}
		resource := declresources.AIGatewayDataPlaneCertificateResourceFromResponse(
			gatewayRef,
			cert.AIGatewayDataPlaneClientCertificate,
		)
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayDataPlaneCertificateResource) int {
		if a.Title == b.Title {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Title, b.Title)
	})

	return result, nil
}

func buildAIGatewayCertificates(
	ctx context.Context,
	client *declstate.Client,
	gatewayID, gatewayRef string,
) ([]declresources.AIGatewayCertificateResource, error) {
	certificates, err := client.ListAIGatewayCertificates(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayCertificateResource, 0, len(certificates))
	for _, certificate := range certificates {
		result = append(result, declresources.AIGatewayCertificateResourceFromResponse(
			gatewayRef, certificate.AIGatewayCertificate,
		))
	}
	slices.SortFunc(result, func(a, b declresources.AIGatewayCertificateResource) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}

func buildAIGatewayCACertificates(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID, gatewayRef string,
) ([]declresources.AIGatewayCACertificateResource, error) {
	certificates, err := client.ListAIGatewayCACertificates(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayCACertificateResource, 0, len(certificates))
	for _, certificate := range certificates {
		resource := declresources.AIGatewayCACertificateResourceFromResponse(
			gatewayRef, certificate.AIGatewayCACertificate,
		)
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway CACertificate",
			certificate.ID,
			certificate.Name,
			certificate.ManagedBy,
		)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}
	slices.SortFunc(result, func(a, b declresources.AIGatewayCACertificateResource) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}

func buildAIGatewaySNIs(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID, gatewayRef string,
) ([]declresources.AIGatewaySNIResource, error) {
	snis, err := client.ListAIGatewaySNIs(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewaySNIResource, 0, len(snis))
	for _, sni := range snis {
		resource, err := declresources.AIGatewaySNIResourceFromResponse(gatewayRef, sni.AIGatewaySNI)
		if err != nil {
			return nil, err
		}
		owner, err := buildAIGatewayChildOwnership(
			logger,
			"AI Gateway SNI",
			sni.ID,
			sni.Name,
			sni.ManagedBy,
		)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}
	slices.SortFunc(result, func(a, b declresources.AIGatewaySNIResource) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}

func buildEventGatewayDataPlaneCertificates(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
) ([]declresources.EventGatewayDataPlaneCertificateResource, error) {
	certs, err := client.ListEventGatewayDataPlaneCertificates(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(certs) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayDataPlaneCertificateResource, 0, len(certs))
	for _, cert := range certs {
		if strings.TrimSpace(cert.ID) == "" {
			logWarn(logger, "data plane certificate missing ID", gatewayID, gatewayName, nil)
			continue
		}
		if strings.TrimSpace(cert.Certificate) == "" {
			logWarn(logger, "data plane certificate missing certificate content", gatewayID, gatewayName, nil)
			continue
		}

		res := declresources.EventGatewayDataPlaneCertificateResource{
			CreateEventGatewayDataPlaneCertificateRequest: kkComps.CreateEventGatewayDataPlaneCertificateRequest{
				Certificate: cert.Certificate,
				Name:        cert.Name,
				Description: cert.Description,
			},
			Ref: cert.ID,
		}

		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewaySchemaRegistries(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
) ([]declresources.EventGatewaySchemaRegistryResource, error) {
	registries, err := client.ListEventGatewaySchemaRegistries(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(registries) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewaySchemaRegistryResource, 0, len(registries))
	for _, sr := range registries {
		if strings.TrimSpace(sr.ID) == "" {
			logWarn(logger, "schema registry missing ID", gatewayID, gatewayName, nil)
			continue
		}

		// Build the create union using a JSON round-trip (same approach as cluster/listener policies)
		// because the SDK response Config field is an opaque empty struct.
		regMap := map[string]any{
			"name": sr.Name,
			"type": sr.Type,
		}
		if sr.Description != nil {
			regMap["description"] = *sr.Description
		}
		if len(sr.Labels) > 0 {
			regMap["labels"] = sr.Labels
		}
		if sr.RawConfig != nil {
			regMap["config"] = sr.RawConfig
		}

		data, marshalErr := json.Marshal(regMap)
		if marshalErr != nil {
			logWarn(logger, "failed to marshal schema registry", sr.ID, gatewayName, marshalErr)
			continue
		}

		var resource declresources.EventGatewaySchemaRegistryResource
		if unmarshalErr := json.Unmarshal(data, &resource); unmarshalErr != nil {
			logWarn(logger, "failed to unmarshal schema registry", sr.ID, gatewayName, unmarshalErr)
			continue
		}
		resource.Ref = sr.ID

		results = append(results, resource)
	}

	return results, nil
}

func buildEventGatewayTLSTrustBundles(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
) ([]declresources.EventGatewayTLSTrustBundleResource, error) {
	bundles, err := client.ListEventGatewayTLSTrustBundles(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(bundles) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayTLSTrustBundleResource, 0, len(bundles))
	for _, tb := range bundles {
		if strings.TrimSpace(tb.ID) == "" {
			logWarn(logger, "TLS trust bundle missing ID", gatewayID, gatewayName, nil)
			continue
		}

		res := declresources.EventGatewayTLSTrustBundleResource{
			CreateTLSTrustBundleRequest: kkComps.CreateTLSTrustBundleRequest{
				Name:        tb.Name,
				Description: tb.Description,
				Config:      kkComps.TLSTrustBundleConfig{TrustedCa: tb.Config.TrustedCa},
				Labels:      tb.Labels,
			},
			Ref: tb.ID,
		}

		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewayStaticKeys(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
) ([]declresources.EventGatewayStaticKeyResource, error) {
	keys, err := client.ListEventGatewayStaticKeys(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayStaticKeyResource, 0, len(keys))
	for _, sk := range keys {
		if strings.TrimSpace(sk.ID) == "" {
			logWarn(logger, "static key missing ID", gatewayID, gatewayName, nil)
			continue
		}

		// Include the value if the API returned it (vault/template references are echoed
		// back verbatim; plain-text secrets are omitted by the API and sk.Value will be nil).
		value := ""
		if sk.Value != nil {
			value = *sk.Value
		}
		res := declresources.EventGatewayStaticKeyResource{
			EventGatewayStaticKeyCreate: kkComps.EventGatewayStaticKeyCreate{
				Name:        sk.Name,
				Description: sk.Description,
				Labels:      sk.Labels,
				Value:       value,
			},
			Ref: sk.ID,
		}

		results = append(results, res)
	}

	return results, nil
}

func buildPortalPages(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	portalID string,
	portalName string,
) ([]declresources.PortalPageResource, error) {
	pages, err := client.ListManagedPortalPages(ctx, portalID)
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, nil
	}

	pageByID := make(map[string]*declresources.PortalPageResource, len(pages))
	parentByID := make(map[string]string, len(pages))
	order := make([]string, 0, len(pages))

	for _, page := range pages {
		parentByID[page.ID] = page.ParentPageID
		full, err := client.GetPortalPage(ctx, portalID, page.ID)
		if err != nil {
			logWarn(logger, "failed to fetch portal page", portalID, portalName, err)
			continue
		}
		if strings.TrimSpace(full.Content) == "" {
			logWarn(logger, "portal page missing content", portalID, portalName, nil)
			continue
		}
		mapped, err := mapPortalPageToResource(full)
		if err != nil {
			return nil, fmt.Errorf("portal page %q in portal %q: %w", full.ID, portalName, err)
		}
		pageByID[page.ID] = &mapped
		order = append(order, page.ID)
	}

	if len(pageByID) == 0 {
		return nil, nil
	}

	childrenByParent := make(map[string][]string)
	roots := make([]string, 0, len(pageByID))

	for _, id := range order {
		if pageByID[id] == nil {
			continue
		}
		parentID := parentByID[id]
		if parentID != "" && pageByID[parentID] != nil {
			childrenByParent[parentID] = append(childrenByParent[parentID], id)
			continue
		}
		roots = append(roots, id)
	}

	var build func(string) declresources.PortalPageResource
	build = func(id string) declresources.PortalPageResource {
		page := *pageByID[id]
		childIDs := childrenByParent[id]
		if len(childIDs) > 0 {
			page.Children = make([]declresources.PortalPageResource, 0, len(childIDs))
			for _, childID := range childIDs {
				page.Children = append(page.Children, build(childID))
			}
		}
		return page
	}

	result := make([]declresources.PortalPageResource, 0, len(roots))
	for _, id := range roots {
		result = append(result, build(id))
	}

	return result, nil
}

func mapPortalPageToResource(page *declstate.PortalPage) (declresources.PortalPageResource, error) {
	slug, err := normalizePortalPageSlug(page.Slug, page.ParentPageID)
	if err != nil {
		return declresources.PortalPageResource{}, err
	}

	res := declresources.PortalPageResource{
		CreatePortalPageRequest: kkComps.CreatePortalPageRequest{
			Slug:    slug,
			Content: page.Content,
		},
		Ref: page.ID,
	}

	contentMetadata := contentFrontmatterFields(page.Content, frontmatter.PortalPageFields)

	if strings.TrimSpace(page.Title) != "" && !contentMetadataHasField(contentMetadata, frontmatter.FieldTitle) {
		title := page.Title
		res.Title = &title
	}
	if strings.TrimSpace(page.Description) != "" &&
		!contentMetadataHasField(contentMetadata, frontmatter.FieldDescription) {
		desc := page.Description
		res.Description = &desc
	}
	if strings.TrimSpace(page.Visibility) != "" {
		visibility := kkComps.PageVisibilityStatus(page.Visibility)
		res.Visibility = &visibility
	}
	if strings.TrimSpace(page.Status) != "" {
		status := kkComps.PublishedStatus(page.Status)
		res.Status = &status
	}

	return res, nil
}

func normalizePortalPageSlug(rawSlug string, parentPageID string) (string, error) {
	trimmed := strings.TrimSpace(rawSlug)
	if trimmed == "" {
		return "", fmt.Errorf("slug is required")
	}

	if trimmed == "/" {
		if strings.TrimSpace(parentPageID) != "" {
			return "", fmt.Errorf("slug '/' is only valid for root pages")
		}
		return "/", nil
	}

	normalized := strings.Trim(trimmed, "/")
	if normalized == "" {
		return "", fmt.Errorf("slug is required")
	}
	if strings.Contains(normalized, "/") {
		return "", fmt.Errorf("slug must be a single path segment (got %q)", rawSlug)
	}

	return normalized, nil
}

func buildPortalSnippets(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	portalID string,
	portalName string,
) ([]declresources.PortalSnippetResource, error) {
	snippets, err := client.ListPortalSnippets(ctx, portalID)
	if err != nil {
		return nil, err
	}
	if len(snippets) == 0 {
		return nil, nil
	}

	results := make([]declresources.PortalSnippetResource, 0, len(snippets))
	for _, snippet := range snippets {
		full, err := client.GetPortalSnippet(ctx, portalID, snippet.ID)
		if err != nil {
			logWarn(logger, "failed to fetch portal snippet", portalID, portalName, err)
			continue
		}
		if strings.TrimSpace(full.Content) == "" {
			logWarn(logger, "portal snippet missing content", portalID, portalName, nil)
			continue
		}
		results = append(results, mapPortalSnippetToResource(full))
	}

	return results, nil
}

func mapPortalSnippetToResource(snippet *declstate.PortalSnippet) declresources.PortalSnippetResource {
	res := declresources.PortalSnippetResource{
		Ref:     snippet.ID,
		Name:    snippet.Name,
		Content: snippet.Content,
	}

	contentMetadata := contentFrontmatterFields(snippet.Content, frontmatter.PortalSnippetFields)

	if strings.TrimSpace(snippet.Title) != "" && !contentMetadataHasField(contentMetadata, frontmatter.FieldTitle) {
		title := snippet.Title
		res.Title = &title
	}
	if strings.TrimSpace(snippet.Description) != "" &&
		!contentMetadataHasField(contentMetadata, frontmatter.FieldDescription) {
		desc := snippet.Description
		res.Description = &desc
	}
	if strings.TrimSpace(snippet.Visibility) != "" {
		visibility := kkComps.SnippetVisibilityStatus(snippet.Visibility)
		res.Visibility = &visibility
	}
	if strings.TrimSpace(snippet.Status) != "" {
		status := kkComps.PublishedStatus(snippet.Status)
		res.Status = &status
	}

	return res
}

func buildPortalTeams(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	portalID string,
	portalName string,
) ([]declresources.PortalTeamResource, error) {
	teams, err := client.ListPortalTeams(ctx, portalID)
	if err != nil {
		return nil, err
	}
	if len(teams) == 0 {
		return nil, nil
	}

	results := make([]declresources.PortalTeamResource, 0, len(teams))
	for _, team := range teams {
		teamRes := declresources.PortalTeamResource{
			PortalCreateTeamRequest: kkComps.PortalCreateTeamRequest{
				Name: team.Name,
			},
			Ref: team.ID,
		}

		if strings.TrimSpace(team.Description) != "" {
			desc := team.Description
			teamRes.Description = &desc
		}
		teamRes.CanOwnApplications = team.CanOwnApplications

		roles, err := client.ListPortalTeamRoles(ctx, portalID, team.ID)
		if err != nil {
			logWarn(logger, "failed to load portal team roles", portalID, portalName, err)
			results = append(results, teamRes)
			continue
		}

		if len(roles) > 0 {
			teamRes.Roles = make([]declresources.PortalTeamRoleResource, 0, len(roles))
			for _, role := range roles {
				teamRes.Roles = append(teamRes.Roles, declresources.PortalTeamRoleResource{
					Ref:            role.ID,
					RoleName:       role.RoleName,
					EntityID:       role.EntityID,
					EntityTypeName: role.EntityTypeName,
					EntityRegion:   role.EntityRegion,
				})
			}
		}

		results = append(results, teamRes)
	}

	return results, nil
}

func populateOrganizationTeamChildren(
	ctx context.Context,
	client *declstate.Client,
	teams []declresources.OrganizationTeamResource,
	pageSize int64,
) error {
	for i := range teams {
		team := &teams[i]
		roles, err := client.ListOrganizationTeamRolesWithPageSize(ctx, team.Ref, pageSize)
		if err != nil {
			return fmt.Errorf("failed to load organization team roles for %s: %w", team.Ref, err)
		}
		if len(roles) == 0 {
			continue
		}
		team.Roles = make([]declresources.OrganizationTeamRoleResource, 0, len(roles))
		for _, role := range roles {
			team.Roles = append(team.Roles, declresources.OrganizationTeamRoleResource{
				Ref:            role.ID,
				RoleName:       role.RoleName,
				EntityID:       role.EntityID,
				EntityTypeName: role.EntityTypeName,
				EntityRegion:   role.EntityRegion,
			})
		}
	}
	return nil
}

func collectOrganizationUsersFromTeamMemberships(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	teams []declresources.OrganizationTeamResource,
) ([]declresources.OrganizationUserResource, error) {
	usersByRef := make(map[string]*declresources.OrganizationUserResource)

	for _, team := range teams {
		memberships, err := client.ListOrganizationTeamUsers(ctx, team.Ref)
		if err != nil {
			logWarn(logger, "failed to load organization team users", team.Ref, team.Name, err)
			continue
		}

		for _, membership := range memberships {
			userRef := membership.UserEmail
			if userRef == "" {
				userRef = membership.UserID
			}
			if userRef == "" {
				continue
			}

			user := usersByRef[userRef]
			if user == nil {
				user = &declresources.OrganizationUserResource{Ref: buildChildRef("user", userRef)}
				if membership.UserEmail != "" {
					user.Email = membership.UserEmail
				} else {
					user.ID = membership.UserID
				}
				user.SetKonnectID(membership.UserID)
				usersByRef[userRef] = user
			}
			user.Teams = append(user.Teams, declresources.OrganizationUserTeamMembershipResource{
				Ref:  buildChildRef("user-team", user.Ref, team.Ref),
				Team: team.Ref,
			})
		}
	}

	users := make([]declresources.OrganizationUserResource, 0, len(usersByRef))
	for _, user := range usersByRef {
		slices.SortFunc(
			user.Teams,
			func(a, b declresources.OrganizationUserTeamMembershipResource) int {
				return cmp.Compare(a.Ref, b.Ref)
			},
		)
		userID := user.GetKonnectID()
		if userID != "" {
			roles, err := client.ListOrganizationUserRoles(ctx, userID)
			if err != nil {
				return nil, fmt.Errorf(
					"failed to load organization user roles for %s: %w",
					userID,
					err,
				)
			}
			for _, role := range roles {
				user.Roles = append(user.Roles, declresources.OrganizationUserRoleResource{
					Ref:            role.ID,
					RoleName:       role.RoleName,
					EntityID:       role.EntityID,
					EntityTypeName: role.EntityTypeName,
					EntityRegion:   role.EntityRegion,
				})
			}
			slices.SortFunc(user.Roles, func(a, b declresources.OrganizationUserRoleResource) int {
				return cmp.Compare(a.Ref, b.Ref)
			})
		}
		users = append(users, *user)
	}
	slices.SortFunc(users, func(a, b declresources.OrganizationUserResource) int {
		return cmp.Compare(a.Ref, b.Ref)
	})

	return users, nil
}

func collectOrganizationSystemAccountsFromTeamMemberships(
	ctx context.Context,
	client *declstate.Client,
	teams []declresources.OrganizationTeamResource,
	pageSize int64,
) ([]declresources.OrganizationSystemAccountResource, error) {
	if client == nil || len(teams) == 0 {
		return nil, nil
	}

	teamsByID := make(map[string]struct{}, len(teams))
	for _, team := range teams {
		if team.Ref != "" {
			teamsByID[team.Ref] = struct{}{}
		}
	}
	if len(teamsByID) == 0 {
		return nil, nil
	}

	accounts, err := client.ListOrganizationSystemAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load organization system accounts: %w", err)
	}

	results := make([]declresources.OrganizationSystemAccountResource, 0, len(accounts))
	for _, account := range accounts {
		memberships, err := client.ListOrganizationSystemAccountTeams(ctx, account.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to load organization system account teams for %s: %w", account.ID, err)
		}

		accountRef := strings.TrimSpace(account.Name)
		if err := declresources.ValidateRef(accountRef); err != nil {
			if account.ID != "" {
				accountRef = buildChildRef("system-account", account.ID)
			} else {
				accountRef = buildChildRef("system-account", account.Name)
			}
		}

		accountTeams := make([]declresources.OrganizationSystemAccountTeamMembershipResource, 0, len(memberships))
		for _, membership := range memberships {
			if _, ok := teamsByID[membership.TeamID]; !ok {
				continue
			}
			accountTeams = append(accountTeams, declresources.OrganizationSystemAccountTeamMembershipResource{
				Ref:           buildChildRef("system-account-team", accountRef, membership.TeamID),
				SystemAccount: accountRef,
				Team:          membership.TeamID,
			})
		}
		if len(accountTeams) == 0 {
			continue
		}

		accountRes := declresources.OrganizationSystemAccountResource{
			Ref:   accountRef,
			Name:  account.Name,
			Teams: accountTeams,
		}
		accountRes.SetKonnectID(account.ID)

		roles, err := client.ListOrganizationSystemAccountRolesWithPageSize(ctx, account.ID, pageSize)
		if err != nil {
			return nil, fmt.Errorf("failed to load organization system account roles for %s: %w", account.ID, err)
		}
		if len(roles) > 0 {
			accountRes.Roles = make([]declresources.OrganizationSystemAccountRoleResource, 0, len(roles))
			for _, role := range roles {
				accountRes.Roles = append(accountRes.Roles, declresources.OrganizationSystemAccountRoleResource{
					Ref:            role.ID,
					RoleName:       role.RoleName,
					EntityID:       role.EntityID,
					EntityTypeName: role.EntityTypeName,
					EntityRegion:   role.EntityRegion,
				})
			}
		}

		slices.SortFunc(accountRes.Teams, func(a, b declresources.OrganizationSystemAccountTeamMembershipResource) int {
			return cmp.Compare(a.Ref, b.Ref)
		})
		slices.SortFunc(accountRes.Roles, func(a, b declresources.OrganizationSystemAccountRoleResource) int {
			return cmp.Compare(a.Ref, b.Ref)
		})
		results = append(results, accountRes)
	}

	slices.SortFunc(results, func(a, b declresources.OrganizationSystemAccountResource) int {
		return cmp.Compare(a.Ref, b.Ref)
	})

	return results, nil
}

func buildPortalAuthSettings(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (*declresources.PortalAuthSettingsResource, error) {
	settings, err := client.GetPortalAuthSettings(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	ref := buildChildRef("portal-auth-settings", portalID)
	resource := declresources.PortalAuthSettingsResource{
		Ref: ref,
		PortalAuthenticationSettingsUpdateRequest: kkComps.PortalAuthenticationSettingsUpdateRequest{
			BasicAuthEnabled:      new(settings.BasicAuthEnabled),
			KonnectMappingEnabled: new(settings.KonnectMappingEnabled),
			IdpMappingEnabled:     settings.IdpMappingEnabled,
		},
	}

	return &resource, nil
}

func buildPortalIPAllowList(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (*declresources.PortalIPAllowListResource, error) {
	entries, err := client.ListPortalIPAllowLists(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{})
	allowedIPs := make([]string, 0)
	for _, entry := range entries {
		for _, value := range entry.AllowedIPs {
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				continue
			}
			if _, exists := seen[trimmed]; exists {
				continue
			}
			seen[trimmed] = struct{}{}
			allowedIPs = append(allowedIPs, trimmed)
		}
	}
	if len(allowedIPs) == 0 {
		return nil, nil
	}

	slices.Sort(allowedIPs)
	return &declresources.PortalIPAllowListResource{
		Ref:        buildChildRef("portal-ip-allow-list", portalID, strings.Join(allowedIPs, ",")),
		AllowedIPs: allowedIPs,
	}, nil
}

func buildPortalAuditLogWebhook(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (*declresources.PortalAuditLogWebhookResource, error) {
	webhook, err := client.GetPortalAuditLogWebhook(ctx, portalID)
	if err != nil {
		return nil, err
	}
	if webhook == nil {
		return nil, nil
	}
	if !portalAuditLogWebhookConfigured(webhook) {
		return nil, nil
	}

	resource := &declresources.PortalAuditLogWebhookResource{
		Ref:     buildChildRef("portal-audit-log-webhook", portalID),
		Enabled: webhook.GetEnabled(),
	}
	if destID := webhook.GetAuditLogDestinationID(); destID != nil {
		resource.AuditLogDestinationID = *destID
	}
	return resource, nil
}

func portalAuditLogWebhookConfigured(webhook *kkComps.PortalAuditLogWebhook) bool {
	if webhook == nil {
		return false
	}
	if webhook.Enabled != nil && *webhook.Enabled {
		return true
	}
	destinationID := webhook.GetAuditLogDestinationID()
	return destinationID != nil && strings.TrimSpace(*destinationID) != ""
}

func buildPortalIntegration(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (*declresources.PortalIntegrationResource, error) {
	integration, err := client.GetPortalIntegrations(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if integration == nil || (integration.GoogleTagManager == nil && integration.GoogleAnalytics4 == nil) {
		return nil, nil
	}

	return &declresources.PortalIntegrationResource{
		Ref:                buildChildRef("portal-integration", portalID),
		PortalIntegrations: *integration,
	}, nil
}

func portalIdentityProviderClaimMappings(
	mapping *kkComps.OIDCIdentityProviderClaimMappings,
) *kkComps.UpdateOIDCIdentityProviderClaimMappings {
	if mapping == nil {
		return nil
	}
	return &kkComps.UpdateOIDCIdentityProviderClaimMappings{
		Name:   mapping.Name,
		Email:  mapping.Email,
		Groups: mapping.Groups,
	}
}

func buildPortalIdentityProviders(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) ([]declresources.PortalIdentityProviderResource, error) {
	providers, err := client.ListPortalIdentityProviders(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	results := make([]declresources.PortalIdentityProviderResource, 0, len(providers))
	for _, provider := range providers {
		providerRes := declresources.PortalIdentityProviderResource{
			Ref:  buildChildRef("portal-identity-provider", provider.ID),
			Type: provider.Type.ToPointer(),
			PortalUpdateIdentityProvider: kkComps.PortalUpdateIdentityProvider{
				Enabled: provider.Enabled,
			},
		}

		if provider.Config != nil {
			switch provider.Config.Type {
			case kkComps.PortalIdentityProviderConfigTypePortalOIDCIdentityProviderConfig:
				if provider.Config.PortalOIDCIdentityProviderConfig != nil {
					config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateOIDCIdentityProviderConfig(
						kkComps.UpdateOIDCIdentityProviderConfig{
							IssuerURL: new(provider.Config.PortalOIDCIdentityProviderConfig.IssuerURL),
							ClientID:  new(provider.Config.PortalOIDCIdentityProviderConfig.ClientID),
							Scopes:    provider.Config.PortalOIDCIdentityProviderConfig.Scopes,
							ClaimMappings: portalIdentityProviderClaimMappings(
								provider.Config.PortalOIDCIdentityProviderConfig.ClaimMappings,
							),
						},
					)
					if logout := provider.Config.PortalOIDCIdentityProviderConfig.BackchannelLogout; logout != nil &&
						logout.Enabled != nil {
						config.UpdateOIDCIdentityProviderConfig.BackchannelLogout = &kkComps.UpdateOIDCIdentityProviderBackChannelLogout{
							Enabled: logout.Enabled,
						}
					}
					providerRes.Config = &config
				}
			case kkComps.PortalIdentityProviderConfigTypePortalSAMLIdentityProviderConfig:
				if provider.Config.PortalSAMLIdentityProviderConfig != nil {
					config := kkComps.CreatePortalUpdateIdentityProviderConfigUpdateSAMLIdentityProviderConfig(
						kkComps.UpdateSAMLIdentityProviderConfig{
							IdpMetadataURL: provider.Config.PortalSAMLIdentityProviderConfig.IdpMetadataURL,
							IdpMetadataXML: provider.Config.PortalSAMLIdentityProviderConfig.IdpMetadataXML,
						},
					)
					providerRes.Config = &config
				}
			}
		}

		results = append(results, providerRes)
	}

	return results, nil
}

func buildPortalCustomization(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (*declresources.PortalCustomizationResource, error) {
	customization, err := client.GetPortalCustomization(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if customization == nil {
		return nil, nil
	}

	ref := buildChildRef("portal-customization", portalID)
	resource := declresources.PortalCustomizationResource{
		PortalCustomization: *customization,
		Ref:                 ref,
	}

	return &resource, nil
}

func buildPortalCustomDomain(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	portalID string,
	portalName string,
) (*declresources.PortalCustomDomainResource, error) {
	domain, err := client.GetPortalCustomDomain(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if domain == nil {
		return nil, nil
	}

	method := strings.ToLower(strings.TrimSpace(domain.DomainVerificationMethod))
	switch method {
	case "http":
		ssl := kkComps.CreateCreatePortalCustomDomainSSLHTTP(kkComps.HTTP{})
		resource := declresources.PortalCustomDomainResource{
			CreatePortalCustomDomainRequest: kkComps.CreatePortalCustomDomainRequest{
				Hostname: domain.Hostname,
				Enabled:  domain.Enabled,
				Ssl:      ssl,
			},
			Ref: buildChildRef("portal-custom-domain", portalID),
		}
		return &resource, nil
	case "custom_certificate":
		logWarn(logger, "portal custom domain uses custom_certificate; skipping (certificate data not available)",
			portalID, portalName, nil)
		return nil, nil
	default:
		if method == "" {
			return nil, nil
		}
		logWarn(
			logger,
			"portal custom domain uses unsupported verification method; skipping",
			portalID,
			portalName,
			nil,
		)
		return nil, nil
	}
}

func buildPortalEmailConfig(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (*declresources.PortalEmailConfigResource, error) {
	cfg, err := client.GetPortalEmailConfig(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if cfg == nil {
		return nil, nil
	}
	if cfg.DomainName == nil && cfg.FromName == nil && cfg.FromEmail == nil && cfg.ReplyToEmail == nil {
		return nil, nil
	}

	ref := cfg.ID
	if strings.TrimSpace(ref) == "" {
		ref = buildChildRef("portal-email-config", portalID)
	}

	resource := declresources.PortalEmailConfigResource{
		Ref: ref,
		PostPortalEmailConfig: kkComps.PostPortalEmailConfig{
			DomainName:   cfg.DomainName,
			FromName:     cfg.FromName,
			FromEmail:    cfg.FromEmail,
			ReplyToEmail: cfg.ReplyToEmail,
		},
	}

	return &resource, nil
}

func buildPortalEmailTemplates(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) (map[string]declresources.PortalEmailTemplateResource, error) {
	templates, err := client.ListPortalCustomEmailTemplates(ctx, portalID)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if len(templates) == 0 {
		return nil, nil
	}

	result := make(map[string]declresources.PortalEmailTemplateResource, len(templates))
	for _, tpl := range templates {
		name := strings.TrimSpace(tpl.Name)
		if name == "" {
			continue
		}
		resource := declresources.PortalEmailTemplateResource{
			Ref:     buildChildRef("portal-email-template", portalID, name),
			Name:    kkComps.EmailTemplateName(name),
			Enabled: new(tpl.Enabled),
		}

		if tpl.Content != nil {
			resource.Content = &declresources.PortalEmailTemplateContent{
				Subject:     tpl.Content.Subject,
				Title:       tpl.Content.Title,
				Body:        tpl.Content.Body,
				ButtonLabel: tpl.Content.ButtonLabel,
			}
		}

		result[name] = resource
	}

	return result, nil
}

func buildPortalAssets(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	portalID string,
	portalName string,
) *declresources.PortalAssetsResource {
	var assets declresources.PortalAssetsResource
	var hasAny bool

	logo, err := client.GetPortalAssetLogo(ctx, portalID)
	if err != nil {
		if !isNotFound(err) {
			logWarn(logger, "failed to fetch portal logo", portalID, portalName, err)
		}
	} else if strings.TrimSpace(logo) != "" {
		assets.Logo = &logo
		hasAny = true
	}

	favicon, err := client.GetPortalAssetFavicon(ctx, portalID)
	if err != nil {
		if !isNotFound(err) {
			logWarn(logger, "failed to fetch portal favicon", portalID, portalName, err)
		}
	} else if strings.TrimSpace(favicon) != "" {
		assets.Favicon = &favicon
		hasAny = true
	}

	if !hasAny {
		return nil
	}

	return &assets
}

func buildAPIVersions(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	apiID string,
	apiName string,
) ([]declresources.APIVersionResource, error) {
	versions, err := client.ListAPIVersions(ctx, apiID)
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, nil
	}

	results := make([]declresources.APIVersionResource, 0, len(versions))
	for _, version := range versions {
		full, err := client.FetchAPIVersion(ctx, apiID, version.ID)
		if err != nil {
			logWarn(logger, "failed to fetch API version", apiID, apiName, err)
			continue
		}
		if full == nil || strings.TrimSpace(full.Spec) == "" {
			logWarn(logger, "API version missing spec content", apiID, apiName, nil)
			continue
		}

		ver := full.Version
		res := declresources.APIVersionResource{
			CreateAPIVersionRequest: kkComps.CreateAPIVersionRequest{
				Version: &ver,
				Spec: kkComps.CreateAPIVersionRequestSpec{
					Content: stringPointer(full.Spec),
				},
			},
			Ref: full.ID,
		}

		results = append(results, res)
	}

	return results, nil
}

func buildAPIPublications(
	ctx context.Context,
	client *declstate.Client,
	apiID string,
) ([]declresources.APIPublicationResource, error) {
	publications, err := client.ListAPIPublications(ctx, apiID)
	if err != nil {
		return nil, err
	}
	if len(publications) == 0 {
		return nil, nil
	}

	results := make([]declresources.APIPublicationResource, 0, len(publications))
	for _, publication := range publications {
		ref, err := resolveAPIPublicationRef(apiID, publication.PortalID, publication.ID)
		if err != nil {
			return nil, err
		}

		res := declresources.APIPublicationResource{
			APIPublication: kkComps.APIPublication{
				AuthStrategyIds:          publication.AuthStrategyIDs,
				AutoApproveRegistrations: new(publication.AutoApproveRegistrations),
			},
			Ref:      ref,
			PortalID: strings.TrimSpace(publication.PortalID),
		}

		if strings.TrimSpace(publication.Visibility) != "" {
			vis := kkComps.APIPublicationVisibility(publication.Visibility)
			res.Visibility = &vis
		}

		results = append(results, res)
	}

	return results, nil
}

func resolveAPIPublicationRef(apiID, portalID, publicationID string) (string, error) {
	ref := strings.TrimSpace(publicationID)
	if ref != "" {
		return ref, nil
	}

	portalID = strings.TrimSpace(portalID)
	if portalID == "" {
		return "", fmt.Errorf("api publication missing portal_id")
	}

	return buildChildRef("api-publication", apiID, portalID), nil
}

func buildAPIImplementations(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	apiID string,
	apiName string,
) ([]declresources.APIImplementationResource, error) {
	implementations, err := client.ListAPIImplementations(ctx, apiID)
	if err != nil {
		return nil, err
	}
	if len(implementations) == 0 {
		return nil, nil
	}

	results := make([]declresources.APIImplementationResource, 0, len(implementations))
	for _, impl := range implementations {
		res, ok := apiImplementationResourceFromState(impl)
		if !ok {
			logWarn(logger, "API implementation missing implementation reference; skipping", apiID, apiName, nil)
			continue
		}
		results = append(results, res)
	}

	return results, nil
}

func apiImplementationResourceFromState(
	impl declstate.APIImplementation,
) (declresources.APIImplementationResource, bool) {
	var implementation kkComps.APIImplementation
	switch {
	case impl.Service != nil && strings.TrimSpace(impl.Service.ID) != "" &&
		strings.TrimSpace(impl.Service.ControlPlaneID) != "":
		service := kkComps.APIImplementationService{
			ID:             impl.Service.ID,
			ControlPlaneID: impl.Service.ControlPlaneID,
		}
		implementation = kkComps.CreateAPIImplementationServiceReference(
			kkComps.ServiceReference{Service: &service},
		)
	case impl.ControlPlane != nil && strings.TrimSpace(impl.ControlPlane.ID) != "":
		implementation = kkComps.CreateAPIImplementationControlPlaneReference(kkComps.ControlPlaneReference{
			ControlPlane: &kkComps.APIImplementationControlPlaneInput{ID: impl.ControlPlane.ID},
		})
	default:
		return declresources.APIImplementationResource{}, false
	}
	return declresources.APIImplementationResource{
		Ref:               impl.ID,
		APIImplementation: implementation,
	}, true
}

func buildAPIDocuments(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	apiID string,
	apiName string,
) ([]declresources.APIDocumentResource, error) {
	documents, err := client.ListAPIDocuments(ctx, apiID)
	if err != nil {
		return nil, err
	}
	if len(documents) == 0 {
		return nil, nil
	}

	docByID := make(map[string]*declresources.APIDocumentResource, len(documents))
	parentByID := make(map[string]string, len(documents))
	order := make([]string, 0, len(documents))

	for _, doc := range documents {
		parentByID[doc.ID] = doc.ParentDocumentID
		full, err := client.GetAPIDocument(ctx, apiID, doc.ID)
		if err != nil {
			logWarn(logger, "failed to fetch API document", apiID, apiName, err)
			continue
		}
		if full == nil || strings.TrimSpace(full.Content) == "" {
			logWarn(logger, "API document missing content", apiID, apiName, nil)
			continue
		}
		mapped := mapAPIDocumentToResource(full)
		docByID[doc.ID] = &mapped
		order = append(order, doc.ID)
	}

	if len(docByID) == 0 {
		return nil, nil
	}

	childrenByParent := make(map[string][]string)
	roots := make([]string, 0, len(docByID))

	for _, id := range order {
		if docByID[id] == nil {
			continue
		}
		parentID := parentByID[id]
		if parentID != "" && docByID[parentID] != nil {
			childrenByParent[parentID] = append(childrenByParent[parentID], id)
			continue
		}
		roots = append(roots, id)
	}

	var build func(string) declresources.APIDocumentResource
	build = func(id string) declresources.APIDocumentResource {
		doc := *docByID[id]
		childIDs := childrenByParent[id]
		if len(childIDs) > 0 {
			doc.Children = make([]declresources.APIDocumentResource, 0, len(childIDs))
			for _, childID := range childIDs {
				doc.Children = append(doc.Children, build(childID))
			}
		}
		return doc
	}

	result := make([]declresources.APIDocumentResource, 0, len(roots))
	for _, id := range roots {
		result = append(result, build(id))
	}

	return result, nil
}

func mapAPIDocumentToResource(doc *declstate.APIDocument) declresources.APIDocumentResource {
	res := declresources.APIDocumentResource{
		CreateAPIDocumentRequest: kkComps.CreateAPIDocumentRequest{
			Content: doc.Content,
		},
		Ref: doc.ID,
	}

	contentMetadata := contentFrontmatterFields(doc.Content, frontmatter.APIDocumentFields)

	if strings.TrimSpace(doc.Title) != "" && !contentMetadataHasField(contentMetadata, frontmatter.FieldTitle) {
		title := doc.Title
		res.Title = &title
	}
	if strings.TrimSpace(doc.Slug) != "" && !contentMetadataHasField(contentMetadata, frontmatter.FieldSlug) {
		slug := doc.Slug
		res.Slug = &slug
	}
	if strings.TrimSpace(doc.Status) != "" && !contentMetadataHasField(contentMetadata, frontmatter.FieldStatus) {
		status := kkComps.APIDocumentStatus(doc.Status)
		res.Status = &status
	}

	return res
}

func contentFrontmatterFields(content string, recognized []string) map[string]string {
	metadata, err := frontmatter.Parse(content, recognized)
	if err != nil {
		return nil
	}
	return metadata
}

func contentMetadataHasField(metadata map[string]string, field string) bool {
	_, ok := metadata[field]
	return ok
}

func buildGatewayServices(
	ctx context.Context,
	client *declstate.Client,
	controlPlaneID string,
	workspace string,
) ([]declresources.GatewayServiceResource, error) {
	services, err := client.ListGatewayServices(ctx, controlPlaneID, workspace)
	if err != nil {
		return nil, err
	}
	if len(services) == 0 {
		return nil, nil
	}

	exportedWorkspace := workspace
	if exportedWorkspace == "default" {
		exportedWorkspace = ""
	}
	results := make([]declresources.GatewayServiceResource, 0, len(services))
	for _, svc := range services {
		ref := strings.TrimSpace(svc.ID)
		if ref == "" {
			name := ""
			if svc.Service.Name != nil {
				name = strings.TrimSpace(*svc.Service.Name)
			}
			if name == "" {
				return nil, fmt.Errorf("gateway service missing id and name for control plane %s", controlPlaneID)
			}
			ref = buildChildRef("gateway-service", controlPlaneID, name)
			res := declresources.GatewayServiceResource{
				Ref:       ref,
				Workspace: exportedWorkspace,
				External: &declresources.ExternalBlock{
					Selector: &declresources.ExternalSelector{
						MatchFields: map[string]string{"name": name},
					},
				},
			}
			results = append(results, res)
			continue
		}

		res := declresources.GatewayServiceResource{
			Ref:       ref,
			Workspace: exportedWorkspace,
			External: &declresources.ExternalBlock{
				ID: ref,
			},
		}
		results = append(results, res)
	}

	return results, nil
}

func buildDataPlaneCertificates(
	ctx context.Context,
	client *declstate.Client,
	controlPlaneID string,
) ([]declresources.ControlPlaneDataPlaneCertificateResource, error) {
	certs, err := client.ListControlPlaneDataPlaneCertificates(ctx, controlPlaneID)
	if err != nil {
		return nil, err
	}
	if len(certs) == 0 {
		return nil, nil
	}

	results := make([]declresources.ControlPlaneDataPlaneCertificateResource, 0, len(certs))
	for _, cert := range certs {
		certValue := ""
		if cert.Cert != nil {
			certValue = *cert.Cert
		}
		if certValue == "" {
			continue
		}

		ref := strings.TrimSpace(declresources.ShortControlPlaneDataPlaneCertificateIdentity(certValue))
		if cert.ID != nil && strings.TrimSpace(*cert.ID) != "" {
			ref = strings.TrimSpace(*cert.ID)
		}

		results = append(results, declresources.ControlPlaneDataPlaneCertificateResource{
			Ref:  ref,
			Cert: certValue,
		})
	}

	return results, nil
}

func buildEventGatewayBackendClusters(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
) ([]declresources.EventGatewayBackendClusterResource, error) {
	clusters, err := client.ListEventGatewayBackendClusters(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(clusters) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayBackendClusterResource, 0, len(clusters))
	for _, cluster := range clusters {
		auth, err := convertBackendClusterAuthentication(cluster.Authentication)
		if err != nil {
			logWarn(logger, "failed to map backend cluster authentication", gatewayID, gatewayName, err)
			continue
		}

		res := declresources.EventGatewayBackendClusterResource{
			CreateBackendClusterRequest: kkComps.CreateBackendClusterRequest{
				Name:                                     cluster.Name,
				Description:                              cluster.Description,
				Authentication:                           auth,
				InsecureAllowAnonymousVirtualClusterAuth: cluster.InsecureAllowAnonymousVirtualClusterAuth,
				BootstrapServers:                         cluster.BootstrapServers,
				TLS:                                      cluster.TLS,
				MetadataUpdateIntervalSeconds:            cluster.MetadataUpdateIntervalSeconds,
				Labels:                                   cluster.Labels,
			},
			Ref: cluster.ID,
		}

		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewayVirtualClusters(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
) ([]declresources.EventGatewayVirtualClusterResource, error) {
	clusters, err := client.ListEventGatewayVirtualClusters(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(clusters) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayVirtualClusterResource, 0, len(clusters))
	for _, cluster := range clusters {
		auth, err := convertVirtualClusterAuthentication(cluster.Authentication)
		if err != nil {
			logWarn(logger, "failed to map virtual cluster authentication", gatewayID, gatewayName, err)
			continue
		}

		destination := convertBackendClusterDestination(cluster.Destination)
		res := declresources.EventGatewayVirtualClusterResource{
			CreateVirtualClusterRequest: kkComps.CreateVirtualClusterRequest{
				Name:           cluster.Name,
				Description:    cluster.Description,
				Destination:    destination,
				Authentication: auth,
				Namespace:      cluster.Namespace,
				TopicAliases:   cluster.TopicAliases,
				ACLMode:        cluster.ACLMode,
				DNSLabel:       cluster.DNSLabel,
				Labels:         cluster.Labels,
			},
			Ref: cluster.ID,
		}

		// Fetch cluster policies for this virtual cluster
		if policies, err := buildEventGatewayClusterPolicies(ctx, logger, client, gatewayID, cluster.ID); err != nil {
			logWarn(logger, "failed to load cluster policies", cluster.ID, cluster.Name, err)
		} else if len(policies) > 0 {
			res.ClusterPolicies = policies
		}

		// Fetch produce policies for this virtual cluster
		if policies, err := buildEventGatewayProducePolicies(ctx, logger, client, gatewayID, cluster.ID); err != nil {
			logWarn(logger, "failed to load produce policies", cluster.ID, cluster.Name, err)
		} else if len(policies) > 0 {
			res.ProducePolicies = policies
		}

		// Fetch consume policies for this virtual cluster
		if consumePolicies, err := buildEventGatewayConsumePolicies(
			ctx, logger, client, gatewayID, cluster.ID,
		); err != nil {
			logWarn(logger, "failed to load consume policies", cluster.ID, cluster.Name, err)
		} else if len(consumePolicies) > 0 {
			res.ConsumePolicies = consumePolicies
		}

		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewayListeners(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
) ([]declresources.EventGatewayListenerResource, error) {
	listeners, err := client.ListEventGatewayListeners(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	if len(listeners) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayListenerResource, 0, len(listeners))
	for _, listener := range listeners {
		res := declresources.EventGatewayListenerResource{
			CreateEventGatewayListenerRequest: kkComps.CreateEventGatewayListenerRequest{
				Name:        listener.Name,
				Description: listener.Description,
				Addresses:   listener.Addresses,
				Ports:       listener.Ports,
				Labels:      listener.Labels,
			},
			Ref: listener.ID,
		}

		// Fetch listener policies for this listener
		if policies, err := buildEventGatewayListenerPolicies(ctx, logger, client, gatewayID, listener.ID); err != nil {
			logWarn(logger, "failed to load listener policies", listener.ID, listener.Name, err)
		} else if len(policies) > 0 {
			res.Policies = policies
		}

		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewayListenerPolicies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	listenerID string,
) ([]declresources.EventGatewayListenerPolicyResource, error) {
	policies, err := client.ListEventGatewayListenerPolicies(ctx, gatewayID, listenerID)
	if err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayListenerPolicyResource, 0, len(policies))
	for _, policy := range policies {
		res, err := convertListenerPolicyToResource(policy.EventGatewayListenerPolicy, policy.RawConfig)
		if err != nil {
			logWarn(logger, "failed to convert listener policy", policy.ID, "", err)
			continue
		}
		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewayClusterPolicies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	virtualClusterID string,
) ([]declresources.EventGatewayClusterPolicyResource, error) {
	policies, err := client.ListEventGatewayClusterPolicies(ctx, gatewayID, virtualClusterID)
	if err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayClusterPolicyResource, 0, len(policies))
	for _, policy := range policies {
		res, err := convertClusterPolicyToResource(policy.EventGatewayPolicy, policy.RawConfig)
		if err != nil {
			logWarn(logger, "failed to convert cluster policy", policy.ID, "", err)
			continue
		}
		results = append(results, res)
	}

	return results, nil
}

func buildEventGatewayProducePolicies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	virtualClusterID string,
) ([]declresources.EventGatewayProducePolicyResource, error) {
	policies, err := client.ListEventGatewayVirtualClusterProducePolicies(ctx, gatewayID, virtualClusterID)
	if err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, nil
	}

	results := make([]declresources.EventGatewayProducePolicyResource, 0, len(policies))
	for _, policy := range policies {
		res, err := convertProducePolicyToResource(policy.EventGatewayPolicy, policy.RawConfig)
		if err != nil {
			logWarn(logger, "failed to convert produce policy", policy.ID, "", err)
			continue
		}
		results = append(results, res)
	}

	return results, nil
}

// convertListenerPolicyToResource converts an EventGatewayListenerPolicy (response type)
// to an EventGatewayListenerPolicyResource (which embeds the Create union type).
// The response type has Type, Name, Description, Enabled, Labels, Config fields.
// We use rawConfig from the raw API response because the SDK's EventGatewayListenerPolicyConfig
// is an empty struct that doesn't capture the actual config data.
func convertListenerPolicyToResource(
	policy kkComps.EventGatewayListenerPolicy,
	rawConfig map[string]any,
) (declresources.EventGatewayListenerPolicyResource, error) {
	if rawConfig == nil {
		return declresources.EventGatewayListenerPolicyResource{},
			fmt.Errorf("listener policy %q has no parsed config", policy.ID)
	}
	// For tls_server policies, the API omits config.certificates[i].key (sensitive field).
	// TLSCertificate.UnmarshalJSON requires the key field, so we default it to "" if absent.
	if policy.Type == "tls_server" {
		if certs, ok := rawConfig["certificates"].([]any); ok {
			for _, c := range certs {
				if certMap, ok := c.(map[string]any); ok {
					if _, hasKey := certMap["key"]; !hasKey {
						certMap["key"] = ""
					}
				}
			}
		}
	}

	// Build a map with policy fields plus the raw config
	policyMap := map[string]any{
		"type":       policy.Type,
		"id":         policy.ID,
		"created_at": policy.CreatedAt,
		"updated_at": policy.UpdatedAt,
		"config":     rawConfig,
	}
	if policy.Name != nil {
		policyMap["name"] = *policy.Name
	}
	if policy.Description != nil {
		policyMap["description"] = *policy.Description
	}
	if policy.Enabled != nil {
		policyMap["enabled"] = *policy.Enabled
	}
	if policy.Labels != nil {
		policyMap["labels"] = policy.Labels
	}
	if policy.ParentPolicyID != nil {
		policyMap["parent_policy_id"] = *policy.ParentPolicyID
	}

	// Marshal the combined map and unmarshal into the Create type
	data, err := json.Marshal(policyMap)
	if err != nil {
		return declresources.EventGatewayListenerPolicyResource{}, fmt.Errorf("failed to marshal policy: %w", err)
	}

	var createPolicy kkComps.EventGatewayListenerPolicyCreate
	if err := json.Unmarshal(data, &createPolicy); err != nil {
		return declresources.EventGatewayListenerPolicyResource{}, fmt.Errorf("failed to unmarshal policy: %w", err)
	}

	return declresources.EventGatewayListenerPolicyResource{
		EventGatewayListenerPolicyCreate: createPolicy,
		Ref:                              policy.ID,
	}, nil
}

// convertClusterPolicyToResource converts an EventGatewayPolicy (response type)
// to an EventGatewayClusterPolicyResource (which embeds the Modify union type).
// The response type has Type, Name, Description, Enabled, Labels, Config fields.
// We use rawConfig from the raw API response because the SDK's EventGatewayPolicyConfig
// is an empty struct that doesn't capture the actual config data.
func convertClusterPolicyToResource(
	policy kkComps.EventGatewayPolicy,
	rawConfig map[string]any,
) (declresources.EventGatewayClusterPolicyResource, error) {
	if rawConfig == nil {
		return declresources.EventGatewayClusterPolicyResource{},
			fmt.Errorf("cluster policy %q has no parsed config", policy.ID)
	}
	// Build a map with policy fields plus the raw config
	policyMap := map[string]any{
		"type":   policy.Type,
		"config": rawConfig,
	}
	if policy.Name != nil {
		policyMap["name"] = *policy.Name
	}
	if policy.Description != nil {
		policyMap["description"] = *policy.Description
	}
	if policy.Enabled != nil {
		policyMap["enabled"] = *policy.Enabled
	}
	if policy.Labels != nil {
		policyMap["labels"] = policy.Labels
	}
	if policy.Condition != nil {
		policyMap["condition"] = *policy.Condition
	}

	// Marshal the combined map and unmarshal into the Modify type
	data, err := json.Marshal(policyMap)
	if err != nil {
		return declresources.EventGatewayClusterPolicyResource{}, fmt.Errorf("failed to marshal policy: %w", err)
	}

	var modifyPolicy kkComps.EventGatewayClusterPolicyModify
	if err := json.Unmarshal(data, &modifyPolicy); err != nil {
		return declresources.EventGatewayClusterPolicyResource{}, fmt.Errorf("failed to unmarshal policy: %w", err)
	}

	return declresources.EventGatewayClusterPolicyResource{
		EventGatewayClusterPolicyModify: modifyPolicy,
		Ref:                             policy.ID,
	}, nil
}

// convertProducePolicyToResource converts an EventGatewayPolicy (response type)
// to an EventGatewayProducePolicyResource (which embeds the Create union type).
// We use rawConfig from the raw API response because the SDK's policy config
// is an empty struct that doesn't capture the actual config data.
func convertProducePolicyToResource(
	policy kkComps.EventGatewayPolicy,
	rawConfig map[string]any,
) (declresources.EventGatewayProducePolicyResource, error) {
	if rawConfig == nil {
		return declresources.EventGatewayProducePolicyResource{},
			fmt.Errorf("produce policy %q has no parsed config", policy.ID)
	}
	policyMap := map[string]any{
		"type":   policy.Type,
		"config": rawConfig,
	}
	if policy.Name != nil {
		policyMap["name"] = *policy.Name
	}
	if policy.Description != nil {
		policyMap["description"] = *policy.Description
	}
	if policy.Enabled != nil {
		policyMap["enabled"] = *policy.Enabled
	}
	if policy.Labels != nil {
		policyMap["labels"] = policy.Labels
	}
	if policy.Condition != nil {
		policyMap["condition"] = *policy.Condition
	}
	if policy.ParentPolicyID != nil {
		policyMap["parent_policy_id"] = *policy.ParentPolicyID
	}

	data, err := json.Marshal(policyMap)
	if err != nil {
		return declresources.EventGatewayProducePolicyResource{}, fmt.Errorf("failed to marshal policy: %w", err)
	}

	var createPolicy kkComps.EventGatewayProducePolicyCreate
	if err := json.Unmarshal(data, &createPolicy); err != nil {
		return declresources.EventGatewayProducePolicyResource{}, fmt.Errorf("failed to unmarshal policy: %w", err)
	}

	return declresources.EventGatewayProducePolicyResource{
		EventGatewayProducePolicyCreate: createPolicy,
		Ref:                             policy.ID,
	}, nil
}

func buildEventGatewayConsumePolicies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	virtualClusterID string,
) ([]declresources.EventGatewayConsumePolicyResource, error) {
	policies, err := client.ListEventGatewayConsumePolicies(ctx, gatewayID, virtualClusterID)
	if err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, nil
	}

	policies, err = client.OrderEventGatewayConsumePolicies(ctx, gatewayID, virtualClusterID, policies)
	if err != nil {
		return nil, err
	}

	results := make([]declresources.EventGatewayConsumePolicyResource, 0, len(policies))
	for _, policy := range policies {
		if policy.ParentPolicyID != nil && *policy.ParentPolicyID != "" {
			policy.ParentPolicyID = new(tags.RefPlaceholderPrefix + *policy.ParentPolicyID + "#id")
		}
		res, err := convertConsumePolicyToResource(policy.EventGatewayPolicy, policy.RawConfig)
		if err != nil {
			logWarn(logger, "failed to convert consume policy", policy.ID, "", err)
			continue
		}
		results = append(results, res)
	}

	return results, nil
}

// convertConsumePolicyToResource converts an EventGatewayPolicy (response type)
// to an EventGatewayConsumePolicyResource (which embeds the Create union type).
// We use rawConfig from the raw API response because the SDK's EventGatewayPolicyConfig
// is an empty struct that doesn't capture the actual config data.
func convertConsumePolicyToResource(
	policy kkComps.EventGatewayPolicy,
	rawConfig map[string]any,
) (declresources.EventGatewayConsumePolicyResource, error) {
	if rawConfig == nil && policy.Type != "skip_record" {
		return declresources.EventGatewayConsumePolicyResource{},
			fmt.Errorf("consume policy %q has no parsed config", policy.ID)
	}
	policyMap := map[string]any{
		"type": policy.Type,
	}
	if rawConfig != nil {
		policyMap["config"] = rawConfig
	}
	if policy.Name != nil {
		policyMap["name"] = *policy.Name
	}
	if policy.Description != nil {
		policyMap["description"] = *policy.Description
	}
	if policy.Enabled != nil {
		policyMap["enabled"] = *policy.Enabled
	}
	if policy.Labels != nil {
		policyMap["labels"] = policy.Labels
	}
	if policy.Condition != nil {
		policyMap["condition"] = *policy.Condition
	}
	if policy.ParentPolicyID != nil {
		policyMap["parent_policy_id"] = *policy.ParentPolicyID
	}

	data, err := json.Marshal(policyMap)
	if err != nil {
		return declresources.EventGatewayConsumePolicyResource{}, fmt.Errorf(
			"failed to marshal consume policy: %w",
			err,
		)
	}

	var createPolicy kkComps.EventGatewayConsumePolicyCreate
	if err := json.Unmarshal(data, &createPolicy); err != nil {
		return declresources.EventGatewayConsumePolicyResource{},
			fmt.Errorf("failed to unmarshal consume policy: %w", err)
	}

	return declresources.EventGatewayConsumePolicyResource{
		EventGatewayConsumePolicyCreate: createPolicy,
		Ref:                             policy.ID,
	}, nil
}

func convertBackendClusterAuthentication(
	auth kkComps.BackendClusterAuthenticationSensitiveDataAwareScheme,
) (kkComps.BackendClusterAuthenticationScheme, error) {
	payload, err := json.Marshal(auth)
	if err != nil {
		return kkComps.BackendClusterAuthenticationScheme{}, err
	}

	var converted kkComps.BackendClusterAuthenticationScheme
	if err := json.Unmarshal(payload, &converted); err != nil {
		return kkComps.BackendClusterAuthenticationScheme{}, err
	}

	return converted, nil
}

func convertVirtualClusterAuthentication(
	auth []kkComps.VirtualClusterAuthenticationSensitiveDataAwareScheme,
) ([]kkComps.VirtualClusterAuthenticationScheme, error) {
	if len(auth) == 0 {
		return []kkComps.VirtualClusterAuthenticationScheme{}, nil
	}

	payload, err := json.Marshal(auth)
	if err != nil {
		return nil, err
	}

	var converted []kkComps.VirtualClusterAuthenticationScheme
	if err := json.Unmarshal(payload, &converted); err != nil {
		return nil, err
	}

	return converted, nil
}

func convertBackendClusterDestination(dest kkComps.BackendClusterReference) kkComps.BackendClusterReferenceModify {
	if strings.TrimSpace(dest.Name) != "" {
		return kkComps.CreateBackendClusterReferenceModifyBackendClusterReferenceByName(
			kkComps.BackendClusterReferenceByName{Name: dest.Name},
		)
	}
	return kkComps.CreateBackendClusterReferenceModifyBackendClusterReferenceByID(
		kkComps.BackendClusterReferenceByID{ID: dest.ID},
	)
}

func buildChildRef(prefix string, parts ...string) string {
	cleanPrefix := sanitizeRefPart(prefix)
	base := cleanPrefix
	if len(parts) > 0 {
		base = base + ":" + strings.Join(parts, ":")
	}

	hash := sha256.Sum256([]byte(base))
	suffix := hex.EncodeToString(hash[:])[:12]

	ref := cleanPrefix + "-" + suffix
	if len(ref) <= declresources.MaxRefLength {
		return ref
	}

	trimLen := declresources.MaxRefLength - len(suffix) - 1
	if trimLen < 1 {
		return suffix
	}

	return cleanPrefix[:trimLen] + "-" + suffix
}

func sanitizeRefPart(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "ref"
	}

	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
			continue
		}
		b.WriteRune('-')
	}

	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "ref"
	}

	first := out[0]
	if (first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || (first >= '0' && first <= '9') {
		return out
	}

	return "r" + out
}

func logWarn(logger *slog.Logger, message, resourceID, resourceName string, err error) {
	if logger == nil {
		return
	}

	fields := []any{}
	if resourceID != "" {
		fields = append(fields, "resource_id", resourceID)
	}
	if resourceName != "" {
		fields = append(fields, "resource_name", resourceName)
	}
	if err != nil {
		fields = append(fields, "error", err)
	}

	logger.Warn(message, fields...)
}

func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	var notFound *kkErrors.NotFoundError
	return errors.As(err, &notFound)
}

func buildAIGatewayCustomPolicies(
	ctx context.Context,
	logger *slog.Logger,
	client *declstate.Client,
	gatewayID string,
	gatewayName string,
	gatewayRef string,
) ([]declresources.AIGatewayCustomPolicyResource, error) {
	policies, err := client.ListAIGatewayCustomPolicies(ctx, gatewayID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.AIGatewayCustomPolicyResource, 0, len(policies))
	for _, policy := range policies {
		resource, err := declresources.AIGatewayCustomPolicyResourceFromResponse(
			gatewayRef,
			policy.AIGatewayCustomPolicy,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to map AI Gateway Custom Policy for gateway %s: %w", gatewayName, err)
		}
		owner, err := buildAIGatewayChildOwnership(logger, "AI Gateway Custom Policy",
			declresources.AIGatewayCustomPolicyID(policy.AIGatewayCustomPolicy), resource.Name, resource.ManagedBy)
		if err != nil {
			continue
		}
		resource.ManagedBy = nil
		resource.Kongctl = owner
		result = append(result, resource)
	}

	slices.SortFunc(result, func(a, b declresources.AIGatewayCustomPolicyResource) int {
		if a.Name == b.Name {
			return cmp.Compare(a.Ref, b.Ref)
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return result, nil
}

func buildAIGatewayChildOwnership(logger *slog.Logger, kind, id, name string,
	managedBy map[string]string,
) (*declresources.KongctlMeta, error) {
	metadata := maps.Clone(managedBy)
	var kongctl *declresources.KongctlMeta
	if namespace := metadata[declresources.ChildNamespaceKey]; namespace != "" {
		if err := declresources.ValidateChildOwnership(kind, metadata, namespace); err != nil {
			logWarn(logger, kind+" has invalid ownership metadata; skipping child in dump", id, name, err)
			return nil, err
		}
		kongctl = &declresources.KongctlMeta{
			Namespace: new(namespace),
			Protected: new(metadata[declresources.ChildProtectedKey] == "true"),
		}
	} else if _, present := metadata[declresources.ChildProtectedKey]; present {
		logWarn(logger, kind+" has protection metadata without an ownership namespace; "+
			"omitting unowned protection metadata from dump", id, name, nil)
	}
	return kongctl, nil
}

func buildPortalNavigations(
	ctx context.Context,
	client *declstate.Client,
	portalID string,
) ([]declresources.PortalNavigationResource, error) {
	items, err := client.ListPortalNavigations(ctx, portalID)
	if err != nil {
		return nil, err
	}
	result := make([]declresources.PortalNavigationResource, 0, len(items))
	for _, item := range items {
		result = append(result, declresources.PortalNavigationResource{
			Ref: buildChildRef("portal-navigation", item.ID),
			CreatePortalNavigationRequest: kkComps.CreatePortalNavigationRequest{
				Name:               item.Name,
				ShowOnPathPrefixes: item.ShowOnPathPrefixes,
				Groups:             item.Groups,
			},
		})
	}
	return result, nil
}
