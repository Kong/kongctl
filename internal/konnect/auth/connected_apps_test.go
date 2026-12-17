package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kong/kongctl/internal/konnect/httpclient"
	"github.com/kong/kongctl/test/identity"
	"github.com/stretchr/testify/require"
)

func connectedConfig(t *testing.T) stubConfig {
	t.Helper()
	return stubConfig{profile: "default", path: t.TempDir() + "/config.yaml"}
}

func TestParseLoginMode(t *testing.T) {
	for _, value := range []string{"", "device", "connected-apps", "invalid", "DEVICE", " device "} {
		t.Run(value, func(t *testing.T) {
			got, err := ParseLoginMode(value)
			switch value {
			case "", "device":
				require.NoError(t, err)
				require.Equal(t, "device", got)
			case "connected-apps":
				require.NoError(t, err)
				require.Equal(t, value, got)
			default:
				require.ErrorContains(t, err, "allowed: device, connected-apps")
				require.ErrorContains(t, err, LoginModeEnv)
			}
		})
	}
}

func TestConnectedAppsRegistration(t *testing.T) {
	for _, record := range []string{"missing", "valid", "different-issuer", "invalid", "incomplete"} {
		t.Run(record, func(t *testing.T) {
			cfg := connectedConfig(t)
			server := identity.New(t)
			if record != "missing" {
				data := []byte(
					`{"issuer":"https://test.identity.konghq.com/auth","client_id":"existing",` +
						`"redirect_uri":"http://127.0.0.1/callback","registered_at":"2026-01-01T00:00:00Z"}`,
				)
				switch record {
				case "different-issuer":
					data = []byte(strings.ReplaceAll(string(data), "test.identity", "other.identity"))
				case "invalid":
					data = []byte("bad json")
				case "incomplete":
					data = []byte(`{}`)
				}
				require.NoError(t, os.WriteFile(clientFilePath(cfg), data, 0o600))
			}
			server.Register = func(r *http.Request) {
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, "kongctl (default)", body["client_name"])
				require.Equal(t, "native", body["application_type"])
				require.Equal(t, "none", body["token_endpoint_auth_method"])
				require.Equal(t, []any{"http://127.0.0.1/callback"}, body["redirect_uris"])
				require.Equal(t, "konnect:read konnect:write", body["scope"])
				require.NotContains(t, body, "client_secret")
			}
			flow, err := BeginConnectedApps(t.Context(), cfg, server.Client, identity.BaseURL, "")
			require.NoError(t, err)
			flow.Close()
			expected := 1
			if record == "valid" {
				expected = 0
			}
			require.Equal(t, expected, server.Calls("/register"))
			data, err := os.ReadFile(clientFilePath(cfg))
			require.NoError(t, err)
			require.NotContains(t, string(data), "secret")
			info, err := os.Stat(clientFilePath(cfg))
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		})
	}
}

func TestConnectedAppsDiscoveryValidation(t *testing.T) {
	for _, invalid := range []string{
		"base", "registration", "S256", "issuer", "authorization_endpoint",
		"token_endpoint", "revocation_endpoint", "untrusted-revocation", "redirect",
		"issuer-empty", "authorization_endpoint-empty", "token_endpoint-empty",
	} {
		t.Run(invalid, func(t *testing.T) {
			cfg := connectedConfig(t)
			server := identity.New(t)
			base := identity.BaseURL
			switch invalid {
			case "base":
				base = "http://test.identity.konghq.com"
			case "registration":
				delete(server.Discovery, "registration_endpoint")
			case "S256":
				server.Discovery["code_challenge_methods_supported"] = []string{"plain"}
			case "issuer-empty", "authorization_endpoint-empty", "token_endpoint-empty":
				server.Discovery[strings.TrimSuffix(invalid, "-empty")] = ""
			case "untrusted-revocation":
				server.Discovery["revocation_endpoint"] = "https://untrusted.example/revoke"
			case "redirect":
				server.Discovery["registration_endpoint"] = "https://evil.example.com/register"
			default:
				server.Discovery[invalid] = "http://test.identity.konghq.com/unsafe"
			}
			_, err := BeginConnectedApps(t.Context(), cfg, server.Client, base, "")
			require.Error(t, err)
			require.Zero(t, server.Calls("/register"))
			require.NoFileExists(t, clientFilePath(cfg))
		})
	}
}

func TestConnectedAppsRegistrationFailure(t *testing.T) {
	cfg := connectedConfig(t)
	server := identity.New(t)
	server.RegistrationStatus = 503
	_, err := BeginConnectedApps(t.Context(), cfg, server.Client, identity.BaseURL, "")
	require.ErrorContains(t, err, "HTTP 503")
	require.NoFileExists(t, clientFilePath(cfg))
}

func sendCallback(t *testing.T, flow *BrowserAuthorization, values url.Values) int {
	t.Helper()
	response, err := http.Get(flow.redirectURI + "?" + values.Encode())
	require.NoError(t, err)
	defer response.Body.Close()
	_, err = io.Copy(io.Discard, response.Body)
	require.NoError(t, err)
	return response.StatusCode
}

func TestConnectedAppsBrowserAuthorization(t *testing.T) {
	for _, result := range []string{
		"success", "state", "error", "no-code", "cancel", "timeout", "invalid_client", "server-error",
	} {
		t.Run(result, func(t *testing.T) {
			cfg := connectedConfig(t)
			server := identity.New(t)
			flow, err := BeginConnectedApps(t.Context(), cfg, server.Client, identity.BaseURL, "custom-name")
			require.NoError(t, err)
			defer flow.Close()
			address, err := url.Parse(flow.URL)
			require.NoError(t, err)
			query := address.Query()
			require.Equal(t, "S256", query.Get("code_challenge_method"))
			require.Len(t, flow.verifier, 43)
			require.Len(t, query.Get("state"), 43)
			require.True(t, strings.HasPrefix(flow.redirectURI, "http://127.0.0.1:"))
			server.Token = func(w http.ResponseWriter, r *http.Request) {
				require.NoError(t, r.ParseForm())
				require.Equal(t, "authorization_code", r.Form.Get("grant_type"))
				require.Equal(t, "public-client", r.Form.Get("client_id"))
				require.Equal(t, "browser-code", r.Form.Get("code"))
				require.Equal(t, flow.redirectURI, r.Form.Get("redirect_uri"))
				digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				require.Equal(t, query.Get("code_challenge"), base64.RawURLEncoding.EncodeToString(digest[:]))
				require.Empty(t, r.Form.Get("client_secret"))
				require.Empty(t, r.Header.Get("Authorization"))
				if result == "invalid_client" {
					w.WriteHeader(401)
					_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
					return
				}
				if result == "server-error" {
					w.WriteHeader(500)
					return
				}
				_, _ = io.WriteString(w, `{"access_token":"access","refresh_token":"refresh","expires_in":300}`)
			}
			// Unrelated paths must not consume the callback.
			response, err := http.Get(strings.TrimSuffix(flow.redirectURI, "/callback") + "/favicon.ico")
			require.NoError(t, err)
			require.Equal(t, 404, response.StatusCode)
			response.Body.Close()
			ctx := t.Context()
			switch result {
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "timeout":
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			default:
				values := url.Values{"state": {flow.state}, "code": {"browser-code"}}
				switch result {
				case "state":
					values.Set("state", "wrong")
				case "error":
					values.Set("error", "access_denied")
					values.Set("error_description", "user denied consent")
				case "no-code":
					values.Del("code")
				}
				status := sendCallback(t, flow, values)
				if result == "state" {
					require.Equal(t, 400, status)
					require.False(t, flow.received.Load())
					require.Empty(t, flow.result)
					require.Zero(t, server.Calls("/token"))
					values.Set("state", flow.state)
					status = sendCallback(t, flow, values)
				}
				if result == "error" || result == "no-code" {
					require.Equal(t, 400, status)
				} else {
					require.Equal(t, 200, status)
				}
			}
			token, err := flow.Wait(ctx)
			switch result {
			case "success", "state":
				require.NoError(t, err)
				require.Equal(t, ConnectedAppsMode, token.AuthMode)
				require.Equal(t, "public-client", token.ClientID)
				require.Equal(t, identity.BaseURL+"/token", token.TokenEndpoint)
				require.Equal(t, identity.BaseURL+"/revoke", token.RevocationEndpoint)
				require.Equal(t, 300, token.Token.ExpiresAfter)
			case "error":
				require.ErrorContains(t, err, "access_denied: user denied consent")
			case "no-code":
				require.ErrorContains(t, err, "no authorization code")
			case "cancel":
				require.ErrorIs(t, err, context.Canceled)
			case "timeout":
				require.ErrorContains(t, err, "unset "+LoginModeEnv)
			case "invalid_client":
				require.ErrorContains(t, err, "run login again")
				require.NoFileExists(t, clientFilePath(cfg))
			case "server-error":
				require.ErrorContains(t, err, "HTTP 500")
			}
			if result == "success" || result == "state" || result == "invalid_client" || result == "server-error" {
				require.Equal(t, 1, server.Calls("/token"))
			} else {
				require.Zero(t, server.Calls("/token"))
			}
			_, err = http.Get(flow.redirectURI)
			require.Error(t, err, "listener must close")
		})
	}
}

func useIdentityClient(t *testing.T, client *http.Client) {
	t.Helper()
	previous := newConnectedAppsHTTPClient
	newConnectedAppsHTTPClient = func(httpclient.ClientConfig) *http.Client { return client }
	t.Cleanup(func() { newConnectedAppsHTTPClient = previous })
}

func TestConnectedAppsTokenSource(t *testing.T) {
	for _, scenario := range []string{
		"rotation", "no-rotation", "401", "invalid_client", "invalid_grant", "reread", "reread-expired", "PAT",
	} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv(LoginModeEnv, "invalid-value-ignored")
			cfg := connectedConfig(t)
			server := identity.New(t)
			useIdentityClient(t, server.Client)
			require.NoError(t, atomicJSON(clientFilePath(cfg), map[string]string{"client_id": "public-client"}))
			original := &AccessToken{
				AuthMode: ConnectedAppsMode, ClientID: "public-client", TokenEndpoint: identity.BaseURL + "/token",
				RevocationEndpoint: identity.BaseURL + "/revoke",
				Token: &AccessTokenResponse{
					AuthToken:    "old-access",
					RefreshToken: "old-refresh",
					ExpiresAfter: 0,
				}, ReceivedAt: time.Now(),
			}
			if scenario == "401" {
				original.Token.ExpiresAfter = 300
			}
			require.NoError(t, SaveAccessToken(cfg, original))
			server.Token = func(w http.ResponseWriter, r *http.Request) {
				require.NoError(t, r.ParseForm())
				require.Equal(t, "refresh_token", r.Form.Get("grant_type"))
				require.Equal(t, "public-client", r.Form.Get("client_id"))
				require.Empty(t, r.Form.Get("client_secret"))
				require.Empty(t, r.Header.Get("Authorization"))
				if scenario == "invalid_client" {
					w.WriteHeader(401)
					_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
					return
				}
				if strings.HasPrefix(scenario, "reread") && r.Form.Get("refresh_token") == "old-refresh" {
					expiry := 300
					if scenario == "reread-expired" {
						expiry = 0
					}
					replacement := *original
					replacement.Token = &AccessTokenResponse{
						AuthToken:    "other-access",
						RefreshToken: "other-refresh",
						ExpiresAfter: expiry,
					}
					require.NoError(t, SaveAccessToken(cfg, &replacement))
					w.WriteHeader(400)
					_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
					return
				}
				if scenario == "invalid_grant" {
					w.WriteHeader(400)
					_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
					return
				}
				if scenario == "no-rotation" {
					_, _ = io.WriteString(w, `{"access_token":"new-access","expires_in":300}`)
					return
				}
				_, _ = io.WriteString(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":300}`)
			}
			opts := TokenSourceOptions{}
			if scenario == "PAT" {
				opts.PAT = "pat-token"
			}
			source := NewTokenSource(cfg, opts)
			var value string
			var err error
			if scenario == "401" {
				value, err = source.Refresh(t.Context(), "old-access")
			} else {
				value, err = source.Token(t.Context())
			}
			if scenario == "invalid_client" || scenario == "invalid_grant" {
				require.ErrorContains(t, err, "run login again")
				saved, err := loadAccessTokenFromDisk(credentialFilePath(cfg))
				require.NoError(t, err)
				require.Equal(t, "old-refresh", saved.Token.RefreshToken)
				if scenario == "invalid_client" {
					require.NoFileExists(t, clientFilePath(cfg))
				} else {
					require.FileExists(t, clientFilePath(cfg))
				}
				return
			}
			require.NoError(t, err)
			if scenario == "PAT" {
				require.Equal(t, "pat-token", value)
				require.Zero(t, server.Calls("/token"))
				return
			}
			if scenario == "reread" {
				require.Equal(t, "other-access", value)
			} else {
				require.Equal(t, "new-access", value)
			}
			saved, err := loadAccessTokenFromDisk(credentialFilePath(cfg))
			require.NoError(t, err)
			require.Equal(t, value, saved.Token.AuthToken)
			require.Equal(t, original.RevocationEndpoint, saved.RevocationEndpoint)
			if scenario == "no-rotation" {
				require.Equal(t, "old-refresh", saved.Token.RefreshToken)
			}
			require.Equal(t, ConnectedAppsMode, saved.AuthMode)
			info, err := os.Stat(credentialFilePath(cfg))
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
			if scenario == "reread-expired" {
				require.Equal(t, 2, server.Calls("/token"))
			}
		})
	}
}

func TestConnectedAppsJWTExpiry(t *testing.T) {
	server := identity.New(t)
	expected := time.Now().Add(2 * time.Minute).Unix()
	payload, err := json.Marshal(map[string]int64{"exp": expected})
	require.NoError(t, err)
	server.Token = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "header." + base64.RawURLEncoding.EncodeToString(payload) + ".signature",
			"refresh_token": "refresh", "expires_in": 999,
		})
	}
	token, err := exchangeConnectedToken(
		t.Context(),
		server.Client,
		identity.BaseURL+"/token",
		"public-client",
		url.Values{},
	)
	require.NoError(t, err)
	require.InDelta(t, 120, token.Token.ExpiresAfter, 2)
}

func TestIdentityRedirectsAreRejected(t *testing.T) {
	server := identity.New(t)
	server.Token = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil.example/steal", http.StatusTemporaryRedirect)
	}
	_, err := exchangeConnectedToken(t.Context(), server.Client, identity.BaseURL+"/token", "client", url.Values{})
	require.ErrorContains(t, err, "HTTP 307")
}

func TestIdentityCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	server := identity.New(t)
	_, err := exchangeConnectedToken(ctx, server.Client, identity.BaseURL+"/token", "client", url.Values{})
	require.True(t, errors.Is(err, context.Canceled))
}

func TestConnectedAppsRefreshAfter401(t *testing.T) {
	cfg := connectedConfig(t)
	server := identity.New(t)
	useIdentityClient(t, server.Client)
	require.NoError(t, SaveAccessToken(cfg, &AccessToken{
		AuthMode: ConnectedAppsMode, ClientID: "public-client", TokenEndpoint: identity.BaseURL + "/token",
		Token: &AccessTokenResponse{
			AuthToken:    "old-access",
			RefreshToken: "old-refresh",
			ExpiresAfter: 300,
		}, ReceivedAt: time.Now(),
	}))
	source := NewTokenSource(cfg, TokenSourceOptions{})
	attempts := 0
	client := NewRefreshingHTTPClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		attempts++
		status := http.StatusUnauthorized
		if attempts == 1 {
			require.Equal(t, "Bearer old-access", r.Header.Get("Authorization"))
		} else {
			require.Equal(t, "Bearer access", r.Header.Get("Authorization"))
			status = http.StatusOK
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     make(http.Header),
		}, nil
	}), source)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://eu.api.konghq.com", nil)
	require.NoError(t, err)
	token, err := source.Token(t.Context())
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, 2, attempts)
	require.Equal(t, 1, server.Calls("/token"))
}

func TestConnectedAppsErrorsDoNotExposeResponseSecrets(t *testing.T) {
	server := identity.New(t)
	server.Token = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": "invalid_grant", "error_description": "refresh token: sensitive-refresh-token",
			"access_token": "sensitive-access-token", "client_secret": "sensitive-secret",
		})
	}
	_, err := exchangeConnectedToken(t.Context(), server.Client, identity.BaseURL+"/token", "client", url.Values{})
	require.ErrorContains(t, err, "invalid_grant")
	require.NotContains(t, err.Error(), "sensitive")
}

func TestConnectedAppsExchangeRefreshTokenRequirements(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		grant       string
		access      string
		refresh     string
		wantRefresh string
		wantError   string
	}{
		{
			name: "login-pair", grant: "authorization_code", access: "access",
			refresh: "new-refresh", wantRefresh: "new-refresh",
		},
		{name: "login-needs-refresh", grant: "authorization_code", access: "access", wantError: "no refresh token"},
		{name: "refresh-retains-previous", grant: "refresh_token", access: "access", wantRefresh: "previous-refresh"},
		{
			name: "refresh-rotates", grant: "refresh_token", access: "access",
			refresh: "new-refresh", wantRefresh: "new-refresh",
		},
		{name: "login-needs-access", grant: "authorization_code", refresh: "new-refresh", wantError: "no access token"},
		{name: "refresh-needs-access", grant: "refresh_token", refresh: "new-refresh", wantError: "no access token"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server := identity.New(t)
			server.Token = func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": scenario.access, "refresh_token": scenario.refresh, "expires_in": 300,
				})
			}
			values := url.Values{"grant_type": {scenario.grant}, "refresh_token": {"previous-refresh"}}
			if scenario.grant == "authorization_code" {
				values.Set("redirect_uri", "http://127.0.0.1:49152/callback")
			}
			token, err := exchangeConnectedToken(
				t.Context(),
				server.Client,
				identity.BaseURL+"/token",
				"client",
				values,
			)
			if scenario.wantError != "" {
				require.ErrorContains(t, err, scenario.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, scenario.wantRefresh, token.Token.RefreshToken)
		})
	}
}

func TestConnectedAppsExchangeHasSeparateDeadline(t *testing.T) {
	for _, callerDeadline := range []bool{false, true} {
		name := "exchange-window"
		if callerDeadline {
			name = "caller-window"
		}
		t.Run(name, func(t *testing.T) {
			server := identity.New(t)
			ctx := t.Context()
			if callerDeadline {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
			}
			flow, err := BeginConnectedApps(ctx, connectedConfig(t), server.Client, identity.BaseURL, "")
			require.NoError(t, err)
			defer flow.Close()
			flow.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				deadline, ok := r.Context().Deadline()
				require.True(t, ok)
				if callerDeadline {
					parentDeadline, _ := ctx.Deadline()
					require.Equal(t, parentDeadline, deadline)
				} else {
					require.Greater(t, time.Until(deadline), 25*time.Second)
					require.LessOrEqual(t, time.Until(deadline), 30*time.Second)
				}
				return server.Client.Transport.RoundTrip(r)
			})}
			require.Equal(t, 200, sendCallback(t, flow, url.Values{"state": {flow.state}, "code": {"code"}}))
			token, err := flow.wait(ctx, time.Second)
			require.NoError(t, err)
			require.NotNil(t, token)
			require.Equal(t, 1, server.Calls("/token"))
		})
	}
}

func TestConnectedAppsWrongStateWaitsForAuthorizationTimeout(t *testing.T) {
	server := identity.New(t)
	flow, err := BeginConnectedApps(t.Context(), connectedConfig(t), server.Client, identity.BaseURL, "")
	require.NoError(t, err)
	defer flow.Close()
	require.Equal(t, 400, sendCallback(t, flow, url.Values{"state": {"wrong"}, "code": {"code"}}))
	_, err = flow.wait(t.Context(), time.Millisecond)
	require.ErrorContains(t, err, "login timed out")
	require.False(t, flow.received.Load())
	require.Zero(t, server.Calls("/token"))
}
