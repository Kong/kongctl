package root

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	konnectcommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/konnect/auth"
	"github.com/stretchr/testify/require"
)

func TestLoginEnvironmentFromEffectiveBaseURL(t *testing.T) {
	const (
		techBase     = "https://eu.api.konghq.tech"
		prodHost     = "global.api.konghq.com"
		techHost     = "global.api.konghq.tech"
		prodIdentity = "konnect-global.us.identity.konghq.com"
		techIdentity = "konnect-global.us.identity.konghq.tech"
	)
	for _, tc := range []struct {
		name, profileConfig, baseEnv     string
		flags                            []string
		authHost, identityHost, clientID string
	}{
		{
			name: "flag", flags: []string{"--base-url", techBase},
			authHost: techHost, identityHost: techIdentity, clientID: konnectcommon.TechMachineClientID,
		},
		{
			name: "config", profileConfig: "    base-url: " + techBase + "\n",
			authHost: techHost, identityHost: techIdentity, clientID: konnectcommon.TechMachineClientID,
		},
		{
			name: "profile_env", baseEnv: techBase,
			authHost: techHost, identityHost: techIdentity, clientID: konnectcommon.TechMachineClientID,
		},
		{
			name: "flag_over_config", profileConfig: "    base-url: https://us.api.konghq.com\n",
			flags: []string{"--base-url", techBase}, authHost: techHost, identityHost: techIdentity,
			clientID: konnectcommon.TechMachineClientID,
		},
		{
			name:          "environment_config_over_inference",
			profileConfig: "    base-url: " + techBase + "\n    environment: production\n",
			authHost:      prodHost, identityHost: prodIdentity, clientID: konnectcommon.MachineClientIDDefault,
		},
		{
			name: "environment_flag_over_inference", baseEnv: techBase,
			flags: []string{"--konnect-env", "production"}, authHost: prodHost, identityHost: prodIdentity,
			clientID: konnectcommon.MachineClientIDDefault,
		},
		{
			name: "explicit_endpoints", baseEnv: techBase,
			profileConfig: "    base-auth-url: https://global.api.konghq.com\n" +
				"    identity-base-url: https://konnect-global.us.identity.konghq.com\n" +
				"    machine-client-id: " + konnectcommon.MachineClientIDDefault + "\n",
			authHost: prodHost, identityHost: prodIdentity, clientID: konnectcommon.MachineClientIDDefault,
		},
		{
			name: "custom_host", flags: []string{"--base-url", "https://konghq.tech.example.test"},
			authHost: prodHost, identityHost: prodIdentity, clientID: konnectcommon.MachineClientIDDefault,
		},
		{
			name: "production", flags: []string{"--base-url", konnectcommon.BaseURLDefault},
			authHost: prodHost, identityHost: prodIdentity, clientID: konnectcommon.MachineClientIDDefault,
		},
		{name: "default", authHost: prodHost, identityHost: prodIdentity, clientID: konnectcommon.MachineClientIDDefault},
	} {
		for _, mode := range []string{"device", auth.ConnectedAppsMode} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				t.Setenv(auth.LoginModeEnv, mode)
				t.Setenv("KONGCTL_DEFAULT_KONNECT_BASE_URL", tc.baseEnv)
				t.Setenv("KONGCTL_DEFAULT_KONNECT_ENVIRONMENT", "")
				t.Setenv("KONGCTL_NO_TELEMETRY", "true")

				type request struct{ host, path, clientID string }
				requests := make(chan request, 1)
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					values, err := url.ParseQuery(string(body))
					if err != nil {
						t.Error(err)
					}
					requests <- request{r.Host, r.URL.Path, values.Get("client_id")}
					// Stop before registering a client, opening a browser or saving any tokens.
					w.WriteHeader(http.StatusBadRequest)
				}))
				t.Cleanup(server.Close)
				address, err := url.Parse(server.URL)
				require.NoError(t, err)
				transport := server.Client().Transport.(*http.Transport).Clone()
				transport.Proxy = nil
				transport.DialTLSContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
					dialer := tls.Dialer{Config: transport.TLSClientConfig}
					return dialer.DialContext(ctx, "tcp", address.Host)
				}
				previous := http.DefaultTransport
				http.DefaultTransport = transport
				t.Cleanup(func() { http.DefaultTransport = previous })

				args := []string{"login", "--no-image"}
				if tc.profileConfig != "" {
					path := filepath.Join(t.TempDir(), "config.yaml")
					require.NoError(t, os.WriteFile(path, []byte("default:\n  konnect:\n"+tc.profileConfig), 0o600))
					args = append(args, "--config-file", path)
				}
				args = append(args, tc.flags...)
				result := executeRootForTest(t, args...)
				require.NotZero(t, result.exitCode, "stub must stop login")
				select {
				case got := <-requests:
					if mode == "device" {
						require.Equal(t, tc.authHost, got.host)
						require.Equal(t, konnectcommon.AuthPathDefault, got.path)
						require.Equal(t, tc.clientID, got.clientID)
					} else {
						require.Equal(t, tc.identityHost, got.host)
						require.Equal(t, "/auth/.well-known/openid-configuration", got.path)
					}
				default:
					t.Fatalf("no request reached the local test server: %s", result.stderr)
				}
			})
		}
	}
}
