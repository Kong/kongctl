package planner

import (
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

func TestMissingAPIClientPreservesDeclaredResourceErrors(t *testing.T) {
	for _, resourceType := range []string{ResourceTypePortal, ResourceTypeApplicationAuthStrategy} {
		for _, mode := range []PlanMode{PlanModeApply, PlanModeSync, PlanModeDelete} {
			for _, declared := range []bool{false, true} {
				name := "empty"
				if declared {
					name = "declared"
				}
				t.Run(resourceType+"/"+string(mode)+"/"+name, func(t *testing.T) {
					rs := &resources.ResourceSet{}
					if declared {
						rs.Portals = []resources.PortalResource{{
							BaseResource: resources.BaseResource{Ref: "portal"},
						}}
						rs.ApplicationAuthStrategies = []resources.ApplicationAuthStrategyResource{{
							BaseResource: resources.BaseResource{Ref: "auth"},
						}}
					}
					p := &Planner{client: state.NewClient(state.ClientConfig{}), resources: rs}
					base := NewBasePlanner(p)
					var component ResourcePlanner
					if resourceType == ResourceTypePortal {
						component = NewPortalPlanner(base)
					} else {
						component = NewAuthStrategyPlanner(base)
					}
					plan := NewPlan("1.0", "test", mode)
					err := component.PlanChanges(t.Context(), &Config{Namespace: DefaultNamespace}, plan)
					if declared {
						var clientErr *state.APIClientError
						require.ErrorAs(t, err, &clientErr)
					} else {
						require.NoError(t, err)
					}
					require.Empty(t, plan.Changes)
				})
			}
		}
	}
}
