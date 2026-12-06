package executor

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/deck"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/log"
	"github.com/stretchr/testify/require"
)

type stubDeckRunner struct {
	calls  []deck.RunOptions
	err    error
	result *deck.RunResult
}

func (s *stubDeckRunner) Run(_ context.Context, opts deck.RunOptions) (*deck.RunResult, error) {
	s.calls = append(s.calls, opts)
	if s.result != nil {
		return s.result, s.err
	}
	return &deck.RunResult{}, s.err
}

type stubDeckTokenSource struct {
	token string
}

func (s stubDeckTokenSource) Token(context.Context) (string, error) {
	return s.token, nil
}

type stubGatewayServiceAPI struct {
	requests []kkOps.ListServiceRequest
	services []kkComps.Service
}

func (s *stubGatewayServiceAPI) ListService(
	_ context.Context,
	request kkOps.ListServiceRequest,
	_ ...kkOps.Option,
) (*kkOps.ListServiceResponse, error) {
	s.requests = append(s.requests, request)
	return &kkOps.ListServiceResponse{
		Object: &kkOps.ListServiceResponseBody{
			Data: s.services,
		},
	}, nil
}

func TestExecuteDeckStepUpdatesImplementation(t *testing.T) {
	cpID := "11111111-1111-1111-1111-111111111111"
	cpName := "cp-name"
	serviceID := "svc-id"
	selectorName := "svc-name"
	rootDir := t.TempDir()
	planBaseDir := filepath.Join(rootDir, "plans")
	deckBaseDir := filepath.Join("..", "configs", "prod")
	expectedWorkDir := filepath.Join(rootDir, "configs", "prod")

	runner := &stubDeckRunner{}
	serviceAPI := &stubGatewayServiceAPI{services: []kkComps.Service{{ID: &serviceID, Name: &selectorName}}}
	stateClient := state.NewClient(state.ClientConfig{
		GatewayServiceAPI: serviceAPI,
	})

	exec := NewWithOptions(stateClient, nil, false, Options{
		DeckRunner:         runner,
		KonnectToken:       "stale-token",
		KonnectTokenSource: stubDeckTokenSource{token: "token-123"},
		KonnectBaseURL:     "https://api.konghq.com",
		Mode:               planner.PlanModeApply,
		PlanBaseDir:        planBaseDir,
	})

	plan := planner.NewPlan("1.0", "test", planner.PlanModeApply)
	plan.Changes = []planner.PlannedChange{
		{
			ID:           "1",
			ResourceType: planner.ResourceTypeDeck,
			ResourceRef:  "cp-ref",
			Action:       planner.ActionExternalTool,
			Fields: map[string]any{
				"control_plane_ref":  cpID,
				"control_plane_id":   cpID,
				"control_plane_name": cpName,
				"deck_base_dir":      deckBaseDir,
				"files":              []string{"gateway-service.yaml"},
			},
			PostResolutionTargets: []planner.PostResolutionTarget{
				{
					ResourceType:     "gateway_service",
					ResourceRef:      "gw-ref",
					Workspace:        "finance",
					ControlPlaneRef:  cpID,
					ControlPlaneID:   cpID,
					ControlPlaneName: cpName,
					Selector: &planner.ExternalToolSelector{
						MatchFields: map[string]string{
							"name": selectorName,
						},
					},
				},
			},
		},
		{
			ID:           "2",
			ResourceType: "api_implementation",
			ResourceRef:  "impl",
			Action:       planner.ActionCreate,
			Fields: map[string]any{
				"service": map[string]any{
					"id":               "__REF__:gw-ref#id",
					"control_plane_id": "",
				},
			},
		},
	}

	ctx := context.WithValue(context.Background(), log.LoggerKey, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := exec.executeDeckStep(ctx, &plan.Changes[0], plan)
	require.NoError(t, err)

	require.Len(t, serviceAPI.requests, 1)
	require.Equal(t, "finance", serviceAPI.requests[0].Workspace)
	require.Len(t, runner.calls, 1)
	require.Equal(t, "apply", runner.calls[0].Mode)
	require.Equal(t, "token-123", runner.calls[0].KonnectToken)
	require.Equal(t, cpName, runner.calls[0].KonnectControlPlaneName)
	require.Equal(t, expectedWorkDir, runner.calls[0].WorkDir)
	expectedArgs := []string{
		"gateway",
		"apply",
		"--json-output",
		"--no-color",
		"gateway-service.yaml",
	}
	require.Equal(t, expectedArgs, runner.calls[0].Args)

	serviceMap := plan.Changes[1].Fields["service"].(map[string]any)
	require.Equal(t, map[string]any{"id": serviceID, "control_plane_id": cpID}, serviceMap)
	require.Equal(t, serviceID, exec.refToID["gateway_service"]["gw-ref"])
}

func TestExecutorDryRunSkipsDeckRunner(t *testing.T) {
	runner := &stubDeckRunner{}
	exec := NewWithOptions(nil, nil, true, Options{
		DeckRunner: runner,
		Mode:       planner.PlanModeApply,
	})

	plan := planner.NewPlan("1.0", "test", planner.PlanModeApply)
	plan.AddChange(planner.PlannedChange{
		ID:           "1",
		ResourceType: planner.ResourceTypeDeck,
		ResourceRef:  "cp-ref",
		Action:       planner.ActionExternalTool,
		Fields: map[string]any{
			"control_plane_id":   "cp-id",
			"control_plane_name": "cp-name",
			"files":              []string{"gateway-service.yaml"},
		},
		PostResolutionTargets: []planner.PostResolutionTarget{
			{
				ResourceType:     "gateway_service",
				ResourceRef:      "gw-ref",
				ControlPlaneRef:  "cp-id",
				ControlPlaneID:   "cp-id",
				ControlPlaneName: "cp-name",
				Selector: &planner.ExternalToolSelector{
					MatchFields: map[string]string{
						"name": "svc-name",
					},
				},
			},
		},
	})
	plan.SetExecutionOrder([]string{"1"})

	result := exec.Execute(context.Background(), plan)
	require.Len(t, runner.calls, 0)
	require.Equal(t, 1, result.SkippedCount)
}

func TestExecuteDeckStepSkipsResolutionWithoutDependencies(t *testing.T) {
	runner := &stubDeckRunner{}
	exec := NewWithOptions(nil, nil, false, Options{
		DeckRunner:     runner,
		KonnectToken:   "token-123",
		KonnectBaseURL: "https://api.konghq.com",
		Mode:           planner.PlanModeSync,
	})

	plan := planner.NewPlan("1.0", "test", planner.PlanModeSync)
	plan.Changes = []planner.PlannedChange{
		{
			ID:           "1",
			ResourceType: planner.ResourceTypeDeck,
			ResourceRef:  "cp-ref",
			Action:       planner.ActionExternalTool,
			Fields: map[string]any{
				"control_plane_id":   "11111111-1111-1111-1111-111111111111",
				"control_plane_name": "cp-name",
				"files":              []string{"gateway-service.yaml"},
			},
			PostResolutionTargets: []planner.PostResolutionTarget{
				{
					ResourceType:     "gateway_service",
					ResourceRef:      "gw-ref",
					ControlPlaneRef:  "cp-ref",
					ControlPlaneID:   "11111111-1111-1111-1111-111111111111",
					ControlPlaneName: "cp-name",
					Selector: &planner.ExternalToolSelector{
						MatchFields: map[string]string{
							"name": "svc-name",
						},
					},
				},
			},
		},
	}

	ctx := context.WithValue(context.Background(), log.LoggerKey, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := exec.executeDeckStep(ctx, &plan.Changes[0], plan)
	require.NoError(t, err)
	require.Len(t, runner.calls, 1)
}

func TestDeckSummaryFromJSONNormalizesBareMaskedDeckEnvValues(t *testing.T) {
	stdout := `{
		"summary":{"created":1,"updated":0,"deleted":0},
		"changes":[{"kind":"plugin","config":{"minute":[masked]}}],
		"warnings":[],
		"errors":[]
	}`

	summary, ok := deckSummaryFromJSON(stdout)
	require.True(t, ok)
	require.Equal(t, "apply", summary.Kind)
	require.Equal(t, 1, summary.Created)
	require.Equal(t, 0, summary.Updated)
	require.Equal(t, 0, summary.Deleted)
	require.True(t, summary.HasSummary)
}
