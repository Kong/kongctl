package dump

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

type navigationDumpStub struct{ kkSDK.PortalNavigationSDK }

func (navigationDumpStub) ListPortalNavigations(
	_ context.Context,
	_ kkOps.ListPortalNavigationsRequest,
	_ ...kkOps.Option,
) (*kkOps.ListPortalNavigationsResponse, error) {
	return &kkOps.ListPortalNavigationsResponse{
		ListPortalNavigationsResponse: &kkComps.ListPortalNavigationsResponse{
			Data: []kkComps.PortalNavigationResponse{
				{
					ID:                 "nav-id",
					Name:               "Guides",
					ShowOnPathPrefixes: []string{"/guides"},
					Groups: []kkComps.NavigationLinkGroup{
						{
							Links: []kkComps.NavigationLink{
								{
									Text:       "Intro",
									Href:       "/guides/intro",
									Visibility: kkComps.NavigationLinkVisibilityPublic,
									Children: []kkComps.NavigationLink{
										{
											Text:       "Next",
											Href:       "/guides/next",
											Visibility: kkComps.NavigationLinkVisibilityPrivate,
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}, nil
}

func TestNavigationDumpReload(t *testing.T) {
	client := state.NewClient(state.ClientConfig{PortalNavigationAPI: navigationDumpStub{}})
	navs, err := buildPortalNavigations(t.Context(), client, "portal-id")
	require.NoError(t, err)
	require.Len(t, navs, 1)
	portal := resources.PortalResource{
		BaseResource: resources.BaseResource{Ref: "portal"},
		CreatePortal: kkComps.CreatePortal{Name: "Portal"},
		Navigations:  navs,
	}
	payload, err := json.Marshal(map[string]any{"portals": []resources.PortalResource{portal}})
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "portal.yaml")
	require.NoError(t, os.WriteFile(path, payload, 0o600))
	loaded, err := loader.New().LoadFile(path)
	require.NoError(t, err)
	require.Len(t, loaded.PortalNavigations, 1)
	require.Equal(t, "portal", loaded.PortalNavigations[0].Portal)
	require.Equal(t, "Guides", loaded.PortalNavigations[0].Name)
	require.Len(t, loaded.PortalNavigations[0].Groups[0].Links[0].Children, 1)
}
