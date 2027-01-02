// Package secrets defines the reviewed declarative write-only field catalog.
package secrets

import (
	"strings"

	"github.com/kong/kongctl/internal/declarative/resources"
)

// Capability describes the supported lifecycle of a write-only field.
type Capability struct {
	ResourceType resources.ResourceType
	PathPattern  string
	Create       bool
	Update       bool
}

var capabilities = []Capability{
	{resources.ResourceTypeAICostChannel, "/slack/webhook_url", true, true},
	{resources.ResourceTypeIdentityPrincipalAPIKey, "/secret", true, false},
	{resources.ResourceTypeIdentityVaultProvider, "/client_secret", true, true},
	{resources.ResourceTypeIdentityVaultProviderCredential, "/secret", true, true},
	{
		resources.ResourceTypeAIGatewayMCPServer,
		"/config/upstream/auth/secret_access_key",
		true,
		true,
	},
	{resources.ResourceTypeAIGatewayMCPServer, "/config/upstream/auth/session_token", true, true},
	{resources.ResourceTypeAIGatewayMCPServer, "/config/proxy/auth/password", true, true},
	{
		resources.ResourceTypeAIGatewayMCPServer,
		"/config/server/tools_list_auth/client_secret",
		true,
		true,
	},
	{resources.ResourceTypeAIGatewayAgent, "/config/upstream/auth/secret_access_key", true, true},
	{resources.ResourceTypeAIGatewayAgent, "/config/upstream/auth/session_token", true, true},
	{resources.ResourceTypeAIGatewayAgent, "/config/proxy/auth/password", true, true},
	{resources.ResourceTypeAIGatewayModel, "/config/balancer/session_affinity/storage/password", true, true},
	{resources.ResourceTypeAIGatewayDatastore, "/config/sentinel_password", true, true},
	{
		resources.ResourceTypeAIGatewayDatastore,
		"/config/cloud_authentication/aws_secret_access_key",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayDatastore,
		"/config/cloud_authentication/gcp_service_account_json",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayDatastore,
		"/config/cloud_authentication/azure_client_secret",
		true,
		true,
	},
	{resources.ResourceTypeAIGatewayDatastore, "/config/keys/*/key", true, true},
	{resources.ResourceTypeAIGatewayDatastore, "/config/password", true, true},
	{resources.ResourceTypeAIGatewayDatastore, "/config/ssl_cert_key", true, true},
	{
		resources.ResourceTypeAIGatewayProvider,
		"/token_vault/cache/redis/cloud_authentication/secret_access_key",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayProvider,
		"/token_vault/cache/redis/cloud_authentication/client_secret",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayProvider,
		"/token_vault/cache/redis/cloud_authentication/service_account_json",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayMCPServer,
		"/token_vault/cache/redis/cloud_authentication/secret_access_key",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayMCPServer,
		"/token_vault/cache/redis/cloud_authentication/client_secret",
		true,
		true,
	},
	{
		resources.ResourceTypeAIGatewayMCPServer,
		"/token_vault/cache/redis/cloud_authentication/service_account_json",
		true,
		true,
	},
	{resources.ResourceTypePortalCustomDomain, "/ssl/custom_private_key", true, true},
	{resources.ResourceTypeEventGatewayBackendCluster, "/authentication/password", true, true},
	{resources.ResourceTypeAIGatewayAuthStrategy, "/config/http_proxy_authorization", true, true},
	{resources.ResourceTypeAIGatewayAuthStrategy, "/config/https_proxy_authorization", true, true},
	{resources.ResourceTypeAIGatewayAuthStrategy, "/config/principals_cache/pepper", true, true},
	{resources.ResourceTypePortalIdentityProvider, "/config/client_secret", true, true},
	{resources.ResourceTypeDCRProvider, "/dcr_config/initial_client_secret", true, true},
	{resources.ResourceTypeDCRProvider, "/dcr_config/dcr_token", true, true},
	{resources.ResourceTypeDCRProvider, "/dcr_config/api_key", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/headers/*/value", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/params/*/value", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/session_token", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/aws/session_token", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/client_secret", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/secret_access_key", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/aws/secret_access_key", true, true},
	{resources.ResourceTypeAIGatewayProvider, "/config/auth/service_account_json", true, true},
	{resources.ResourceTypeAIGatewayAuthStrategy, "/config/client_secret/*", true, true},
	{resources.ResourceTypeAIGatewayAuthStrategy, "/config/client_secret", true, true},
	{resources.ResourceTypeAIGatewayVault, "/config/api_key", true, true},
	{resources.ResourceTypeAIGatewayVault, "/config/token", true, true},
	{resources.ResourceTypeAIGatewayVault, "/config/key", true, true},
	{resources.ResourceTypeAIGatewayVault, "/config/client_secret", true, true},
	{resources.ResourceTypeAIGatewayVault, "/config/secret_access_key", true, true},
	{resources.ResourceTypeAIGatewayVault, "/config/secret_id", true, true},
	{
		resources.ResourceTypeEventGatewaySchemaRegistry,
		"/config/authentication/password",
		true,
		true,
	},
	{resources.ResourceTypeAIGatewayConsumerCredential, "/api_key", true, false},
	{resources.ResourceTypeAIGatewayConfigStoreSecret, "/value", true, true},
	{resources.ResourceTypeAIGatewayCertificate, "/key", true, true},
	{resources.ResourceTypeAIGatewayCertificate, "/key_alt", true, true},
}

// Match returns the reviewed capability for a concrete resource field path.
func Match(resourceType resources.ResourceType, fieldPath string) (Capability, bool) {
	for _, capability := range capabilities {
		if capability.ResourceType == resourceType && matchPath(capability.PathPattern, fieldPath) {
			return capability, true
		}
	}
	return Capability{}, false
}

// Capabilities returns a copy of the reviewed catalog.
func Capabilities() []Capability {
	return append([]Capability(nil), capabilities...)
}

// IsVaultReference reports whether value is a public Konnect vault reference
// rather than secret material itself.
func IsVaultReference(value string) bool {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "{vault://") && strings.HasSuffix(value, "}") {
		return len(value) > len("{vault://}")
	}
	return (strings.HasPrefix(value, "${vault[") || strings.HasPrefix(value, "${vault.")) &&
		strings.HasSuffix(value, "]}")
}

func matchPath(pattern, value string) bool {
	patternSegments := splitPath(pattern)
	valueSegments := splitPath(value)
	return matchSegments(patternSegments, valueSegments)
}

func matchSegments(pattern, value []string) bool {
	if len(pattern) == 0 {
		return len(value) == 0
	}
	if len(value) == 0 || (pattern[0] != "*" && pattern[0] != value[0]) {
		return false
	}
	return matchSegments(pattern[1:], value[1:])
}

func splitPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}
