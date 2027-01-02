package export

import (
	"fmt"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func MapMeshControlPlane(plane state.MeshControlPlane) (resources.MeshControlPlaneResource, error) {
	result := resources.MeshControlPlaneResource{
		Name: plane.Name, Description: plane.Description, Version: plane.Version,
		Labels: labels.GetUserLabels(plane.Labels), Features: plane.Features,

		Ref:     plane.ID,
		Kongctl: KongctlMetaFromLabels(plane.Labels),
	}
	if err := result.Validate(); err != nil {
		return resources.MeshControlPlaneResource{}, fmt.Errorf(
			"cannot export Mesh control plane %s: %w",
			plane.ID,
			err,
		)
	}
	return result, nil
}
