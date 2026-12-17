package konnect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/auth"
	"github.com/kong/kongctl/test/identity"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

type connectedCommandConfig struct {
	stubConfig
	values map[string]string
}

func (c connectedCommandConfig) GetString(key string) string { return c.values[key] }

func commandIdentityClient(t *testing.T, server *identity.Server) {
	t.Helper()
	previous := newIdentityHTTPClient
	newIdentityHTTPClient = func() *http.Client { return server.Client }
	t.Cleanup(func() { newIdentityHTTPClient = previous })
}

func newConnectedCommandConfig(t *testing.T) connectedCommandConfig {
	t.Helper()
	return connectedCommandConfig{
		profile: "default", path: filepath.Join(t.TempDir(), "config.yaml"),
		values: map[string]string{},
	}
}

func TestConnectedAppsLoginCommand(t *testing.T) {
	for _, scenario := range []string{
		"success", "read-only", "omitted-scope", "no-revocation",
		"browser-failure", "registration-failure", "exchange-failure", "invalid-client",
	} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv(auth.LoginModeEnv, "connected-apps")
			cfg := newConnectedCommandConfig(t)
			server := identity.New(t)
			commandIdentityClient(t, server)
			if scenario == "no-revocation" {
				delete(server.Discovery, "revocation_endpoint")
			}
			if scenario == "omitted-scope" {
				server.Token = func(w http.ResponseWriter, _ *http.Request) {
					_, _ = io.WriteString(w, `{"access_token":"access","refresh_token":"refresh","expires_in":300}`)
				}
			}
			if scenario == "registration-failure" {
				server.RegistrationStatus = 500
			}
			if scenario == "read-only" {
				server.Token = func(w http.ResponseWriter, _ *http.Request) {
					_, _ = io.WriteString(
						w,
						`{"access_token":"access","refresh_token":"refresh","expires_in":300,"scope":"konnect:read"}`,
					)
				}
			}
			if scenario == "exchange-failure" || scenario == "invalid-client" {
				server.Token = func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(400)
					if scenario == "invalid-client" {
						_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
					} else {
						_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
					}
				}
			}
			require.NoError(
				t,
				auth.SaveAccessToken(
					cfg,
					&auth.AccessToken{Token: &auth.AccessTokenResponse{AuthToken: "existing-token"}},
				),
			)
			tokenPath := filepath.Join(filepath.Dir(cfg.path), ".default-konnect-token.json")
			before, err := os.ReadFile(tokenPath)
			require.NoError(t, err)
			streams, _, out, _ := iostreams.NewTestIOStreams()
			oldOpener := openLoginBrowser
			t.Cleanup(func() { openLoginBrowser = oldOpener })
			opened := false
			openLoginBrowser = func(address string) error {
				opened = true
				require.Contains(t, out.String(), address, "print the full URL before launching the browser")
				require.Equal(t, 1, strings.Count(out.String(), address))
				endpoint, err := url.Parse(address)
				require.NoError(t, err)
				browser := *server.Client
				browser.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
				authorize, err := browser.Get(endpoint.String())
				require.NoError(t, err)
				authorize.Body.Close()
				require.Equal(t, http.StatusFound, authorize.StatusCode)
				callback, err := authorize.Location()
				require.NoError(t, err)
				// Simulate a manual browser visit even if the OS opener reports failure.
				resp, err := http.Get(callback.String())
				require.NoError(t, err)
				resp.Body.Close()
				if scenario == "browser-failure" {
					return errors.New("no browser")
				}
				return nil
			}
			helper := cmd.NewMockHelper(t)
			helper.EXPECT().GetConfig().Return(cfg, nil)
			helper.EXPECT().GetLogger().Return(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
			helper.EXPECT().GetStreams().Return(streams)
			helper.EXPECT().GetContext().Return(context.Background())
			command := loginKonnectCmd{Command: &cobra.Command{}, noImage: true}
			require.NoError(t, command.validate(helper))
			err = command.run(helper)
			failed := scenario == "registration-failure" || scenario == "exchange-failure" ||
				scenario == "invalid-client"
			if failed {
				require.Error(t, err)
				after, readErr := os.ReadFile(tokenPath)
				require.NoError(t, readErr)
				require.Equal(t, before, after)
				require.NotContains(t, out.String(), "successfully authorized")
			} else {
				require.NoError(t, err)
				require.Contains(t, out.String(), "successfully authorized")
				require.Contains(t, out.String(), "https://test.identity.konghq.com/authorize?")
				data, err := os.ReadFile(tokenPath)
				require.NoError(t, err)
				require.Contains(t, string(data), `"auth_mode":"connected-apps"`)
				require.NotContains(t, string(data), "secret")
				var credential auth.AccessToken
				require.NoError(t, json.Unmarshal(data, &credential))
				expectedRevocation := identity.BaseURL + "/revoke"
				if scenario == "no-revocation" {
					expectedRevocation = ""
					require.NotContains(t, string(data), `"revocation_endpoint"`)
				}
				require.Equal(t, expectedRevocation, credential.RevocationEndpoint)
			}
			if scenario == "registration-failure" {
				require.False(t, opened)
			} else {
				require.True(t, opened)
			}
			if scenario == "invalid-client" {
				require.NoFileExists(t, filepath.Join(filepath.Dir(cfg.path), ".default-konnect-client.json"))
			}
			switch scenario {
			case "read-only":
				require.Contains(t, out.String(), "does not include konnect:write")
			case "omitted-scope":
				require.NotContains(t, out.String(), "does not include konnect:write")
			}
			require.Zero(t, server.Calls("/v3/internal/oauth/device/authorize"))
			require.Zero(t, server.Calls("/v3/internal/oauth/device/token"))
		})
	}
}

func TestLoginInvalidGateBeforeNetwork(t *testing.T) {
	t.Setenv(auth.LoginModeEnv, "unknown")
	helper := cmd.NewMockHelper(t)
	command := loginKonnectCmd{Command: &cobra.Command{}}
	require.ErrorContains(t, command.run(helper), "allowed: device, connected-apps")
}

func TestConnectedAppsLogoutCommand(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		endpoint string
		status   int
		revoke   bool
		debug    bool
	}{
		{name: "stored-endpoint", endpoint: identity.BaseURL + "/revoke", status: 200, revoke: true},
		{name: "server-error", endpoint: identity.BaseURL + "/revoke", status: 500, revoke: true, debug: true},
		{name: "legacy-no-endpoint"},
		{name: "untrusted-endpoint", endpoint: "https://untrusted.example/revoke", debug: true},
		{name: "insecure-endpoint", endpoint: "http://test.identity.konghq.com/revoke", debug: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Setenv(auth.LoginModeEnv, "ignored-invalid-gate")
			cfg := newConnectedCommandConfig(t)
			cfg.values[common.EnvironmentConfigPath] = common.EnvironmentTech
			cfg.values[common.IdentityBaseURLConfigPath] = "https://different.identity.konghq.tech"
			server := identity.New(t)
			server.Discovery["revocation_endpoint"] = "https://different.identity.konghq.tech/revoke"
			commandIdentityClient(t, server)
			require.NoError(t, auth.SaveAccessToken(cfg, &auth.AccessToken{
				AuthMode: auth.ConnectedAppsMode, ClientID: "client", TokenEndpoint: identity.BaseURL + "/token",
				RevocationEndpoint: scenario.endpoint,
				Token:              &auth.AccessTokenResponse{RefreshToken: "refresh"}, ReceivedAt: time.Now(),
			}))
			clientPath := filepath.Join(filepath.Dir(cfg.path), ".default-konnect-client.json")
			require.NoError(t, os.WriteFile(clientPath, []byte(`{"client_id":"client"}`), 0o600))
			server.Revoke = func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "test.identity.konghq.com", r.Host)
				require.NoError(t, r.ParseForm())
				require.Equal(
					t,
					url.Values{"token": {"refresh"}, "token_type_hint": {"refresh_token"}, "client_id": {"client"}},
					r.Form,
				)
				w.WriteHeader(scenario.status)
			}
			streams, _, out, _ := iostreams.NewTestIOStreams()
			helper := cmd.NewMockHelper(t)
			helper.EXPECT().GetConfig().Return(cfg, nil)
			helper.EXPECT().GetStreams().Return(streams)
			helper.EXPECT().GetContext().Return(context.Background())
			var logs bytes.Buffer
			if scenario.debug {
				helper.EXPECT().GetLogger().Return(slog.New(slog.NewTextHandler(&logs,
					&slog.HandlerOptions{Level: slog.LevelDebug})), nil)
			}
			command := logoutKonnectCmd{Command: &cobra.Command{}}
			require.NoError(t, command.run(helper))
			expectedRevokes := 0
			if scenario.revoke {
				expectedRevokes = 1
			}
			require.Equal(t, expectedRevokes, server.Calls("/revoke"))
			require.Zero(t, server.Calls("/auth/.well-known/openid-configuration"))
			require.NoFileExists(t, filepath.Join(filepath.Dir(cfg.path), ".default-konnect-token.json"))
			require.FileExists(t, clientPath)
			require.Contains(t, out.String(), "Removed stored Konnect credentials")
			require.NotContains(t, out.String(), "revoked")
			if scenario.debug {
				require.Contains(t, logs.String(), "level=DEBUG")
				require.NotContains(t, logs.String(), "level=ERROR")
				require.NotContains(t, logs.String(), "level=WARN")
				require.NotContains(t, logs.String(), "refresh")
			}
		})
	}
}

func TestResolveIdentityEnvironment(t *testing.T) {
	for _, environment := range []string{"", "production", "tech"} {
		cfg := newConnectedCommandConfig(t)
		cfg.values[common.EnvironmentConfigPath] = environment
		address, err := common.ResolveIdentityBaseURL(&cobra.Command{}, cfg)
		require.NoError(t, err)
		expected := common.IdentityBaseURLDefault
		if environment == "tech" {
			expected = common.TechIdentityBaseURLDefault
		}
		require.Equal(t, expected, address)
		cfg.values[common.IdentityBaseURLConfigPath] = "https://override.identity.konghq.tech"
		address, err = common.ResolveIdentityBaseURL(&cobra.Command{}, cfg)
		require.NoError(t, err)
		require.Equal(t, cfg.values[common.IdentityBaseURLConfigPath], address)
	}
}

func TestLoginDefaultGateKeepsDeviceValidation(t *testing.T) {
	for _, mode := range []string{"", "device", "connected-apps"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(auth.LoginModeEnv, mode)
			cfg := newConnectedCommandConfig(t)
			cfg.values[common.IdentityBaseURLConfigPath] = "http://untrusted.example"
			helper := cmd.NewMockHelper(t)
			helper.EXPECT().GetConfig().Return(cfg, nil)
			command := loginKonnectCmd{Command: &cobra.Command{}}
			if mode == "connected-apps" {
				helper.EXPECT().GetCmd().Return(command.Command)
			}
			err := command.validate(helper)
			if mode == "connected-apps" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestConnectedAppsAnimationKeepsURLInPrintedInstructions(t *testing.T) {
	for _, styled := range []bool{false, true} {
		name := "plain"
		if styled {
			name = "styled"
		}
		t.Run(name, func(t *testing.T) {
			address := identity.BaseURL + "/authorize?state=" + strings.Repeat("a", 256)
			printed := connectedAppsInstructions(address, styled)
			require.Contains(t, printed, address)
			require.Equal(t, 1, strings.Count(printed, address))
			model := newLoginAnimationModel(t.Context(), []string{"frame"},
				connectedAppsAnimationStatus(styled), 0, time.Now().Add(time.Minute), nil)
			animated := model.View().Content
			require.Contains(t, animated, "Waiting for authorization in your browser...")
			require.NotContains(t, animated, address)
			require.NotContains(t, animated, "https://")
		})
	}
}

func TestConnectedAppsValidationWrapsIdentityErrors(t *testing.T) {
	for _, failure := range []string{"resolve", "validate"} {
		t.Run(failure, func(t *testing.T) {
			t.Setenv(auth.LoginModeEnv, auth.ConnectedAppsMode)
			cfg := newConnectedCommandConfig(t)
			if failure == "resolve" {
				cfg.values[common.EnvironmentConfigPath] = "unsupported"
			} else {
				cfg.values[common.IdentityBaseURLConfigPath] = "http://untrusted.example"
			}
			command := loginKonnectCmd{Command: &cobra.Command{}}
			helper := cmd.NewMockHelper(t)
			helper.EXPECT().GetConfig().Return(cfg, nil)
			helper.EXPECT().GetCmd().Return(command.Command)
			err := command.validate(helper)
			var executionError *cmd.ExecutionError
			require.ErrorAs(t, err, &executionError)
			require.Equal(t, "invalid identity URL", executionError.Msg)
			require.Error(t, executionError.Err)
			require.True(t, command.SilenceUsage)
			require.True(t, command.SilenceErrors)
		})
	}
}
