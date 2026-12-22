package planner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

const (
	meshTestPath = "/v1/mesh/control-planes"
	meshTestID   = "b4ef185e-282c-4667-ac6e-d41492258321"
)

func meshTestAPI(t *testing.T, response func(http.ResponseWriter, *http.Request)) *state.MeshControlPlaneAPI {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(response))
	t.Cleanup(server.Close)
	return state.NewMeshControlPlaneAPI(&helpers.KonnectSDK{BaseURL: server.URL, HTTPClient: server.Client()})
}

func TestMeshDeletePlanSkipsMissingPinnedPlane(t *testing.T) {
	// A plane now using the missing plane's name must never be selected.
	api := meshTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != meshTestPath {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a8fbc620-0326-441a-889b-653ca972898c","name":"mesh"}],
			"meta":{"page":{"number":1,"total":1}}}`))
	})
	rs := &resources.ResourceSet{MeshControlPlanes: []resources.MeshControlPlaneResource{{
		Ref: "mesh", ID: meshTestID, Name: "mesh", Version: "v3",
	}}}
	p := NewPlanner(state.NewClient(state.ClientConfig{MeshControlPlanes: api}), discardPlannerLogger())
	plan, err := p.GeneratePlan(t.Context(), rs, Options{Mode: PlanModeDelete})
	require.NoError(t, err)
	require.Empty(t, plan.Changes)
	require.Len(t, plan.Warnings, 1)
	require.Contains(t, plan.Warnings[0].Message, meshTestID)

	_, err = p.GeneratePlan(t.Context(), rs, Options{Mode: PlanModeApply})
	require.ErrorContains(t, err, "omit id when provisioning")
}

func TestMeshListNotFoundReportsHTTPStatus(t *testing.T) {
	api := meshTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page[number]") == "" {
			t.Error("expected a paginated Mesh Manager request")
		}
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := api.List(t.Context())
	require.ErrorContains(t, err, "HTTP 404")
}

func TestMeshRoleMatchesExistingAssignmentAcrossNamespaces(t *testing.T) {
	const teamID = "team-123"
	const teamNamespace = "aa-team"
	const planeNamespace = "zz-mesh"
	plane := state.MeshControlPlane{
		ID: meshTestID, Name: "mesh", Version: "v3", Labels: map[string]string{labels.NamespaceKey: planeNamespace},
	}
	api := meshTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		var payload any
		switch r.URL.Path {
		case meshTestPath:
			payload = map[string]any{
				"data": []state.MeshControlPlane{plane},
				"meta": map[string]any{"page": map[string]int{"number": 1, "total": 1}},
			}
		case meshTestPath + "/" + meshTestID:
			payload = plane
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Error(err)
		}
	})
	roleLists := 0
	client := state.NewClient(state.ClientConfig{
		MeshControlPlanes: api,
		OrganizationTeamAPI: &organizationTeamAPIStub{listOrganizationTeams: func(
			context.Context, kkOps.ListTeamsRequest,
		) (*kkOps.ListTeamsResponse, error) {
			return &kkOps.ListTeamsResponse{TeamCollectionResponse: &kkComps.TeamCollectionResponse{
				Data: []kkComps.TeamResponse{{
					ID: teamID, Name: "team", Labels: map[string]string{labels.NamespaceKey: teamNamespace},
				}},
				Meta: &kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: 1}},
			}}, nil
		}},
		OrganizationTeamRolesAPI: &organizationTeamRolesAPIStub{listTeamRoles: func(
			_ context.Context, gotTeamID string, _ *kkOps.ListTeamRolesQueryParamFilter, _ ...kkOps.Option,
		) (*kkOps.ListTeamRolesResponse, error) {
			require.Equal(t, teamID, gotTeamID)
			roleLists++
			return &kkOps.ListTeamRolesResponse{AssignedRoleCollection: assignedRoleCollection(
				assignedRole("role-123", "Viewer", meshTestID, "Mesh Control Planes"),
			)}, nil
		}},
	})
	rs := &resources.ResourceSet{
		MeshControlPlanes: []resources.MeshControlPlaneResource{{
			Ref: "mesh", Kongctl: &resources.KongctlMeta{Namespace: new(planeNamespace)},
			Name: "mesh", Version: "v3",
		}},
		OrganizationTeams: []resources.OrganizationTeamResource{{
			Ref: "team", Name: "team", Kongctl: &resources.KongctlMeta{Namespace: new(teamNamespace)},
		}},
		OrganizationTeamRoles: []resources.OrganizationTeamRoleResource{{
			Ref: "viewer", Team: "team", RoleName: "Viewer", EntityID: "__REF__:mesh#id",
			EntityTypeName: "Mesh Control Planes", EntityRegion: "us",
		}},
	}
	scope := rs.EnsureSyncScope()
	scope.AddRoot(resources.ResourceTypeMeshControlPlane)
	scope.AddRoot(resources.ResourceTypeOrganizationTeam)
	scope.AddChild(resources.ResourceTypeOrganizationTeam, "team", resources.ResourceTypeOrganizationTeamRole)
	rs.CaptureMeshControlPlaneNamespaces("default")
	p := NewPlanner(client, discardPlannerLogger())
	plan, err := p.GeneratePlan(t.Context(), rs, Options{Mode: PlanModeSync})
	require.NoError(t, err)
	require.Positive(t, roleLists)
	require.Empty(t, plan.Changes)
}
