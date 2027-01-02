package executor

import (
	"context"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

type systemAccountRoleLookupAPI struct {
	helpers.SystemAccountRolesAPI
	calls int
}

func (a *systemAccountRoleLookupAPI) ListSystemAccountRolesPage(
	_ context.Context, accountID string, size, page int64,
) (*kkComps.AssignedRoleCollection, error) {
	a.calls++
	if accountID != "account-1" || size != 1 || page != 1 {
		panic("lookup fetched beyond its matching page or ignored its configured page size")
	}
	return &kkComps.AssignedRoleCollection{
		Data: []kkComps.AssignedRole{{ID: new("target")}},
		Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 2}},
	}, nil
}

func TestSystemAccountRoleAdapterStopsAfterMatchingPage(t *testing.T) {
	api := &systemAccountRoleLookupAPI{}
	adapter := NewOrganizationSystemAccountRoleAdapter(state.NewClient(state.ClientConfig{
		SystemAccountRolesAPI: api, SystemAccountRolePageSize: 1,
	}))
	info, err := adapter.GetByID(t.Context(), "target", &ExecutionContext{
		PlannedChange: &planner.PlannedChange{Parent: &planner.ParentInfo{ID: "account-1"}},
	})
	require.NoError(t, err)
	require.NotNil(t, info)
	require.Equal(t, "target", info.GetID())
	require.Equal(t, 1, api.calls)
}
