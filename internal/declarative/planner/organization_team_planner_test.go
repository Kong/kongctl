package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"

	"github.com/stretchr/testify/require"
)

type organizationTeamAPIStub struct {
	listOrganizationTeams func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error)
}

type organizationTeamRolesAPIStub struct {
	listTeamRoles func(
		context.Context,
		string,
		*kkOps.ListTeamRolesQueryParamFilter,
		...kkOps.Option,
	) (*kkOps.ListTeamRolesResponse, error)
	listUserRoles func(
		context.Context,
		string,
		*kkOps.ListUserRolesQueryParamFilter,
		...kkOps.Option,
	) (*kkOps.ListUserRolesResponse, error)
}

func (s *organizationTeamRolesAPIStub) ListTeamRolesPage(
	ctx context.Context, teamID string, _, _ int64,
) (*kkComps.AssignedRoleCollection, error) {
	response, err := s.ListTeamRoles(ctx, teamID, nil)
	if err != nil || response == nil {
		return nil, err
	}
	return response.AssignedRoleCollection, nil
}

type systemAccountRolesAPIStub struct {
	listSystemAccountRoles func(
		context.Context,
		string,
		*kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
		...kkOps.Option,
	) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error)
}

type organizationTeamMembershipAPIStub struct {
	listUserTeams func(
		context.Context,
		kkOps.ListUserTeamsRequest,
		...kkOps.Option,
	) (*kkOps.ListUserTeamsResponse, error)
}

type systemAccountTeamMembershipAPIStub struct {
	listSystemAccountTeams func(
		context.Context,
		kkOps.GetSystemAccountsAccountIDTeamsRequest,
		...kkOps.Option,
	) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error)
}

func (s *organizationTeamAPIStub) ListOrganizationTeams(
	ctx context.Context,
	req kkOps.ListTeamsRequest,
) (*kkOps.ListTeamsResponse, error) {
	if s.listOrganizationTeams != nil {
		return s.listOrganizationTeams(ctx, req)
	}
	return &kkOps.ListTeamsResponse{
		TeamCollectionResponse: &kkComps.TeamCollectionResponse{
			Data: []kkComps.TeamResponse{},
			Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 0}},
		},
	}, nil
}

func (s *organizationTeamAPIStub) GetOrganizationTeam(
	_ context.Context,
	_ string,
) (*kkOps.GetTeamResponse, error) {
	return nil, fmt.Errorf("GetOrganizationTeam not implemented")
}

func (s *organizationTeamAPIStub) CreateOrganizationTeam(
	_ context.Context,
	_ *kkComps.CreateTeam,
) (*kkOps.CreateTeamResponse, error) {
	return nil, fmt.Errorf("CreateOrganizationTeam not implemented")
}

func (s *organizationTeamAPIStub) UpdateOrganizationTeam(
	_ context.Context,
	_ string,
	_ *kkComps.UpdateTeam,
) (*kkOps.UpdateTeamResponse, error) {
	return nil, fmt.Errorf("UpdateOrganizationTeam not implemented")
}

func (s *organizationTeamAPIStub) DeleteOrganizationTeam(
	_ context.Context,
	_ string,
) (*kkOps.DeleteTeamResponse, error) {
	return nil, fmt.Errorf("DeleteOrganizationTeam not implemented")
}

func (s *organizationTeamRolesAPIStub) ListTeamRoles(
	ctx context.Context,
	teamID string,
	filter *kkOps.ListTeamRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.ListTeamRolesResponse, error) {
	if s.listTeamRoles != nil {
		return s.listTeamRoles(ctx, teamID, filter, opts...)
	}
	return &kkOps.ListTeamRolesResponse{AssignedRoleCollection: assignedRoleCollection()}, nil
}

func (s *organizationTeamRolesAPIStub) ListUserRoles(
	ctx context.Context,
	userID string,
	filter *kkOps.ListUserRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.ListUserRolesResponse, error) {
	if s.listUserRoles != nil {
		return s.listUserRoles(ctx, userID, filter, opts...)
	}
	return &kkOps.ListUserRolesResponse{AssignedRoleCollection: assignedRoleCollection()}, nil
}

func (s *organizationTeamRolesAPIStub) TeamsAssignRole(
	_ context.Context,
	_ string,
	_ *kkComps.AssignRole,
	_ ...kkOps.Option,
) (*kkOps.TeamsAssignRoleResponse, error) {
	return nil, fmt.Errorf("TeamsAssignRole not implemented")
}

func (s *organizationTeamRolesAPIStub) TeamsRemoveRole(
	_ context.Context,
	_ string,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.TeamsRemoveRoleResponse, error) {
	return nil, fmt.Errorf("TeamsRemoveRole not implemented")
}

func (s *organizationTeamRolesAPIStub) UsersAssignRole(
	_ context.Context,
	_ string,
	_ *kkComps.AssignRole,
	_ ...kkOps.Option,
) (*kkOps.UsersAssignRoleResponse, error) {
	return nil, fmt.Errorf("UsersAssignRole not implemented")
}

func (s *organizationTeamRolesAPIStub) UsersRemoveRole(
	_ context.Context,
	_ string,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.UsersRemoveRoleResponse, error) {
	return nil, fmt.Errorf("UsersRemoveRole not implemented")
}

func (s *systemAccountRolesAPIStub) ListSystemAccountRoles(
	ctx context.Context,
	accountID string,
	filter *kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error) {
	if s.listSystemAccountRoles != nil {
		return s.listSystemAccountRoles(ctx, accountID, filter, opts...)
	}
	return &kkOps.GetSystemAccountsAccountIDAssignedRolesResponse{
		AssignedRoleCollection: assignedRoleCollection(),
	}, nil
}

func (s *systemAccountRolesAPIStub) AssignSystemAccountRole(
	_ context.Context,
	_ string,
	_ *kkComps.AssignRole,
	_ ...kkOps.Option,
) (*kkOps.PostSystemAccountsAccountIDAssignedRolesResponse, error) {
	return nil, fmt.Errorf("AssignSystemAccountRole not implemented")
}

func (s *systemAccountRolesAPIStub) RemoveSystemAccountRole(
	_ context.Context,
	_ string,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.DeleteSystemAccountsAccountIDAssignedRolesRoleIDResponse, error) {
	return nil, fmt.Errorf("RemoveSystemAccountRole not implemented")
}

func (s *organizationTeamMembershipAPIStub) ListTeamUsers(
	_ context.Context,
	_ kkOps.ListTeamUsersRequest,
	_ ...kkOps.Option,
) (*kkOps.ListTeamUsersResponse, error) {
	return nil, fmt.Errorf("ListTeamUsers not implemented")
}

func (s *organizationTeamMembershipAPIStub) ListUserTeams(
	ctx context.Context,
	req kkOps.ListUserTeamsRequest,
	opts ...kkOps.Option,
) (*kkOps.ListUserTeamsResponse, error) {
	if s.listUserTeams != nil {
		return s.listUserTeams(ctx, req, opts...)
	}
	return &kkOps.ListUserTeamsResponse{UserTeamMembershipCollection: userTeamMembershipCollection()}, nil
}

func (s *organizationTeamMembershipAPIStub) AddUserToTeam(
	_ context.Context,
	_ string,
	_ *kkComps.AddUserToTeam,
	_ ...kkOps.Option,
) (*kkOps.AddUserToTeamResponse, error) {
	return nil, fmt.Errorf("AddUserToTeam not implemented")
}

func (s *organizationTeamMembershipAPIStub) RemoveUserFromTeam(
	_ context.Context,
	_ string,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.RemoveUserFromTeamResponse, error) {
	return nil, fmt.Errorf("RemoveUserFromTeam not implemented")
}

func (s *systemAccountTeamMembershipAPIStub) ListSystemAccountTeams(
	ctx context.Context,
	req kkOps.GetSystemAccountsAccountIDTeamsRequest,
	opts ...kkOps.Option,
) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
	if s.listSystemAccountTeams != nil {
		return s.listSystemAccountTeams(ctx, req, opts...)
	}
	return &kkOps.GetSystemAccountsAccountIDTeamsResponse{TeamCollection: teamCollection()}, nil
}

func (s *systemAccountTeamMembershipAPIStub) AddSystemAccountToTeam(
	_ context.Context,
	_ string,
	_ *kkComps.AddSystemAccountToTeam,
	_ ...kkOps.Option,
) (*kkOps.PostTeamsTeamIDSystemAccountsResponse, error) {
	return nil, fmt.Errorf("AddSystemAccountToTeam not implemented")
}

func (s *systemAccountTeamMembershipAPIStub) RemoveSystemAccountFromTeam(
	_ context.Context,
	_ string,
	_ string,
	_ ...kkOps.Option,
) (*kkOps.DeleteTeamsTeamIDSystemAccountsAccountIDResponse, error) {
	return nil, fmt.Errorf("RemoveSystemAccountFromTeam not implemented")
}

func discardPlannerLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func plannerNamespaceMeta(namespace string) *resources.KongctlMeta {
	return &resources.KongctlMeta{Namespace: &namespace}
}

func teamCollection(teams ...kkComps.Team) *kkComps.TeamCollection {
	return &kkComps.TeamCollection{
		Data: teams,
		Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: float64(len(teams))}},
	}
}

func userTeamMembershipCollection(teams ...kkComps.Team) *kkComps.UserTeamMembershipCollection {
	memberships := make([]kkComps.UserTeamMembership, 0, len(teams))
	for _, team := range teams {
		memberships = append(memberships, kkComps.UserTeamMembership{
			ID: getString(team.ID), Name: getString(team.Name),
		})
	}
	return &kkComps.UserTeamMembershipCollection{
		Data: memberships,
		Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: float64(len(teams))}},
	}
}

func assignedRoleCollection(roles ...kkComps.AssignedRole) *kkComps.AssignedRoleCollection {
	return &kkComps.AssignedRoleCollection{
		Data: roles,
		Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: float64(len(roles))}},
	}
}

func assignedRole(id, roleName, entityID, entityTypeName string) kkComps.AssignedRole {
	region := kkComps.AssignedRoleEntityRegion("us")
	return kkComps.AssignedRole{
		ID:             &id,
		RoleName:       &roleName,
		EntityID:       &entityID,
		EntityTypeName: &entityTypeName,
		EntityRegion:   &region,
	}
}

func TestOrganizationTeamExternalConfigContributesExternalNamespace(t *testing.T) {
	planner := &Planner{}
	rs := &resources.ResourceSet{
		OrganizationTeams: []resources.OrganizationTeamResource{
			{
				BaseResource: resources.BaseResource{Ref: "external-team"},
				CreateTeam:   kkComps.CreateTeam{Name: "External Team"},
				External:     &resources.ExternalBlock{ID: "team-123"},
			},
		},
		OrganizationTeamRoles: []resources.OrganizationTeamRoleResource{
			{
				Ref:            "external-team-admin",
				Team:           "external-team",
				RoleName:       "Admin",
				EntityID:       "*",
				EntityTypeName: "APIs",
				EntityRegion:   "us",
			},
		},
	}

	namespaces := planner.getResourceNamespaces(rs)
	require.Equal(t, []string{resources.NamespaceExternal}, namespaces)
}

func TestOrganizationTeamRoleSyncDeletesStaleRoleFromExternalTeam(t *testing.T) {
	const (
		teamRef = "external-team"
		teamID  = "team-123"
	)

	team := resources.OrganizationTeamResource{
		BaseResource: resources.BaseResource{Ref: teamRef},
		CreateTeam:   kkComps.CreateTeam{Name: "External Team"},
		External:     &resources.ExternalBlock{ID: teamID},
	}
	scope := resources.NewSyncScope()
	scope.AddChild(
		resources.ResourceTypeOrganizationTeam,
		teamRef,
		resources.ResourceTypeOrganizationTeamRole,
	)
	resourceSet := &resources.ResourceSet{
		OrganizationTeams: []resources.OrganizationTeamResource{team},
		SyncScope:         scope,
	}
	client := state.NewClient(state.ClientConfig{
		OrganizationTeamRolesAPI: &organizationTeamRolesAPIStub{
			listTeamRoles: func(
				_ context.Context,
				gotTeamID string,
				_ *kkOps.ListTeamRolesQueryParamFilter,
				_ ...kkOps.Option,
			) (*kkOps.ListTeamRolesResponse, error) {
				require.Equal(t, teamID, gotTeamID)
				return &kkOps.ListTeamRolesResponse{
					AssignedRoleCollection: assignedRoleCollection(
						assignedRole("stale-role-123", "Admin", "*", "APIs"),
					),
				}, nil
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = resourceSet
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeSync)

	err := teamPlanner.planOrganizationTeamRoleChanges(
		t.Context(),
		resources.NamespaceExternal,
		resourceSet.OrganizationTeams,
		map[string]state.OrganizationTeam{},
		plan,
	)

	require.NoError(t, err)
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ActionDelete, plan.Changes[0].Action)
	require.Equal(t, ResourceTypeOrganizationTeamRole, plan.Changes[0].ResourceType)
	require.Equal(t, teamID, plan.Changes[0].Parent.ID)
}

func TestOrganizationTeamRoleDeleteUsesUniqueCompositeRef(t *testing.T) {
	planner := NewPlanner(nil, nil)
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeSync)

	teamPlanner.planOrganizationTeamRoleDelete(
		"default",
		"api-admins",
		"API Admins",
		"team-123",
		state.OrganizationTeamRole{
			ID:             "role-1",
			RoleName:       "Admin",
			EntityID:       "api-1",
			EntityTypeName: "APIs",
			EntityRegion:   "us",
		},
		plan,
	)
	teamPlanner.planOrganizationTeamRoleDelete(
		"default",
		"api-admins",
		"API Admins",
		"team-123",
		state.OrganizationTeamRole{
			ID:             "role-2",
			RoleName:       "Admin",
			EntityID:       "api-2",
			EntityTypeName: "APIs",
			EntityRegion:   "us",
		},
		plan,
	)

	require.Len(t, plan.Changes, 2)
	require.NotEqual(t, plan.Changes[0].ResourceRef, plan.Changes[1].ResourceRef)
	require.NotEqual(t, plan.Changes[0].ID, plan.Changes[1].ID)
	require.Equal(t, "api-admins|Admin|api-1|APIs|us", plan.Changes[0].ResourceRef)
	require.Equal(t, "api-admins|Admin|api-2|APIs|us", plan.Changes[1].ResourceRef)
}

func TestOrganizationUserAssignmentPlansCreateChanges(t *testing.T) {
	planner := NewPlanner(nil, nil)
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeApply)

	teamPlanner.planOrganizationUserTeamMembershipCreate(
		"default",
		"alice",
		"user-123",
		"alice-platform-team",
		"platform-team",
		"team-123",
		"Platform Engineering",
		plan,
	)
	teamPlanner.planOrganizationUserRoleCreate(
		"default",
		"alice",
		"user-123",
		resources.OrganizationUserRoleResource{
			Ref:            "alice-products-viewer",
			User:           "alice",
			RoleName:       "Viewer",
			EntityID:       "__REF__:products-api#id",
			EntityTypeName: "APIs",
			EntityRegion:   "us",
		},
		plan,
	)

	require.Len(t, plan.Changes, 2)
	require.Equal(t, ResourceTypeOrganizationUserTeamMembership, plan.Changes[0].ResourceType)
	require.Equal(t, "user-123", plan.Changes[0].References[FieldUserID].ID)
	require.Equal(t, "team-123", plan.Changes[0].References[FieldTeamID].ID)
	require.Equal(t, ResourceTypeOrganizationUserRole, plan.Changes[1].ResourceType)
	require.Equal(t, "alice-products-viewer", plan.Changes[1].ResourceRef)
	require.Equal(t, "__REF__:products-api#id", plan.Changes[1].References[FieldEntityID].Ref)
}

func TestOrganizationUserTeamMembershipSyncDeletesScopedTeamForSelectorInDifferentNamespace(t *testing.T) {
	const (
		namespace = "team-namespace"
		userID    = "user-123"
		teamID    = "team-123"
		teamName  = "Platform Engineering"
	)
	teamIDValue := teamID
	teamNameValue := teamName

	user := resources.OrganizationUserResource{Ref: "alice", Email: "alice@example.com"}
	user.SetKonnectID(userID)

	resourceSet := &resources.ResourceSet{
		Organization: &resources.OrganizationResource{
			Users: []resources.OrganizationUserResource{user},
		},
		OrganizationTeams: []resources.OrganizationTeamResource{
			{
				BaseResource: resources.BaseResource{
					Ref:     "platform-team",
					Kongctl: plannerNamespaceMeta(namespace),
				},
				CreateTeam: kkComps.CreateTeam{Name: teamName},
			},
		},
	}

	var queriedUserIDs []string
	client := state.NewClient(state.ClientConfig{
		OrganizationMembershipAPI: &organizationTeamMembershipAPIStub{
			listUserTeams: func(
				_ context.Context,
				req kkOps.ListUserTeamsRequest,
				_ ...kkOps.Option,
			) (*kkOps.ListUserTeamsResponse, error) {
				queriedUserIDs = append(queriedUserIDs, req.UserID)
				return &kkOps.ListUserTeamsResponse{
					UserTeamMembershipCollection: userTeamMembershipCollection(kkComps.Team{
						ID:   &teamIDValue,
						Name: &teamNameValue,
					}),
				}, nil
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = resourceSet
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeSync)

	err := teamPlanner.planOrganizationUserTeamMembershipChanges(
		t.Context(),
		namespace,
		nil,
		map[string]state.OrganizationTeam{
			teamName: {TeamResponse: kkComps.TeamResponse{ID: teamIDValue, Name: teamNameValue}},
		},
		plan,
	)

	require.NoError(t, err)
	require.Equal(t, []string{userID}, queriedUserIDs)
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ActionDelete, plan.Changes[0].Action)
	require.Equal(t, ResourceTypeOrganizationUserTeamMembership, plan.Changes[0].ResourceType)
	require.Equal(t, "alice|team-123", plan.Changes[0].ResourceRef)
	require.Equal(t, namespace, plan.Changes[0].Namespace)
}

func TestOrganizationSystemAccountTeamMembershipSyncDeletesScopedTeamForSelectorInDifferentNamespace(t *testing.T) {
	const (
		namespace = "team-namespace"
		accountID = "account-123"
		teamID    = "team-123"
		teamName  = "Platform Engineering"
	)
	teamIDValue := teamID
	teamNameValue := teamName

	account := resources.OrganizationSystemAccountResource{Ref: "ci-bot", Name: "CI Bot"}
	account.SetKonnectID(accountID)

	resourceSet := &resources.ResourceSet{
		Organization: &resources.OrganizationResource{
			SystemAccounts: []resources.OrganizationSystemAccountResource{account},
		},
		OrganizationTeams: []resources.OrganizationTeamResource{
			{
				BaseResource: resources.BaseResource{
					Ref:     "platform-team",
					Kongctl: plannerNamespaceMeta(namespace),
				},
				CreateTeam: kkComps.CreateTeam{Name: teamName},
			},
		},
	}

	var queriedAccountIDs []string
	client := state.NewClient(state.ClientConfig{
		SystemAccountMembershipAPI: &systemAccountTeamMembershipAPIStub{
			listSystemAccountTeams: func(
				_ context.Context,
				req kkOps.GetSystemAccountsAccountIDTeamsRequest,
				_ ...kkOps.Option,
			) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
				queriedAccountIDs = append(queriedAccountIDs, req.AccountID)
				return &kkOps.GetSystemAccountsAccountIDTeamsResponse{
					TeamCollection: teamCollection(kkComps.Team{
						ID:   &teamIDValue,
						Name: &teamNameValue,
					}),
				}, nil
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = resourceSet
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeSync)

	err := teamPlanner.planOrganizationSystemAccountTeamMembershipChanges(
		t.Context(),
		namespace,
		nil,
		map[string]state.OrganizationTeam{
			teamName: {TeamResponse: kkComps.TeamResponse{ID: teamIDValue, Name: teamNameValue}},
		},
		plan,
	)

	require.NoError(t, err)
	require.Equal(t, []string{accountID}, queriedAccountIDs)
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ActionDelete, plan.Changes[0].Action)
	require.Equal(t, ResourceTypeOrganizationSystemAccountTeamMembership, plan.Changes[0].ResourceType)
	require.Equal(t, "ci-bot|team-123", plan.Changes[0].ResourceRef)
	require.Equal(t, namespace, plan.Changes[0].Namespace)
}

func TestOrganizationSystemAccountExternalTeamMembershipSync(t *testing.T) {
	const (
		accountID = "account-123"
		teamID    = "team-123"
		teamRef   = "external-team"
		teamName  = "External Team"
	)
	for _, removeMembership := range []bool{false, true} {
		t.Run(fmt.Sprintf("remove=%t", removeMembership), func(t *testing.T) {
			account := resources.OrganizationSystemAccountResource{Ref: "ci-bot", Name: "CI Bot"}
			account.SetKonnectID(accountID)
			team := resources.OrganizationTeamResource{
				BaseResource: resources.BaseResource{Ref: teamRef},
				CreateTeam:   kkComps.CreateTeam{Name: teamName},
				External: &resources.ExternalBlock{
					Selector: &resources.ExternalSelector{MatchFields: map[string]string{FieldName: teamName}},
				},
			}
			team.SetKonnectID(teamID)
			resourceSet := &resources.ResourceSet{
				Organization: &resources.OrganizationResource{
					SystemAccounts: []resources.OrganizationSystemAccountResource{account},
				},
				OrganizationTeams: []resources.OrganizationTeamResource{team},
			}
			if !removeMembership {
				memberships := []resources.OrganizationSystemAccountTeamMembershipResource{
					{Ref: "ci-bot-external-team", SystemAccount: account.Ref, Team: teamRef},
				}
				resourceSet.OrganizationSystemAccountTeamMemberships = memberships
			}
			client := state.NewClient(state.ClientConfig{
				SystemAccountMembershipAPI: &systemAccountTeamMembershipAPIStub{
					listSystemAccountTeams: func(
						_ context.Context,
						req kkOps.GetSystemAccountsAccountIDTeamsRequest,
						_ ...kkOps.Option,
					) (*kkOps.GetSystemAccountsAccountIDTeamsResponse, error) {
						require.Equal(t, accountID, req.AccountID)
						return &kkOps.GetSystemAccountsAccountIDTeamsResponse{
							TeamCollection: teamCollection(
								kkComps.Team{ID: new(teamID), Name: new(teamName)},
								kkComps.Team{ID: new("unrelated-team-123"), Name: new("Unrelated Team")},
							),
						}, nil
					},
				},
			})
			planner := NewPlanner(client, discardPlannerLogger())
			planner.resources = resourceSet
			teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
			plan := NewPlan("1.0", "test", PlanModeSync)

			err := teamPlanner.planOrganizationSystemAccountTeamMembershipChanges(
				t.Context(), resources.NamespaceExternal, resourceSet.OrganizationTeams,
				map[string]state.OrganizationTeam{}, plan,
			)
			require.NoError(t, err)
			if !removeMembership {
				require.Empty(t, plan.Changes)
				return
			}
			require.Len(t, plan.Changes, 1)
			require.Equal(t, ActionDelete, plan.Changes[0].Action)
			require.Equal(t, ResourceTypeOrganizationSystemAccountTeamMembership, plan.Changes[0].ResourceType)
			require.Equal(t, teamID, plan.Changes[0].References[FieldTeamID].ID)
			require.Equal(t, accountID, plan.Changes[0].References[FieldSystemAccountID].ID)
		})
	}
}

func TestOrganizationUserExternalTeamMembershipSync(t *testing.T) {
	const (
		userID   = "user-123"
		teamID   = "team-123"
		teamRef  = "external-team"
		teamName = "External Team"
	)
	for _, removeMembership := range []bool{false, true} {
		t.Run(fmt.Sprintf("remove=%t", removeMembership), func(t *testing.T) {
			user := resources.OrganizationUserResource{Ref: "alice", Email: "alice@example.com"}
			user.SetKonnectID(userID)
			team := resources.OrganizationTeamResource{
				BaseResource: resources.BaseResource{Ref: teamRef},
				CreateTeam:   kkComps.CreateTeam{Name: teamName},
				External: &resources.ExternalBlock{
					Selector: &resources.ExternalSelector{MatchFields: map[string]string{FieldName: teamName}},
				},
			}
			team.SetKonnectID(teamID)
			resourceSet := &resources.ResourceSet{
				Organization: &resources.OrganizationResource{
					Users: []resources.OrganizationUserResource{user},
				},
				OrganizationTeams: []resources.OrganizationTeamResource{team},
			}
			if !removeMembership {
				memberships := []resources.OrganizationUserTeamMembershipResource{
					{Ref: "alice-external-team", User: user.Ref, Team: teamRef},
				}
				resourceSet.OrganizationUserTeamMemberships = memberships
			}
			client := state.NewClient(state.ClientConfig{
				OrganizationMembershipAPI: &organizationTeamMembershipAPIStub{
					listUserTeams: func(
						_ context.Context,
						req kkOps.ListUserTeamsRequest,
						_ ...kkOps.Option,
					) (*kkOps.ListUserTeamsResponse, error) {
						require.Equal(t, userID, req.UserID)
						return &kkOps.ListUserTeamsResponse{
							UserTeamMembershipCollection: userTeamMembershipCollection(
								kkComps.Team{ID: new(teamID), Name: new(teamName)},
								kkComps.Team{ID: new("unrelated-team-123"), Name: new("Unrelated Team")},
							),
						}, nil
					},
				},
			})
			planner := NewPlanner(client, discardPlannerLogger())
			planner.resources = resourceSet
			teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
			plan := NewPlan("1.0", "test", PlanModeSync)

			err := teamPlanner.planOrganizationUserTeamMembershipChanges(
				t.Context(), resources.NamespaceExternal, resourceSet.OrganizationTeams,
				map[string]state.OrganizationTeam{}, plan,
			)
			require.NoError(t, err)
			if !removeMembership {
				require.Empty(t, plan.Changes)
				return
			}
			require.Len(t, plan.Changes, 1)
			require.Equal(t, ActionDelete, plan.Changes[0].Action)
			require.Equal(t, ResourceTypeOrganizationUserTeamMembership, plan.Changes[0].ResourceType)
			require.Equal(t, teamID, plan.Changes[0].References[FieldTeamID].ID)
			require.Equal(t, userID, plan.Changes[0].References[FieldUserID].ID)
		})
	}
}

func TestOrganizationTeamRolePortalEntityRefMatchesExistingRole(t *testing.T) {
	const (
		portalID = "portal-123"
		teamID   = "team-123"
	)

	portal := resources.PortalResource{
		BaseResource: resources.BaseResource{Ref: "developer-portal"},
		CreatePortal: kkComps.CreatePortal{
			Name: "Developer Portal",
		},
	}
	portal.SetKonnectID(portalID)
	team := resources.OrganizationTeamResource{
		BaseResource: resources.BaseResource{Ref: "platform-team"},
		CreateTeam:   kkComps.CreateTeam{Name: "Platform Team"},
	}
	team.SetKonnectID(teamID)

	resourceSet := &resources.ResourceSet{
		Portals:           []resources.PortalResource{portal},
		OrganizationTeams: []resources.OrganizationTeamResource{team},
		OrganizationTeamRoles: []resources.OrganizationTeamRoleResource{
			{
				Ref:            "platform-team-portal-viewer",
				Team:           "platform-team",
				RoleName:       "Viewer",
				EntityID:       "__REF__:developer-portal#id",
				EntityTypeName: "Portals",
				EntityRegion:   "us",
			},
		},
	}
	client := state.NewClient(state.ClientConfig{
		OrganizationTeamRolesAPI: &organizationTeamRolesAPIStub{
			listTeamRoles: func(
				_ context.Context,
				gotTeamID string,
				_ *kkOps.ListTeamRolesQueryParamFilter,
				_ ...kkOps.Option,
			) (*kkOps.ListTeamRolesResponse, error) {
				require.Equal(t, teamID, gotTeamID)
				return &kkOps.ListTeamRolesResponse{
					AssignedRoleCollection: assignedRoleCollection(
						assignedRole("role-123", "Viewer", portalID, "Portals"),
					),
				}, nil
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = resourceSet
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeApply)

	err := teamPlanner.planOrganizationTeamRoleChanges(
		t.Context(),
		"default",
		resourceSet.OrganizationTeams,
		map[string]state.OrganizationTeam{},
		plan,
	)

	require.NoError(t, err)
	require.Empty(t, plan.Changes)
}

func TestOrganizationUserRolePortalEntityRefMatchesExistingRoleInSyncScope(t *testing.T) {
	const (
		portalID = "portal-123"
		userID   = "user-123"
	)

	portal := resources.PortalResource{
		BaseResource: resources.BaseResource{Ref: "developer-portal"},
		CreatePortal: kkComps.CreatePortal{
			Name: "Developer Portal",
		},
	}
	portal.SetKonnectID(portalID)
	user := resources.OrganizationUserResource{
		Ref:   "alice",
		Email: "alice@example.com",
	}
	user.SetKonnectID(userID)

	resourceSet := &resources.ResourceSet{
		Portals: []resources.PortalResource{portal},
		Organization: &resources.OrganizationResource{
			Users: []resources.OrganizationUserResource{user},
		},
		OrganizationUserRoles: []resources.OrganizationUserRoleResource{
			{
				Ref:            "alice-portal-viewer",
				User:           "alice",
				RoleName:       "Viewer",
				EntityID:       "__REF__:developer-portal#id",
				EntityTypeName: "Portals",
				EntityRegion:   "us",
			},
		},
	}
	client := state.NewClient(state.ClientConfig{
		OrganizationTeamRolesAPI: &organizationTeamRolesAPIStub{
			listUserRoles: func(
				_ context.Context,
				gotUserID string,
				_ *kkOps.ListUserRolesQueryParamFilter,
				_ ...kkOps.Option,
			) (*kkOps.ListUserRolesResponse, error) {
				require.Equal(t, userID, gotUserID)
				return &kkOps.ListUserRolesResponse{
					AssignedRoleCollection: assignedRoleCollection(
						assignedRole("role-123", "Viewer", portalID, "Portals"),
					),
				}, nil
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = resourceSet
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeSync)

	err := teamPlanner.planOrganizationUserRoleChanges(t.Context(), "default", plan)

	require.NoError(t, err)
	require.Empty(t, plan.Changes)
}

func TestOrganizationSystemAccountRolePortalEntityRefMatchesExistingRoleInSyncScope(t *testing.T) {
	const (
		portalID  = "portal-123"
		accountID = "system-account-123"
	)

	portal := resources.PortalResource{
		BaseResource: resources.BaseResource{Ref: "developer-portal"},
		CreatePortal: kkComps.CreatePortal{
			Name: "Developer Portal",
		},
	}
	portal.SetKonnectID(portalID)
	account := resources.OrganizationSystemAccountResource{
		Ref:  "automation",
		Name: "Automation",
	}
	account.SetKonnectID(accountID)

	resourceSet := &resources.ResourceSet{
		Portals: []resources.PortalResource{portal},
		Organization: &resources.OrganizationResource{
			SystemAccounts: []resources.OrganizationSystemAccountResource{account},
		},
		OrganizationSystemAccountRoles: []resources.OrganizationSystemAccountRoleResource{
			{
				Ref:            "automation-portal-viewer",
				SystemAccount:  "automation",
				RoleName:       "Viewer",
				EntityID:       "__REF__:developer-portal#id",
				EntityTypeName: "Portals",
				EntityRegion:   "us",
			},
		},
	}
	client := state.NewClient(state.ClientConfig{
		SystemAccountRolesAPI: &systemAccountRolesAPIStub{
			listSystemAccountRoles: func(
				_ context.Context,
				gotAccountID string,
				_ *kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
				_ ...kkOps.Option,
			) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error) {
				require.Equal(t, accountID, gotAccountID)
				return &kkOps.GetSystemAccountsAccountIDAssignedRolesResponse{
					AssignedRoleCollection: assignedRoleCollection(
						assignedRole("role-123", "Viewer", portalID, "Portals"),
					),
				}, nil
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = resourceSet
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)
	plan := NewPlan("1.0", "test", PlanModeSync)

	err := teamPlanner.planOrganizationSystemAccountRoleChanges(t.Context(), "default", plan)

	require.NoError(t, err)
	require.Empty(t, plan.Changes)
}

func TestAPIOnlyApplyDoesNotListOrganizationTeams(t *testing.T) {
	var listTeamCalls int
	apiClient := &MockAPIAPI{}
	mockEmptyAPIsList(t.Context(), apiClient)
	client := state.NewClient(state.ClientConfig{
		APIAPI: apiClient,
		OrganizationTeamAPI: &organizationTeamAPIStub{
			listOrganizationTeams: func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error) {
				listTeamCalls++
				return nil, fmt.Errorf("forbidden team list")
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())

	plan, err := planner.GeneratePlan(t.Context(), &resources.ResourceSet{
		APIs: []resources.APIResource{
			{
				BaseResource: resources.BaseResource{Ref: "api-only"},
				CreateAPIRequest: kkComps.CreateAPIRequest{
					Name: "API Only",
				},
			},
		},
	}, Options{Mode: PlanModeApply})

	require.NoError(t, err)
	require.Zero(t, listTeamCalls)
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ResourceTypeAPI, plan.Changes[0].ResourceType)
}

func TestOrganizationAssignmentInputsStillListOrganizationTeams(t *testing.T) {
	tests := []struct {
		name      string
		resource  *resources.ResourceSet
		namespace string
	}{
		{
			name: "user assignment",
			resource: &resources.ResourceSet{
				Organization: &resources.OrganizationResource{
					Users: []resources.OrganizationUserResource{
						{
							Ref: "alice",
							ID:  "user-123",
						},
					},
				},
				OrganizationUserRoles: []resources.OrganizationUserRoleResource{
					{
						Ref:            "alice-api-viewer",
						User:           "alice",
						RoleName:       "Viewer",
						EntityID:       "*",
						EntityTypeName: "APIs",
						EntityRegion:   "us",
					},
				},
			},
			namespace: "default",
		},
		{
			name: "system account assignment",
			resource: &resources.ResourceSet{
				Organization: &resources.OrganizationResource{
					SystemAccounts: []resources.OrganizationSystemAccountResource{
						{
							Ref: "automation",
							ID:  "system-account-123",
						},
					},
				},
				OrganizationSystemAccountRoles: []resources.OrganizationSystemAccountRoleResource{
					{
						Ref:            "automation-api-viewer",
						SystemAccount:  "automation",
						RoleName:       "Viewer",
						EntityID:       "*",
						EntityTypeName: "APIs",
						EntityRegion:   "us",
					},
				},
			},
			namespace: "default",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var listTeamCalls int
			client := state.NewClient(state.ClientConfig{
				OrganizationTeamAPI: &organizationTeamAPIStub{
					listOrganizationTeams: func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error) {
						listTeamCalls++
						return nil, fmt.Errorf("team list called")
					},
				},
			})
			planner := NewPlanner(client, discardPlannerLogger())
			planner.resources = tt.resource
			teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)

			err := teamPlanner.PlanChanges(t.Context(), NewConfig(tt.namespace), NewPlan("1.0", "test", PlanModeApply))

			require.ErrorContains(t, err, "team list called")
			require.Equal(t, 1, listTeamCalls)
		})
	}
}

func TestOrganizationTeamSyncStillListsOrganizationTeams(t *testing.T) {
	var listTeamCalls int
	client := state.NewClient(state.ClientConfig{
		OrganizationTeamAPI: &organizationTeamAPIStub{
			listOrganizationTeams: func(context.Context, kkOps.ListTeamsRequest) (*kkOps.ListTeamsResponse, error) {
				listTeamCalls++
				return nil, fmt.Errorf("team list called")
			},
		},
	})
	planner := NewPlanner(client, discardPlannerLogger())
	planner.resources = &resources.ResourceSet{}
	teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(planner)).(*OrganizationTeamPlannerImpl)

	err := teamPlanner.PlanChanges(t.Context(), NewConfig("default"), NewPlan("1.0", "test", PlanModeSync))

	require.ErrorContains(t, err, "team list called")
	require.Equal(t, 1, listTeamCalls)
}

func TestOrganizationTeamRolePlanRecognizesAllPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page[number]"))
		require.NoError(t, err)
		roles := make([]kkComps.AssignedRole, 0)
		for i := (page - 1) * 10; i < min(page*10, 29); i++ {
			role := assignedRole(fmt.Sprintf("role-%d", i), "Viewer", fmt.Sprintf("cp-%d", i), "Control Planes")
			role.EntityRegion = new(kkComps.AssignedRoleEntityRegionEu)
			roles = append(roles, role)
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(kkComps.AssignedRoleCollection{
			Data: roles, Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 29}},
		}))
	}))
	defer server.Close()
	client := state.NewClient(state.ClientConfig{OrganizationTeamRolesAPI: &helpers.OrganizationTeamRolesAPIImpl{
		OrganizationAssignedRolesClientConfig: helpers.OrganizationAssignedRolesClientConfig{
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
		},
	}})
	for _, mode := range []PlanMode{PlanModeApply, PlanModeSync} {
		t.Run(string(mode), func(t *testing.T) {
			p := NewPlanner(client, discardPlannerLogger())
			team := teamRootDesired("team", false)
			team.SetKonnectID("team-id")
			p.resources = &resources.ResourceSet{OrganizationTeams: []resources.OrganizationTeamResource{team}}
			for i := range 29 {
				role := resources.OrganizationTeamRoleResource{
					Ref: fmt.Sprintf("role-%d", i), Team: "team", RoleName: "Viewer", EntityID: fmt.Sprintf("cp-%d", i),
					EntityTypeName: "Control Planes", EntityRegion: "eu",
				}
				p.resources.OrganizationTeamRoles = append(p.resources.OrganizationTeamRoles, role)
			}
			plan := NewPlan(CurrentPlanVersion, "test", mode)
			teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(p)).(*OrganizationTeamPlannerImpl)
			require.NoError(
				t,
				teamPlanner.planOrganizationTeamRoleChanges(t.Context(), "default", p.resources.OrganizationTeams,
					map[string]state.OrganizationTeam{}, plan),
			)
			require.Empty(t, plan.Changes)
		})
	}
}

func (s *organizationTeamRolesAPIStub) ListUserRolesPage(
	ctx context.Context,
	userID string,
	_, _ int64,
) (*kkComps.AssignedRoleCollection, error) {
	response, err := s.ListUserRoles(ctx, userID, nil)
	if err != nil || response == nil {
		return nil, err
	}
	return response.AssignedRoleCollection, nil
}

func TestOrganizationSystemAccountRolePlanRecognizesAllPages(t *testing.T) {
	for _, mode := range []PlanMode{PlanModeApply, PlanModeSync} {
		t.Run(string(mode), func(t *testing.T) {
			var pages []int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, "/v3/system-accounts/account-id/assigned-roles", r.URL.Path)
				page, err := strconv.Atoi(r.URL.Query().Get("page[number]"))
				require.NoError(t, err)
				require.Equal(t, "100", r.URL.Query().Get("page[size]"))
				pages = append(pages, page)
				roles := make([]kkComps.AssignedRole, 0)
				for i := (page - 1) * 10; i < min(page*10, 29); i++ {
					roles = append(
						roles,
						assignedRole(fmt.Sprintf("role-%d", i), "Viewer", fmt.Sprintf("portal-%d", i), "Portals"),
					)
				}
				w.Header().Set("Content-Type", "application/json")
				require.NoError(t, json.NewEncoder(w).Encode(kkComps.AssignedRoleCollection{
					Data: roles, Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 29}},
				}))
			}))
			defer server.Close()
			sdk := &helpers.KonnectSDK{
				SDK:     kkSDK.New(),
				BaseURL: server.URL, HTTPClient: server.Client(),
			}
			client := state.NewClient(state.ClientConfig{SystemAccountRolesAPI: sdk.GetSystemAccountRolesAPI()})
			p := NewPlanner(client, discardPlannerLogger())
			account := resources.OrganizationSystemAccountResource{Ref: "automation", Name: "Automation"}
			account.SetKonnectID("account-id")
			p.resources = &resources.ResourceSet{Organization: &resources.OrganizationResource{
				SystemAccounts: []resources.OrganizationSystemAccountResource{account},
			}}
			// Existing assignments from the first and last pages must both be recognized.
			for _, i := range []int{0, 28} {
				portal := resources.PortalResource{
					BaseResource: resources.BaseResource{Ref: fmt.Sprintf("portal-%d", i)},
				}
				portal.SetKonnectID(fmt.Sprintf("portal-%d", i))
				p.resources.Portals = append(p.resources.Portals, portal)
				p.resources.OrganizationSystemAccountRoles = append(p.resources.OrganizationSystemAccountRoles,
					resources.OrganizationSystemAccountRoleResource{
						Ref: fmt.Sprintf("role-%d", i), SystemAccount: "automation", RoleName: "Viewer",
						EntityID: fmt.Sprintf("portal-%d", i), EntityTypeName: "Portals", EntityRegion: "us",
					})
			}
			plan := NewPlan(CurrentPlanVersion, "test", mode)
			teamPlanner := NewOrganizationTeamPlanner(NewBasePlanner(p)).(*OrganizationTeamPlannerImpl)
			require.NoError(t, teamPlanner.planOrganizationSystemAccountRoleChanges(t.Context(), "default", plan))
			require.Empty(t, plan.Changes)
			require.Equal(t, []int{1, 2, 3}, pages)
		})
	}
}

func (s *systemAccountRolesAPIStub) ListSystemAccountRolesPage(
	ctx context.Context, accountID string, pageSize, pageNumber int64,
) (*kkComps.AssignedRoleCollection, error) {
	response, err := s.ListSystemAccountRoles(ctx, accountID, nil)
	if err != nil || response == nil {
		return nil, err
	}
	collection := response.AssignedRoleCollection
	if collection == nil {
		return nil, nil
	}
	start := min((pageNumber-1)*pageSize, int64(len(collection.Data)))
	end := min(start+pageSize, int64(len(collection.Data)))
	return &kkComps.AssignedRoleCollection{Meta: collection.Meta, Data: collection.Data[start:end]}, nil
}
