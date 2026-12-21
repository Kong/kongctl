package common

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfirmExecution(t *testing.T) {
	tests := []struct {
		name        string
		plan        *planner.Plan
		input       string
		expected    bool
		checkStdout func(t *testing.T, stdout string)
		checkStderr func(t *testing.T, stderr string)
	}{
		{
			name: "user confirms with yes",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 2,
						planner.ActionUpdate: 1,
					},
				},
				Changes: []planner.PlannedChange{
					{
						Action:       planner.ActionCreate,
						ResourceType: "portal",
						ResourceRef:  "new-portal-1",
					},
					{
						Action:       planner.ActionCreate,
						ResourceType: "portal",
						ResourceRef:  "new-portal-2",
					},
					{
						Action:       planner.ActionUpdate,
						ResourceType: "api",
						ResourceRef:  "existing-api",
					},
				},
			},
			input:    "yes\n",
			expected: true,
			checkStdout: func(t *testing.T, stdout string) {
				// ConfirmExecution doesn't call DisplayPlanSummary,
				// so stdout should be empty
				assert.Empty(t, stdout)
			},
			checkStderr: func(t *testing.T, stderr string) {
				assert.Contains(t, stderr, "Do you want to continue? Type 'yes' to confirm:")
			},
		},
		{
			name: "user denies with no",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 1,
					},
				},
			},
			input:    "no\n",
			expected: false,
		},
		{
			name: "user denies with empty input",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionUpdate: 1,
					},
				},
			},
			input:    "\n",
			expected: false,
		},
		{
			name: "plan with delete operations shows warning",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 1,
						planner.ActionDelete: 2,
					},
				},
				Changes: []planner.PlannedChange{
					{
						Action:       planner.ActionDelete,
						ResourceType: "portal",
						ResourceRef:  "old-portal",
					},
					{
						Action:       planner.ActionDelete,
						ResourceType: "api",
						ResourceRef:  "deprecated-api",
					},
				},
			},
			input:    "yes\n",
			expected: true,
			checkStderr: func(t *testing.T, stderr string) {
				assert.Contains(t, stderr, "WARNING: This operation will DELETE resources:")
				assert.Contains(t, stderr, "- portal: old-portal")
				assert.Contains(t, stderr, "- api: deprecated-api")
			},
		},
		{
			name: "plan with warnings",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 1,
					},
				},
				Changes: []planner.PlannedChange{
					{
						Action:       planner.ActionCreate,
						ResourceType: "portal",
						ResourceRef:  "portal-with-warning",
					},
				},
				Warnings: []planner.PlanWarning{
					{Message: "Resource foo has unresolved references"},
					{Message: "Resource bar may be protected"},
				},
			},
			input:    "yes\n",
			expected: true,
			checkStdout: func(t *testing.T, stdout string) {
				// ConfirmExecution doesn't call DisplayPlanSummary,
				// so stdout should be empty
				assert.Empty(t, stdout)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout := &bytes.Buffer{}
			stderr := &bytes.Buffer{}
			stdin := strings.NewReader(tt.input)

			result := ConfirmExecution(tt.plan, stdout, stderr, stdin)
			assert.Equal(t, tt.expected, result)

			if tt.checkStdout != nil {
				tt.checkStdout(t, stdout.String())
			}
			if tt.checkStderr != nil {
				tt.checkStderr(t, stderr.String())
			}
		})
	}
}

func TestDisplayPlanSummary(t *testing.T) {
	tests := []struct {
		name     string
		plan     *planner.Plan
		expected []string
	}{
		{
			name: "plan with all action types",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 3,
						planner.ActionUpdate: 2,
						planner.ActionDelete: 1,
					},
				},
				Changes: []planner.PlannedChange{
					{Action: planner.ActionCreate, ResourceType: "portal", ResourceRef: "p1"},
					{Action: planner.ActionCreate, ResourceType: "portal", ResourceRef: "p2"},
					{Action: planner.ActionCreate, ResourceType: "api", ResourceRef: "a1"},
					{Action: planner.ActionUpdate, ResourceType: "portal", ResourceRef: "p3"},
					{Action: planner.ActionUpdate, ResourceType: "api", ResourceRef: "a2"},
					{Action: planner.ActionDelete, ResourceType: "portal", ResourceRef: "p4"},
				},
			},
			expected: []string{
				"RESOURCE CHANGES",
				"SUMMARY",
				"Namespace: default",
				"<configuration changes detected>",
			},
		},
		{
			name: "plan with only creates",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 5,
					},
				},
				Changes: []planner.PlannedChange{
					{Action: planner.ActionCreate, ResourceType: "portal", ResourceRef: "p1"},
					{Action: planner.ActionCreate, ResourceType: "portal", ResourceRef: "p2"},
					{Action: planner.ActionCreate, ResourceType: "portal", ResourceRef: "p3"},
					{Action: planner.ActionCreate, ResourceType: "api", ResourceRef: "a1"},
					{Action: planner.ActionCreate, ResourceType: "api", ResourceRef: "a2"},
				},
			},
			expected: []string{
				"RESOURCE CHANGES",
				"SUMMARY",
				"Namespace: default",
				"+ p1",
				"+ p2",
				"+ p3",
				"+ a1",
				"+ a2",
			},
		},
		{
			name: "empty plan",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{},
			},
			expected: []string{
				"No changes detected. Configuration matches current state.",
			},
		},
		{
			name: "empty plan with warning",
			plan: &planner.Plan{
				Summary:  planner.PlanSummary{},
				Warnings: []planner.PlanWarning{{ChangeID: "secret-resource", Message: "safe warning"}},
			},
			expected: []string{
				"No changes detected. Configuration matches current state.",
				"WARNINGS",
				"safe warning",
			},
		},
		{
			name: "empty plan with unverified provider vault reference",
			plan: &planner.Plan{
				Warnings: []planner.PlanWarning{{
					ChangeID: "model-provider",
					Message:  "Konnect omits the configured vault reference from reads",
					Code:     planner.WarningUnverifiedProviderVaultReference,
				}},
			},
			expected: []string{
				"No changes detected.\n",
				"WARNINGS",
				"Konnect omits the configured vault reference from reads",
			},
		},
		{
			name: "plan with duplicate dependencies deduplicated",
			plan: &planner.Plan{
				Summary: planner.PlanSummary{
					ByAction: map[planner.ActionType]int{
						planner.ActionCreate: 2,
					},
					TotalChanges: 2,
				},
				Changes: []planner.PlannedChange{
					{
						ID:           "1:c:api:test-api",
						Action:       planner.ActionCreate,
						ResourceType: "api",
						ResourceRef:  "test-api",
					},
					{
						ID:           "2:c:api_document:test-doc",
						Action:       planner.ActionCreate,
						ResourceType: "api_document",
						ResourceRef:  "test-doc",
						Parent:       &planner.ParentInfo{Ref: "test-api"},
						DependsOn:    []string{"1:c:api:test-api"},
					},
				},
			},
			expected: []string{
				"RESOURCE CHANGES",
				"SUMMARY",
				"Namespace: default",
				"+ test-api",
				"+ test-doc",
				"depends on: api:test-api",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := &bytes.Buffer{}
			DisplayPlanSummary(tt.plan, out)
			output := out.String()

			for _, exp := range tt.expected {
				assert.Contains(t, output, exp)
			}
		})
	}
}

func TestFormatFieldValueStrings(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "empty", value: "", want: `""`},
		{name: "plain", value: "plain text", want: `"plain text"`},
		{name: "quotes", value: `a "quoted" value`, want: `"a \"quoted\" value"`},
		{name: "backslashes", value: `a\b\`, want: `"a\\b\\"`},
		{name: "control characters", value: "a\n\r\t\x1b[31m", want: `"a\n\r\t\x1b[31m"`},
		{name: "unicode", value: "café 世界", want: `"café 世界"`},
		{
			name: "length boundary", value: strings.Repeat("x", 50),
			want: `"` + strings.Repeat("x", 50) + `"`,
		},
		{
			name: "truncated", value: strings.Repeat("x", 51),
			want: `"` + strings.Repeat("x", 47) + `..."`,
		},
		{
			name: "truncated with escaping", value: strings.Repeat("x", 45) + "\"\n" + strings.Repeat("y", 10),
			want: `"` + strings.Repeat("x", 45) + `\"\n..."`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, formatFieldValue(tt.value))
		})
	}
}

func TestDisplayPlanSummary_RedactsDeferredEnvValues(t *testing.T) {
	plan := &planner.Plan{
		Summary: planner.PlanSummary{
			ByAction: map[planner.ActionType]int{
				planner.ActionUpdate: 1,
			},
			TotalChanges: 1,
		},
		Changes: []planner.PlannedChange{
			{
				ID:           "1:u:portal:env-portal",
				Action:       planner.ActionUpdate,
				ResourceType: "portal",
				ResourceRef:  "env-portal",
				Fields: map[string]any{
					"description": planner.FieldChange{
						Old: "old-value",
						New: "__ENV__:PORTAL_DESCRIPTION",
					},
				},
			},
		},
	}

	var out bytes.Buffer
	DisplayPlanSummary(plan, &out)

	assert.Contains(t, out.String(), DeferredEnvRedactedDisplay)
	assert.NotContains(t, out.String(), "__ENV__:PORTAL_DESCRIPTION")
	assert.NotContains(t, out.String(), "old-value")

	encoded, err := json.Marshal(plan)
	require.NoError(t, err)
	var saved planner.Plan
	require.NoError(t, json.Unmarshal(encoded, &saved))
	out.Reset()
	DisplayPlanSummary(&saved, &out)
	assert.Contains(t, out.String(), DeferredEnvRedactedDisplay)
	assert.NotContains(t, out.String(), "old-value")
	assert.NotContains(t, out.String(), "__ENV__:PORTAL_DESCRIPTION")
}

func TestDisplayPlanSummaryRedactsOpaqueConfig(t *testing.T) {
	plan := planner.NewPlan("1.0", "test", planner.PlanModeApply)
	plan.AddChange(planner.PlannedChange{
		ID: "update-policy", Action: planner.ActionUpdate,
		ResourceType: planner.ResourceTypeAIGatewayPolicy, ResourceRef: "policy",
		Fields: map[string]any{planner.FieldConfig: planner.FieldChange{
			Old: map[string]any{"password": "remote-test-value"},
			New: map[string]any{"password": "literal-test-value"},
		}},
	})
	var out bytes.Buffer
	DisplayPlanSummary(plan, &out)
	assert.NotContains(t, out.String(), "remote-test-value")
	assert.NotContains(t, out.String(), "literal-test-value")
	assert.Contains(t, out.String(), "[REDACTED]")
}

func TestDisplayDependencies_WithDocumentDeleteMonikers(t *testing.T) {
	child := planner.PlannedChange{
		ID:           "child-delete",
		ResourceType: string(resources.ResourceTypeAPIDocument),
		ResourceRef:  resources.UnknownReferenceID,
		Action:       planner.ActionDelete,
		ResourceMonikers: map[string]string{
			"slug":       "root-document/child-document",
			"parent_api": "api-nested",
		},
	}
	parent := planner.PlannedChange{DependsOn: []string{child.ID}}
	var out bytes.Buffer
	displayDependencies(&out, parent, []planner.PlannedChange{child}, "")
	assert.Equal(
		t,
		"depends on: api_document:document 'root-document/child-document' in api:api-nested\n",
		out.String(),
	)
}

func TestDisplayPlanSummary_WithResourceMonikers(t *testing.T) {
	plan := &planner.Plan{
		Changes: []planner.PlannedChange{
			{
				ID:           "1:d:portal_page:page1",
				ResourceType: "portal_page",
				ResourceRef:  "[unknown]",
				ResourceMonikers: map[string]string{
					"slug":          "getting-started",
					"parent_portal": "simple",
				},
				Action: planner.ActionDelete,
				Parent: &planner.ParentInfo{
					Ref: "simple",
					ID:  "portal-123",
				},
			},
			{
				ID:           "2:d:portal_page:page2",
				ResourceType: "portal_page",
				ResourceRef:  "[unknown]",
				ResourceMonikers: map[string]string{
					"slug":          "api-guide",
					"parent_portal": "simple",
				},
				Action: planner.ActionDelete,
				Parent: &planner.ParentInfo{
					Ref: "simple",
					ID:  "portal-123",
				},
			},
		},
		Summary: planner.PlanSummary{
			TotalChanges: 2,
			ByAction: map[planner.ActionType]int{
				planner.ActionDelete: 2,
			},
			ByResource: map[string]int{
				"portal_page": 2,
			},
		},
	}

	var out bytes.Buffer
	DisplayPlanSummary(plan, &out)

	output := out.String()
	t.Log("Plan Summary Output:\n", output)

	// Check that monikers are properly displayed
	assert.Contains(t, output, "page 'getting-started' in portal:simple")
	assert.Contains(t, output, "page 'api-guide' in portal:simple")
	assert.Contains(t, output, "depends on: portal:simple")

	// Should not contain [unknown]
	assert.NotContains(t, output, "[unknown]")
}

func TestConfirmExecution_WithResourceMonikers(t *testing.T) {
	plan := &planner.Plan{
		Changes: []planner.PlannedChange{
			{
				ID:           "1:d:portal_page:page1",
				ResourceType: "portal_page",
				ResourceRef:  "[unknown]",
				ResourceMonikers: map[string]string{
					"slug":          "getting-started",
					"parent_portal": "simple",
				},
				Action: planner.ActionDelete,
			},
		},
		Summary: planner.PlanSummary{
			TotalChanges: 1,
			ByAction: map[planner.ActionType]int{
				planner.ActionDelete: 1,
			},
			ByResource: map[string]int{
				"portal_page": 1,
			},
		},
	}

	var stderr bytes.Buffer
	stdin := strings.NewReader("no\n")

	result := ConfirmExecution(plan, nil, &stderr, stdin)
	require.False(t, result)

	output := stderr.String()
	t.Log("Confirmation Output:\n", output)

	// Check that the DELETE warning shows monikers
	assert.Contains(t, output, "WARNING: This operation will DELETE resources:")
	assert.Contains(t, output, "- portal_page: page 'getting-started' in portal:simple")

	// Should not contain [unknown]
	assert.NotContains(t, output, "[unknown]")
}

func TestFormatResourceName_AllResourceTypes(t *testing.T) {
	testCases := []struct {
		name     string
		change   planner.PlannedChange
		expected string
	}{
		{
			name: "portal_page with monikers",
			change: planner.PlannedChange{
				ResourceRef:  "[unknown]",
				ResourceType: "portal_page",
				ResourceMonikers: map[string]string{
					"slug":          "getting-started",
					"parent_portal": "dev-portal",
				},
			},
			expected: "page 'getting-started' in portal:dev-portal",
		},
		{
			name: "portal_snippet with monikers",
			change: planner.PlannedChange{
				ResourceRef:  "[unknown]",
				ResourceType: "portal_snippet",
				ResourceMonikers: map[string]string{
					"name":          "header-snippet",
					"parent_portal": "dev-portal",
				},
			},
			expected: "snippet 'header-snippet' in portal:dev-portal",
		},
		{
			name: "api_document with monikers",
			change: planner.PlannedChange{
				ResourceRef:  "[unknown]",
				ResourceType: "api_document",
				ResourceMonikers: map[string]string{
					"slug":       "api-guide",
					"parent_api": "my-api",
				},
			},
			expected: "document 'api-guide' in api:my-api",
		},
		{
			name: "api_publication with monikers",
			change: planner.PlannedChange{
				ResourceRef:  "[unknown]",
				ResourceType: "api_publication",
				ResourceMonikers: map[string]string{
					"portal_name": "dev-portal",
					"api_ref":     "my-api",
				},
			},
			expected: "api:my-api published to portal:dev-portal",
		},
		{
			name: "generic resource with monikers",
			change: planner.PlannedChange{
				ResourceRef:  "[unknown]",
				ResourceType: "some_resource",
				ResourceMonikers: map[string]string{
					"name": "test",
					"type": "custom",
				},
			},
			expected: "name=test, type=custom",
		},
		{
			name: "normal resource ref",
			change: planner.PlannedChange{
				ResourceRef:  "my-resource",
				ResourceType: "api",
			},
			expected: "my-resource",
		},
		{
			name: "empty ref with name in fields",
			change: planner.PlannedChange{
				ResourceRef:  "",
				ResourceType: "api",
				Fields: map[string]any{
					"name": "my-api",
				},
			},
			expected: "my-api",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := formatResourceName(tc.change)
			assert.Equal(t, tc.expected, result)
		})
	}
}
