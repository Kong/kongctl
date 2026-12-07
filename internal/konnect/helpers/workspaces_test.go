package helpers

import (
	"context"
	"errors"
	"fmt"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/stretchr/testify/require"
)

type workspacePages struct {
	calls  []kkOps.ListWorkspacesRequest
	fail   bool
	repeat bool
}

func (p *workspacePages) ListWorkspaces(_ context.Context, req kkOps.ListWorkspacesRequest,
	_ ...kkOps.Option,
) (*kkOps.ListWorkspacesResponse, error) {
	p.calls = append(p.calls, req)
	if len(p.calls) > 1 && p.fail {
		return nil, errors.New("denied")
	}
	name := "default"
	if len(p.calls) > 1 {
		name = "finance"
	}
	page := &kkComps.ListWorkspacesResponse{Data: []kkComps.Workspace{{Name: name}}}
	if len(p.calls) == 1 || p.repeat {
		page.Offset = new("next")
	}
	return &kkOps.ListWorkspacesResponse{ListWorkspacesResponse: page}, nil
}

func TestWorkspaceInventoryRequiresCompletePagination(t *testing.T) {
	for _, mode := range []string{"complete", "denied", "repeated"} {
		t.Run(mode, func(t *testing.T) {
			api := &workspacePages{fail: mode == "denied", repeat: mode == "repeated"}
			values, err := GetAllGatewayWorkspaces(t.Context(), api, "cp", 1)
			require.Len(t, api.calls, 2)
			require.Equal(t, "next", *api.calls[1].Offset)
			if mode == "complete" {
				require.NoError(t, err)
				require.Len(t, values, 2)
			} else {
				require.Error(t, err)
				require.Nil(t, values, "partial discovery must not appear complete")
			}
		})
	}
}

func TestWorkspaceInventoryBoundsDistinctPaginationOffsets(t *testing.T) {
	calls := 0
	api := workspaceListFunc(func(kkOps.ListWorkspacesRequest) (*kkOps.ListWorkspacesResponse, error) {
		calls++
		return &kkOps.ListWorkspacesResponse{ListWorkspacesResponse: &kkComps.ListWorkspacesResponse{
			Next: new(fmt.Sprintf("/workspaces?offset=page-%d", calls)),
		}}, nil
	})
	values, err := GetAllGatewayWorkspaces(t.Context(), api, "cp", 1)
	require.ErrorContains(t, err, "pagination exceeded safety limit")
	require.EqualValues(t, maxPaginationPages, calls)
	require.Nil(t, values)
}

type implicitDefaultAPI struct{}

func (implicitDefaultAPI) ListWorkspaces(context.Context, kkOps.ListWorkspacesRequest,
	...kkOps.Option,
) (*kkOps.ListWorkspacesResponse, error) {
	return &kkOps.ListWorkspacesResponse{
		ListWorkspacesResponse: &kkComps.ListWorkspacesResponse{Data: []kkComps.Workspace{}},
	}, nil
}

func TestEmptySuccessfulInventoryHasImplicitDefault(t *testing.T) {
	values, err := GetAllGatewayWorkspaces(t.Context(), implicitDefaultAPI{}, "cp", 100)
	require.NoError(t, err)
	require.Equal(t, []kkComps.Workspace{{Name: "default"}}, values)
}

type workspaceListFunc func(kkOps.ListWorkspacesRequest) (*kkOps.ListWorkspacesResponse, error)

func (f workspaceListFunc) ListWorkspaces(_ context.Context, req kkOps.ListWorkspacesRequest,
	_ ...kkOps.Option,
) (*kkOps.ListWorkspacesResponse, error) {
	return f(req)
}

func TestWorkspaceInventoryFollowsNextURI(t *testing.T) {
	api := workspaceListFunc(func(req kkOps.ListWorkspacesRequest) (*kkOps.ListWorkspacesResponse, error) {
		page := &kkComps.ListWorkspacesResponse{Data: []kkComps.Workspace{{Name: "default"}}}
		if req.Offset == nil {
			page.Next = new("/v2/control-planes/cp/core-entities/workspaces?offset=page-two")
		} else {
			require.Equal(t, "page-two", *req.Offset)
			page.Data[0].Name = "finance"
		}
		return &kkOps.ListWorkspacesResponse{ListWorkspacesResponse: page}, nil
	})
	values, err := GetAllGatewayWorkspaces(t.Context(), api, "cp", 1)
	require.NoError(t, err)
	require.Equal(t, []kkComps.Workspace{{Name: "default"}, {Name: "finance"}}, values)
}

func TestWorkspaceInventoryRejectsIncompleteOrAmbiguousResponses(t *testing.T) {
	for _, mode := range []string{"nil", "next-without-offset", "next-blank-offset", "duplicate", "missing-name"} {
		t.Run(mode, func(t *testing.T) {
			api := workspaceListFunc(func(kkOps.ListWorkspacesRequest) (*kkOps.ListWorkspacesResponse, error) {
				if mode == "nil" {
					return nil, nil
				}
				page := &kkComps.ListWorkspacesResponse{Data: []kkComps.Workspace{{Name: "finance"}}}
				switch mode {
				case "next-without-offset":
					page.Next = new("/workspaces?page=2")
				case "next-blank-offset":
					page.Next = new("/workspaces?offset=%20")
				case "duplicate":
					page.Data = append(page.Data, page.Data[0])
				case "missing-name":
					page.Data[0].Name = ""
				}
				return &kkOps.ListWorkspacesResponse{ListWorkspacesResponse: page}, nil
			})
			values, err := GetAllGatewayWorkspaces(t.Context(), api, "cp", 1)
			require.Error(t, err)
			require.Nil(t, values)
		})
	}
}
