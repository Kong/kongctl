package root

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

func TestHostedMeshControlPlaneLifecycle(t *testing.T) {
	const (
		path    = "/v1/mesh/control-planes"
		id      = "b4ef185e-282c-4667-ac6e-d41492258321"
		otherID = "a8fbc620-0326-441a-889b-653ca972898c"
	)
	var guard sync.Mutex
	planes := map[string]map[string]any{
		otherID: {
			"id": otherID, "name": "unmanaged", "version": "v3", "updated_at": "1",
			"labels": map[string]any{"preserve": "true"},
		},
	}
	revision := 1
	zonesPresent := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		guard.Lock()
		defer guard.Unlock()
		if r.Header.Get("Authorization") != "Bearer local-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET " + path:
			ids := slices.Sorted(maps.Keys(planes))
			page, _ := strconv.Atoi(r.URL.Query().Get("page[number]"))
			if page <= 0 || page > max(1, len(ids)) {
				t.Errorf("invalid page %d", page)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			rows := make([]map[string]any, 0, 1)
			if page <= len(ids) {
				rows = append(rows, planes[ids[page-1]])
			}
			writeJSON(t, w, http.StatusOK, map[string]any{
				"data": rows, "meta": map[string]any{"page": map[string]any{"total": len(ids), "number": page}},
			})
		case "POST " + path:
			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if request["version"] != "v3" {
				t.Errorf("expected explicit v3, got %v", request["version"])
			}
			revision++
			request["id"] = id
			request["updated_at"] = strconv.Itoa(revision)
			planes[id] = request
			writeJSON(t, w, http.StatusCreated, request)
		case "GET " + path + "/" + id, "GET " + path + "/" + otherID:
			target := planes[r.URL.Path[len(path)+1:]]
			if target == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeJSON(t, w, http.StatusOK, target)
		case "PATCH " + path + "/" + id, "PATCH " + path + "/" + otherID:
			target := planes[r.URL.Path[len(path)+1:]]
			var request struct {
				Name        *string            `json:"name"`
				Description *string            `json:"description"`
				Labels      map[string]*string `json:"labels"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if request.Name != nil {
				target["name"] = *request.Name
			}
			if request.Description != nil {
				target["description"] = *request.Description
			}
			currentLabels := target["labels"].(map[string]any)
			for key, value := range request.Labels {
				if value == nil {
					delete(currentLabels, key)
				} else {
					currentLabels[key] = *value
				}
			}
			revision++
			target["updated_at"] = strconv.Itoa(revision)
			writeJSON(t, w, http.StatusOK, target)
		case "GET /v3/mesh/control-planes/" + id + "/zones", "GET /v3/mesh/control-planes/" + otherID + "/zones":
			items := []any{}
			if zonesPresent {
				items = append(items, map[string]any{"name": "connected"})
			}
			writeJSON(t, w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
		case "DELETE " + path + "/" + id, "DELETE " + path + "/" + otherID:
			delete(planes, r.URL.Path[len(path)+1:])
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	original := helpers.DefaultSDKFactory
	t.Cleanup(func() { helpers.DefaultSDKFactory = original })
	helpers.DefaultSDKFactory = func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
		return &helpers.KonnectSDK{
			SDK:        sdk.New(sdk.WithServerURL(server.URL), sdk.WithClient(server.Client())),
			BaseURL:    server.URL,
			Token:      "local-test",
			HTTPClient: server.Client(),
		}, nil
	}

	run := func(args ...string) rootCommandResult {
		t.Helper()
		return executeRootForTest(t, append(args, "--base-url", server.URL, "--pat", "local-test")...)
	}
	ok := func(args ...string) string {
		t.Helper()
		result := run(args...)
		require.Zero(t, result.exitCode, "%v: %s\n%s", args, result.stderr, result.stdout)
		return result.stdout
	}
	reject := func(message string, args ...string) {
		t.Helper()
		result := run(args...)
		require.NotZero(t, result.exitCode, "%v: %s", args, result.stdout)
		require.Contains(t, result.stderr+result.stdout, message)
	}
	workdir := t.TempDir()
	input := func(name, content string) string {
		t.Helper()
		file := filepath.Join(workdir, name)
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
		return file
	}
	manifest := func(name, version, extra string) string {
		return fmt.Sprintf("mesh_control_planes:\n- ref: sample\n  name: %s\n  version: %s\n%s", name, version, extra)
	}

	require.Zero(t, executeRootForTest(t, "explain", "mesh_control_plane").exitCode)
	scaffold := executeRootForTest(t, "scaffold", "mesh_control_plane")
	require.Zero(t, scaffold.exitCode)
	require.Contains(t, scaffold.stdout, "version: v3")
	require.Contains(t, scaffold.stdout, "name: my-mesh-control-plane")
	initial := input("initial.yaml", manifest("hosted", "v3", "  labels: {team: payments}\n"))
	createPlan := filepath.Join(workdir, "create.json")
	ok("plan", "--mode", "apply", "-f", initial, "--output-file", createPlan)
	require.Contains(t, ok("diff", "--plan", createPlan, "-o", "json"), "\"CREATE\"")
	ok("apply", "--plan", createPlan, "--auto-approve")
	reject("now exists", "apply", "--plan", createPlan, "--auto-approve")
	read := ok("get", "mesh", "control-planes", "hosted", "-o", "json")
	require.Contains(t, read, id)
	require.Contains(t, read, "payments")

	reject("cannot change version", "plan", "-f", input("version.yaml", manifest("hosted", "v2", "")))
	reject("check adoption", "plan", "-f", input("unowned.yaml", manifest("unmanaged", "v3", "")))
	guard.Lock()
	planes[otherID]["name"] = "hosted"
	guard.Unlock()
	reject("ambiguous", "plan", "-f", initial)
	guard.Lock()
	planes[otherID]["name"] = "unmanaged"
	guard.Unlock()

	renamed := input("renamed.yaml", manifest("renamed", "v3",
		"  id: "+id+"\n  description: ''\n  labels: {}\n  kongctl: {protected: true}\n"))
	ok("apply", "-f", renamed, "--auto-approve")
	dumped := input("export.yaml", ok("dump", "declarative", "--resources", "mesh_control_planes", "--filter-id", id))
	require.Contains(t, ok("diff", "--mode", "apply", "-f", dumped, "-o", "json"), "\"total_changes\": 0")
	renamedDetail := ok("get", "mesh", "cp", id, "-o", "json")
	require.Contains(t, renamedDetail, "renamed")
	require.NotContains(t, renamedDetail, "payments")

	empty := input("empty.yaml", "mesh_control_planes: []\n")
	reject("protected", "sync", "-f", empty, "--auto-approve")
	unprotect := input("unprotected.yaml", manifest("renamed", "v3", "  kongctl: {protected: false}\n"))
	ok("apply", "-f", unprotect, "--auto-approve")
	deletePlan := filepath.Join(workdir, "delete.json")
	ok("plan", "--mode", "delete", "-f", unprotect, "--output-file", deletePlan)
	guard.Lock()
	zonesPresent = true
	guard.Unlock()
	reject("has zones", "delete", "--plan", deletePlan, "--auto-approve")
	guard.Lock()
	zonesPresent = false
	planes[id]["updated_at"] = "out-of-band-change"
	guard.Unlock()
	reject("changed since planning", "delete", "--plan", deletePlan, "--auto-approve")
	refreshed := filepath.Join(workdir, "refreshed-delete.json")
	ok("plan", "--mode", "delete", "-f", unprotect, "--output-file", refreshed)
	ok("delete", "--plan", refreshed, "--auto-approve")

	ok("adopt", "mesh-control-plane", otherID, "--namespace", "mesh-ns", "--dry-run")
	adoptExport := filepath.Join(workdir, "adopted.yaml")
	ok("adopt", "mesh-control-plane", "unmanaged", "--namespace", "mesh-ns", "--declarative-output", adoptExport)
	require.Contains(t, ok("diff", "--mode", "apply", "-f", adoptExport, "-o", "json"), "\"total_changes\": 0")
	external := input(
		"external.yaml",
		"mesh_control_planes:\n- ref: external-mesh\n  _external: {selector: {matchFields: {name: unmanaged}}}\n",
	)
	require.Contains(t, ok("diff", "-f", external, "-o", "json"), "\"total_changes\": 0")
	require.Contains(t, ok("get", "mesh", "control-planes", otherID, "-o", "json"), "preserve")
	ok("sync", "-f", empty, "--auto-approve")
	require.Contains(t, ok("get", "mesh", "control-planes", otherID, "-o", "json"), "mesh-ns")
	scoped := input("scoped.yaml", "_defaults: {kongctl: {namespace: mesh-ns}}\nmesh_control_planes: []\n")
	ok("sync", "-f", scoped, "--auto-approve")
	reject("not found", "get", "mesh", "control-planes", otherID)
}
