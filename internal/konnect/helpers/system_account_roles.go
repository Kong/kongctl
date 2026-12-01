package helpers

import (
	"context"
	"net/url"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

// SystemAccountRolesAPI defines organization system account role operations.
type SystemAccountRolesAPI interface {
	ListSystemAccountRolesPage(
		ctx context.Context, accountID string, pageSize, pageNumber int64,
	) (*kkComps.AssignedRoleCollection, error)

	ListSystemAccountRoles(
		ctx context.Context,
		accountID string,
		filter *kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
		opts ...kkOps.Option,
	) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error)
	AssignSystemAccountRole(
		ctx context.Context,
		accountID string,
		assignRole *kkComps.AssignRole,
		opts ...kkOps.Option,
	) (*kkOps.PostSystemAccountsAccountIDAssignedRolesResponse, error)
	RemoveSystemAccountRole(
		ctx context.Context,
		accountID string,
		roleID string,
		opts ...kkOps.Option,
	) (*kkOps.DeleteSystemAccountsAccountIDAssignedRolesRoleIDResponse, error)
}

// SystemAccountRolesAPIImpl provides an SDK-backed implementation.
type SystemAccountRolesAPIImpl struct {
	SDK *kkSDK.SDK
	OrganizationAssignedRolesClientConfig
}

func (s *SystemAccountRolesAPIImpl) ListSystemAccountRoles(
	ctx context.Context,
	accountID string,
	filter *kkOps.GetSystemAccountsAccountIDAssignedRolesQueryParamFilter,
	opts ...kkOps.Option,
) (*kkOps.GetSystemAccountsAccountIDAssignedRolesResponse, error) {
	return s.SDK.SystemAccountsRoles.GetSystemAccountsAccountIDAssignedRoles(ctx, accountID, filter, opts...)
}

func (s *SystemAccountRolesAPIImpl) AssignSystemAccountRole(
	ctx context.Context,
	accountID string,
	assignRole *kkComps.AssignRole,
	opts ...kkOps.Option,
) (*kkOps.PostSystemAccountsAccountIDAssignedRolesResponse, error) {
	return s.SDK.SystemAccountsRoles.PostSystemAccountsAccountIDAssignedRoles(ctx, accountID, assignRole, opts...)
}

func (s *SystemAccountRolesAPIImpl) RemoveSystemAccountRole(
	ctx context.Context,
	accountID string,
	roleID string,
	opts ...kkOps.Option,
) (*kkOps.DeleteSystemAccountsAccountIDAssignedRolesRoleIDResponse, error) {
	return s.SDK.SystemAccountsRoles.DeleteSystemAccountsAccountIDAssignedRolesRoleID(ctx, accountID, roleID, opts...)
}

var _ SystemAccountRolesAPI = (*SystemAccountRolesAPIImpl)(nil)

// ListSystemAccountRolesPage supplies pagination parameters missing from the SDK operation.
func (s *SystemAccountRolesAPIImpl) ListSystemAccountRolesPage(
	ctx context.Context, accountID string, pageSize, pageNumber int64,
) (*kkComps.AssignedRoleCollection, error) {
	return listOrganizationAssignedRolesPage(
		ctx, s.OrganizationAssignedRolesClientConfig,
		"/v3/system-accounts/"+url.PathEscape(accountID)+"/assigned-roles", pageSize, pageNumber,
	)
}

func ListAllOrganizationSystemAccountRoles(
	ctx context.Context, api SystemAccountRolesAPI, accountID string, pageSize int64,
) ([]kkComps.AssignedRole, error) {
	return organizationAssignedRoleReader(
		func(ctx context.Context, size, page int64) (*kkComps.AssignedRoleCollection, error) {
			return api.ListSystemAccountRolesPage(ctx, accountID, size, page)
		},
	).All(ctx, pageSize)
}

// FindOrganizationSystemAccountRole stops once the requested assignment is found.
func FindOrganizationSystemAccountRole(
	ctx context.Context, api SystemAccountRolesAPI, accountID, roleID string, pageSize int64,
) (*kkComps.AssignedRole, error) {
	return organizationAssignedRoleReader(
		func(ctx context.Context, size, page int64) (*kkComps.AssignedRoleCollection, error) {
			return api.ListSystemAccountRolesPage(ctx, accountID, size, page)
		},
	).Find(ctx, pageSize, func(role kkComps.AssignedRole) bool {
		return role.ID != nil && *role.ID == roleID
	})
}
