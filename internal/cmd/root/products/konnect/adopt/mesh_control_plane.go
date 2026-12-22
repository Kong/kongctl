package adopt

import (
	"context"
	"fmt"
	"maps"
	"strings"

	adoptCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/adopt/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/export"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/spf13/cobra"
)

func NewMeshControlPlaneCmd(
	verb verbs.VerbValue,
	addParentFlags func(verbs.VerbValue, *cobra.Command),
	parentPreRun func(*cobra.Command, []string) error,
) *cobra.Command {
	command := &cobra.Command{
		Use: "mesh-control-plane <id-or-name>", Aliases: []string{"mesh-control-planes"},
		Short: "Adopt a Konnect-hosted Mesh control plane", Args: cobra.ExactArgs(1), PreRunE: parentPreRun,
		RunE: func(command *cobra.Command, args []string) error {
			setup, cleanup, err := adoptCommon.SetupExportRun(command, args)
			if err != nil {
				return err
			}
			defer cleanup()
			namespace := setup.AdoptFlags.Namespace
			ctx := adoptCommon.EnsureContext(setup.Helper.GetContext())
			api := state.NewMeshControlPlaneAPI(setup.SDK)
			result, err := adoptMeshControlPlane(
				ctx,
				api,
				strings.TrimSpace(args[0]),
				namespace,
				setup.AdoptFlags.OverwriteNamespace,
			)
			return adoptCommon.PrintAdoptionOutcome(setup.Helper, setup.OutType, result, err, "Mesh control plane")
		},
	}
	if addParentFlags != nil {
		addParentFlags(verb, command)
	}
	adoptCommon.AddDeclarativeRootExportFlag(command)
	return command
}

func adoptMeshControlPlane(
	ctx context.Context, api *state.MeshControlPlaneAPI, identifier, namespace string, overwrite bool,
) (*adoptCommon.AdoptResult, error) {
	inventory, err := api.List(ctx)
	if err != nil {
		return nil, err
	}
	match, err := state.ResolveMeshControlPlane(inventory, identifier)
	if err != nil {
		return nil, err
	}
	if match == nil {
		return nil, fmt.Errorf("mesh control plane %q not found", identifier)
	}
	plane, err := api.Get(ctx, match.ID)
	if err != nil {
		return nil, err
	}
	if plane == nil || plane.Name != match.Name ||
		plane.Labels[labels.NamespaceKey] != match.Labels[labels.NamespaceKey] {
		return nil, fmt.Errorf("mesh control plane %s changed during adoption", match.ID)
	}
	for _, other := range inventory {
		if other.ID != plane.ID && other.Name == plane.Name {
			return nil, fmt.Errorf(
				"mesh control plane %s has an ambiguous name %q; resolve the duplicate before adoption",
				plane.ID,
				plane.Name,
			)
		}
	}
	if existing := plane.Labels[labels.NamespaceKey]; existing != "" && !overwrite {
		return nil, fmt.Errorf("mesh control plane %q is already owned by namespace %q", plane.Name, existing)
	}
	expected := make(map[string]string, len(plane.Labels)+1)
	maps.Copy(expected, plane.Labels)
	expected[labels.NamespaceKey] = namespace
	if len(expected) > 10 {
		return nil, fmt.Errorf("mesh control plane label limit is 10 including the namespace label")
	}
	kind := string(resources.ResourceTypeMeshControlPlane)
	var payload any = *plane
	if adoptCommon.AdoptionExportFromContext(ctx) != nil {
		projected := *plane
		projected.Labels = expected
		mapped, err := export.MapMeshControlPlane(projected)
		if err != nil {
			return nil, err
		}
		payload = &mapped
	}
	result, dryRun, err := adoptCommon.PrepareRootAdoption(ctx, adoptCommon.AdoptionChange{
		ResourceType: kind, ID: plane.ID, Name: plane.Name, Namespace: namespace,
		MetadataLocation: resources.SchemaFieldLabels, Before: plane.Labels, After: expected,
	}, payload, labels.IsProtectedResource(plane.Labels))
	if err != nil || dryRun {
		return result, err
	}
	if !maps.Equal(plane.Labels, expected) {
		request := state.PatchMeshControlPlane{Labels: state.MeshLabelPatch(plane.Labels, expected)}
		if err := api.Patch(ctx, plane.ID, request, expected); err != nil {
			return nil, err
		}
	}
	return adoptCommon.FinishAdoption(ctx, &adoptCommon.AdoptResult{
		ResourceType: kind, ID: plane.ID, Name: plane.Name, Namespace: namespace,
	})
}
