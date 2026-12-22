package declarative

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	cmdpkg "github.com/kong/kongctl/internal/cmd"
	konnectcommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/declarative/executor"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/kong/kongctl/internal/konnect/helpers"
	utilviper "github.com/kong/kongctl/internal/util/viper"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testDeclarativeConfig() *config.ProfiledConfig {
	return config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))
}

func testDeclarativeLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testDeclarativeLoggerTo(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func TestNormalizeSecretFileSourcesMakesPlanPathsPortable(t *testing.T) {
	planDir := t.TempDir()
	secretPath := filepath.Join(planDir, "certs", "runtime.key")
	plan := planner.NewPlan(planner.CurrentPlanVersion, "test", planner.PlanModeApply)
	plan.AddChange(planner.PlannedChange{
		ResourceType: planner.ResourceTypeAIGatewayCertificate, ResourceRef: "runtime-cert",
		SecretWrites: []planner.SecretWriteIntent{{Expression: tags.SecretExpression{Parts: []tags.SecretPart{{
			Source: &tags.SecretSource{Kind: "file", Reference: secretPath, RootDir: planDir},
		}}}}},
	})

	require.NoError(t, normalizeSecretFileSources(plan, filepath.Join(planDir, "plan.json")))
	source := plan.Changes[0].SecretWrites[0].Expression.Parts[0].Source
	require.Equal(t, filepath.Join("certs", "runtime.key"), source.Reference)
	require.Empty(t, source.RootDir)
}

func TestNormalizeSecretFileSourcesRejectsSourceOutsidePlanDirectory(t *testing.T) {
	planDir := t.TempDir()
	outsideDir := t.TempDir()
	plan := planner.NewPlan(planner.CurrentPlanVersion, "test", planner.PlanModeApply)
	plan.AddChange(planner.PlannedChange{
		ResourceType: planner.ResourceTypeAIGatewayCertificate, ResourceRef: "runtime-cert",
		SecretWrites: []planner.SecretWriteIntent{{Expression: tags.SecretExpression{Parts: []tags.SecretPart{{
			Source: &tags.SecretSource{
				Kind: "file", Reference: filepath.Join(outsideDir, "runtime.key"), RootDir: outsideDir,
			},
		}}}}},
	})

	err := normalizeSecretFileSources(plan, filepath.Join(planDir, "plan.json"))
	require.ErrorContains(t, err, "outside plan directory")
}

type declarativeAIGatewayConsumerGroupsAPI struct {
	listCalled bool
}

func (d *declarativeAIGatewayConsumerGroupsAPI) ListAiGatewayConsumerGroups(
	context.Context,
	kkOps.ListAiGatewayConsumerGroupsRequest,
	...kkOps.Option,
) (*kkOps.ListAiGatewayConsumerGroupsResponse, error) {
	d.listCalled = true
	return &kkOps.ListAiGatewayConsumerGroupsResponse{
		ListAIGatewayConsumerGroupsResponse: &kkComps.ListAIGatewayConsumerGroupsResponse{},
	}, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) CreateAiGatewayConsumerGroup(
	context.Context,
	string,
	kkComps.CreateAIGatewayConsumerGroupRequest,
	...kkOps.Option,
) (*kkOps.CreateAiGatewayConsumerGroupResponse, error) {
	return nil, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) GetAiGatewayConsumerGroup(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.GetAiGatewayConsumerGroupResponse, error) {
	return nil, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) UpdateAiGatewayConsumerGroup(
	context.Context,
	kkOps.UpdateAiGatewayConsumerGroupRequest,
	...kkOps.Option,
) (*kkOps.UpdateAiGatewayConsumerGroupResponse, error) {
	return nil, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) DeleteAiGatewayConsumerGroup(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.DeleteAiGatewayConsumerGroupResponse, error) {
	return nil, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) ListAiGatewayConsumersInConsumerGroup(
	context.Context,
	kkOps.ListAiGatewayConsumersInConsumerGroupRequest,
	...kkOps.Option,
) (*kkOps.ListAiGatewayConsumersInConsumerGroupResponse, error) {
	return &kkOps.ListAiGatewayConsumersInConsumerGroupResponse{
		ListAIGatewayConsumersResponse: &kkComps.ListAIGatewayConsumersResponse{},
	}, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) AddAiGatewayConsumerToConsumerGroup(
	context.Context,
	kkOps.AddAiGatewayConsumerToConsumerGroupRequest,
	...kkOps.Option,
) (*kkOps.AddAiGatewayConsumerToConsumerGroupResponse, error) {
	return nil, nil
}

func (d *declarativeAIGatewayConsumerGroupsAPI) RemoveAiGatewayConsumerFromConsumerGroup(
	context.Context,
	kkOps.RemoveAiGatewayConsumerFromConsumerGroupRequest,
	...kkOps.Option,
) (*kkOps.RemoveAiGatewayConsumerFromConsumerGroupResponse, error) {
	return nil, nil
}

var _ helpers.AIGatewayConsumerGroupsAPI = (*declarativeAIGatewayConsumerGroupsAPI)(nil)

func TestCreateStateClientWiresAIGatewayConsumerGroupsAPI(t *testing.T) {
	groupAPI := &declarativeAIGatewayConsumerGroupsAPI{}
	client := createStateClient(&helpers.MockKonnectSDK{
		CPAPIFactory: func() helpers.ControlPlaneAPI { return nil },
		AIGatewayConsumerGroupsFactory: func() helpers.AIGatewayConsumerGroupsAPI {
			return groupAPI
		},
	}, testDeclarativeConfig())

	groups, err := client.ListAIGatewayConsumerGroups(context.Background(), "gateway-id")

	require.NoError(t, err)
	require.True(t, groupAPI.listCalled)
	require.Empty(t, groups)
}

func TestMaxConcurrencyFromCmd(t *testing.T) {
	t.Run("uses default value when flag is not set", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))

		got, err := maxConcurrencyFromCmd(cmd, cfg)
		require.NoError(t, err)
		assert.Equal(t, executor.DefaultMaxConcurrency, got)
	})

	t.Run("uses config value when flag is not set", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))
		cfg.Set(maxConcurrencyConfigPath, 17)

		got, err := maxConcurrencyFromCmd(cmd, cfg)
		require.NoError(t, err)
		assert.Equal(t, 17, got)
	})

	t.Run("accepts value within range", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)
		require.NoError(t, cmd.Flags().Set("max-concurrency", "42"))

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))

		got, err := maxConcurrencyFromCmd(cmd, cfg)
		require.NoError(t, err)
		assert.Equal(t, 42, got)
	})

	t.Run("prefers flag value over config value", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)
		require.NoError(t, cmd.Flags().Set("max-concurrency", "42"))

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))
		cfg.Set(maxConcurrencyConfigPath, 17)

		got, err := maxConcurrencyFromCmd(cmd, cfg)
		require.NoError(t, err)
		assert.Equal(t, 42, got)
	})

	t.Run("rejects value below minimum", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)
		require.NoError(t, cmd.Flags().Set("max-concurrency", "0"))

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))

		_, err := maxConcurrencyFromCmd(cmd, cfg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--max-concurrency must be between")
	})

	t.Run("rejects value above maximum", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)
		require.NoError(t, cmd.Flags().Set("max-concurrency", "1000"))

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))

		_, err := maxConcurrencyFromCmd(cmd, cfg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--max-concurrency must be between")
	})

	t.Run("rejects out-of-range value from config (below minimum)", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))
		cfg.Set(maxConcurrencyConfigPath, 0)

		_, err := maxConcurrencyFromCmd(cmd, cfg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--max-concurrency must be between")
	})

	t.Run("rejects out-of-range value from config (above maximum)", func(t *testing.T) {
		cmd := &cobra.Command{}
		addMaxConcurrencyFlag(cmd)

		cfg := config.BuildProfiledConfig("default", "nonexistent.yaml", utilviper.NewViper("nonexistent.yaml"))
		cfg.Set(maxConcurrencyConfigPath, 1000)

		_, err := maxConcurrencyFromCmd(cmd, cfg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--max-concurrency must be between")
	})
}

func Test_validateExecutionPlans(t *testing.T) {
	tests := []struct {
		name      string
		validate  func(*planner.Plan, string) error
		mode      planner.PlanMode
		actions   []planner.ActionType
		wantError []string
	}{
		{
			name:     "apply accepts create update and external tool actions",
			validate: validateApplyPlan,
			mode:     planner.PlanModeApply,
			actions: []planner.ActionType{
				planner.ActionCreate,
				planner.ActionUpdate,
				planner.ActionExternalTool,
			},
		},
		{
			name:     "apply rejects sync mode",
			validate: validateApplyPlan,
			mode:     planner.PlanModeSync,
			wantError: []string{
				`plan "test-plan.json" was generated in "sync" mode`,
				`apply command, which requires "apply" mode`,
				"To use the apply command, regenerate the plan with:\n" +
					"> kongctl plan --mode apply -f <files> --output-file <plan-file>",
				"To execute this plan, use the sync command:\n" +
					"> kongctl sync --plan <plan-file>",
			},
		},
		{
			name:     "apply rejects delete mode",
			validate: validateApplyPlan,
			mode:     planner.PlanModeDelete,
			wantError: []string{
				`plan "test-plan.json" was generated in "delete" mode`,
				`apply command, which requires "apply" mode`,
				`kongctl delete --plan <plan-file>`,
			},
		},
		{
			name:     "apply rejects delete actions",
			validate: validateApplyPlan,
			mode:     planner.PlanModeApply,
			actions:  []planner.ActionType{planner.ActionDelete},
			wantError: []string{
				`contains "DELETE" action`,
				`cannot be executed by the apply command`,
				`Allowed actions for apply plans: CREATE, UPDATE, EXTERNAL_TOOL`,
				"To use the apply command, regenerate the plan with:\n" +
					"> kongctl plan --mode apply",
			},
		},
		{
			name:     "apply rejects unknown actions",
			validate: validateApplyPlan,
			mode:     planner.PlanModeApply,
			actions:  []planner.ActionType{"REPLACE"},
			wantError: []string{
				`contains "REPLACE" action`,
				`Allowed actions for apply plans: CREATE, UPDATE, EXTERNAL_TOOL`,
			},
		},
		{
			name:     "sync accepts all supported actions",
			validate: validateSyncPlan,
			mode:     planner.PlanModeSync,
			actions: []planner.ActionType{
				planner.ActionCreate,
				planner.ActionUpdate,
				planner.ActionDelete,
				planner.ActionExternalTool,
			},
		},
		{
			name:     "sync rejects apply mode",
			validate: validateSyncPlan,
			mode:     planner.PlanModeApply,
			wantError: []string{
				`plan "test-plan.json" was generated in "apply" mode`,
				`sync command, which requires "sync" mode`,
				`kongctl apply --plan <plan-file>`,
			},
		},
		{
			name:     "sync rejects delete mode",
			validate: validateSyncPlan,
			mode:     planner.PlanModeDelete,
			wantError: []string{
				`plan "test-plan.json" was generated in "delete" mode`,
				`sync command, which requires "sync" mode`,
				`kongctl delete --plan <plan-file>`,
			},
		},
		{
			name:     "sync rejects unknown actions",
			validate: validateSyncPlan,
			mode:     planner.PlanModeSync,
			actions:  []planner.ActionType{"REPLACE"},
			wantError: []string{
				`contains "REPLACE" action`,
				`Allowed actions for sync plans: CREATE, UPDATE, DELETE, EXTERNAL_TOOL`,
			},
		},
		{
			name:     "delete accepts delete actions",
			validate: validateDeletePlan,
			mode:     planner.PlanModeDelete,
			actions:  []planner.ActionType{planner.ActionDelete},
		},
		{
			name:     "delete rejects apply mode",
			validate: validateDeletePlan,
			mode:     planner.PlanModeApply,
			wantError: []string{
				`plan "test-plan.json" was generated in "apply" mode`,
				`delete command, which requires "delete" mode`,
				`kongctl apply --plan <plan-file>`,
			},
		},
		{
			name:     "delete rejects sync mode",
			validate: validateDeletePlan,
			mode:     planner.PlanModeSync,
			wantError: []string{
				`plan "test-plan.json" was generated in "sync" mode`,
				`delete command, which requires "delete" mode`,
				`kongctl sync --plan <plan-file>`,
			},
		},
		{
			name:     "delete rejects create actions",
			validate: validateDeletePlan,
			mode:     planner.PlanModeDelete,
			actions:  []planner.ActionType{planner.ActionCreate},
			wantError: []string{
				`contains "CREATE" action`,
				`Allowed actions for delete plans: DELETE`,
			},
		},
		{
			name:     "delete rejects update actions",
			validate: validateDeletePlan,
			mode:     planner.PlanModeDelete,
			actions:  []planner.ActionType{planner.ActionUpdate},
			wantError: []string{
				`contains "UPDATE" action`,
				`Allowed actions for delete plans: DELETE`,
			},
		},
		{
			name:     "delete rejects external tool actions",
			validate: validateDeletePlan,
			mode:     planner.PlanModeDelete,
			actions:  []planner.ActionType{planner.ActionExternalTool},
			wantError: []string{
				`contains "EXTERNAL_TOOL" action`,
				`Allowed actions for delete plans: DELETE`,
			},
		},
		{
			name:     "delete rejects unknown actions",
			validate: validateDeletePlan,
			mode:     planner.PlanModeDelete,
			actions:  []planner.ActionType{"REPLACE"},
			wantError: []string{
				`contains "REPLACE" action`,
				`Allowed actions for delete plans: DELETE`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := &planner.Plan{
				Metadata: planner.PlanMetadata{Mode: tt.mode},
				Changes:  make([]planner.PlannedChange, 0, len(tt.actions)),
			}
			for _, action := range tt.actions {
				plan.Changes = append(plan.Changes, planner.PlannedChange{Action: action})
			}

			err := tt.validate(plan, "test-plan.json")
			if len(tt.wantError) == 0 {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			for _, expected := range tt.wantError {
				assert.Contains(t, err.Error(), expected)
			}
		})
	}
}

func Test_validateExecutionPlanDescribesStdin(t *testing.T) {
	plan := &planner.Plan{
		Metadata: planner.PlanMetadata{Mode: planner.PlanModeDelete},
	}

	err := validateApplyPlan(plan, "-")

	require.Error(t, err)
	assert.Contains(t, err.Error(), `plan from stdin was generated in "delete" mode`)
	assert.Contains(
		t,
		err.Error(),
		"To use the apply command, regenerate the plan with:\n"+
			"> kongctl plan --mode apply -f <files> --output-file <plan-file>",
	)
	assert.Contains(
		t,
		err.Error(),
		"To execute this plan, use the delete command:\n"+
			"> kongctl delete --plan -",
	)
}

func Test_validateExecutionPlanDoesNotRecommendInvalidPlanModeCommand(t *testing.T) {
	plan := &planner.Plan{
		Metadata: planner.PlanMetadata{Mode: planner.PlanModeApply},
		Changes: []planner.PlannedChange{
			{Action: planner.ActionDelete},
		},
	}

	err := validateSyncPlan(plan, "edited-plan.json")

	require.Error(t, err)
	assert.Contains(t, err.Error(), `sync command, which requires "sync" mode`)
	assert.NotContains(t, err.Error(), "To execute this plan, use the ")
	assert.NotContains(t, err.Error(), "kongctl apply --plan")
}

func Test_parsePlanMode(t *testing.T) {
	tests := []struct {
		name     string
		mode     string
		expected planner.PlanMode
		errMsg   string
	}{
		{
			name:     "sync mode",
			mode:     "sync",
			expected: planner.PlanModeSync,
		},
		{
			name:     "apply mode",
			mode:     "apply",
			expected: planner.PlanModeApply,
		},
		{
			name:     "delete mode",
			mode:     "delete",
			expected: planner.PlanModeDelete,
		},
		{
			name:   "invalid mode",
			mode:   "invalid",
			errMsg: `invalid mode "invalid": must be 'sync', 'apply', or 'delete'`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode, err := parsePlanMode(tt.mode)
			if tt.errMsg != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errMsg)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.expected, mode)
		})
	}
}

func TestDeclarativeCommandsRequireExplicitFilename(t *testing.T) {
	tests := []struct {
		name string
		cmd  *cobra.Command
	}{
		{name: "plan", cmd: newDeclarativePlanCmd()},
		{name: "apply", cmd: newDeclarativeApplyCmd()},
		{name: "sync", cmd: newDeclarativeSyncCmd()},
		{name: "diff", cmd: newDeclarativeDiffCmd()},
		{name: "delete", cmd: newDeclarativeDeleteCmd()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cmd.RunE(tt.cmd, nil)
			require.Error(t, err)
			assert.True(t, cmdpkg.IsUsageError(err))
			assert.Equal(
				t,
				"no configuration sources specified; use -f to specify files, directories, or URLs",
				err.Error(),
			)
		})
	}
}

func TestDeclarativeCommandsExposeRemoteSourceFlags(t *testing.T) {
	tests := []struct {
		name string
		cmd  *cobra.Command
	}{
		{name: "plan", cmd: newDeclarativePlanCmd()},
		{name: "apply", cmd: newDeclarativeApplyCmd()},
		{name: "sync", cmd: newDeclarativeSyncCmd()},
		{name: "diff", cmd: newDeclarativeDiffCmd()},
		{name: "delete", cmd: newDeclarativeDeleteCmd()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filenameFlag := tt.cmd.Flags().Lookup("filename")
			require.NotNil(t, filenameFlag)
			assert.Contains(t, filenameFlag.Usage, "URL")

			saveDirFlag := tt.cmd.Flags().Lookup(remoteFileSaveDirFlagName)
			require.NotNil(t, saveDirFlag)
			assert.Contains(t, saveDirFlag.Usage, "remote")
			assert.Equal(t, remoteFileSaveDirFlagShort, saveDirFlag.Shorthand)

			saveForceFlag := tt.cmd.Flags().Lookup(remoteFileSaveForceFlagName)
			require.NotNil(t, saveForceFlag)
			assert.Contains(t, saveForceFlag.Usage, "Overwrite")
			assert.Equal(t, remoteFileSaveForceFlagShort, saveForceFlag.Shorthand)

			remoteAuthFlag := tt.cmd.Flags().Lookup(remoteFileAuthFlagName)
			require.NotNil(t, remoteAuthFlag)
			assert.Contains(t, remoteAuthFlag.Usage, "auto|none")
		})
	}
}

func TestSourcesForCommand_SaveDir(t *testing.T) {
	t.Run("saves URL source and returns saved file source", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte("portals: []\n"))
			require.NoError(t, err)
		}))
		defer server.Close()

		cmd := newDeclarativeApplyCmd()
		var stderr bytes.Buffer
		cmd.SetErr(&stderr)
		var logs bytes.Buffer

		saveDir := t.TempDir()
		savePath := filepath.Join(saveDir, "config.yaml")
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, saveDir))

		sources, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{server.URL + "/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLoggerTo(&logs),
		)
		require.NoError(t, err)
		require.Len(t, sources, 1)
		assert.Equal(t, savePath, sources[0].Path)
		assert.Equal(t, loader.SourceTypeFile, sources[0].Type)

		content, err := os.ReadFile(savePath)
		require.NoError(t, err)
		assert.Equal(t, "portals: []\n", string(content))
		assert.Empty(t, stderr.String())
		assert.Contains(t, logs.String(), "saved remote source")
		assert.Contains(t, logs.String(), "path="+savePath)
	})

	t.Run("saves multiple URL sources and returns saved file sources", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/portal.yaml":
				_, err := w.Write([]byte("portals: []\n"))
				require.NoError(t, err)
			case "/api.yaml":
				_, err := w.Write([]byte("apis: []\n"))
				require.NoError(t, err)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		cmd := newDeclarativeApplyCmd()
		var stderr bytes.Buffer
		cmd.SetErr(&stderr)

		saveDir := t.TempDir()
		portalPath := filepath.Join(saveDir, "portal.yaml")
		apiPath := filepath.Join(saveDir, "api.yaml")
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, saveDir))

		sources, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{server.URL + "/portal.yaml", server.URL + "/api.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.NoError(t, err)
		require.Len(t, sources, 2)
		assert.Equal(t, loader.Source{Path: portalPath, Type: loader.SourceTypeFile}, sources[0])
		assert.Equal(t, loader.Source{Path: apiPath, Type: loader.SourceTypeFile}, sources[1])

		content, err := os.ReadFile(portalPath)
		require.NoError(t, err)
		assert.Equal(t, "portals: []\n", string(content))
		content, err = os.ReadFile(apiPath)
		require.NoError(t, err)
		assert.Equal(t, "apis: []\n", string(content))
		assert.Empty(t, stderr.String())
	})

	t.Run("saves URL sources and preserves local sources", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte("apis: []\n"))
			require.NoError(t, err)
		}))
		defer server.Close()

		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.yaml")
		require.NoError(t, os.WriteFile(configPath, []byte("portals: []\n"), 0o600))
		saveDir := filepath.Join(dir, "saved")
		savePath := filepath.Join(saveDir, "api.yaml")

		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, saveDir))

		sources, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{configPath, server.URL + "/api.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.NoError(t, err)
		require.Len(t, sources, 2)
		assert.Equal(t, loader.Source{Path: configPath, Type: loader.SourceTypeFile}, sources[0])
		assert.Equal(t, loader.Source{Path: savePath, Type: loader.SourceTypeFile}, sources[1])
	})

	t.Run("rejects plan input", func(t *testing.T) {
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, t.TempDir()))

		_, _, err := sourcesForCommand(cmd, "plan.json", nil, testDeclarativeConfig(), testDeclarativeLogger())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--remote-file-save-dir cannot be used with --plan")
	})

	t.Run("rejects input without URL sources", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.yaml")
		require.NoError(t, os.WriteFile(configPath, []byte("portals: []\n"), 0o600))

		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, filepath.Join(dir, "saved")))

		_, _, err := sourcesForCommand(cmd, "", []string{configPath}, testDeclarativeConfig(), testDeclarativeLogger())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--remote-file-save-dir requires at least one URL source")
	})

	t.Run("rejects duplicate remote filenames before fetching", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			_, err := w.Write([]byte("portals: []\n"))
			require.NoError(t, err)
		}))
		defer server.Close()

		dir := t.TempDir()
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, dir))

		_, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{server.URL + "/one/config.yaml", server.URL + "/two/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `would save as "config.yaml"`)
		assert.Zero(t, requests.Load())
	})

	t.Run("rejects URL without filename", func(t *testing.T) {
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, t.TempDir()))

		_, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{"https://example.com/config/"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "URL path must include a filename")
	})

	t.Run("rejects existing save target", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte("portals: []\n"))
			require.NoError(t, err)
		}))
		defer server.Close()

		saveDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(saveDir, "config.yaml"), []byte("existing"), 0o600))
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, saveDir))

		_, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{server.URL + "/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "file already exists")
	})

	t.Run("overwrites existing save target when requested", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte("portals: []\n"))
			require.NoError(t, err)
		}))
		defer server.Close()

		saveDir := t.TempDir()
		savePath := filepath.Join(saveDir, "config.yaml")
		require.NoError(t, os.WriteFile(savePath, []byte("old content"), 0o600))
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, saveDir))
		require.NoError(t, cmd.Flags().Set(remoteFileSaveForceFlagName, "true"))

		sources, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{server.URL + "/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.NoError(t, err)
		require.Len(t, sources, 1)
		assert.Equal(t, loader.Source{Path: savePath, Type: loader.SourceTypeFile}, sources[0])

		content, err := os.ReadFile(savePath)
		require.NoError(t, err)
		assert.Equal(t, "portals: []\n", string(content))
	})

	t.Run("rejects overwrite without save dir", func(t *testing.T) {
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveForceFlagName, "true"))

		_, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{"https://example.com/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--remote-file-save-force requires --remote-file-save-dir")
	})

	t.Run("rejects non regular save target before fetching", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			_, err := w.Write([]byte("portals: []\n"))
			require.NoError(t, err)
		}))
		defer server.Close()

		saveDir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(saveDir, "config.yaml"), 0o755))
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, saveDir))
		require.NoError(t, cmd.Flags().Set(remoteFileSaveForceFlagName, "true"))

		_, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{server.URL + "/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "target is not a regular file")
		assert.Zero(t, requests.Load())
	})

	t.Run("rejects empty save dir", func(t *testing.T) {
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileSaveDirFlagName, ""))

		_, _, err := sourcesForCommand(
			cmd,
			"",
			[]string{"https://example.com/config.yaml"},
			testDeclarativeConfig(),
			testDeclarativeLogger(),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--remote-file-save-dir cannot be empty")
	})
}

func TestResolveRemoteFileAuthPolicy(t *testing.T) {
	t.Run("defaults to auto", func(t *testing.T) {
		got, err := resolveRemoteFileAuthPolicy(newDeclarativeApplyCmd(), testDeclarativeConfig())
		require.NoError(t, err)
		assert.Equal(t, loader.URLFetchAuthAuto, got)
	})

	t.Run("uses config value", func(t *testing.T) {
		cfg := testDeclarativeConfig()
		cfg.Set(remoteFileAuthConfigPath, "none")

		got, err := resolveRemoteFileAuthPolicy(newDeclarativeApplyCmd(), cfg)
		require.NoError(t, err)
		assert.Equal(t, loader.URLFetchAuthNone, got)
	})

	t.Run("flag overrides config value", func(t *testing.T) {
		cfg := testDeclarativeConfig()
		cfg.Set(remoteFileAuthConfigPath, "none")
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileAuthFlagName, "auto"))

		got, err := resolveRemoteFileAuthPolicy(cmd, cfg)
		require.NoError(t, err)
		assert.Equal(t, loader.URLFetchAuthAuto, got)
	})

	t.Run("rejects invalid value", func(t *testing.T) {
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileAuthFlagName, "always"))

		_, err := resolveRemoteFileAuthPolicy(cmd, testDeclarativeConfig())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--remote-file-auth must be one of")
	})
}

func TestRemoteFileFetchOptionsForSources(t *testing.T) {
	t.Run("enables token source for default Konnect cloud host", func(t *testing.T) {
		cfg := testDeclarativeConfig()
		cfg.Set(konnectcommon.PATConfigPath, "test-token")

		options, err := remoteFileFetchOptionsForSources(
			newDeclarativeApplyCmd(),
			cfg,
			testDeclarativeLogger(),
			[]loader.Source{{Path: "https://us.cloud.konghq.com/remote-file.yaml", Type: loader.SourceTypeURL}},
		)
		require.NoError(t, err)
		assert.Equal(t, loader.URLFetchAuthAuto, options.AuthPolicy)
		assert.True(t, options.AllowsAuthenticationForURL("https://us.cloud.konghq.com/remote-file.yaml"))
		assert.NotNil(t, options.TokenSource)
	})

	t.Run("does not enable token source for arbitrary host", func(t *testing.T) {
		cfg := testDeclarativeConfig()
		cfg.Set(konnectcommon.PATConfigPath, "test-token")

		options, err := remoteFileFetchOptionsForSources(
			newDeclarativeApplyCmd(),
			cfg,
			testDeclarativeLogger(),
			[]loader.Source{{Path: "https://example.com/config.yaml", Type: loader.SourceTypeURL}},
		)
		require.NoError(t, err)
		assert.False(t, options.AllowsAuthenticationForURL("https://example.com/config.yaml"))
		assert.Nil(t, options.TokenSource)
	})

	t.Run("honors remote-file-auth none", func(t *testing.T) {
		cfg := testDeclarativeConfig()
		cfg.Set(konnectcommon.PATConfigPath, "test-token")
		cmd := newDeclarativeApplyCmd()
		require.NoError(t, cmd.Flags().Set(remoteFileAuthFlagName, "none"))

		options, err := remoteFileFetchOptionsForSources(
			cmd,
			cfg,
			testDeclarativeLogger(),
			[]loader.Source{{Path: "https://us.cloud.konghq.com/remote-file.yaml", Type: loader.SourceTypeURL}},
		)
		require.NoError(t, err)
		assert.Equal(t, loader.URLFetchAuthNone, options.AuthPolicy)
		assert.False(t, options.AllowsAuthenticationForURL("https://us.cloud.konghq.com/remote-file.yaml"))
		assert.Nil(t, options.TokenSource)
	})

	t.Run("supports additional configured hosts", func(t *testing.T) {
		cfg := testDeclarativeConfig()
		cfg.Set(konnectcommon.PATConfigPath, "test-token")
		cfg.Set(remoteFileAuthHostsConfigPath, []string{"example.com"})

		options, err := remoteFileFetchOptionsForSources(
			newDeclarativeApplyCmd(),
			cfg,
			testDeclarativeLogger(),
			[]loader.Source{{Path: "https://example.com/config.yaml", Type: loader.SourceTypeURL}},
		)
		require.NoError(t, err)
		assert.True(t, options.AllowsAuthenticationForURL("https://example.com/config.yaml"))
		assert.NotNil(t, options.TokenSource)
	})
}

func TestDisplayTextDiff_UsesChangedFieldsForUpdateOutput(t *testing.T) {
	plan := &planner.Plan{
		Changes: []planner.PlannedChange{
			{
				ID:           "1:u:event_gateway_listener:listener-a",
				ResourceType: planner.ResourceTypeEventGatewayListener,
				ResourceRef:  "listener-a",
				ResourceID:   "listener-id",
				Action:       planner.ActionUpdate,
				Namespace:    "default",
				Fields: map[string]any{
					"name":        "listener-a",
					"description": "new description",
					"addresses":   []string{"0.0.0.0"},
				},
				ChangedFields: map[string]planner.FieldChange{
					"description": {
						Old: "old description",
						New: "new description",
					},
				},
			},
		},
		ExecutionOrder: []string{"1:u:event_gateway_listener:listener-a"},
		Summary: planner.PlanSummary{
			TotalChanges: 1,
			ByAction: map[planner.ActionType]int{
				planner.ActionUpdate: 1,
			},
			ByResource: map[string]int{
				planner.ResourceTypeEventGatewayListener: 1,
			},
		},
	}

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)

	err := displayTextDiff(cmd, plan, false)
	require.NoError(t, err)

	output := out.String()
	assert.Contains(t, output, `description: "old description" → "new description"`)
	assert.NotContains(t, output, "addresses:")
	assert.NotContains(t, output, `name: "listener-a"`)
}

func TestDisplayTextDiff_RedactsSensitiveChangedFields(t *testing.T) {
	plan := &planner.Plan{
		Changes: []planner.PlannedChange{
			{
				ID:           "1:u:ai_gateway_auth_strategy:portal-auth",
				ResourceType: "ai_gateway_auth_strategy",
				ResourceRef:  "portal-auth",
				Action:       planner.ActionUpdate,
				Namespace:    "default",
				ChangedFields: map[string]planner.FieldChange{
					planner.FieldConfig: {
						Old: map[string]any{"client_secret": "old-secret-value"},
						New: map[string]any{"client_secret": "new-secret-value"},
					},
				},
			},
		},
		ExecutionOrder: []string{"1:u:ai_gateway_auth_strategy:portal-auth"},
		Summary: planner.PlanSummary{
			TotalChanges: 1,
			ByAction: map[planner.ActionType]int{
				planner.ActionUpdate: 1,
			},
			ByResource: map[string]int{
				"ai_gateway_auth_strategy": 1,
			},
		},
	}

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)

	err := displayTextDiff(cmd, plan, false)
	require.NoError(t, err)

	output := out.String()
	assert.Contains(t, output, "client_secret: (secret write; no value comparison)")
	assert.NotContains(t, output, "old-secret-value")
	assert.NotContains(t, output, "new-secret-value")
}

func TestDisplayTextDiff_RedactsSensitiveCreateFields(t *testing.T) {
	plan := &planner.Plan{
		Changes: []planner.PlannedChange{
			{
				ID:           "1:c:portal_custom_domain:my-domain",
				ResourceType: "portal_custom_domain",
				ResourceRef:  "my-domain",
				Action:       planner.ActionCreate,
				Namespace:    "default",
				Fields: map[string]any{
					"hostname": "portal.example.com",
					"ssl": map[string]any{
						"custom_private_key": "very-secret-private-key",
					},
				},
			},
		},
		ExecutionOrder: []string{"1:c:portal_custom_domain:my-domain"},
		Summary: planner.PlanSummary{
			TotalChanges: 1,
			ByAction: map[planner.ActionType]int{
				planner.ActionCreate: 1,
			},
			ByResource: map[string]int{
				"portal_custom_domain": 1,
			},
		},
	}

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)

	err := displayTextDiff(cmd, plan, false)
	require.NoError(t, err)

	output := out.String()
	assert.Contains(t, output, "custom_private_key: [REDACTED]")
	assert.NotContains(t, output, "very-secret-private-key")
}

func TestDisplayTextDiff_RedactsDeferredEnvValues(t *testing.T) {
	plan := planner.NewPlan("1.0", "test", planner.PlanModeApply)
	plan.AddChange(planner.PlannedChange{
		ID:           "1:c:portal:env-portal",
		Action:       planner.ActionCreate,
		ResourceType: "portal",
		ResourceRef:  "env-portal",
		Fields: map[string]any{
			"name":        "env-portal",
			"description": "__ENV__:PORTAL_DESCRIPTION",
		},
		References: map[string]planner.ReferenceInfo{
			"default_application_auth_strategy_id": {
				Ref: "__ENV__:PORTAL_AUTH_STRATEGY",
			},
		},
	})
	plan.SetExecutionOrder([]string{"1:c:portal:env-portal"})

	var out bytes.Buffer
	command := &cobra.Command{}
	command.SetOut(&out)

	err := displayTextDiff(command, plan, false)
	require.NoError(t, err)

	assert.Contains(t, out.String(), "[redacted from !env]")
	assert.NotContains(t, out.String(), "__ENV__:PORTAL_DESCRIPTION")
	assert.NotContains(t, out.String(), "__ENV__:PORTAL_AUTH_STRATEGY")
}

func TestDisplayTextDiff_WritesWarningsToStderr(t *testing.T) {
	for _, tc := range []struct {
		name, stdout string
		warning      planner.PlanWarning
	}{
		{
			name:   "consumer credential metadata drift",
			stdout: "No changes detected. Konnect is up to date.\n",
			warning: planner.PlanWarning{
				ChangeID: "consumer-key",
				Message:  "AI Gateway consumer credential has managed_by drift; no replacement was planned",
			},
		},
		{
			name:   "unverified provider vault reference",
			stdout: "No changes detected.\n",
			warning: planner.PlanWarning{
				ChangeID: "model-provider",
				Message:  "Konnect omits the configured vault reference from reads",
				Code:     planner.WarningUnverifiedProviderVaultReference,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := planner.NewPlan("1.0", "test", planner.PlanModeApply)
			plan.Warnings = append(plan.Warnings, tc.warning)
			saved, err := json.Marshal(plan)
			require.NoError(t, err)
			var loaded planner.Plan
			require.NoError(t, json.Unmarshal(saved, &loaded))

			var stdout, stderr bytes.Buffer
			command := &cobra.Command{}
			command.SetOut(&stdout)
			command.SetErr(&stderr)

			require.NoError(t, displayTextDiff(command, &loaded, false))
			assert.Equal(t, tc.stdout, stdout.String())
			assert.Contains(t, stderr.String(), "Warning: "+tc.warning.Message)
		})
	}
}

func TestDisplayTextDiff_ShowsUnknownReferencesAsPending(t *testing.T) {
	plan := planner.NewPlan("1.0", "test", planner.PlanModeApply)
	plan.AddChange(planner.PlannedChange{
		ID:           "1:c:portal:env-portal",
		Action:       planner.ActionCreate,
		ResourceType: "portal",
		ResourceRef:  "env-portal",
		Fields: map[string]any{
			"name": "env-portal",
		},
		References: map[string]planner.ReferenceInfo{
			"default_application_auth_strategy_id": {
				Ref: "basic-auth",
				ID:  resources.UnknownReferenceID,
			},
		},
	})
	plan.SetExecutionOrder([]string{"1:c:portal:env-portal"})

	var out bytes.Buffer
	command := &cobra.Command{}
	command.SetOut(&out)

	err := displayTextDiff(command, plan, false)
	require.NoError(t, err)

	assert.Contains(t, out.String(), "default_application_auth_strategy_id: basic-auth (to be resolved)")
	assert.NotContains(t, out.String(), "basic-auth → [unknown]")
}

func TestCreateStateClientHonorsSystemAccountRolePageSize(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		configured, environment, want int
	}{
		{"default", 0, 0, 10}, {"profile", 3, 0, 3}, {"environment", 0, 7, 7}, {"API cap", 1000, 0, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.environment > 0 {
				t.Setenv("KONGCTL_DEFAULT_KONNECT_PAGE_SIZE", fmt.Sprint(tc.environment))
			}
			cfg := testDeclarativeConfig()
			if tc.configured > 0 {
				cfg.Set(konnectcommon.RequestPageSizeConfigPath, tc.configured)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, fmt.Sprint(tc.want), r.URL.Query().Get("page[size]"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"id":"role-1"}],"meta":{"page":{"total":1}}}`))
			}))
			defer server.Close()
			client := createStateClient(&helpers.MockKonnectSDK{
				CPAPIFactory: func() helpers.ControlPlaneAPI { return nil },
				SystemAccountRolesFactory: func() helpers.SystemAccountRolesAPI {
					return &helpers.SystemAccountRolesAPIImpl{
						BaseURL: server.URL, HTTPClient: server.Client(),
					}
				},
			}, cfg)
			roles, err := client.ListOrganizationSystemAccountRoles(t.Context(), "account-1")
			require.NoError(t, err)
			require.Len(t, roles, 1)
		})
	}
}
