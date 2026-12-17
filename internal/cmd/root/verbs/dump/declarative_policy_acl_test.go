package dump

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

// A root-only dump has no child state client. The collector must still follow
// cursors, omit unmanaged ACLs and strip response-only fields from definitions.
func TestPolicyACLDumpWithoutChildren(t *testing.T) {
	t.Run("small pages", func(t *testing.T) { checkPolicyACLDump(t, 1, "1") })
	t.Run("above the API limit", func(t *testing.T) { checkPolicyACLDump(t, 250, "100") })
}

func checkPolicyACLDump(t *testing.T, pageSize int64, wantSize string) {
	t.Helper()
	const common = `"display_name":"Duplicated name","labels":{"env":"stage"},
	"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/v1/policies/acls" || q.Get("page[size]") != wantSize {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch q.Get("page[after]") {
		case "":
			fmt.Fprint(w, `{"meta":{"page":{"size":1,"next":"?page[after]=cursor1"}},"data":[{
			    "id":"34a1b3fb-86c9-4851-b035-22dfea43b65c","type":"definition","effect":"allow",
			    "anchor":{"type":"agent","display_name":"Resolved","id":"abebfd8f-7ba1-4a3b-a093-fa28ba3581d4",
			      "directory_id":"c2b67af8-39ae-40c8-a01b-7742a0d49cf9"},
			    "resources":[{"type":"Model","model_id":"chat"}],"cedar_policy":"generated",
			    "managed_by":{"tool":"kongctl","kongctl-ref":"chat","kongctl-namespace":"ops","kongctl-protected":"true"},
			    `+common+`}]}`)
		case "cursor1":
			fmt.Fprint(w, `{"meta":{"page":{"size":1,"next":"cursor2"}},"data":[{
			    "id":"4e3d85b8-bff6-43ed-83e3-7e852a3caad4","type":"raw","cedar_policy":"unowned","managed_by":{},
			    `+common+`}]}`)
		case "cursor2":
			fmt.Fprint(w, `{"meta":{"page":{"size":1}},"data":[{
			    "id":"9c6ee356-b640-413b-abaa-a3bb505ced8a","type":"raw","cedar_policy":"original\n",
			    "managed_by":{"tool":"kongctl","kongctl-ref":"raw","kongctl-namespace":"ops"},
			    `+common+`}]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx := &declarativeDumpContext{
		sdk:      &helpers.KonnectSDK{SDK: sdk.New(sdk.WithServerURL(server.URL), sdk.WithClient(server.Client()))},
		pageSize: pageSize,
	}
	var rs resources.ResourceSet
	err := policyACLCollector().collect(t.Context(), ctx, &rs)
	require.NoError(t, err)
	require.NotNil(t, rs.Policies)
	acls := rs.Policies.ACLs
	require.Len(t, acls, 2)
	require.Equal(t, "chat", acls[0].Ref)
	require.True(t, acls[0].Protected())
	require.Nil(t, acls[0].CedarPolicy)
	fields, err := acls[0].PayloadMap()
	require.NoError(t, err)
	require.NotContains(t, fields["anchor"], "display_name")
	require.Equal(t, "ops", resources.GetNamespace(acls[1].Kongctl))
	require.Equal(t, "original\n", *acls[1].CedarPolicy)
}
