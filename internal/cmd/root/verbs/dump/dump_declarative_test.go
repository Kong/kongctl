package dump

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	declexport "github.com/kong/kongctl/internal/declarative/export"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"

	cmdpkg "github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/config"
	decllabels "github.com/kong/kongctl/internal/declarative/labels"
	declresources "github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/helpers"
	cmdtest "github.com/kong/kongctl/test/cmd"
	configtest "github.com/kong/kongctl/test/config"
	"sigs.k8s.io/yaml"
)

type runDumpOrganizationTeamAPIStub struct {
	list func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error)
}

type dumpTeamRolesStub struct {
	helpers.OrganizationTeamRolesAPI
	list func(context.Context, string, int64, int64) (*kkComps.AssignedRoleCollection, error)
}

func (s dumpTeamRolesStub) ListTeamRolesPage(
	ctx context.Context,
	id string,
	size, page int64,
) (*kkComps.AssignedRoleCollection, error) {
	if s.list != nil {
		return s.list(ctx, id, size, page)
	}
	return &kkComps.AssignedRoleCollection{Meta: &kkComps.PaginatedMeta{}}, nil
}

func (s runDumpOrganizationTeamAPIStub) ListOrganizationTeams(
	ctx context.Context,
	request kkOps.ListTeamsRequest,
) (*kkOps.ListTeamsResponse, error) {
	return s.list(ctx, request)
}

func (runDumpOrganizationTeamAPIStub) GetOrganizationTeam(
	context.Context,
	string,
) (*kkOps.GetTeamResponse, error) {
	return nil, nil
}

func (runDumpOrganizationTeamAPIStub) CreateOrganizationTeam(
	context.Context,
	*kkComps.CreateTeam,
) (*kkOps.CreateTeamResponse, error) {
	return nil, nil
}

func (runDumpOrganizationTeamAPIStub) UpdateOrganizationTeam(
	context.Context,
	string,
	*kkComps.UpdateTeam,
) (*kkOps.UpdateTeamResponse, error) {
	return nil, nil
}

func (runDumpOrganizationTeamAPIStub) DeleteOrganizationTeam(
	context.Context,
	string,
) (*kkOps.DeleteTeamResponse, error) {
	return nil, nil
}

func TestDeclarativeDumpRejectsRemovedAICostManagementSelector(t *testing.T) {
	// A nil helper ensures selector validation happens before client setup.
	err := RunDeclarativeDump(nil, DeclarativeDumpOptions{Resources: []string{"ai_cost_management_tags"}})
	var configurationError *cmdpkg.ConfigurationError
	if !errors.As(err, &configurationError) ||
		!strings.HasPrefix(err.Error(), "unsupported resource type: ai_cost_management_tags. Supported types:") {
		t.Fatalf("expected unsupported selector error, got %v", err)
	}
}

func TestDeclarativeDumpHasSkipDefaultsFlag(t *testing.T) {
	flag := newDeclarativeCmd().Flags().Lookup("skip-defaults")
	if flag == nil {
		t.Fatal("expected --skip-defaults flag")
		return
	}
	if flag.DefValue != "false" {
		t.Fatalf("--skip-defaults default = %q, want false", flag.DefValue)
	}
}

func TestRunDeclarativeDumpIncludesSystemAccountAssignments(t *testing.T) {
	for _, missingMetadata := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing_metadata_%t", missingMetadata), func(t *testing.T) {
			teamID := "team-123"
			teamName := "team-one"
			accountID := "sa-123"
			accountName := "system-account-one"
			roleID := "role-123"
			roleName := "Viewer"
			entityID := "*"
			entityTypeName := "APIs"
			entityRegion := kkComps.AssignedRoleEntityRegion("us")

			sdk := &helpers.MockKonnectSDK{
				CPAPIFactory:                 func() helpers.ControlPlaneAPI { return nil },
				OrganizationTeamRolesFactory: func() helpers.OrganizationTeamRolesAPI { return &dumpTeamRolesStub{} },
				OrganizationTeamFactory: func() helpers.OrganizationTeamAPI {
					return runDumpOrganizationTeamAPIStub{
						list: func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error) {
							return &kkOps.ListTeamsResponse{
								TeamCollectionResponse: &kkComps.TeamCollectionResponse{
									Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
									Data: []kkComps.TeamResponse{{ID: teamID, Name: teamName}},
								},
							}, nil
						},
					}
				},
				SystemAccountFactory: func() helpers.SystemAccountAPI {
					return &stubDumpSystemAccountAPI{
						list: func(context.Context, kkOps.GetSystemAccountsRequest) (*kkOps.GetSystemAccountsResponse, error) {
							return &kkOps.GetSystemAccountsResponse{
								SystemAccountCollection: &kkComps.SystemAccountCollection{
									Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
									Data: []kkComps.SystemAccount{{ID: &accountID, Name: &accountName}},
								},
							}, nil
						},
					}
				},
				SystemAccountTeamMembershipFactory: func() helpers.SystemAccountTeamMembershipAPI {
					return &stubDumpSystemAccountMembershipAPI{
						list: func(
							context.Context,
							kkOps.GetSystemAccountsAccountIDTeamsRequest,
							...kkOps.Option,
						) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
							return &kkOps.GetSystemAccountsAccountIDTeamsResponse{
								TeamCollection: &kkComps.TeamCollection{
									Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
									Data: []kkComps.Team{{ID: &teamID, Name: &teamName}},
								},
							}, nil
						},
					}
				},
				SystemAccountRolesFactory: func() helpers.SystemAccountRolesAPI {
					return &stubDumpSystemAccountRolesAPI{
						list: func(
							context.Context,
							string,
							*kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
							...kkOps.Option,
						) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error) {
							if missingMetadata {
								return &kkOps.GetSystemAccountsAccountIDAssignedRolesResponse{
									AssignedRoleCollection: &kkComps.AssignedRoleCollection{},
								}, nil
							}
							return &kkOps.GetSystemAccountsAccountIDAssignedRolesResponse{
								AssignedRoleCollection: &kkComps.AssignedRoleCollection{
									Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
									Data: []kkComps.AssignedRole{{
										ID:             &roleID,
										RoleName:       &roleName,
										EntityID:       &entityID,
										EntityTypeName: &entityTypeName,
										EntityRegion:   &entityRegion,
									}},
								},
							}, nil
						},
					}
				},
			}

			var output bytes.Buffer
			helper := &cmdtest.MockHelper{
				GetStreamsMock: func() *iostreams.IOStreams {
					return &iostreams.IOStreams{Out: &output}
				},
				GetConfigMock: func() (config.Hook, error) {
					return &configtest.MockConfigHook{}, nil
				},
				GetLoggerMock: func() (*slog.Logger, error) {
					return slog.New(slog.NewTextHandler(io.Discard, nil)), nil
				},
				GetContextMock: func() context.Context { return t.Context() },
				GetKonnectSDKMock: func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
					return sdk, nil
				},
			}

			err := runDeclarativeDump(helper, declarativeOptions{
				resources:             []string{"organization.teams"},
				includeChildResources: true,
			})
			if missingMetadata {
				if err == nil || !strings.Contains(err.Error(), "pagination metadata") {
					t.Fatalf("expected incomplete-role observation error, got %v", err)
				}
				if output.Len() != 0 {
					t.Fatal("failed dump emitted a partial manifest")
				}
				return
			}
			if err != nil {
				t.Fatalf("runDeclarativeDump() error = %v", err)
			}

			var got declarativeDumpOutput
			if err := yaml.Unmarshal(output.Bytes(), &got); err != nil {
				t.Fatalf("unmarshal declarative dump: %v", err)
			}
			if got.Organization == nil || len(got.Organization.SystemAccounts) != 1 {
				t.Fatalf("expected one organization system account, got %#v", got.Organization)
			}
			account := got.Organization.SystemAccounts[0]
			if account.Ref != accountName || len(account.Teams) != 1 || len(account.Roles) != 1 {
				t.Fatalf("unexpected system account assignments: %#v", account)
			}
			if account.Teams[0].Team != teamID {
				t.Fatalf("expected team membership %q, got %q", teamID, account.Teams[0].Team)
			}
			if account.Roles[0].RoleName != roleName {
				t.Fatalf("expected role %q, got %q", roleName, account.Roles[0].RoleName)
			}
		})
	}
}

func TestRunDeclarativeDumpSkipDefaults(t *testing.T) {
	for _, test := range []struct {
		name         string
		skipDefaults bool
		wantAuth     bool
	}{
		{name: "default output unchanged", wantAuth: true},
		{name: "API default omitted", skipDefaults: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			authenticationEnabled := true
			api := &portalPaginationStub{
				t: t,
				listPortalsFunc: func(
					_ context.Context,
					request kkOps.ListPortalsRequest,
				) (*kkOps.ListPortalsResponse, error) {
					if request.PageNumber != nil && *request.PageNumber > 1 {
						return &kkOps.ListPortalsResponse{
							ListPortalsResponse: &kkComps.ListPortalsResponse{},
						}, nil
					}
					return &kkOps.ListPortalsResponse{ListPortalsResponse: &kkComps.ListPortalsResponse{
						Data: []kkComps.ListPortalsResponsePortal{{ID: "portal-id", Name: "developer-portal"}},
					}}, nil
				},
				getPortalFunc: func(context.Context, string) (*kkOps.GetPortalResponse, error) {
					return &kkOps.GetPortalResponse{PortalResponse: &kkComps.PortalResponse{
						ID:                    "portal-id",
						Name:                  "developer-portal",
						AuthenticationEnabled: &authenticationEnabled,
					}}, nil
				},
			}
			sdk := &helpers.MockKonnectSDK{PortalFactory: func() helpers.PortalAPI { return api }}
			var output bytes.Buffer
			helper := &cmdtest.MockHelper{
				GetStreamsMock: func() *iostreams.IOStreams { return &iostreams.IOStreams{Out: &output} },
				GetConfigMock:  func() (config.Hook, error) { return &configtest.MockConfigHook{}, nil },
				GetLoggerMock: func() (*slog.Logger, error) {
					return slog.New(slog.NewTextHandler(io.Discard, nil)), nil
				},
				GetContextMock:    func() context.Context { return t.Context() },
				GetKonnectSDKMock: func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) { return sdk, nil },
			}

			err := runDeclarativeDump(helper, declarativeOptions{
				resources:    []string{"portals"},
				skipDefaults: test.skipDefaults,
			})
			if err != nil {
				t.Fatalf("runDeclarativeDump() error = %v", err)
			}
			if got := strings.Contains(output.String(), "authentication_enabled: true"); got != test.wantAuth {
				t.Fatalf("authentication_enabled presence = %v, want %v\n%s", got, test.wantAuth, output.String())
			}
		})
	}
}

func requireKongctlMeta(
	t *testing.T,
	meta *declresources.KongctlMeta,
	wantNamespace string,
	wantProtected bool,
) {
	t.Helper()

	if meta == nil {
		t.Fatalf("expected kongctl metadata")
	}

	if wantNamespace == "" {
		if meta.Namespace != nil {
			t.Fatalf("expected namespace to be omitted, got %q", *meta.Namespace)
		}
	} else if meta.Namespace == nil || *meta.Namespace != wantNamespace {
		got := "<nil>"
		if meta.Namespace != nil {
			got = *meta.Namespace
		}
		t.Fatalf("expected namespace %q, got %q", wantNamespace, got)
	}

	if wantProtected {
		if meta.Protected == nil || !*meta.Protected {
			t.Fatalf("expected protected metadata to be true")
		}
	} else if meta.Protected != nil && *meta.Protected {
		t.Fatalf("expected protected metadata to be omitted or false")
	}
}

func TestMapPortalToDeclarativeResource(t *testing.T) {
	description := "Portal description"
	authID := "auth-strategy"

	portal := kkComps.ListPortalsResponsePortal{
		ID:                               "portal-id",
		Name:                             "portal-name",
		DisplayName:                      "Portal Display",
		DefaultAPIVisibility:             kkComps.ListPortalsResponseDefaultAPIVisibilityPrivate,
		DefaultPageVisibility:            kkComps.ListPortalsResponseDefaultPageVisibilityPublic,
		DefaultApplicationAuthStrategyID: &authID,
		Labels: map[string]string{
			decllabels.NamespaceKey: "team-alpha",
			decllabels.ProtectedKey: decllabels.TrueValue,
			"custom":                "value",
		},
	}
	portal.Description = &description
	authTrue := true
	authFalse := false
	portal.AuthenticationEnabled = &authTrue
	portal.RbacEnabled = &authTrue
	portal.SiprEnabled = &authTrue
	portal.AutoApproveDevelopers = &authTrue
	portal.AutoApproveApplications = &authFalse

	resource := declexport.MapPortalToDeclarativeResource(portal)

	if resource.Ref != portal.ID {
		t.Fatalf("expected ref %q, got %q", portal.ID, resource.Ref)
	}

	if resource.Name != portal.Name {
		t.Fatalf("expected name %q, got %q", portal.Name, resource.Name)
	}

	if resource.DisplayName == nil || *resource.DisplayName != portal.DisplayName {
		t.Fatalf("expected display name pointer with %q", portal.DisplayName)
	}

	if resource.Description == nil || *resource.Description != description {
		t.Fatalf("expected description pointer with %q", description)
	}

	requireKongctlMeta(t, resource.Kongctl, "team-alpha", true)

	if resource.Labels == nil {
		t.Fatalf("expected user labels to be preserved")
	}

	if len(resource.Labels) != 1 {
		t.Fatalf("expected only user labels to remain, got %v", resource.Labels)
	}

	if _, exists := resource.Labels[decllabels.NamespaceKey]; exists {
		t.Fatalf("expected namespace label to be stripped from user labels")
	}

	if _, exists := resource.Labels[decllabels.ProtectedKey]; exists {
		t.Fatalf("expected protected label to be stripped from user labels")
	}

	if val, exists := resource.Labels["custom"]; !exists || val == nil || *val != "value" {
		t.Fatalf("expected custom label to be preserved, got %v", resource.Labels)
	}

	if resource.DefaultAPIVisibility == nil || *resource.DefaultAPIVisibility != kkComps.DefaultAPIVisibilityPrivate {
		t.Fatalf("expected default API visibility private, got %+v", resource.DefaultAPIVisibility)
	}

	if resource.DefaultPageVisibility == nil || *resource.DefaultPageVisibility != kkComps.DefaultPageVisibilityPublic {
		t.Fatalf("expected default page visibility public, got %+v", resource.DefaultPageVisibility)
	}

	if resource.SiprEnabled == nil || !*resource.SiprEnabled {
		t.Fatalf("expected sipr_enabled to be true")
	}

	if resource.AutoApproveDevelopers == nil || !*resource.AutoApproveDevelopers {
		t.Fatalf("expected auto approve developers to be true")
	}

	if resource.AutoApproveApplications == nil {
		t.Fatalf("expected auto approve applications pointer to be set")
	}

	if *resource.AutoApproveApplications != *portal.AutoApproveApplications {
		t.Fatalf("expected auto approve applications to match input")
	}
}

func TestMapEventGatewayToDeclarativeResourcePreservesMinRuntimeVersion(t *testing.T) {
	resource := declexport.MapEventGatewayToDeclarativeResource(kkComps.EventGatewayInfo{
		ID:                "event-gateway-id",
		Name:              "event-gateway",
		MinRuntimeVersion: "1.2",
	})

	if resource.MinRuntimeVersion == nil || *resource.MinRuntimeVersion != "1.2" {
		t.Fatalf("expected min_runtime_version to be preserved, got %#v", resource.MinRuntimeVersion)
	}
}

func TestCollectDeclarativePortalsUsesPortalDetails(t *testing.T) {
	listAuthEnabled := false
	detailAuthEnabled := true
	detailSIPREnabled := true
	var getPortalIDs []string

	api := &portalPaginationStub{
		t: t,
		listPortalsFunc: func(
			_ context.Context,
			req kkOps.ListPortalsRequest,
		) (*kkOps.ListPortalsResponse, error) {
			pageNumber := int64(1)
			if req.PageNumber != nil {
				pageNumber = *req.PageNumber
			}

			switch pageNumber {
			case 1:
				return &kkOps.ListPortalsResponse{
					ListPortalsResponse: &kkComps.ListPortalsResponse{
						Data: []kkComps.ListPortalsResponsePortal{
							{
								ID:                    "portal-id",
								Name:                  "portal-name",
								AuthenticationEnabled: &listAuthEnabled,
							},
						},
					},
				}, nil
			case 2:
				return &kkOps.ListPortalsResponse{
					ListPortalsResponse: &kkComps.ListPortalsResponse{},
				}, nil
			default:
				t.Fatalf("unexpected page request: %d", pageNumber)
				return nil, nil
			}
		},
		getPortalFunc: func(_ context.Context, id string) (*kkOps.GetPortalResponse, error) {
			getPortalIDs = append(getPortalIDs, id)
			return &kkOps.GetPortalResponse{
				PortalResponse: &kkComps.PortalResponse{
					ID:                    id,
					Name:                  "portal-name",
					AuthenticationEnabled: &detailAuthEnabled,
					SiprEnabled:           &detailSIPREnabled,
				},
			}, nil
		},
	}

	resources, err := collectDeclarativePortals(t.Context(), api, 100, filterOptions{})
	if err != nil {
		t.Fatalf("unexpected error collecting portals: %v", err)
	}

	if len(resources) != 1 {
		t.Fatalf("expected one portal resource, got %d", len(resources))
	}

	if resources[0].AuthenticationEnabled == nil || !*resources[0].AuthenticationEnabled {
		t.Fatalf("expected authentication_enabled to come from portal detail, got %+v",
			resources[0].AuthenticationEnabled)
	}

	if resources[0].SiprEnabled == nil || !*resources[0].SiprEnabled {
		t.Fatalf("expected sipr_enabled to come from portal detail, got %+v", resources[0].SiprEnabled)
	}

	if len(getPortalIDs) != 1 || getPortalIDs[0] != "portal-id" {
		t.Fatalf("expected GetPortal to be called once for portal-id, got %v", getPortalIDs)
	}
}

func TestMapAPIToDeclarativeResource(t *testing.T) {
	description := "API description"
	version := "v1"
	slug := "api-slug"

	api := kkComps.APIResponseSchema{
		ID:          "api-id",
		Name:        "api-name",
		Description: &description,
		Version:     &version,
		Slug:        &slug,
		Labels: map[string]string{
			decllabels.NamespaceKey: "team-beta",
			decllabels.ProtectedKey: decllabels.TrueValue,
			"feature":               "payments",
		},
	}

	resource := declexport.MapAPIToDeclarativeResource(api)

	if resource.Ref != api.ID {
		t.Fatalf("expected ref %q, got %q", api.ID, resource.Ref)
	}

	if resource.Name != api.Name {
		t.Fatalf("expected name %q, got %q", api.Name, resource.Name)
	}

	if resource.Description == nil || *resource.Description != description {
		t.Fatalf("expected description pointer with %q", description)
	}

	if resource.Version == nil || *resource.Version != version {
		t.Fatalf("expected version pointer with %q", version)
	}

	if resource.Slug == nil || *resource.Slug != slug {
		t.Fatalf("expected slug pointer with %q", slug)
	}

	requireKongctlMeta(t, resource.Kongctl, "team-beta", true)

	if len(resource.Labels) != 1 || resource.Labels["feature"] != "payments" {
		t.Fatalf("expected only user labels to remain, got %v", resource.Labels)
	}
}

func TestMapDashboardToDeclarativeResource(t *testing.T) {
	id := "dashboard-id"
	dashboard := kkComps.DashboardResponse{
		ID:   &id,
		Name: "API Summary",
		Definition: kkComps.Dashboard{
			Tiles: []kkComps.Tile{},
		},
		Labels: map[string]string{
			decllabels.NamespaceKey: "team-alpha",
			decllabels.ProtectedKey: decllabels.TrueValue,
			"team":                  "platform",
		},
	}

	resource := declexport.MapDashboardToDeclarativeResource(dashboard)

	if resource.Ref != id {
		t.Fatalf("expected ref %q, got %q", id, resource.Ref)
	}

	if resource.Name != dashboard.Name {
		t.Fatalf("expected name %q, got %q", dashboard.Name, resource.Name)
	}

	if resource.Definition.Tiles == nil || len(resource.Definition.Tiles) != 0 {
		t.Fatalf("expected definition tiles to be preserved, got %v", resource.Definition.Tiles)
	}

	requireKongctlMeta(t, resource.Kongctl, "team-alpha", true)

	if len(resource.Labels) != 1 || resource.Labels["team"] != "platform" {
		t.Fatalf("expected only user labels to remain, got %v", resource.Labels)
	}
}

func TestMapAIGatewayToDeclarativeResource(t *testing.T) {
	description := "AI Gateway description"
	gateway := kkComps.AIGateway{
		ID:          "ai-gateway-id",
		DisplayName: "AI Gateway",
		Name:        "sdk-name",
		Description: &description,
		ManagedBy:   map[string]string{"tool": "kongctl"},
		ProxyUrls: []kkComps.AIGatewayProxyURL{
			{Host: "proxy.example.com", Port: 443, Protocol: "https"},
		},
		Labels: map[string]string{
			decllabels.NamespaceKey: "team-ai",
			decllabels.ProtectedKey: decllabels.TrueValue,
			"owner":                 "platform",
		},
	}

	resource := declexport.MapAIGatewayToDeclarativeResource(gateway)
	if len(resource.ManagedBy) != 0 {
		t.Fatalf("expected reserved managed_by metadata to be omitted, got %v", resource.ManagedBy)
	}

	if resource.Ref != gateway.ID {
		t.Fatalf("expected ref %q, got %q", gateway.ID, resource.Ref)
	}
	if resource.DisplayName != gateway.DisplayName {
		t.Fatalf("expected display name %q, got %q", gateway.DisplayName, resource.DisplayName)
	}
	if resource.Name != gateway.Name {
		t.Fatalf("expected name %q, got %q", gateway.Name, resource.Name)
	}
	if resource.Description == nil || *resource.Description != description {
		t.Fatalf("expected description pointer with %q", description)
	}
	if len(resource.ProxyUrls) != 1 || resource.ProxyUrls[0].Host != "proxy.example.com" {
		t.Fatalf("expected proxy URL to be preserved, got %v", resource.ProxyUrls)
	}
	if len(resource.Labels) != 1 || resource.Labels["owner"] != "platform" {
		t.Fatalf("expected only user labels to remain, got %v", resource.Labels)
	}
	if resource.Kongctl == nil || resource.Kongctl.Namespace == nil || *resource.Kongctl.Namespace != "team-ai" {
		t.Fatalf("expected namespace metadata to be preserved, got %#v", resource.Kongctl)
	}
	if resource.Kongctl.Protected == nil || !*resource.Kongctl.Protected {
		t.Fatalf("expected protected metadata to be preserved, got %#v", resource.Kongctl)
	}
}

func TestAIGatewayDeploymentTypeDumpBehavior(t *testing.T) {
	tests := []struct {
		name             string
		deploymentType   kkComps.DeploymentType
		wantAfterOmitAPI bool
	}{
		{name: "hybrid default", deploymentType: kkComps.DeploymentTypeHybrid},
		{name: "managed", deploymentType: kkComps.DeploymentTypeManaged, wantAfterOmitAPI: true},
		{name: "serverless", deploymentType: kkComps.DeploymentTypeServerless, wantAfterOmitAPI: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resource := declexport.MapAIGatewayToDeclarativeResource(kkComps.AIGateway{
				ID:             "ai-gateway-id",
				Name:           "ai-gateway",
				DisplayName:    "AI Gateway",
				DeploymentType: test.deploymentType.ToPointer(),
			})
			output := declarativeDumpOutput{
				ResourceSet: declresources.ResourceSet{AIGateways: []declresources.AIGatewayResource{resource}},
			}

			normal, err := yaml.Marshal(output)
			if err != nil {
				t.Fatalf("marshal normal dump: %v", err)
			}
			deploymentLine := "deployment_type: " + string(test.deploymentType)
			if !strings.Contains(string(normal), deploymentLine) {
				t.Fatalf("normal dump does not contain %q:\n%s", deploymentLine, normal)
			}

			withoutAPIDefaults, err := declresources.OmitAPIDefaults(normal)
			if err != nil {
				t.Fatalf("omit API defaults: %v", err)
			}
			if got := strings.Contains(string(withoutAPIDefaults), deploymentLine); got != test.wantAfterOmitAPI {
				t.Fatalf(
					"deployment type presence after omitting API defaults = %t, want %t:\n%s",
					got,
					test.wantAfterOmitAPI,
					withoutAPIDefaults,
				)
			}
		})
	}
}

func TestBuildDeclarativeDefaults(t *testing.T) {
	if buildDeclarativeDefaults("") != nil {
		t.Fatalf("expected nil defaults when namespace is empty")
	}

	defaults := buildDeclarativeDefaults("shared")
	if defaults == nil || defaults.Kongctl == nil || defaults.Kongctl.Namespace == nil {
		t.Fatalf("expected defaults to include kongctl namespace")
	}

	if *defaults.Kongctl.Namespace != "shared" {
		t.Fatalf("expected namespace 'shared', got %q", *defaults.Kongctl.Namespace)
	}
}

func TestMapAuthStrategyToDeclarativeResource_KeyAuth(t *testing.T) {
	strategyID := "key-auth-id"
	strategy := kkComps.CreateAppAuthStrategyKeyAuth(
		kkComps.AppAuthStrategyKeyAuthResponseAppAuthStrategyKeyAuthResponse{
			ID:          strategyID,
			Name:        "key-auth",
			DisplayName: "Key Auth",
			Configs: kkComps.AppAuthStrategyKeyAuthResponseAppAuthStrategyConfigs{
				KeyAuth: kkComps.AppAuthStrategyConfigKeyAuth{KeyNames: []string{"apikey"}},
			},
			Labels: map[string]string{
				decllabels.NamespaceKey: "default",
				"tier":                  "gold",
			},
		},
	)

	resource, err := declexport.MapAuthStrategyToDeclarativeResource(strategy)
	if err != nil {
		t.Fatalf("unexpected error mapping key auth strategy: %v", err)
	}

	if resource.Ref != strategyID {
		t.Fatalf("expected ref %q, got %q", strategyID, resource.Ref)
	}

	if resource.Type != kkComps.CreateAppAuthStrategyRequestTypeKeyAuth {
		t.Fatalf("expected type key_auth, got %s", resource.Type)
	}

	if resource.AppAuthStrategyKeyAuthRequest == nil {
		t.Fatalf("expected key auth request to be populated")
	}

	if resource.AppAuthStrategyKeyAuthRequest.Name != "key-auth" {
		t.Fatalf("expected name to be preserved")
	}

	configs := resource.AppAuthStrategyKeyAuthRequest.Configs.KeyAuth.KeyNames
	if len(configs) != 1 || configs[0] != "apikey" {
		t.Fatalf("expected key names to be preserved, got %v", configs)
	}

	requireKongctlMeta(t, resource.Kongctl, "default", false)

	labels := resource.AppAuthStrategyKeyAuthRequest.Labels
	if len(labels) != 1 || labels["tier"] != "gold" {
		t.Fatalf("expected only user labels to remain, got %v", labels)
	}

	if _, exists := resource.AppAuthStrategyKeyAuthRequest.Labels[decllabels.NamespaceKey]; exists {
		t.Fatalf("expected namespace label to be stripped")
	}

	yamlBytes, err := yaml.Marshal(resource)
	if err != nil {
		t.Fatalf("failed to marshal auth strategy to yaml: %v", err)
	}

	if !strings.Contains(string(yamlBytes), "ref: "+strategyID) {
		t.Fatalf("expected yaml to include ref %q, got:\n%s", strategyID, string(yamlBytes))
	}
}

func TestMapAuthStrategyToDeclarativeResource_OIDC(t *testing.T) {
	strategyID := "oidc-id"
	strategy := kkComps.CreateAppAuthStrategyOpenidConnect(
		kkComps.AppAuthStrategyOpenIDConnectResponseAppAuthStrategyOpenIDConnectResponse{
			ID:          strategyID,
			Name:        "oidc",
			DisplayName: "OIDC",
			Configs: kkComps.AppAuthStrategyOpenIDConnectResponseAppAuthStrategyConfigs{
				OpenidConnect: kkComps.AppAuthStrategyConfigOpenIDConnect{
					Issuer:          "https://issuer.example.com",
					CredentialClaim: []string{"sub"},
				},
			},
			DcrProvider: &kkComps.AppAuthStrategyOpenIDConnectResponseAppAuthStrategyDcrProvider{ID: "provider-123"},
			Labels: map[string]string{
				decllabels.NamespaceKey: "default",
				"team":                  "identity",
			},
		},
	)

	resource, err := declexport.MapAuthStrategyToDeclarativeResource(strategy)
	if err != nil {
		t.Fatalf("unexpected error mapping oidc strategy: %v", err)
	}

	if resource.Ref != strategyID {
		t.Fatalf("expected ref %q, got %q", strategyID, resource.Ref)
	}

	if resource.Type != kkComps.CreateAppAuthStrategyRequestTypeOpenidConnect {
		t.Fatalf("expected type openid_connect, got %s", resource.Type)
	}

	if resource.AppAuthStrategyOpenIDConnectRequest == nil {
		t.Fatalf("expected oidc request to be populated")
	}

	if resource.AppAuthStrategyOpenIDConnectRequest.Name != "oidc" {
		t.Fatalf("expected name to be preserved")
	}

	providerID := resource.AppAuthStrategyOpenIDConnectRequest.DcrProviderID
	if providerID == nil || *providerID != "provider-123" {
		t.Fatalf("expected DCR provider ID to be preserved")
	}

	labels := resource.AppAuthStrategyOpenIDConnectRequest.Labels
	if len(labels) != 1 || labels["team"] != "identity" {
		t.Fatalf("expected only user labels to remain, got %v", labels)
	}

	requireKongctlMeta(t, resource.Kongctl, "default", false)

	yamlBytes, err := yaml.Marshal(resource)
	if err != nil {
		t.Fatalf("failed to marshal oidc strategy to yaml: %v", err)
	}

	if !strings.Contains(string(yamlBytes), "ref: "+strategyID) {
		t.Fatalf("expected yaml to include ref %q, got:\n%s", strategyID, string(yamlBytes))
	}
}

func TestValidateFilterOptions(t *testing.T) {
	tests := []struct {
		name    string
		filter  filterOptions
		wantErr bool
	}{
		{name: "no filter", filter: filterOptions{}, wantErr: false},
		{name: "name only", filter: filterOptions{name: "my-portal"}, wantErr: false},
		{name: "id only", filter: filterOptions{id: "abc-123"}, wantErr: false},
		{name: "both set", filter: filterOptions{name: "x", id: "y"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateFilterOptions(tt.filter)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateFilterOptions() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestParseFilterName(t *testing.T) {
	tests := []struct {
		input  string
		wantOp string
		wantV  string
	}{
		{input: "my-portal", wantOp: "eq", wantV: "my-portal"},
		{input: "*portal*", wantOp: "contains", wantV: "portal"},
		{input: "*portal", wantOp: "contains", wantV: "portal"},
		{input: "portal*", wantOp: "contains", wantV: "portal"},
		{input: "***portal***", wantOp: "contains", wantV: "portal"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			op, val := parseFilterName(tt.input)
			if op != tt.wantOp || val != tt.wantV {
				t.Fatalf("parseFilterName(%q) = (%q, %q), want (%q, %q)",
					tt.input, op, val, tt.wantOp, tt.wantV)
			}
		})
	}
}

func TestFilterOptionsHasFilter(t *testing.T) {
	if (filterOptions{}).hasFilter() {
		t.Fatal("empty filter should return false")
	}
	if !(filterOptions{name: "x"}).hasFilter() {
		t.Fatal("filter with name should return true")
	}
	if !(filterOptions{id: "x"}).hasFilter() {
		t.Fatal("filter with id should return true")
	}
}

func TestNormalizeResourceListMapsSupportedAliases(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{input: "dashboard", want: []string{"analytics.dashboards"}},
		{input: "dashboards", want: []string{"analytics.dashboards"}},
		{input: "analytics.dashboard", want: []string{"analytics.dashboards"}},
		{input: "analytics.dashboards", want: []string{"analytics.dashboards"}},
		{input: "organization.teams,dashboards", want: []string{"organization.teams", "analytics.dashboards"}},
		{input: "ai-gateway", want: []string{"ai_gateways"}},
		{input: "ai-gateways", want: []string{"ai_gateways"}},
		{input: "aigw", want: []string{"ai_gateways"}},
		{input: "ai_gateways,analytics.dashboards", want: []string{"ai_gateways", "analytics.dashboards"}},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := normalizeResourceList(tt.input, declarativeAllowedResources)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("expected %v, got %v", tt.want, got)
			}
		})
	}
}

func TestNormalizeResourceListRejectsAIGatewayChildren(t *testing.T) {
	resources := []string{
		"ai-gateway-model-provider",
		"ai-gateway-model-providers",
		"ai_gateway_model_provider",
		"ai_gateway_model_providers",
		"ai-gateway-auth-strategy",
		"ai-gateway-auth-strategies",
		"ai_gateway_auth_strategy",
		"ai_gateway_auth_strategies",
		"ai-gateway-policy",
		"ai-gateway-policies",
		"ai_gateway_policy",
		"ai_gateway_policies",
		"ai-gateway-agent",
		"ai-gateway-agents",
		"ai_gateway_agent",
		"ai_gateway_agents",
		"ai-gateway-consumer",
		"ai-gateway-consumers",
		"ai_gateway_consumer",
		"ai_gateway_consumers",
		"ai-gateway-consumer-credential",
		"ai-gateway-consumer-credentials",
		"ai_gateway_consumer_credential",
		"ai_gateway_consumer_credentials",
		"ai-gateway-consumer-group",
		"ai-gateway-consumer-groups",
		"ai_gateway_consumer_group",
		"ai_gateway_consumer_groups",
		"ai-gateway-model",
		"ai-gateway-models",
		"ai_gateway_model",
		"ai_gateway_models",
		"ai-gateway-mcp-server",
		"ai-gateway-mcp-servers",
		"ai_gateway_mcp_server",
		"ai_gateway_mcp_servers",
		"ai-gateway-config-store",
		"ai-gateway-config-stores",
		"ai_gateway_config_store",
		"ai_gateway_config_stores",
		"aigw-config-store",
		"ai-gateway-vault",
		"ai-gateway-vaults",
		"ai_gateway_vault",
		"ai_gateway_vaults",
		"ai-gateway-data-plane-certificate",
		"ai-gateway-data-plane-certificates",
		"ai_gateway_data_plane_certificate",
		"ai_gateway_data_plane_certificates",
		"aigw-dpc",
		"aigw-dpcs",
	}

	for _, resource := range resources {
		t.Run(resource, func(t *testing.T) {
			if _, err := normalizeResourceList(resource, declarativeAllowedResources); err == nil {
				t.Fatalf("expected %q to be rejected", resource)
			}
		})
	}
}

func TestFilterByNameOrID(t *testing.T) {
	portals := []declresources.PortalResource{
		{BaseResource: declresources.BaseResource{Ref: "id-1"}, CreatePortal: kkComps.CreatePortal{Name: "alpha"}},
		{BaseResource: declresources.BaseResource{Ref: "id-2"}, CreatePortal: kkComps.CreatePortal{Name: "beta"}},
		{BaseResource: declresources.BaseResource{Ref: "id-3"}, CreatePortal: kkComps.CreatePortal{Name: "alpha-dev"}},
	}
	accessor := func(p declresources.PortalResource) (string, string) { return p.Name, p.Ref }

	t.Run("no filter", func(t *testing.T) {
		result := filterByNameOrID(portals, filterOptions{}, accessor)
		if len(result) != 3 {
			t.Fatalf("expected 3 results, got %d", len(result))
		}
	})

	t.Run("exact name match", func(t *testing.T) {
		result := filterByNameOrID(portals, filterOptions{name: "alpha"}, accessor)
		if len(result) != 1 || result[0].Name != "alpha" {
			t.Fatalf("expected [alpha], got %v", result)
		}
	})

	t.Run("contains name match", func(t *testing.T) {
		result := filterByNameOrID(portals, filterOptions{name: "*alpha*"}, accessor)
		if len(result) != 2 {
			t.Fatalf("expected 2 results for *alpha*, got %d", len(result))
		}
	})

	t.Run("id match", func(t *testing.T) {
		result := filterByNameOrID(portals, filterOptions{id: "id-2"}, accessor)
		if len(result) != 1 || result[0].Name != "beta" {
			t.Fatalf("expected [beta], got %v", result)
		}
	})

	t.Run("no match", func(t *testing.T) {
		result := filterByNameOrID(portals, filterOptions{name: "gamma"}, accessor)
		if len(result) != 0 {
			t.Fatalf("expected 0 results, got %d", len(result))
		}
	})
}

func TestRunDeclarativeDumpRejectsIncompleteOrganizationTeamRoles(t *testing.T) {
	for _, failure := range []string{"later page error", "empty page", "repeated ID", "missing metadata"} {
		t.Run(failure, func(t *testing.T) {
			calls := 0
			roleAPI := &dumpTeamRolesStub{
				list: func(_ context.Context, _ string, _, page int64) (*kkComps.AssignedRoleCollection, error) {
					calls++
					if page == 2 {
						switch failure {
						case "later page error":
							return nil, fmt.Errorf("upstream unavailable")
						case "empty page":
							return &kkComps.AssignedRoleCollection{
								Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 2}},
							}, nil
						case "missing metadata":
							return &kkComps.AssignedRoleCollection{}, nil
						}
					}
					return &kkComps.AssignedRoleCollection{
						Data: []kkComps.AssignedRole{{ID: new("role-1")}},
						Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 2}},
					}, nil
				},
			}
			sdk := &helpers.MockKonnectSDK{
				CPAPIFactory:                 func() helpers.ControlPlaneAPI { return nil },
				OrganizationTeamRolesFactory: func() helpers.OrganizationTeamRolesAPI { return roleAPI },
				OrganizationTeamFactory: func() helpers.OrganizationTeamAPI {
					return runDumpOrganizationTeamAPIStub{
						list: func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error) {
							return &kkOps.ListTeamsResponse{
								TeamCollectionResponse: &kkComps.TeamCollectionResponse{
									Data: []kkComps.TeamResponse{
										{ID: "team-1", Name: "team"},
									}, Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
								},
							}, nil
						},
					}
				},
			}
			var output bytes.Buffer
			helper := &cmdtest.MockHelper{
				GetStreamsMock:    func() *iostreams.IOStreams { return &iostreams.IOStreams{Out: &output} },
				GetConfigMock:     func() (config.Hook, error) { return &configtest.MockConfigHook{}, nil },
				GetLoggerMock:     func() (*slog.Logger, error) { return slog.New(slog.NewTextHandler(io.Discard, nil)), nil },
				GetContextMock:    func() context.Context { return t.Context() },
				GetKonnectSDKMock: func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) { return sdk, nil },
			}
			path := filepath.Join(t.TempDir(), "dump.yaml")
			require.NoError(t, os.WriteFile(path, []byte("original file"), 0o600))
			err := runDeclarativeDump(
				helper,
				declarativeOptions{
					resources:             []string{"organization.teams"},
					includeChildResources: true,
					outputFile:            path,
				},
			)
			require.ErrorContains(t, err, "failed to load organization team roles")
			require.Equal(t, 2, calls)
			require.Empty(t, output.String())
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, "original file", string(data))
		})
	}
}
