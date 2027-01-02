package state

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

type navigationHTTPClient func(*http.Request) (*http.Response, error)

func (f navigationHTTPClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestNavigationSDKLifecycle(t *testing.T) {
	var calls []string
	httpClient := navigationHTTPClient(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		var payload any = map[string]any{
			"id": "nav-id", "name": "Guides", "show_on_path_prefixes": []string{"/guides"},
			"groups": []any{}, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, "Guides", body["name"])
			require.Equal(t, []any{}, body["groups"])
			require.NotContains(t, body, "ref")
		}
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		if r.Method == http.MethodDelete {
			status = http.StatusNoContent
		}
		if r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "/nav-id") {
			require.Equal(t, "100", r.URL.Query().Get("page[size]"))
			page := r.URL.Query().Get("page[number]")
			count := 1
			if page == "1" {
				count = 100
			} else {
				require.Equal(t, "2", page)
			}
			items := make([]any, count)
			for i := range count {
				items[i] = payload
			}
			payload = map[string]any{"data": items, "meta": map[string]any{"page": map[string]any{"total": 101}}}
		}
		data, err := json.Marshal(payload)
		require.NoError(t, err)
		return &http.Response{
			StatusCode: status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(data))),
			Request:    r,
		}, nil
	})
	sdk := kkSDK.New(kkSDK.WithServerURL("https://example.test"), kkSDK.WithClient(httpClient))
	client := NewClient(ClientConfig{PortalNavigationAPI: sdk.PortalNavigation})
	items, err := client.ListPortalNavigations(t.Context(), "portal-id")
	require.NoError(t, err)
	require.Len(t, items, 101)
	create := kkComps.CreatePortalNavigationRequest{
		Name:               "Guides",
		ShowOnPathPrefixes: []string{"/guides"},
		Groups:             []kkComps.NavigationLinkGroup{},
	}
	id, err := client.CreatePortalNavigation(t.Context(), "portal-id", create)
	require.NoError(t, err)
	require.Equal(t, "nav-id", id)
	item, err := client.GetPortalNavigation(t.Context(), "portal-id", id)
	require.NoError(t, err)
	require.Equal(t, "Guides", item.Name)
	require.NoError(
		t,
		client.ReplacePortalNavigation(
			t.Context(),
			"portal-id",
			id,
			kkComps.ReplacePortalNavigationRequest(create),
		),
	)
	require.NoError(t, client.DeletePortalNavigation(t.Context(), "portal-id", id))
	require.Equal(
		t,
		[]string{
			"GET /v3/portals/portal-id/customization/navigations",
			"GET /v3/portals/portal-id/customization/navigations",
			"POST /v3/portals/portal-id/customization/navigations",
			"GET /v3/portals/portal-id/customization/navigations/nav-id",
			"PUT /v3/portals/portal-id/customization/navigations/nav-id",
			"DELETE /v3/portals/portal-id/customization/navigations/nav-id",
		},
		calls,
	)
}
