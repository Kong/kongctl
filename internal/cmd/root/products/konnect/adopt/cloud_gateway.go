package adopt

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"reflect"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/build"
	adoptCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/adopt/common"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/util"
	"github.com/spf13/cobra"
)

func NewCloudGatewayCmd(
	verb verbs.VerbValue, addFlags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error,
) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "cloud-gateway <configuration-id>",
		Aliases: []string{"cloud-gateways", "cloud_gateway", "cloud_gateways"},
		Short:   "Adopt an existing hosted AI Gateway configuration",
		Example: "  kongctl adopt cloud-gateway <configuration-id> --namespace platform",
		Args:    cobra.ExactArgs(1),
		PreRunE: preRun,
	}
	addFlags(verb, cmd)
	adoptCommon.AddDeclarativeRootExportFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		id := args[0]
		if !util.IsValidUUID(id) {
			return fmt.Errorf("configuration ID must be a UUID")
		}
		setup, cleanup, err := adoptCommon.SetupExportRun(cmd, args)
		if err != nil {
			return err
		}
		defer cleanup()

		ctx := setup.Helper.GetContext()
		client := state.NewClient(state.ClientConfig{CloudGatewaysAPI: setup.SDK.GetCloudGatewaysAPI()})
		row, err := resolveCloudGatewayAdoption(ctx, client, id, common.ResolveRequestPageSize(setup.Cfg))
		if err != nil {
			return err
		}
		result, err := adoptCloudGateway(ctx, client, row, setup.AdoptFlags.Namespace,
			setup.AdoptFlags.OverwriteNamespace)
		return adoptCommon.PrintAdoptionOutcome(setup.Helper, setup.OutType, result, err, "Cloud Gateway configuration")
	}
	return cmd
}

func resolveCloudGatewayAdoption(
	ctx context.Context, client *state.Client, id string, pageSize int64,
) (*components.ConfigurationManifest, error) {
	observed, err := client.GetCloudGatewayConfiguration(ctx, id)
	if err != nil {
		return nil, err
	}
	planeID, geo := observed.ControlPlaneID, string(observed.ControlPlaneGeo)
	if planeID == "" || geo == "" {
		return nil, fmt.Errorf("cloud gateway configuration %q has incomplete identity", id)
	}
	rows, err := client.ListCloudGatewayConfigurations(ctx, pageSize)
	if err != nil {
		return nil, err
	}
	current, err := state.ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
		return state.CloudGatewayConfigurationMatches(row, planeID, geo)
	})
	if err != nil {
		return nil, err
	}
	latest, exists := current[[2]string{planeID, geo}]
	if !exists {
		return nil, fmt.Errorf("no current cloud gateway configuration for control plane %q in %q", planeID, geo)
	}
	if latest.ID != id {
		return nil, fmt.Errorf(
			"cloud gateway configuration %q is superseded; use current configuration %q",
			id,
			latest.ID,
		)
	}
	row, err := client.GetCloudGatewayConfiguration(ctx, latest.ID)
	if err != nil {
		return nil, err
	}
	if row.ControlPlaneID != planeID || string(row.ControlPlaneGeo) != geo ||
		row.EntityVersion != latest.EntityVersion {
		return nil, fmt.Errorf("cloud gateway configuration %q changed during selection; retry adoption", latest.ID)
	}
	return row, nil
}

func adoptCloudGateway(
	ctx context.Context, client *state.Client, row *components.ConfigurationManifest, namespace string,
	overwrite bool,
) (*adoptCommon.AdoptResult, error) {
	metadata, err := adoptionManagedBy(row.ManagedBy, namespace, overwrite, build.Version(ctx))
	if err != nil {
		return nil, fmt.Errorf("cannot adopt cloud gateway configuration %q: %w", row.ID, err)
	}
	ref := cmp.Or(row.ManagedBy[resources.ManagedByRefKey], row.ID)
	metadata[resources.ManagedByRefKey] = ref
	if err := resources.ValidateChildManagedBy(metadata, false); err != nil {
		return nil, err
	}
	cfg := planner.CloudGatewayObservedConfig(*row)
	cfg.Ref = ref
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("cannot adopt cloud gateway configuration %q: %w", row.ID, err)
	}
	// The API only offers a full replacement. Require the desired group configuration
	// and refuse settings the declarative resource cannot manage.
	if row.DataplaneGroupConfig == nil ||
		(len(row.DataplaneGroupConfig) == 0 && state.CloudGatewayConfigurationActive(*row)) {
		return nil, fmt.Errorf(
			"cloud gateway configuration %q has missing group configuration or is still draining",
			row.ID,
		)
	}
	groups := make([]components.CreateConfigurationDataPlaneGroup, 0, len(row.DataplaneGroupConfig))
	for _, group := range row.DataplaneGroupConfig {
		if group.Autoscale != nil || len(group.Environment) != 0 {
			return nil, fmt.Errorf(
				"cloud gateway configuration %q has unsupported autoscaling or environment settings",
				row.ID,
			)
		}
		groups = append(groups, components.CreateConfigurationDataPlaneGroup{
			Provider: group.Provider, Region: group.Region, CloudGatewayNetworkID: group.CloudGatewayNetworkID,
		})
	}
	if err := adoptCommon.PrepareDeclarativeChild(ctx, resources.ResourceTypeCloudGateway, row.ID, ref, namespace,
		resources.IsChildProtected(metadata), cfg, adoptCommon.AdoptionParent{}); err != nil {
		return nil, err
	}
	kind := string(resources.ResourceTypeCloudGateway)
	parent := map[string]string{
		planner.FieldControlPlaneID:  row.ControlPlaneID,
		planner.FieldControlPlaneGeo: string(row.ControlPlaneGeo),
	}
	before, after := maps.Clone(row.ManagedBy), maps.Clone(metadata)
	delete(before, resources.ManagedByVersionKey)
	delete(after, resources.ManagedByVersionKey)
	writeNeeded := !maps.Equal(before, after)
	if !writeNeeded {
		metadata = row.ManagedBy
	}
	if result, dryRun := adoptCommon.PreviewAdoption(ctx, kind, row.ID, ref, namespace,
		parent, resources.SchemaFieldManagedBy, row.ManagedBy, metadata); dryRun {
		return adoptCommon.FinishAdoption(ctx, result)
	}
	if writeNeeded {
		request := components.CreateConfigurationRequest{
			ControlPlaneID: row.ControlPlaneID, ControlPlaneGeo: row.ControlPlaneGeo, Kind: row.Kind, Type: row.Type,
			DataplaneGroups: groups, ManagedBy: metadata,
		}
		// Dedicated AI and Serverless requests omit the observed gateway version.
		if *row.Kind == components.ConfigurationKindDedicatedV0 {
			request.APIAccess = row.APIAccess
		}
		fresh, err := client.GetCloudGatewayConfiguration(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		if fresh.ControlPlaneID != row.ControlPlaneID || fresh.ControlPlaneGeo != row.ControlPlaneGeo ||
			fresh.EntityVersion != row.EntityVersion || !maps.Equal(fresh.ManagedBy, row.ManagedBy) ||
			!reflect.DeepEqual(fresh.Kind, row.Kind) || !reflect.DeepEqual(fresh.Type, row.Type) ||
			!reflect.DeepEqual(fresh.APIAccess, row.APIAccess) ||
			!reflect.DeepEqual(fresh.DataplaneGroupConfig, row.DataplaneGroupConfig) {
			return nil, fmt.Errorf(
				"cloud gateway configuration %q changed after adoption validation; retry adoption",
				row.ID,
			)
		}
		updated, err := client.ReplaceCloudGatewayConfiguration(state.WithAdoptionMetadata(ctx), request)
		if err != nil {
			return nil, err
		}
		if updated.ID != row.ID {
			return nil, fmt.Errorf(
				"adoption returned configuration %q instead of %q; inspect the current configuration",
				updated.ID,
				row.ID,
			)
		}
	}
	return adoptCommon.FinishAdoption(ctx, &adoptCommon.AdoptResult{
		ResourceType: kind, ID: row.ID, Name: ref, Namespace: namespace,
	})
}
