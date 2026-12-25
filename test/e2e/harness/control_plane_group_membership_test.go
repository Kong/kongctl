//go:build e2e

package harness

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateControlPlaneGroupMembership(t *testing.T) {
	const groupID = "f5efbb7e-b0ca-4fb0-bd23-034440f76d2a"
	const payload = `{"members":[{"id":"c28f5bcf-9fb0-4980-9150-91e092900b2c"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v2/control-planes/"+groupID+"/group-memberships" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != payload {
			t.Errorf("request body = %q, error = %v", body, err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv(KonnectBaseURLEnvName, server.URL)
	t.Setenv("KONGCTL_E2E_KONNECT_PAT", "test-token")
	step := &Step{cli: &CLI{TestDir: t.TempDir()}}
	opts := CreateResourceOptions{
		ExpectStatus: http.StatusNoContent,
		PathParams:   map[string]string{"controlPlaneId": groupID},
	}
	res, err := step.CreateResource("control_plane_group_membership", []byte(payload), opts)
	if err != nil || res.Status != http.StatusNoContent || len(res.Body) != 0 {
		t.Fatalf("response = %+v, error = %v", res, err)
	}

	opts.PathParams["controlPlaneId"] = groupID + "/other"
	_, err = step.CreateResource("control_plane_group_membership", []byte(payload), opts)
	if err == nil || !strings.Contains(err.Error(), `endpoint parameter "controlPlaneId" must be a UUID`) {
		t.Fatalf("invalid control plane ID error = %v", err)
	}
}
