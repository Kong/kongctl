//go:build e2e

package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResetDeprovisionsCloudGatewayBeforeDeletingParent(t *testing.T) {
	for _, tc := range []struct {
		name             string
		deployment       string
		putStatus        int
		wantParentDelete bool
	}{
		{"hosted", "serverless", http.StatusOK, true},
		{"failed deprovision", "serverless", http.StatusBadRequest, false},
		{"hybrid", "hybrid", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var puts, parentDeletes, cloudLists, polls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/v1/ai-gateways":
					_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
						{"id": "ai-parent", "deployment_type": tc.deployment},
						{"id": "system-parent", "deployment_type": "serverless", "konnect_managed": true},
					}})
				case r.Method == http.MethodGet && r.URL.Path == "/v2/cloud-gateways/configurations":
					cloudLists.Add(1)
					_, _ = w.Write([]byte(`{"data":[
      {"id":"previous","control_plane_id":"ai-parent","control_plane_geo":"us","entity_version":1,
       "kind":"serverless.v1","type":"ai","dataplane_group_config":[{"provider":"aws","region":"us"}]},
      {"id":"current","control_plane_id":"ai-parent","control_plane_geo":"us","entity_version":2,
       "kind":"serverless.v1","type":"ai","dataplane_group_config":[{"provider":"aws","region":"us"}]},
      {"id":"unrelated","control_plane_id":"other-parent","control_plane_geo":"eu","entity_version":1,
       "kind":"serverless.v1","type":"ai","dataplane_group_config":[{"provider":"aws","region":"us"}]}
     ]}`))
				case r.Method == http.MethodPost && r.URL.Path == "/v2/cloud-gateways/configurations":
					w.Header().Set("Allow", "GET, PUT")
					w.WriteHeader(http.StatusMethodNotAllowed)
				case r.Method == http.MethodPut && r.URL.Path == "/v2/cloud-gateways/configurations":
					puts.Add(1)
					assert.Zero(t, parentDeletes.Load(), "the parent must survive until deprovisioning is confirmed")
					var request map[string]json.RawMessage
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
					assert.JSONEq(t, `"ai-parent"`, string(request["control_plane_id"]))
					assert.JSONEq(t, `"us"`, string(request["control_plane_geo"]))
					assert.JSONEq(t, `"serverless.v1"`, string(request["kind"]))
					assert.JSONEq(t, `[]`, string(request["dataplane_groups"]))
					assert.NotContains(t, request, "api_access")
					w.WriteHeader(tc.putStatus)
					_, _ = w.Write([]byte(`{"id":"cleared","control_plane_id":"ai-parent","control_plane_geo":"us",
      "kind":"serverless.v1","type":"ai","dataplane_group_config":[],"dataplane_groups":[{"state":"terminating"}]}`))
				case r.Method == http.MethodGet && r.URL.Path == "/v2/cloud-gateways/configurations/cleared":
					polls.Add(1)
					assert.Zero(t, parentDeletes.Load())
					_, _ = w.Write([]byte(`{"id":"cleared","control_plane_id":"ai-parent","control_plane_geo":"us",
      "kind":"serverless.v1","type":"ai","dataplane_group_config":[],"dataplane_groups":[{"state":"terminated"}]}`))
				case r.Method == http.MethodDelete && r.URL.Path == "/v1/ai-gateways/ai-parent":
					parentDeletes.Add(1)
					if tc.putStatus != 0 {
						assert.EqualValues(t, 1, puts.Load())
						assert.EqualValues(t, 1, polls.Load())
					}
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected reset request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			server := httptest.NewServer(handler)
			defer server.Close()
			result, err := resetResources(
				t.Context(),
				server.URL,
				server.URL,
				"test-token",
				[]resetResourceSpec{
					{Version: "v1", Endpoint: "ai-gateways"},
				},
				defaultResetHTTPPolicy(),
				HTTPTransportOptions{},
			)
			if tc.wantParentDelete {
				require.NoError(t, err)
				require.EqualValues(t, 1, parentDeletes.Load())
			} else {
				require.ErrorContains(t, err, "deprovision Cloud Gateway configuration")
				require.Zero(t, parentDeletes.Load())
			}
			if tc.putStatus == 0 {
				require.Zero(t, cloudLists.Load())
				require.Zero(t, puts.Load())
				require.Len(t, result, 1)
			} else {
				require.EqualValues(t, 1, cloudLists.Load())
				require.EqualValues(t, 1, puts.Load())
				require.Equal(t, cloudGatewayResetEndpoint, result[0].Endpoint)
			}
		})
	}
}
