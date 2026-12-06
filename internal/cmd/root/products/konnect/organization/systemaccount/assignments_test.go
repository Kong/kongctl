package systemaccount

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/konnect/helpers"
	cmdtest "github.com/kong/kongctl/test/cmd"
	configtest "github.com/kong/kongctl/test/config"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestSystemAccountRolesGetAndViewHonorPageSize(t *testing.T) {
	for _, configured := range []int{0, 1, 3, 10, 101, 1000} {
		t.Run(strconv.Itoa(configured), func(t *testing.T) {
			size := configured
			if size < 1 {
				size = common.DefaultRequestPageSize
			}
			size = min(size, 100)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				require.Equal(t, "/v3/system-accounts/account-1/assigned-roles", r.URL.Path)
				require.Equal(t, strconv.Itoa(size), r.URL.Query().Get("page[size]"))
				page, err := strconv.Atoi(r.URL.Query().Get("page[number]"))
				require.NoError(t, err)
				roles := make([]kkComps.AssignedRole, 0)
				for i := (page - 1) * size; i < min(page*size, 11); i++ {
					roles = append(
						roles,
						kkComps.AssignedRole{ID: new(fmt.Sprintf("role-%d", i)), RoleName: new("Viewer")},
					)
				}
				w.Header().Set("Content-Type", "application/json")
				require.NoError(t, json.NewEncoder(w).Encode(kkComps.AssignedRoleCollection{
					Data: roles,
					Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 11}},
				}))
			}))
			defer server.Close()
			cfg := &configtest.MockConfigHook{GetIntMock: func(key string) int {
				require.Equal(t, common.RequestPageSizeConfigPath, key)
				return configured
			}}
			roleAPI := &helpers.SystemAccountRolesAPIImpl{
				OrganizationAssignedRolesClientConfig: helpers.OrganizationAssignedRolesClientConfig{
					BaseURL: server.URL, HTTPClient: server.Client(),
				},
			}
			helper := &cmdtest.MockHelper{
				GetContextMock: func() context.Context { return t.Context() },
				GetConfigMock:  func() (config.Hook, error) { return cfg, nil },
				GetLoggerMock:  func() (*slog.Logger, error) { return slog.New(slog.NewTextHandler(io.Discard, nil)), nil },
				GetKonnectSDKMock: func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
					return &helpers.MockKonnectSDK{
						SystemAccountRolesFactory: func() helpers.SystemAccountRolesAPI { return roleAPI },
					}, nil
				},
			}
			roles, err := fetchSystemAccountRoles(helper, roleAPI, "account-1", cfg)
			require.NoError(t, err)
			require.Len(t, roles, 11)
			require.Equal(t, (11+size-1)/size, calls)
			calls = 0
			view, err := loadSystemAccountRolesForSystemAccount(
				t.Context(),
				helper,
				kkComps.SystemAccount{ID: new("account-1")},
			)
			require.NoError(t, err)
			require.Len(t, view.Rows, 11)
			require.Equal(t, (11+size-1)/size, calls)
		})
	}
}

func TestSystemAccountRolesRejectPartialReads(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			_, _ = w.Write([]byte(`{"data":[{"id":"first"}],"meta":{"page":{"total":2}}}`))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"message":"unavailable"}`))
	}))
	defer server.Close()
	cfg := &configtest.MockConfigHook{GetIntMock: func(string) int { return 1 }}
	helper := &cmdtest.MockHelper{
		GetContextMock: func() context.Context { return t.Context() },
		GetCmdMock:     func() *cobra.Command { return &cobra.Command{} },
	}
	roles, err := fetchSystemAccountRoles(helper, &helpers.SystemAccountRolesAPIImpl{
		OrganizationAssignedRolesClientConfig: helpers.OrganizationAssignedRolesClientConfig{
			BaseURL: server.URL, HTTPClient: server.Client(),
		},
	}, "account-1", cfg)
	require.ErrorContains(t, err, "503")
	require.Nil(t, roles)
	require.Equal(t, 2, calls)
}
