package aigateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	cmdCommon "github.com/kong/kongctl/internal/cmd/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/log"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestAIGatewayListModelsWithIntelligentRouting(t *testing.T) {
	const gatewayID = "00000000-0000-4000-8000-000000000001"
	const roundRobin = `{"algorithm":"round-robin"}`
	const intelligent = `{"algorithm":"intelligent","version":"v1","session_affinity":{"ttl":120}}`

	model := func(id, name, balancer string) map[string]any {
		return map[string]any{
			"id":           id,
			"name":         name,
			"display_name": name,
			"type":         "model",
			"created_at":   "2026-06-25T00:00:00Z",
			"updated_at":   "2026-06-25T00:00:00Z",
			"formats":      []any{},
			"targets":      []any{},
			"capabilities": []string{"generate"},
			"config": map[string]any{
				"route":    map[string]any{"model": map[string]any{"values": []string{name}}},
				"balancer": json.RawMessage(balancer),
			},
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/ai-gateways/"+gatewayID+"/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(w).Encode(map[string]any{
			"data": []any{
				model("00000000-0000-4000-8000-000000000002", "standard-model", roundRobin),
				model("00000000-0000-4000-8000-000000000003", "intelligent-model", intelligent),
			},
			"meta": map[string]any{"page": map[string]any{"size": 2}},
		})
		if err != nil {
			t.Errorf("write model page: %v", err)
		}
	}))
	defer server.Close()

	sdk := &helpers.KonnectSDK{SDK: kkSDK.New(kkSDK.WithServerURL(server.URL), kkSDK.WithClient(server.Client()))}
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			command := newGetAIGatewayModelsCmd(verbs.Get, nil, nil)
			cfg := config.BuildProfiledConfig("default", "", viper.New())
			cfg.Set(cmdCommon.OutputConfigPath, format)
			streams, _, stdout, _ := iostreams.NewTestIOStreams()
			ctx := context.WithValue(t.Context(), config.ConfigKey, cfg)
			ctx = context.WithValue(ctx, iostreams.StreamsKey, streams)
			ctx = context.WithValue(ctx, log.LoggerKey, slog.New(slog.DiscardHandler))
			ctx = context.WithValue(ctx, helpers.SDKAPIFactoryKey,
				helpers.SDKAPIFactory(func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
					return sdk, nil
				}))
			command.SetArgs([]string{"--gateway-id", gatewayID})
			require.NoError(t, command.ExecuteContext(ctx))
			output := stdout.Bytes()
			if format == "yaml" {
				var err error
				output, err = yaml.YAMLToJSON(output)
				require.NoError(t, err)
			}
			var models []struct {
				Name   string `json:"name"`
				Config struct {
					Balancer json.RawMessage `json:"balancer"`
				} `json:"config"`
			}
			require.NoError(t, json.Unmarshal(output, &models))
			require.Len(t, models, 2)
			require.Equal(t, "standard-model", models[0].Name)
			var standard struct {
				Algorithm string `json:"algorithm"`
			}
			require.NoError(t, json.Unmarshal(models[0].Config.Balancer, &standard))
			require.Equal(t, "round-robin", standard.Algorithm)
			require.Equal(t, "intelligent-model", models[1].Name)
			require.JSONEq(t, intelligent, string(models[1].Config.Balancer))
		})
	}
}
