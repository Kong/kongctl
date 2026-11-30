package helpers

import (
	"context"
	"net/url"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"

	"github.com/kong/kongctl/internal/konnect/apiutil"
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
	SDK         *kkSDK.SDK
	BaseURL     string
	Token       string
	TokenSource apiutil.TokenSource
	HTTPClient  kkSDK.HTTPClient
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
	client := &OrganizationTeamRolesAPIImpl{
		BaseURL: s.BaseURL, Token: s.Token, TokenSource: s.TokenSource, HTTPClient: s.HTTPClient,
	}
	return client.listAssignedRolesPage(
		ctx, "/v3/system-accounts/"+url.PathEscape(accountID)+"/assigned-roles", pageSize, pageNumber,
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
