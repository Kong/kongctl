package cloudgateway

import (
	"cmp"
	"context"
	"slices"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/spf13/cobra"
)

func NewDirectNetworksCmd() *cobra.Command {
	return newNetworksCmd(nil, directPreRun(verbs.Get))
}

func newNetworksCmd(
	addFlags func(verbs.VerbValue, *cobra.Command),
	preRun func(*cobra.Command, []string) error,
) *cobra.Command {
	c := &cobra.Command{
		Use:     "networks [id]",
		Short:   "List or get Konnect Cloud Gateway networks",
		Args:    cobra.MaximumNArgs(1),
		Example: "  kongctl get networks\n  kongctl get cloud-gateways networks <network-id> -o json",
		PreRunE: preRun,
		RunE: func(c *cobra.Command, args []string) error {
			return runRead(c, args, "cloud gateway network", readNetworks)
		},
	}
	if addFlags != nil {
		addFlags(verbs.Get, c)
	}
	return c
}

func readNetworks(ctx context.Context, client *state.Client, args []string, pageSize int64) (any, any, error) {
	if len(args) == 1 {
		network, err := client.GetCloudGatewayNetwork(ctx, args[0])
		if err != nil {
			return nil, nil, err
		}
		return networkRecord(*network), network, nil
	}
	networks, err := client.ListCloudGatewayNetworks(ctx, "", pageSize)
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(networks, func(a, b components.Network) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Region, b.Region), cmp.Compare(a.ID, b.ID))
	})
	display := make([]networkDisplayRecord, 0, len(networks))
	for _, network := range networks {
		display = append(display, networkRecord(network))
	}
	if networks == nil {
		networks = []components.Network{}
	}
	return display, networks, nil
}

type networkDisplayRecord struct {
	ID     string
	Name   string
	Region string
	State  string
}

func networkRecord(network components.Network) networkDisplayRecord {
	return networkDisplayRecord{
		ID:     network.ID,
		Name:   network.Name,
		Region: network.Region,
		State:  string(network.State),
	}
}
