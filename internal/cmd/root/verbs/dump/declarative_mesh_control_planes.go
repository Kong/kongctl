package dump

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/kong/kongctl/internal/declarative/export"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func meshControlPlaneCollector() declarativeCollector {
	return rootCollector(
		resources.MeshControlPlaneCollection,
		collectMeshControlPlanes,
		func(rs *resources.ResourceSet) *[]resources.MeshControlPlaneResource { return &rs.MeshControlPlanes },
		nil,
	)
}

func collectMeshControlPlanes(
	ctx context.Context,
	d *declarativeDumpContext,
) ([]resources.MeshControlPlaneResource, error) {
	api := state.NewMeshControlPlaneAPI(d.sdk)
	rows, err := api.List(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]int)
	for _, row := range rows {
		names[row.Name]++
	}
	rows = filterByNameOrID(rows, d.filter, func(v state.MeshControlPlane) (string, string) { return v.Name, v.ID })
	slices.SortFunc(rows, func(a, b state.MeshControlPlane) int { return cmp.Compare(a.ID, b.ID) })
	result := make([]resources.MeshControlPlaneResource, 0, len(rows))
	for _, row := range rows {
		if names[row.Name] > 1 {
			return nil, fmt.Errorf("cannot export ambiguous Mesh control plane name %q", row.Name)
		}
		current, err := api.Get(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		if current == nil || current.Name != row.Name {
			return nil, fmt.Errorf("mesh control plane %s changed during export", row.ID)
		}
		resource, err := export.MapMeshControlPlane(*current)
		if err != nil {
			return nil, err
		}
		result = append(result, resource)
	}
	return result, nil
}
