package helpers

import (
	"context"
	"net/url"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

// OrganizationTeamRolesAPI defines the interface for organization team role operations.
type OrganizationTeamRolesAPI interface {
	ListUserRolesPage(
		ctx context.Context,
		userID string,
		pageSize, pageNumber int64,
	) (*kkComps.AssignedRoleCollection, error)

	ListTeamRolesPage(
		ctx context.Context, teamID string, pageSize, pageNumber int64,
	) (*kkComps.AssignedRoleCollection, error)
	ListTeamRoles(
		ctx context.Context,
		teamID string,
		filter *kkOps.ListTeamRolesQueryParamFilter,
		opts ...kkOps.Option,
	) (*kkOps.ListTeamRolesResponse, error)
	ListUserRoles(
		ctx context.Context,
		userID string,
		filter *kkOps.ListUserRolesQueryParamFilter,
		opts ...kkOps.Option,
	) (*kkOps.ListUserRolesResponse, error)
	TeamsAssignRole(
		ctx context.Context,
		teamID string,
		assignRole *kkComps.AssignRole,
		opts ...kkOps.Option,
	) (*kkOps.TeamsAssignRoleResponse, error)
	TeamsRemoveRole(
		ctx context.Context,
		teamID string,
		roleID string,
		opts ...kkOps.Option,
	) (*kkOps.TeamsRemoveRoleResponse, error)
	UsersAssignRole(
		ctx context.Context,
		userID string,
		assignRole *kkComps.AssignRole,
		opts ...kkOps.Option,
	) (*kkOps.UsersAssignRoleResponse, error)
	UsersRemoveRole(
		ctx context.Context,
		userID string,
		roleID string,
		opts ...kkOps.Option,
	) (*kkOps.UsersRemoveRoleResponse, error)
}

// OrganizationTeamRolesAPIImpl provides an SDK-backed implementation of OrganizationTeamRolesAPI.
type OrganizationTeamRolesAPIImpl struct {
	SDK *kkSDK.SDK
	OrganizationAssignedRolesClientConfig
}

func ListAllOrganizationTeamRoles(
	ctx context.Context,
	api OrganizationTeamRolesAPI,
	teamID string,
	pageSize int64,
) ([]kkComps.AssignedRole, error) {
	return organizationAssignedRoleReader(
		func(ctx context.Context, size, page int64) (*kkComps.AssignedRoleCollection, error) {
			return api.ListTeamRolesPage(ctx, teamID, size, page)
		},
	).All(ctx, pageSize)
}

func FindOrganizationTeamRole(
	ctx context.Context,
	api OrganizationTeamRolesAPI,
	teamID, roleID string,
) (*kkComps.AssignedRole, error) {
	return organizationAssignedRoleReader(
		func(ctx context.Context, size, page int64) (*kkComps.AssignedRoleCollection, error) {
			return api.ListTeamRolesPage(ctx, teamID, size, page)
		},
	).Find(ctx, 100, func(role kkComps.AssignedRole) bool {
		return role.ID != nil && *role.ID == roleID
	})
}

// ListTeamRolesPage supplies pagination parameters missing from the SDK operation.
func (o *OrganizationTeamRolesAPIImpl) ListTeamRolesPage(
	ctx context.Context, teamID string, pageSize, pageNumber int64,
) (*kkComps.AssignedRoleCollection, error) {
	return listOrganizationAssignedRolesPage(
		ctx,
		o.OrganizationAssignedRolesClientConfig,
		"/v3/teams/"+url.PathEscape(teamID)+"/assigned-roles",
		pageSize,
		pageNumber,
	)
}

func (o *OrganizationTeamRolesAPIImpl) ListUserRolesPage(
	ctx context.Context,
	userID string,
	pageSize, pageNumber int64,
) (*kkComps.AssignedRoleCollection, error) {
	return listOrganizationAssignedRolesPage(
		ctx,
		o.OrganizationAssignedRolesClientConfig,
		"/v3/users/"+url.PathEscape(userID)+"/assigned-roles",
		pageSize,
		pageNumber,
	)
}

func ListAllOrganizationUserRoles(
	ctx context.Context,
	api OrganizationTeamRolesAPI,
	userID string,
	pageSize int64,
) ([]kkComps.AssignedRole, error) {
	return organizationAssignedRoleReader(
		func(ctx context.Context, size, page int64) (*kkComps.AssignedRoleCollection, error) {
			return api.ListUserRolesPage(ctx, userID, size, page)
		},
	).All(ctx, pageSize)
}

func (o *OrganizationTeamRolesAPIImpl) ListTeamRoles(
	ctx context.Context,
	teamID string,
	filter *kkOps.ListTeamRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.ListTeamRolesResponse, error) {
	return o.SDK.Roles.ListTeamRoles(ctx, teamID, filter, opts...)
}

func (o *OrganizationTeamRolesAPIImpl) TeamsAssignRole(
	ctx context.Context,
	teamID string,
	assignRole *kkComps.AssignRole,
	opts ...kkOps.Option,
) (*kkOps.TeamsAssignRoleResponse, error) {
	return o.SDK.Roles.TeamsAssignRole(ctx, teamID, assignRole, opts...)
}

func (o *OrganizationTeamRolesAPIImpl) ListUserRoles(
	ctx context.Context,
	userID string,
	filter *kkOps.ListUserRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.ListUserRolesResponse, error) {
	return o.SDK.Roles.ListUserRoles(ctx, userID, filter, opts...)
}

func (o *OrganizationTeamRolesAPIImpl) TeamsRemoveRole(
	ctx context.Context,
	teamID string,
	roleID string,
	opts ...kkOps.Option,
) (*kkOps.TeamsRemoveRoleResponse, error) {
	return o.SDK.Roles.TeamsRemoveRole(ctx, teamID, roleID, opts...)
}

func (o *OrganizationTeamRolesAPIImpl) UsersAssignRole(
	ctx context.Context,
	userID string,
	assignRole *kkComps.AssignRole,
	opts ...kkOps.Option,
) (*kkOps.UsersAssignRoleResponse, error) {
	return o.SDK.Roles.UsersAssignRole(ctx, userID, assignRole, opts...)
}

func (o *OrganizationTeamRolesAPIImpl) UsersRemoveRole(
	ctx context.Context,
	userID string,
	roleID string,
	opts ...kkOps.Option,
) (*kkOps.UsersRemoveRoleResponse, error) {
	return o.SDK.Roles.UsersRemoveRole(ctx, userID, roleID, opts...)
}

var _ OrganizationTeamRolesAPI = (*OrganizationTeamRolesAPIImpl)(nil)
