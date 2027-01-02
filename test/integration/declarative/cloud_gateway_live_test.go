//go:build integration

package declarative_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kong/kongctl/internal/declarative/executor"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/stretchr/testify/require"
)

func TestHostedAIGatewayLive(t *testing.T) {
	profile := os.Getenv("KONGCTL_HOSTED_AI_TEST_PROFILE")
	if profile == "" {
		t.Skip("set KONGCTL_HOSTED_AI_TEST_PROFILE to run against a hosted AI Gateway test organization")
	}
	require.NotEmpty(t, os.Getenv("OPENAI_API_KEY"), "the upstream model provider needs a credential")
	require.NotEmpty(t, os.Getenv("CLOUD_GATEWAY_NETWORK_NAME"), "Dedicated requires an existing network")
	binary, err := filepath.Abs("../../../kongctl")
	require.NoError(t, err)

	for _, kind := range []string{"serverless", "dedicated"} {
		t.Run(kind, func(t *testing.T) {
			config, err := os.ReadFile(
				filepath.Join("../../../docs/examples/declarative/ai-gateway/hosted", kind+".yaml"),
			)
			require.NoError(t, err)
			name := "hosted-" + kind
			uniqueName := name + "-" + time.Now().UTC().Format("20060102150405")
			path := filepath.Join(t.TempDir(), "gateway.yaml")
			require.NoError(t, os.WriteFile(path, []byte(strings.ReplaceAll(string(config), name, uniqueName)), 0o600))

			run := func(ctx context.Context, verb string, extra ...string) ([]byte, error) {
				args := append([]string{verb, "--profile", profile, "-f", path}, extra...)
				return exec.CommandContext(ctx, binary, args...).Output()
			}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 20*time.Minute)
				defer cancel()
				if _, err := run(ctx, "delete", "--auto-approve", "-o", "json"); err != nil {
					t.Errorf("delete hosted test gateway %s: %v", uniqueName, err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
			defer cancel()
			applied, err := run(ctx, "apply", "--auto-approve", "-o", "json")
			require.NoError(t, err)
			var output struct {
				Execution struct {
					Applied []executor.AppliedChange `json:"applied_changes"`
				} `json:"execution"`
			}
			require.NoError(t, json.Unmarshal(applied, &output))
			var hosts []string
			for _, change := range output.Execution.Applied {
				if change.ResourceType == planner.ResourceTypeCloudGateway {
					hosts = append(hosts, change.ProxyHostnames...)
				}
			}
			require.NotEmpty(t, hosts)
			require.Eventually(t, func() bool {
				request, err := http.NewRequestWithContext(
					ctx,
					http.MethodPost,
					"https://"+hosts[0]+"/v1/chat/completions",
					strings.NewReader(`{"model":"my-gpt-4o","messages":[{"role":"user","content":"Say hello"}]}`),
				)
				if err != nil {
					return false
				}
				request.Header.Set("Content-Type", "application/json")
				response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
				if err != nil {
					return false
				}
				defer response.Body.Close()
				var body struct {
					Choices []json.RawMessage `json:"choices"`
				}
				if response.StatusCode != http.StatusOK {
					return false
				}
				return json.NewDecoder(response.Body).Decode(&body) == nil && len(body.Choices) > 0
			}, time.Minute, 5*time.Second, "the provisioned proxy should serve the declared model")

			planPath := filepath.Join(t.TempDir(), "plan.json")
			_, err = run(ctx, "plan", "--output-file", planPath)
			require.NoError(t, err)
			planned, err := os.ReadFile(planPath)
			require.NoError(t, err)
			var plan planner.Plan
			require.NoError(t, json.Unmarshal(planned, &plan))
			require.Zero(t, plan.Summary.TotalChanges)
			reapplied, err := run(ctx, "apply", "--auto-approve", "-o", "json")
			require.NoError(t, err)
			output.Execution.Applied = nil
			require.NoError(t, json.Unmarshal(reapplied, &output))
			require.Empty(t, output.Execution.Applied)
		})
	}
}
