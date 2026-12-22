package planner

import (
	"github.com/kong/kongctl/internal/declarative/fieldcontracts"
	"github.com/kong/kongctl/internal/declarative/resources"
)

// Field names used for communication between planner and executor. Internal
// fields are prefixed with underscore to avoid confusion with resource fields.
const (
	FieldSelector                   = "selector"
	FieldPriority                   = "priority"
	FieldSecret                     = "secret"
	FieldProviderName               = "_provider_name"
	FieldMeshExpectedUpdatedAt      = "_mesh_expected_updated_at"
	FieldMeshFeatures               = "features"
	FieldExpectedSelector           = "_expected_selector"
	FieldExpectedPriority           = "_expected_priority"
	FieldIssuerURL                  = "issuer_url"
	FieldJwksURI                    = "jwks_uri"
	FieldJit                        = "jit"
	FieldJitProvisioningEnabled     = "jit_provisioning_enabled"
	FieldVaultAccessEnabled         = "vault_access_enabled"
	FieldPublicKey                  = "public_key"
	FieldDirectoryID                = "directory_id"
	FieldPrincipalID                = "principal_id"
	FieldIssuer                     = "issuer"
	FieldClaim                      = "claim"
	FieldConsumerID                 = "consumer_id"
	FieldWorkspace                  = "workspace"
	FieldWorkspaceID                = "workspace_id"
	FieldAudience                   = "audience"
	FieldAuthServerID               = "auth_server_id"
	FieldGrantTypes                 = "grant_types"
	FieldResponseTypes              = "response_types"
	FieldRedirectURIs               = "redirect_uris"
	FieldLoginURI                   = "login_uri"
	FieldAccessTokenDuration        = "access_token_duration"
	FieldIDTokenDuration            = "id_token_duration" //nolint:gosec // API field name, not credential material.
	FieldAllowAllScopes             = "allow_all_scopes"
	FieldAllowScopes                = "allow_scopes"
	FieldTokenEndpointAuthMethod    = "token_endpoint_auth_method"
	FieldDefault                    = "default"
	FieldIncludeInMetadata          = "include_in_metadata"
	FieldIncludeInToken             = "include_in_token"
	FieldIncludeInAllScopes         = "include_in_all_scopes"
	FieldIncludeInScopes            = "include_in_scopes"
	FieldProtected                  = "protected"
	FieldDefaultAccessTokenDuration = "default_access_token_duration"
	FieldDCR                        = "dcr"
	FieldTrustedOrigins             = "trusted_origins"
	FieldSigningAlgorithm           = "signing_algorithm"
	FieldAllowedControlPlanes       = "allowed_control_planes"
	FieldAllowAllControlPlanes      = "allow_all_control_planes"
	FieldTTLSecs                    = "ttl_secs"
	FieldNegativeTTLSecs            = "negative_ttl_secs"
	FieldVaultEnabled               = "vault_enabled"
	// FieldID contains a resource ID
	FieldID = "id"

	// FieldName contains a resource name
	FieldName     = "name"
	FieldUsername = "username"

	// FieldDescription contains a resource description
	FieldDescription = fieldcontracts.FieldDescription

	// FieldCurrentLabels contains the current labels of a resource
	// Used during updates to determine which labels should be removed
	FieldCurrentLabels = "_current_labels"

	// FieldStrategyType contains the current strategy type for auth strategies
	// Used during updates since strategy type cannot be changed
	FieldStrategyType = "_strategy_type"

	// FieldDCRProviderUpdateType contains the current provider type for DCR providers
	// Used during updates since provider type cannot be changed and update config is a union type
	FieldDCRProviderUpdateType = "_provider_type"

	// FieldDCRProviderID contains the DCR provider reference or resolved ID for OIDC auth strategies
	FieldDCRProviderID = "dcr_provider_id"

	// FieldDCRProviderProviderType contains the DCR provider type
	FieldDCRProviderProviderType = "provider_type"

	// FieldDCRProviderIssuer contains the DCR provider issuer URL
	FieldDCRProviderIssuer = "issuer"

	// FieldDCRProviderConfig contains provider-specific DCR configuration
	FieldDCRProviderConfig = "dcr_config"

	// FieldDisplayName contains a resource display name
	FieldDisplayName = fieldcontracts.FieldDisplayName

	// FieldLabels contains user-managed labels
	FieldLabels = "labels"

	// FieldManagedBy contains tool ownership metadata for resources that expose managed_by
	FieldManagedBy = "managed_by"

	// FieldError contains validation errors that should be reported
	// Used when the planner detects an invalid operation
	FieldError = "_error"
)

// Common plan field identifiers.
const (
	FieldNamespace             = "namespace"
	FieldContent               = "content"
	FieldTitle                 = "title"
	FieldStatus                = "status"
	FieldAttributes            = fieldcontracts.FieldAttributes
	FieldType                  = resources.SchemaFieldType
	FieldExpiresAt             = "expires_at"
	FieldConfig                = resources.SchemaFieldConfig
	FieldDatastores            = resources.SchemaFieldDatastores
	FieldCertificates          = "certificates"
	FieldCACertificates        = "ca_certificates"
	FieldSASLAWSIAM            = "sasl_aws_iam"
	FieldTokenVault            = "token_vault"
	FieldConfigStoreID         = "config_store_id"
	FieldConfigs               = "configs"
	FieldModel                 = "model"
	FieldListed                = "listed"
	FieldRoute                 = "route"
	FieldTools                 = "tools"
	FieldConsumers             = "consumers"
	FieldEnabled               = "enabled"
	FieldActive                = "active"
	FieldGlobal                = "global"
	FieldVersion               = fieldcontracts.FieldVersion
	FieldSpec                  = "spec"
	FieldSlug                  = fieldcontracts.FieldSlug
	FieldKey                   = "key"
	FieldValue                 = "value"
	FieldAPIKey                = "api_key"
	FieldClaimMappings         = "claim_mappings"
	FieldBackchannelLogout     = "backchannel_logout"
	FieldClientID              = "client_id"
	FieldTemplateName          = "template_name"
	FieldCredentialType        = "credential_type" //nolint:gosec // API field name, not credential material.
	FieldDCREnabled            = "dcr_enabled"
	FieldPKCEEnabled           = "pkce_enabled"
	FieldRefreshBufferSeconds  = "refresh_buffer_seconds"
	FieldTokenEndpoint         = "token_endpoint"
	FieldAuthorizationEndpoint = "authorization_endpoint"
	FieldRegistrationEndpoint  = "registration_endpoint"
	FieldScopes                = "scopes"
	FieldClientSecret          = "client_secret"
	FieldPepper                = "pepper"
	FieldToken                 = "token"
	FieldMetadata              = "metadata"
	FieldDataURL               = "data_url"
	FieldDeckBaseDir           = "deck_base_dir"
	FieldFlags                 = "flags"
	FieldFiles                 = "files"
	FieldDefinition            = "definition"
	FieldDomain                = "domain"
	FieldFoundry               = "foundry"
	FieldResource              = "resource"
	FieldDeploymentType        = "deployment_type"
	FieldCertAlt               = "cert_alt"
	FieldKeyAlt                = "key_alt"
)

// Common relationship and reference field identifiers.
const (
	FieldAPI                          = "api"
	FieldAPIID                        = "api_id"
	FieldAuthStrategyIDs              = "auth_strategy_ids"
	FieldAuthStrategyType             = "strategy_type"
	FieldAuditLogDestinationID        = "audit_log_destination_id"
	FieldControlPlaneID               = resources.SchemaFieldControlPlaneID
	FieldControlPlaneName             = "control_plane_name"
	FieldControlPlaneRef              = "control_plane_ref"
	FieldDefaultApplicationStrategyID = "default_application_auth_strategy_id"
	FieldAccessPolicyEngine           = resources.SchemaFieldAccessPolicyEngine
	FieldBudgetStatus                 = resources.SchemaFieldBudgetStatus
	FieldObservability                = resources.SchemaFieldObservability
	FieldAIGatewayID                  = "ai_gateway_id"
	FieldAIGatewayConsumerID          = "ai_gateway_consumer_id"
	FieldAccess                       = "access"
	FieldAuthStrategies               = "auth_strategies"
	FieldPrincipals                   = "principals"
	FieldActors                       = "actors"
	FieldSources                      = "sources"
	FieldMaxDepth                     = "max_depth"
	FieldIdentityProviders            = "identity_providers"
	FieldACLAttributeType             = "acl_attribute_type"
	FieldDCRProvider                  = "dcr_provider"
	FieldEntityID                     = "entity_id"
	FieldEntityRegion                 = "entity_region"
	FieldEntityTypeName               = "entity_type_name"
	FieldEventGatewayID               = "event_gateway_id"
	FieldEventGatewayBackendClusterID = "event_gateway_backend_cluster_id"
	FieldEventGatewayListenerID       = "event_gateway_listener_id"
	FieldEventGatewayVirtualClusterID = "event_gateway_virtual_cluster_id"
	FieldGatewayServices              = "gateway_services"
	FieldParentDocumentID             = "parent_document_id"
	FieldParentPageID                 = "parent_page_id"
	FieldParentPath                   = "parent_path"
	FieldParentPolicyID               = "parent_policy_id"
	FieldPolicyOrder                  = "policy_order"
	FieldPortalID                     = "portal_id"
	FieldRoleName                     = "role_name"
	FieldControlPlane                 = "control_plane"
	FieldService                      = "service"
	FieldUpstream                     = "upstream"
	FieldAuth                         = "auth"
	FieldSlugPath                     = "slug_path"
	FieldTeamID                       = "team_id"
	FieldUserID                       = "user_id"
	FieldSystemAccountID              = "system_account_id"
)

// Common portal plan field identifiers.
const (
	FieldAuthenticationEnabled        = fieldcontracts.FieldAuthenticationEnabled
	FieldAllowedIPs                   = "allowed_ips"
	FieldAutoApproveApplications      = fieldcontracts.FieldAutoApproveApplications
	FieldAutoApproveDevelopers        = fieldcontracts.FieldAutoApproveDevelopers
	FieldAutoApproveRegistrations     = "auto_approve_registrations"
	FieldBasicAuthEnabled             = "basic_auth_enabled"
	FieldCanOwnApplications           = "can_own_applications"
	FieldCSS                          = "css"
	FieldConfigData                   = "config_data"
	FieldAuthReferrerPolicy           = "auth_referrer_policy"
	FieldCookiesWin                   = "cookies_win"
	FieldDataLayer                    = "data_layer"
	FieldDefaultAPIVisibility         = fieldcontracts.FieldDefaultAPIVisibility
	FieldDefaultPageVisibility        = fieldcontracts.FieldDefaultPageVisibility
	FieldDomainName                   = "domain_name"
	FieldDebug                        = "debug"
	FieldEnvName                      = "env_name"
	FieldFromEmail                    = "from_email"
	FieldFromName                     = "from_name"
	FieldGoogleAnalytics4             = "google_analytics_4"
	FieldGoogleTagManager             = "google_tag_manager"
	FieldHostname                     = "hostname"
	FieldIDPMappingEnabled            = "idp_mapping_enabled"
	FieldKonnectMappingEnabled        = "konnect_mapping_enabled"
	FieldL                            = "l"
	FieldLayout                       = "layout"
	FieldLoginPath                    = "login_path"
	FieldMenu                         = "menu"
	FieldGroups                       = "groups"
	FieldNPA                          = "npa"
	FieldPreview                      = "preview"
	FieldReplyToEmail                 = "reply_to_email"
	FieldRBACEnabled                  = fieldcontracts.FieldRBACEnabled
	FieldSIPREnabled                  = fieldcontracts.FieldSIPREnabled
	FieldSSL                          = "ssl"
	FieldRobots                       = "robots"
	FieldBorderRadius                 = "border_radius"
	FieldTryItUIAudience              = "try_it_ui_audience"
	FieldAI                           = fieldcontracts.FieldAI
	FieldShowOnPathPrefixes           = "show_on_path_prefixes"
	FieldSpecRenderer                 = "spec_renderer"
	FieldTheme                        = "theme"
	FieldVisibility                   = "visibility"
	FieldCustomFields                 = "custom_fields"
	FieldAuthenticationStrategyUpdate = "authentication_strategy_update"
)

// Common portal customization spec renderer plan field identifiers.
const (
	FieldAllowCustomServerURLs = "allow_custom_server_urls"
	FieldHideDeprecated        = "hide_deprecated"
	FieldHideInternal          = "hide_internal"
	FieldInfiniteScroll        = "infinite_scroll"
	FieldShowSchemas           = "show_schemas"
	FieldTryItInsomnia         = "try_it_insomnia"
	FieldTryItUI               = "try_it_ui"
)

// Common portal customization menu plan field identifiers.
const (
	FieldMenuMain           = "main"
	FieldMenuFooterSections = "footer_sections"
	FieldMenuFooterBottom   = "footer_bottom"
)

// Common gateway and event-gateway plan field identifiers.
const (
	FieldACLMode                                    = "acl_mode"
	FieldAddress                                    = "address"
	FieldAddresses                                  = "addresses"
	FieldAuthentication                             = "authentication"
	FieldAuthType                                   = fieldcontracts.FieldAuthType
	FieldBootstrapServers                           = "bootstrap_servers"
	FieldCertificate                                = "certificate"
	FieldCert                                       = "cert"
	FieldCloudGateway                               = fieldcontracts.FieldCloudGateway
	FieldClusterType                                = fieldcontracts.FieldClusterType
	FieldDestination                                = "destination"
	FieldDNSLabel                                   = "dns_label"
	FieldInsecureAllowAnonymousVirtualClusterAuth   = "insecure_allow_anonymous_virtual_cluster_auth"
	FieldMember                                     = "member"
	FieldMembers                                    = "members"
	FieldMetadataUpdateIntervalSeconds              = "metadata_update_interval_seconds"
	FieldMinRuntimeVersion                          = "min_runtime_version"
	FieldRuntimeAutoUpgrade                         = "runtime_auto_upgrade"
	FieldPorts                                      = "ports"
	FieldBalancer                                   = "balancer"
	FieldSessionAffinity                            = "session_affinity"
	FieldEmbeddings                                 = "embeddings"
	FieldProvider                                   = "provider"
	FieldProxyURLs                                  = fieldcontracts.FieldProxyURLs
	FieldFormats                                    = "formats"
	FieldTargets                                    = "targets"
	FieldPolicies                                   = "policies"
	FieldCapabilities                               = "capabilities"
	FieldACLS                                       = "acls"
	FieldDefaultToolACLS                            = "default_tool_acls"
	FieldTLS                                        = "tls"
	FieldTopicAliases                               = "topic_aliases"
	FieldDefaultVirtualClusterTarget                = "default_virtual_cluster_target"
	FieldGatewayControlPlaneMembershipControlPlanes = "control_planes"
)

// Resource type constants are aliases for the canonical resource identifiers in
// the resources package. Keep these only for planner/executor compatibility.
const (
	ResourceTypePortal                           = string(resources.ResourceTypePortal)
	ResourceTypeIdentityAuthServer               = string(resources.ResourceTypeIdentityAuthServer)
	ResourceTypeIdentityAuthServerScope          = string(resources.ResourceTypeIdentityAuthServerScope)
	ResourceTypeIdentityAuthServerClaim          = string(resources.ResourceTypeIdentityAuthServerClaim)
	ResourceTypeIdentityAuthServerClient         = string(resources.ResourceTypeIdentityAuthServerClient)
	ResourceTypeIdentityDirectory                = string(resources.ResourceTypeIdentityDirectory)
	ResourceTypeIdentityVaultKey                 = string(resources.ResourceTypeIdentityVaultKey)
	ResourceTypeIdentityVaultProvider            = string(resources.ResourceTypeIdentityVaultProvider)
	ResourceTypeIdentityVaultProviderCredential  = string(resources.ResourceTypeIdentityVaultProviderCredential)
	ResourceTypeIdentityTrustedIDP               = string(resources.ResourceTypeIdentityTrustedIDP)
	ResourceTypeIdentityGroupMembership          = string(resources.ResourceTypeIdentityGroupMembership)
	ResourceTypeIdentityPrincipalAPIKey          = string(resources.ResourceTypeIdentityPrincipalAPIKey)
	ResourceTypeIdentityGroupAPIKey              = string(resources.ResourceTypeIdentityGroupAPIKey)
	ResourceTypeIdentityBasicAuth                = string(resources.ResourceTypeIdentityBasicAuth)
	ResourceTypeIdentityGroup                    = string(resources.ResourceTypeIdentityGroup)
	ResourceTypeIdentityPrincipal                = string(resources.ResourceTypeIdentityPrincipal)
	ResourceTypeIdentityPrincipalIdentity        = string(resources.ResourceTypeIdentityPrincipalIdentity)
	ResourceTypeApplicationAuthStrategy          = string(resources.ResourceTypeApplicationAuthStrategy)
	ResourceTypeDCRProvider                      = string(resources.ResourceTypeDCRProvider)
	ResourceTypeMeshControlPlane                 = string(resources.ResourceTypeMeshControlPlane)
	ResourceTypeControlPlane                     = string(resources.ResourceTypeControlPlane)
	ResourceTypeAPI                              = string(resources.ResourceTypeAPI)
	ResourceTypeAIGateway                        = string(resources.ResourceTypeAIGateway)
	ResourceTypeAIGatewayProvider                = string(resources.ResourceTypeAIGatewayProvider)
	ResourceTypeAIGatewayAuthStrategy            = string(resources.ResourceTypeAIGatewayAuthStrategy)
	ResourceTypeAIGatewayCustomPolicy            = string(resources.ResourceTypeAIGatewayCustomPolicy)
	ResourceTypeAIGatewayPolicy                  = string(resources.ResourceTypeAIGatewayPolicy)
	ResourceTypeAIGatewayAgent                   = string(resources.ResourceTypeAIGatewayAgent)
	ResourceTypeAIGatewayConsumer                = string(resources.ResourceTypeAIGatewayConsumer)
	ResourceTypeAIGatewayConsumerCredential      = string(resources.ResourceTypeAIGatewayConsumerCredential)
	ResourceTypeAIGatewayConsumerGroup           = string(resources.ResourceTypeAIGatewayConsumerGroup)
	ResourceTypeAIGatewayModel                   = string(resources.ResourceTypeAIGatewayModel)
	ResourceTypeAIGatewayMCPServer               = string(resources.ResourceTypeAIGatewayMCPServer)
	ResourceTypeAIGatewayConfigStore             = string(resources.ResourceTypeAIGatewayConfigStore)
	ResourceTypeAIGatewayConfigStoreSecret       = string(resources.ResourceTypeAIGatewayConfigStoreSecret)
	ResourceTypeAIGatewayVault                   = string(resources.ResourceTypeAIGatewayVault)
	ResourceTypeAIGatewaySettings                = string(resources.ResourceTypeAIGatewaySettings)
	ResourceTypeAIGatewayDatastore               = string(resources.ResourceTypeAIGatewayDatastore)
	ResourceTypeAIGatewayDataPlaneCertificate    = string(resources.ResourceTypeAIGatewayDataPlaneCertificate)
	ResourceTypeAIGatewayCertificate             = string(resources.ResourceTypeAIGatewayCertificate)
	ResourceTypeAIGatewayCACertificate           = string(resources.ResourceTypeAIGatewayCACertificate)
	ResourceTypeAIGatewaySNI                     = string(resources.ResourceTypeAIGatewaySNI)
	ResourceTypeDashboard                        = string(resources.ResourceTypeDashboard)
	ResourceTypeAPIVersion                       = string(resources.ResourceTypeAPIVersion)
	ResourceTypeAPIPublication                   = string(resources.ResourceTypeAPIPublication)
	ResourceTypeAPIImplementation                = string(resources.ResourceTypeAPIImplementation)
	ResourceTypeAPIDocument                      = string(resources.ResourceTypeAPIDocument)
	ResourceTypeGatewayService                   = string(resources.ResourceTypeGatewayService)
	ResourceTypeControlPlaneDataPlaneCertificate = string(resources.ResourceTypeControlPlaneDataPlaneCertificate)
	ResourceTypeCatalogService                   = string(resources.ResourceTypeCatalogService)

	ResourceTypePortalCustomization        = string(resources.ResourceTypePortalCustomization)
	ResourceTypePortalCustomDomain         = string(resources.ResourceTypePortalCustomDomain)
	ResourceTypePortalAuthSettings         = string(resources.ResourceTypePortalAuthSettings)
	ResourceTypePortalIPAllowList          = string(resources.ResourceTypePortalIPAllowList)
	ResourceTypePortalIntegration          = string(resources.ResourceTypePortalIntegration)
	ResourceTypePortalNavigation           = string(resources.ResourceTypePortalNavigation)
	ResourceTypePortalIdentityProvider     = string(resources.ResourceTypePortalIdentityProvider)
	ResourceTypePortalTeamGroupMapping     = string(resources.ResourceTypePortalTeamGroupMapping)
	ResourceTypePortalPage                 = string(resources.ResourceTypePortalPage)
	ResourceTypePortalSnippet              = string(resources.ResourceTypePortalSnippet)
	ResourceTypePortalTeam                 = string(resources.ResourceTypePortalTeam)
	ResourceTypePortalTeamRole             = string(resources.ResourceTypePortalTeamRole)
	ResourceTypePortalAssetLogo            = string(resources.ResourceTypePortalAssetLogo)
	ResourceTypePortalAssetFavicon         = string(resources.ResourceTypePortalAssetFavicon)
	ResourceTypePortalEmailConfig          = string(resources.ResourceTypePortalEmailConfig)
	ResourceTypePortalEmailTemplate        = string(resources.ResourceTypePortalEmailTemplate)
	ResourceTypePortalAuditLogWebhook      = string(resources.ResourceTypePortalAuditLogWebhook)
	ResourceTypeAuditLogWebhookDestination = string(resources.ResourceTypeAuditLogWebhookDestination)

	ResourceTypeEventGatewayControlPlane                = string(resources.ResourceTypeEventGatewayControlPlane)
	ResourceTypeEventGatewayBackendCluster              = string(resources.ResourceTypeEventGatewayBackendCluster)
	ResourceTypeEventGatewayVirtualCluster              = string(resources.ResourceTypeEventGatewayVirtualCluster)
	ResourceTypeEventGatewayListener                    = string(resources.ResourceTypeEventGatewayListener)
	ResourceTypeEventGatewayListenerPolicy              = string(resources.ResourceTypeEventGatewayListenerPolicy)
	ResourceTypeEventGatewayDataPlaneCertificate        = string(resources.ResourceTypeEventGatewayDataPlaneCertificate)
	ResourceTypeEventGatewayClusterPolicy               = string(resources.ResourceTypeEventGatewayClusterPolicy)
	ResourceTypeEventGatewayProducePolicy               = string(resources.ResourceTypeEventGatewayProducePolicy)
	ResourceTypeEventGatewayConsumePolicy               = string(resources.ResourceTypeEventGatewayConsumePolicy)
	ResourceTypeEventGatewaySchemaRegistry              = string(resources.ResourceTypeEventGatewaySchemaRegistry)
	ResourceTypeEventGatewayStaticKey                   = string(resources.ResourceTypeEventGatewayStaticKey)
	ResourceTypeEventGatewayTLSTrustBundle              = string(resources.ResourceTypeEventGatewayTLSTrustBundle)
	ResourceTypeOrganizationTeam                        = string(resources.ResourceTypeOrganizationTeam)
	ResourceTypeOrganizationTeamRole                    = string(resources.ResourceTypeOrganizationTeamRole)
	ResourceTypeOrganizationUserTeamMembership          = string(resources.ResourceTypeOrganizationUserTeamMembership)
	ResourceTypeOrganizationUserRole                    = string(resources.ResourceTypeOrganizationUserRole)
	ResourceTypeOrganizationSystemAccountTeamMembership = string(
		resources.ResourceTypeOrganizationSystemAccountTeamMembership,
	)
	ResourceTypeOrganizationSystemAccountRole = string(resources.ResourceTypeOrganizationSystemAccountRole)

	// ResourceTypeDeck represents an internal deck execution step.
	ResourceTypeDeck = "_deck"
)

// Default values
const (
	// DefaultNamespace is the default namespace when none is specified
	DefaultNamespace = "default"
)

const (
	FieldCondition = "condition"
	FieldSchema    = "schema"
	FieldHandler   = "handler"
)
