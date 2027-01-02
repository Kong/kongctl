package executor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

const policyACLID = "a99a15d1-34b6-40e8-8db6-2f5dcd2f53b1"

func policyACLChange() planner.PlannedChange {
	metadata := resources.BuildChildManagedBy("ops", false, "dev")
	metadata[resources.ManagedByRefKey] = "rule"
	return planner.PlannedChange{
		Action: planner.ActionCreate, ResourceType: planner.ResourceTypePolicyACL,
		Namespace: "ops", ResourceRef: "rule",
		Fields: map[string]any{
			planner.FieldType: "raw", planner.FieldDisplayName: "Rule", planner.FieldCedarPolicy: "original",
			planner.FieldManagedBy: metadata,
		},
	}
}

func TestPolicyACLSavedPayload(t *testing.T) {
	handler := &policyACLExecutor{}
	change := policyACLChange()
	require.NoError(t, handler.ValidatePayload(t.Context(), change))
	change.ResourceID = policyACLID
	require.ErrorContains(t, handler.ValidatePayload(t.Context(), change), "cannot select")
	change.Action = planner.ActionUpdate
	change.ResourceRef = "wrong"
	require.ErrorContains(t, handler.ValidatePayload(t.Context(), change), "ownership")
	change.ResourceRef = "rule"
	change.Fields[planner.FieldAnchor] = nil
	require.ErrorContains(t, handler.ValidatePayload(t.Context(), change), "null")
	change.Fields[planner.FieldAnchor] = map[string]any{planner.FieldType: "agent"}
	require.ErrorContains(t, handler.ValidatePayload(t.Context(), change), "raw")
	delete(change.Fields, planner.FieldAnchor)
	change.Fields[planner.FieldID] = policyACLID
	require.ErrorContains(t, handler.ValidatePayload(t.Context(), change), "unknown field")
}

func TestPolicyACLRejectsStalePlanBeforeWrite(t *testing.T) {
	for _, tc := range []struct {
		name, namespace, ref string
		protected            bool
		want                 string
	}{
		{"different namespace", "other", "rule", false, "ownership"},
		{"different ref", "ops", "another", false, "ownership"},
		{"now protected", "ops", "rule", true, "protected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := resources.BuildChildManagedBy(tc.namespace, tc.protected, "dev")
			metadata[resources.ManagedByRefKey] = tc.ref
			handler := newPolicyACLTestExecutor(t, metadata)
			change := policyACLChange()
			change.Action, change.ResourceID = planner.ActionUpdate, policyACLID
			_, err := handler.write(t.Context(), &change)
			require.ErrorContains(t, err, tc.want)
			change.Action = planner.ActionDelete
			require.ErrorContains(t, handler.remove(t.Context(), &change), tc.want)
		})
	}
}

func TestPolicyACLRejectsConcurrentEditBeforeReplacement(t *testing.T) {
	metadata := resources.BuildChildManagedBy("ops", false, "dev")
	metadata[resources.ManagedByRefKey] = "rule"
	handler := newPolicyACLTestExecutor(t, metadata)

	// Only the rename was reviewed. Writing the saved body would also roll
	// back the live Cedar policy, which changed after the plan was saved.
	change := policyACLChange()
	change.Action, change.ResourceID = planner.ActionUpdate, policyACLID
	change.Fields[planner.FieldDisplayName] = "Renamed"
	change.Fields[planner.FieldCedarPolicy] = "prior policy"
	change.ChangedFields = map[string]planner.FieldChange{
		planner.FieldDisplayName: {Old: "Rule", New: "Renamed"},
	}
	_, err := handler.write(t.Context(), &change)
	require.ErrorContains(t, err, "changed since planning")
}

func TestPolicyACLCreateCannotDuplicateAndUnprotectCannotHideContentChange(t *testing.T) {
	current := resources.BuildChildManagedBy("ops", true, "dev")
	current[resources.ManagedByRefKey] = "rule"
	handler := newPolicyACLTestExecutor(t, current)
	change := policyACLChange()
	_, err := handler.write(t.Context(), &change)
	require.ErrorContains(t, err, "already exists")
	change.ResourceID = policyACLID
	change.Action = planner.ActionUpdate
	change.Protection = planner.ProtectionChange{Old: true, New: false}
	change.ChangedFields = map[string]planner.FieldChange{
		planner.FieldManagedBy: {Old: current, New: change.Fields[planner.FieldManagedBy]},
	}
	change.Fields[planner.FieldCedarPolicy] = "changed"
	_, err = handler.write(t.Context(), &change)
	require.ErrorContains(t, err, "protected")
}

func newPolicyACLTestExecutor(t *testing.T, metadata map[string]string) *policyACLExecutor {
	t.Helper()
	data, err := json.Marshal(metadata)
	require.NoError(t, err)
	record := fmt.Sprintf(`{"id":%q,"type":"raw","display_name":"Rule","cedar_policy":"original","labels":{},
	"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","managed_by":%s}`, policyACLID, data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected write: %s", r.Method)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/policies/acls/" + policyACLID:
			fmt.Fprint(w, record)
		case "/v1/policies/acls":
			fmt.Fprint(w, `{"meta":{"page":{"size":100}},"data":[`+record+`]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	return &policyACLExecutor{api: state.NewPolicyACLAPI(&helpers.KonnectSDK{
		SDK: sdk.New(sdk.WithServerURL(server.URL), sdk.WithClient(server.Client())),
	})}
}
