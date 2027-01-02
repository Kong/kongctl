package dump

import (
	"net/http"
	"net/http/httptest"
	"testing"

	kk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestDumpServiceReferencesPreserveWorkspace(t *testing.T) {
	for _, forbidden := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "denied"}[forbidden], func(t *testing.T) {
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				paths = append(paths, req.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				if forbidden {
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte(`{"message":"denied"}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"finance-id","name":"payments"}]}`))
			}))
			t.Cleanup(server.Close)
			sdk := &helpers.KonnectSDK{SDK: kk.New(kk.WithServerURL(server.URL), kk.WithClient(server.Client()))}
			client := state.NewClient(state.ClientConfig{GatewayServiceAPI: sdk.GetGatewayServiceAPI()})
			refs, err := buildGatewayServices(t.Context(), client, "cp", "finance")
			require.Equal(t, []string{"/v2/control-planes/cp/core-entities/finance/services"}, paths)
			if forbidden {
				require.Error(t, err)
				require.Nil(t, refs)
				return
			}
			require.NoError(t, err)
			data, err := yaml.Marshal(refs)
			require.NoError(t, err)
			var restored []resources.GatewayServiceResource
			require.NoError(t, yaml.Unmarshal(data, &restored))
			require.Equal(t, "finance", restored[0].Workspace)
			require.Equal(t, "finance-id", restored[0].External.ID)
		})
	}
}
