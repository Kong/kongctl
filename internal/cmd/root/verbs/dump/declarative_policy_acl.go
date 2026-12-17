package dump

import (
	"cmp"
	"context"
	"slices"

	declexport "github.com/kong/kongctl/internal/declarative/export"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

func policyACLCollector() declarativeCollector {
	return rootCollector(
		resources.PolicyACLCollection,
		collectPolicyACLs,
		func(rs *resources.ResourceSet) *[]resources.PolicyACLResource {
			if rs.Policies == nil {
				rs.Policies = &resources.PoliciesResource{}
			}
			return &rs.Policies.ACLs
		},
		nil,
	)
}

func collectPolicyACLs(ctx context.Context, d *declarativeDumpContext) ([]resources.PolicyACLResource, error) {
	size := d.pageSize
	if size == 0 {
		size = 100
	}
	items, err := state.NewPolicyACLAPI(d.sdk).List(ctx, size, nil)
	if err != nil {
		return nil, err
	}
	items = filterByNameOrID(items, d.filter, func(v state.PolicyACL) (string, string) { return v.DisplayName, v.ID })
	slices.SortFunc(items, func(a, b state.PolicyACL) int { return cmp.Compare(a.ID, b.ID) })
	result := make([]resources.PolicyACLResource, 0, len(items))
	for _, item := range items {
		meta := item.ManagedBy
		ref := meta[resources.ManagedByRefKey]
		if ref == "" || meta[resources.ManagedByToolKey] != resources.ManagedByTool ||
			meta[resources.ChildNamespaceKey] == "" {
			continue
		}
		decl := resources.PolicyACLResource{
			Ref: ref, Kongctl: declexport.KongctlMetaFromLabels(resources.NormalizedChildOwnership(meta)),
			PolicyACLConfig: item.PolicyACLConfig,
		}
		decl.SetKonnectID(item.ID)
		if err := decl.Validate(); err != nil {
			return nil, err
		}
		result = append(result, decl)
	}
	return result, nil
}
