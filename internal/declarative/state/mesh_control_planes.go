package state

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/konnect/apiutil"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/util"
)

// Platform API excludes version from the public SDK spec. The public Mesh
// provisioning guide sends version to the regional Mesh Manager /v1 endpoint.
const meshControlPlanesPath = "/v1/mesh/control-planes"

type MeshControlPlaneAPI struct {
	sdk *helpers.KonnectSDK
}

func NewMeshControlPlaneAPI(sdk helpers.SDKAPI) *MeshControlPlaneAPI {
	client, ok := sdk.(*helpers.KonnectSDK)
	if !ok || client == nil {
		return nil
	}
	return &MeshControlPlaneAPI{sdk: client}
}

func (c *Client) MeshControlPlaneAPI() *MeshControlPlaneAPI {
	if c == nil {
		return nil
	}
	return c.meshControlPlanes
}

type MeshControlPlane struct {
	ID          string                              `json:"id"`
	Name        string                              `json:"name"`
	Version     string                              `json:"version"`
	Description *string                             `json:"description,omitempty"`
	Labels      map[string]string                   `json:"labels"`
	CreatedAt   string                              `json:"created_at"`
	UpdatedAt   string                              `json:"updated_at"`
	Features    []resources.MeshControlPlaneFeature `json:"features,omitempty"`
}

type CreateMeshControlPlane struct {
	Features    []resources.MeshControlPlaneFeature `json:"features,omitempty"`
	Name        string                              `json:"name"`
	Version     string                              `json:"version"`
	Description *string                             `json:"description,omitempty"`
	Labels      map[string]string                   `json:"labels"`
}

type PatchMeshControlPlane struct {
	Name        *string            `json:"name,omitempty"`
	Description *string            `json:"description,omitempty"`
	Labels      map[string]*string `json:"labels,omitempty"`
}

func (a *MeshControlPlaneAPI) request(ctx context.Context, method, path string, payload, output any) (bool, error) {
	if a == nil {
		return false, fmt.Errorf("mesh Manager client unavailable")
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return false, err
		}
		body = bytes.NewReader(data)
	}
	var result *apiutil.Result
	var err error
	baseURL := strings.TrimRight(a.sdk.BaseURL, "/")
	headers := map[string]string{"Content-Type": "application/json"}
	if a.sdk.TokenSource != nil {
		result, err = apiutil.RequestWithTokenSource(
			ctx,
			a.sdk.HTTPClient,
			method,
			baseURL,
			path,
			a.sdk.TokenSource,
			headers,
			body,
		)
	} else {
		result, err = apiutil.Request(ctx, a.sdk.HTTPClient, method, baseURL, path, a.sdk.Token, headers, body)
	}
	if err != nil {
		return false, fmt.Errorf("mesh Manager %s %s: %w", method, path, err)
	}
	basePath, _, _ := strings.Cut(path, "?")
	if result.StatusCode == http.StatusNotFound && basePath != meshControlPlanesPath {
		return false, nil
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return false, fmt.Errorf("mesh Manager %s %s returned HTTP %d", method, path, result.StatusCode)
	}
	if output != nil {
		if err := json.Unmarshal(result.Body, output); err != nil {
			return false, fmt.Errorf("decode Mesh Manager response: %w", err)
		}
	}
	return true, nil
}

func (a *MeshControlPlaneAPI) List(ctx context.Context) ([]MeshControlPlane, error) {
	var planes []MeshControlPlane
	seen := make(map[string]bool)
	total := -1
	for page := 1; ; page++ {
		var response struct {
			Data []MeshControlPlane `json:"data"`
			Meta struct {
				Page struct {
					Number int  `json:"number"`
					Total  *int `json:"total"`
				} `json:"page"`
			} `json:"meta"`
		}
		query := url.Values{"page[size]": {"100"}, "page[number]": {strconv.Itoa(page)}}
		found, err := a.request(ctx, http.MethodGet, meshControlPlanesPath+"?"+query.Encode(), nil, &response)
		if err != nil {
			return nil, err
		}
		meta := response.Meta.Page
		if !found || response.Data == nil || meta.Total == nil || meta.Number != page ||
			(total >= 0 && total != *meta.Total) {
			return nil, fmt.Errorf("incomplete or changing Mesh Manager inventory")
		}
		total = *meta.Total
		for _, plane := range response.Data {
			if !util.IsValidUUID(plane.ID) || plane.Name == "" || seen[plane.ID] {
				return nil, fmt.Errorf("invalid or duplicate control plane in Mesh Manager inventory")
			}
			seen[plane.ID] = true
			planes = append(planes, plane)
		}
		if len(planes) == total {
			return planes, nil
		}
		if len(planes) > total || len(response.Data) == 0 {
			return nil, fmt.Errorf("incomplete Mesh Manager inventory")
		}
	}
}

// ResolveMeshControlPlane prefers exact IDs and rejects duplicate names.
func ResolveMeshControlPlane(planes []MeshControlPlane, identifier string) (*MeshControlPlane, error) {
	for i := range planes {
		if planes[i].ID == identifier {
			return &planes[i], nil
		}
	}
	var match *MeshControlPlane
	for i := range planes {
		if planes[i].Name == identifier {
			if match != nil {
				return nil, fmt.Errorf("ambiguous Mesh control plane name %q; select by ID", identifier)
			}
			match = &planes[i]
		}
	}
	return match, nil
}

func (a *MeshControlPlaneAPI) Get(ctx context.Context, id string) (*MeshControlPlane, error) {
	if !util.IsValidUUID(id) {
		return nil, fmt.Errorf("invalid Mesh control plane ID %q", id)
	}
	var plane MeshControlPlane
	found, err := a.request(ctx, http.MethodGet, meshControlPlanesPath+"/"+id, nil, &plane)
	if err != nil || !found {
		return nil, err
	}
	if plane.ID != id || plane.Name == "" {
		return nil, fmt.Errorf("invalid Mesh Manager detail for %s", id)
	}
	return &plane, nil
}

func (a *MeshControlPlaneAPI) Create(ctx context.Context, request CreateMeshControlPlane) (string, error) {
	var result MeshControlPlane
	if _, err := a.request(ctx, http.MethodPost, meshControlPlanesPath, request, &result); err != nil {
		return "", err
	}
	if !util.IsValidUUID(result.ID) {
		return "", fmt.Errorf("mesh Manager creation returned no valid ID; inspect the inventory before retrying")
	}
	observed, err := a.Get(ctx, result.ID)
	if err != nil {
		return "", err
	}
	if observed == nil || observed.Name != request.Name || observed.Version != request.Version ||
		!maps.Equal(observed.Labels, request.Labels) {
		return "", fmt.Errorf(
			"mesh control plane %s was created but its name, version or labels could not be verified",
			result.ID,
		)
	}
	return result.ID, nil
}

func (a *MeshControlPlaneAPI) Patch(
	ctx context.Context,
	id string,
	request PatchMeshControlPlane,
	expected map[string]string,
) error {
	if !util.IsValidUUID(id) {
		return fmt.Errorf("invalid Mesh control plane ID %q", id)
	}
	found, err := a.request(ctx, http.MethodPatch, meshControlPlanesPath+"/"+id, request, nil)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("mesh control plane %s no longer exists", id)
	}
	current, err := a.Get(ctx, id)
	if err != nil {
		return err
	}
	if current == nil || !maps.Equal(current.Labels, expected) ||
		(request.Name != nil && current.Name != *request.Name) ||
		(request.Description != nil && (meshDescriptionValue(current.Description) != *request.Description)) {
		return fmt.Errorf("mesh control plane %s was patched but its requested metadata could not be verified", id)
	}
	return nil
}

func (a *MeshControlPlaneAPI) Delete(ctx context.Context, id string) error {
	if !util.IsValidUUID(id) {
		return fmt.Errorf("invalid Mesh control plane ID %q", id)
	}
	_, err := a.request(ctx, http.MethodDelete, meshControlPlanesPath+"/"+id, nil, nil)
	return err
}

// MeshLabelPatch sends all retained labels, with null entries for removals.
func MeshLabelPatch(current, desired map[string]string) map[string]*string {
	patch := make(map[string]*string, len(current)+len(desired))
	for key, value := range desired {
		patch[key] = &value
	}
	for key := range current {
		if _, keep := desired[key]; !keep {
			patch[key] = nil
		}
	}
	return patch
}

func (p MeshControlPlane) GetID() string                          { return p.ID }
func (p MeshControlPlane) GetName() string                        { return p.Name }
func (p MeshControlPlane) GetLabels() map[string]string           { return p.Labels }
func (p MeshControlPlane) GetNormalizedLabels() map[string]string { return p.Labels }

func (p MeshControlPlane) OwnedBy(namespace string) bool {
	return namespace != "" && p.Labels[labels.NamespaceKey] == namespace
}

func (a *MeshControlPlaneAPI) VerifyNoZones(ctx context.Context, plane MeshControlPlane) error {
	var path string
	switch plane.Version {
	case "v3":
		path = "/v3/mesh/control-planes/" + plane.ID + "/zones"
	case "v2":
		path = meshControlPlanesPath + "/" + plane.ID + "/api/zones"
	default:
		return fmt.Errorf(
			"cannot verify zone dependencies for Mesh control plane %s with version %q",
			plane.ID,
			plane.Version,
		)
	}
	var response struct {
		Items []json.RawMessage `json:"items"`
		Next  *string           `json:"next"`
		Total *int              `json:"total"`
	}
	found, err := a.request(ctx, http.MethodGet, path, nil, &response)
	if err != nil {
		return err
	}
	if !found || response.Items == nil || response.Total == nil || (response.Next != nil && *response.Next != "") {
		return fmt.Errorf("cannot verify zone dependencies for Mesh control plane %s", plane.ID)
	}
	if len(response.Items) != 0 || *response.Total != 0 {
		return fmt.Errorf(
			"mesh control plane %s has zones; remove its zone dependencies before deleting the plane",
			plane.ID,
		)
	}
	return nil
}

func meshDescriptionValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
