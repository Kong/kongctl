package helpers

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

// WorkspacesAPI is the read-only workspace discovery API.
type WorkspacesAPI interface {
	ListWorkspaces(context.Context, kkOps.ListWorkspacesRequest, ...kkOps.Option) (*kkOps.ListWorkspacesResponse, error)
}

// GetAllGatewayWorkspaces returns a complete workspace inventory or an error.
func GetAllGatewayWorkspaces(
	ctx context.Context,
	api WorkspacesAPI,
	cpID string,
	pageSize int64,
) ([]kkComps.Workspace, error) {
	var result []kkComps.Workspace
	seen := make(map[string]bool)
	names := make(map[string]bool)
	var offset *string
	for pageNumber := int64(1); ; pageNumber++ {
		if pageNumber > maxPaginationPages {
			return nil, fmt.Errorf("list workspaces: pagination exceeded safety limit of %d pages", maxPaginationPages)
		}
		response, err := api.ListWorkspaces(ctx, kkOps.ListWorkspacesRequest{
			ControlPlaneID: cpID, Size: new(pageSize), Offset: offset,
		})
		if err != nil {
			return nil, fmt.Errorf("list workspaces for control plane %s: %w", cpID, err)
		}
		if response == nil || response.ListWorkspacesResponse == nil {
			return nil, fmt.Errorf("list workspaces for control plane %s: missing response", cpID)
		}
		page := response.ListWorkspacesResponse
		for _, workspace := range page.Data {
			if workspace.Name == "" || workspace.Name != strings.TrimSpace(workspace.Name) {
				return nil, fmt.Errorf("list workspaces: missing or invalid workspace name")
			}
			if names[workspace.Name] {
				return nil, fmt.Errorf("list workspaces: duplicate workspace name %q", workspace.Name)
			}
			names[workspace.Name] = true
		}
		result = append(result, page.Data...)
		next, hasNext := nextOffsetToken(page.Offset)
		if !hasNext && page.Next != nil && strings.TrimSpace(*page.Next) != "" {
			uri, err := url.Parse(*page.Next)
			if err != nil {
				return nil, fmt.Errorf("list workspaces: invalid next page: %w", err)
			}
			query, err := url.ParseQuery(uri.RawQuery)
			if err != nil {
				return nil, fmt.Errorf("list workspaces: invalid next-page query: %w", err)
			}
			value := query.Get("offset")
			next, hasNext = nextOffsetToken(&value)
			if !hasNext {
				return nil, fmt.Errorf("list workspaces: next page has no offset")
			}
		}
		if !hasNext {
			// A control plane without explicit workspaces has an implicit default
			// workspace, which the API omits until a named workspace is created.
			if len(result) == 0 {
				result = []kkComps.Workspace{{Name: "default"}}
			}
			return result, nil
		}
		if seen[next] {
			return nil, fmt.Errorf("list workspaces: repeated pagination offset")
		}
		seen[next] = true
		offset = &next
	}
}
