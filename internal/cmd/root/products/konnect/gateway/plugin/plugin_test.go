package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	kk "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	cmdCommon "github.com/kong/kongctl/internal/cmd/common"
	jqoutput "github.com/kong/kongctl/internal/cmd/output/jq"
	textoutput "github.com/kong/kongctl/internal/cmd/output/text"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func newPluginTestCommand(
	t *testing.T,
	handler http.HandlerFunc,
	verb verbs.VerbValue,
) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	sdk := kk.New(kk.WithServerURL(server.URL), kk.WithClient(server.Client()))
	cfg := config.BuildProfiledConfig("default", "", viper.New())
	cfg.Set(kkCommon.RequestPageSizeConfigPath, 2)
	streams, _, out, _ := iostreams.NewTestIOStreams()
	command, err := NewPluginCmd(verb, func(_ verbs.VerbValue, c *cobra.Command) {
		c.Flags().StringP("output", "o", "text", "")
		require.NoError(t, cfg.BindFlag(cmdCommon.OutputConfigPath, c.Flags().Lookup("output")))
		jqoutput.AddFlags(c.Flags())
		textoutput.AddFlags(c.Flags())
		require.NoError(t, textoutput.BindFlags(cfg, c.Flags()))
	}, nil)
	require.NoError(t, err)
	ctx := context.WithValue(t.Context(), config.ConfigKey, cfg)
	ctx = context.WithValue(ctx, log.LoggerKey, slog.Default())
	ctx = context.WithValue(ctx, iostreams.StreamsKey, streams)
	ctx = context.WithValue(ctx, helpers.SDKAPIFactoryKey,
		helpers.SDKAPIFactory(func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
			return &helpers.KonnectSDK{SDK: sdk}, nil
		}))
	command.SetContext(ctx)
	command.SetOut(streams.Out)
	command.SetErr(streams.ErrOut)
	return command, out
}

func TestListPluginsPaginationAndOutput(t *testing.T) {
	for _, format := range []string{"text", "json", "yaml", "jq"} {
		t.Run(format, func(t *testing.T) {
			var offsets []string
			command, out := newPluginTestCommand(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/v2/control-planes/cp-id/core-entities/finance/plugins", r.URL.Path)
				require.Equal(t, "2", r.URL.Query().Get("size"))
				offset := r.URL.Query().Get("offset")
				offsets = append(offsets, offset)
				w.Header().Set("Content-Type", "application/json")
				if offset == "" {
					_, _ = fmt.Fprint(w, `{"data":[
						{"id":"plugin-1","name":"rate-limiting","enabled":true,"config":{"minute":10}},
						{"id":"plugin-2","name":"rate-limiting","enabled":false,"service":{"id":"svc-id"}}
					],"offset":"next-page"}`)
				} else {
					require.Equal(t, "next-page", offset)
					_, _ = fmt.Fprint(w, `{"data":[
						{"id":"plugin-3","name":"cors","enabled":true,"route":{"id":"route-id"}}
					],"offset":null}`)
				}
			}, verbs.Get)
			args := []string{"--control-plane-id", "cp-id", "--workspace", "finance"}
			if format == "jq" {
				args = append(args, "-o", "json", "--jq", "[.[] | select(.name == \"rate-limiting\") | .id]")
			} else {
				args = append(args, "-o", format)
			}
			command.SetArgs(args)
			require.NoError(t, command.Execute())
			require.Equal(t, []string{"", "next-page"}, offsets)
			if format == "jq" {
				var ids []string
				require.NoError(t, json.Unmarshal(out.Bytes(), &ids))
				require.Equal(t, []string{"plugin-1", "plugin-2"}, ids)
				return
			}
			if format == "text" {
				for _, expected := range []string{
					"ID", "NAME", "ENABLED", "SCOPE", "plugin-1", "plugin-2", "plugin-3",
					"rate-limiting", "cors", "true", "false", "global", "service=svc-id", "route=route-id",
				} {
					require.Contains(t, out.String(), expected)
				}
				return
			}
			var plugins []kkComps.Plugin
			if format == "json" {
				require.NoError(t, json.Unmarshal(out.Bytes(), &plugins))
			} else {
				require.NoError(t, yaml.Unmarshal(out.Bytes(), &plugins))
			}
			require.Len(t, plugins, 3)
			require.Equal(t, "plugin-1", *plugins[0].ID)
			require.Equal(t, "plugin-2", *plugins[1].ID)
			require.Equal(t, float64(10), plugins[0].Config["minute"])
			require.Equal(t, "svc-id", *plugins[1].Service.ID)
			require.Equal(t, "route-id", *plugins[2].Route.ID)
		})
	}
}

func TestListPluginsByControlPlaneName(t *testing.T) {
	var paths []string
	command, out := newPluginTestCommand(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/control-planes":
			require.Contains(t, r.URL.RawQuery, "example-cp")
			_, _ = fmt.Fprint(w, `{"data":[{"id":"cp-id","name":"example-cp"}]}`)
		case "/v2/control-planes/cp-id/core-entities/default/plugins":
			_, _ = fmt.Fprint(w, `{"data":[],"offset":null}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}, verbs.List)
	command.SetArgs([]string{"--control-plane-name", "example-cp", "-o", "json"})
	require.NoError(t, command.Execute())
	require.Len(t, paths, 2)
	require.JSONEq(t, "[]", out.String())
}

func TestListPluginsValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"missing control plane", nil, "control plane ID or name is required"},
		{"empty workspace", []string{"--control-plane-id", "cp-id", "--workspace", ""}, "workspace must be non-empty"},
		{"invalid workspace", []string{"--workspace", " finance "}, "workspace"},
		{"positional name", []string{"rate-limiting"}, "unknown command"},
		{
			"conflicting selection",
			[]string{"--control-plane-id", "cp-id", "--control-plane-name", "cp"},
			"none of the others",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command, _ := newPluginTestCommand(t, func(http.ResponseWriter, *http.Request) {
				t.Error("validation should prevent API requests")
			}, verbs.Get)
			command.SetArgs(tc.args)
			require.ErrorContains(t, command.Execute(), tc.want)
		})
	}
}

func TestListPluginsAPIError(t *testing.T) {
	command, out := newPluginTestCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"message":"forbidden"}`)
	}, verbs.Get)
	command.SetArgs([]string{"--control-plane-id", "cp-id", "-o", "json"})
	require.ErrorContains(t, command.Execute(), "forbidden")
	require.Empty(t, out.String())
	require.True(t, command.SilenceUsage)
}

func TestPluginScope(t *testing.T) {
	p := &kkComps.Plugin{}
	require.Equal(t, "global", pluginScope(p))
	p.Service = &kkComps.PluginService{ID: new("svc-id")}
	p.Route = &kkComps.PluginRoute{ID: new("route-id")}
	p.Consumer = &kkComps.PluginConsumer{ID: new("consumer-id")}
	p.ConsumerGroup = &kkComps.PluginConsumerGroup{ID: new("group-id")}
	require.Equal(t, "service=svc-id, route=route-id, consumer=consumer-id, consumer_group=group-id", pluginScope(p))
}

func TestPluginScopeNormalizesNestedIDsLikeDetails(t *testing.T) {
	p := &kkComps.Plugin{
		Service:       &kkComps.PluginService{ID: new(" \t ")},
		Route:         &kkComps.PluginRoute{ID: new("\n")},
		Consumer:      &kkComps.PluginConsumer{ID: new("")},
		ConsumerGroup: &kkComps.PluginConsumerGroup{},
	}
	require.Equal(t, "global", pluginScope(p))
	for _, field := range []string{"service_id", "route_id", "consumer_id", "consumer_group_id"} {
		require.Contains(t, pluginDetailView(p), field+": n/a\n")
	}
	p.Service.ID = new(" svc-id ")
	require.Equal(t, "service=svc-id", pluginScope(p))
	require.Contains(t, pluginDetailView(p), "service_id: svc-id\n")
}

func TestListPluginsFullIDs(t *testing.T) {
	const id = "6f91e1fb-f846-4127-9571-e8d5d6026fa5"
	command, out := newPluginTestCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":[{"id":%q,"name":"key-auth"}],"offset":null}`, id)
	}, verbs.Get)
	command.SetArgs([]string{"--control-plane-id", "cp-id", "--text-id-format", "full", "--no-trunc"})
	require.NoError(t, command.Execute())
	require.Contains(t, out.String(), id)
	require.Contains(t, out.String(), "true")
	require.Contains(t, out.String(), "global")
}
