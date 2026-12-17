package executor

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

func TestSavedMCPUpstreamAuthExecution(t *testing.T) {
	for _, serverType := range []string{
		"conversion-only", "conversion-listener", "upstream-server", "passthrough-listener",
	} {
		for _, action := range []planner.ActionType{planner.ActionCreate, planner.ActionUpdate} {
			for _, status := range []int{200, 400, 422} {
				t.Run(fmt.Sprintf("%s/%s/%d", serverType, action, status), func(t *testing.T) {
					rejection := "AWS auth on " + serverType + " requires runtime 2.4 or later"
					if serverType == "passthrough-listener" {
						rejection = "AWS auth on passthrough-listener has invalid credentials"
					}
					fields := map[string]any{
						planner.FieldName: "tools", planner.FieldDisplayName: "Tools", planner.FieldType: serverType,
						planner.FieldManagedBy: resources.BuildChildManagedBy("default", false, "dev"),
						planner.FieldConfig: map[string]any{
							"url": "https://example.com/mcp", planner.FieldRoute: map[string]any{"paths": []any{"/mcp"}},
							planner.FieldUpstream: map[string]any{
								planner.FieldAuth: map[string]any{ // #nosec G101 -- vault references.
									planner.FieldType: "aws", planner.FieldRegion: "us-east-1",
									"access_key_id": "{vault://aws/id}", "secret_access_key": "{vault://aws/secret}",
									"session_token": "{vault://aws/session}", "assume_role_arn": "role-arn",
									"role_session_name": "tools", "sts_endpoint_url": "https://sts.example.com",
								},
							},
						},
						planner.FieldTools: []any{},
					}
					if strings.HasPrefix(serverType, "conversion-") {
						fields[planner.FieldTools] = []any{map[string]any{
							planner.FieldName: "lookup", "description": "Lookup", "method": "GET", "path": "/lookup",
						}}
					}
					if serverType == "upstream-server" {
						fields[planner.FieldConfig].(map[string]any)["tools_cache_ttl_seconds"] = float64(60)
					}
					response := map[string]any{}
					maps.Copy(response, fields)
					response[planner.FieldID] = "server-id"
					response["created_at"] = "2026-01-01T00:00:00Z"
					response["updated_at"] = "2026-01-01T00:00:00Z"
					responseData, err := json.Marshal(response)
					require.NoError(t, err)
					writes := 0
					httpClient := customPolicyHTTPClient(func(r *http.Request) (*http.Response, error) {
						code, body := 200, string(responseData)
						if r.Method == http.MethodGet {
							if strings.HasSuffix(r.URL.Path, "/mcp-servers") {
								body = `{"data":[]}`
								if action == planner.ActionUpdate {
									body = `{"data":[` + string(responseData) + `]}`
								}
							}
						} else {
							writes++
							wantMethod := http.MethodPost
							if action == planner.ActionUpdate {
								wantMethod = http.MethodPut
							} else {
								code = http.StatusCreated
							}
							require.Equal(t, wantMethod, r.Method)
							var sent map[string]any
							require.NoError(t, json.NewDecoder(r.Body).Decode(&sent))
							sentConfig := sent[planner.FieldConfig].(map[string]any)
							wantUpstream := fields[planner.FieldConfig].(map[string]any)[planner.FieldUpstream]
							require.Equal(t, wantUpstream, sentConfig[planner.FieldUpstream])
							if status != 200 {
								code = status
								body = fmt.Sprintf(`{"status":%d,"title":"Invalid configuration","instance":"test",`+
									`"detail":"MCP Server configuration rejected",`+
									`"invalid_parameters":[{"field":"config.upstream.auth","reason":%q}]}`,
									status, rejection)
							}
						}
						return &http.Response{
							StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
							Body: io.NopCloser(strings.NewReader(body)), Request: r,
						}, nil
					})
					sdk := &helpers.KonnectSDK{
						SDK: kkSDK.New(kkSDK.WithServerURL("https://example.test"), kkSDK.WithClient(httpClient)),
					}
					client := state.NewClient(
						state.ClientConfig{AIGatewayMCPServersAPI: sdk.GetAIGatewayMCPServersAPI()},
					)
					plan := planner.NewPlan(planner.CurrentPlanVersion, "test", planner.PlanModeApply)
					plan.AddChange(planner.PlannedChange{
						ID: "write-tools", ResourceType: planner.ResourceTypeAIGatewayMCPServer,
						ResourceRef: "tools", ResourceID: "server-id", Namespace: "default", Action: action,
						Parent: &planner.ParentInfo{ID: "gateway-id"}, Fields: fields,
						ChangedFields: map[string]planner.FieldChange{
							planner.FieldConfig: {New: fields[planner.FieldConfig]},
						},
					})
					plan.ExecutionOrder = []string{"write-tools"}
					data, err := json.Marshal(plan)
					require.NoError(t, err)
					var saved planner.Plan
					require.NoError(t, json.Unmarshal(data, &saved))
					result := New(client, nil, false).Execute(testContextWithLogger(), &saved)
					require.Equal(t, 1, writes)
					if status == 200 {
						require.Zerof(t, result.FailureCount, "%+v", result.Errors)
						require.Equal(t, 1, result.SuccessCount)
					} else {
						require.Equal(t, 1, result.FailureCount)
						require.Len(t, result.Errors, 1)
						message := result.Errors[0].Error
						require.Contains(t, message, "config.upstream.auth: "+rejection)
						require.Contains(t, message, fmt.Sprintf("HTTP %d", status))
						require.NotContains(t, message, `"invalid_parameters"`)
						t.Log(message)
					}
				})
			}
		}
	}
}
