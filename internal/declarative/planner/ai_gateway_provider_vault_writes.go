package planner

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/secrets"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/kong/kongctl/internal/declarative/values"
)

type providerVaultReference struct {
	ref, field, value string
	unobservable      bool
	protected         bool
}

func (p *Plan) recordProviderVaultReferences(
	desired resources.AIGatewayProviderResource, current *state.AIGatewayProvider,
) {
	fields := normalizeAIGatewayJSONMap(
		map[string]any{FieldConfig: desired.Config, FieldTokenVault: desired.TokenVault},
	)
	var observed map[string]any
	if current != nil {
		observed = normalizeAIGatewayJSONMap(
			map[string]any{FieldConfig: current.Config, FieldTokenVault: current.TokenVault},
		)
	}
	_ = values.Transform(fields, func(field, value string) (any, error) {
		if !secrets.IsVaultReference(value) {
			return value, nil
		}
		capability, ok := secrets.Match(desired.GetType(), field)
		if !ok || !capability.Update {
			return value, nil
		}
		observable := secrets.IsVaultReference(providerVaultStringAt(observed, decodeJSONPointer(field)))
		p.providerVaultReferences = append(p.providerVaultReferences, providerVaultReference{
			ref: desired.Ref, field: field, value: value, unobservable: current != nil && !observable,
			protected: current != nil && resources.IsChildProtected(current.ManagedBy),
		})
		return value, nil
	})
}

func providerVaultStringAt(value any, path []string) string {
	for _, segment := range path {
		switch container := value.(type) {
		case map[string]any:
			value = container[segment]
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(container) {
				return ""
			}
			value = container[index]
		default:
			return ""
		}
	}
	result, _ := value.(string)
	return result
}

func selectProviderVaultWrites(
	plan *Plan, rs *resources.ResourceSet, opts Options, selectors []*secretSelector,
) (map[string][]SecretWriteIntent, error) {
	writes := make(map[string][]SecretWriteIntent)
	for _, ref := range plan.providerVaultReferences {
		resource, ok := rs.GetResourceByRef(ref.ref)
		if !ok {
			return nil, fmt.Errorf("vault reference provider %q was not found", ref.ref)
		}
		explicit := matchesSecretSelector(selectors, resource, ref.field)
		if !explicit && !opts.WriteSecrets {
			continue
		}
		if ref.protected {
			message := fmt.Sprintf(
				"AI Gateway provider %q field %s is protected; unprotect the provider in a separate update",
				ref.ref,
				ref.field,
			)
			if explicit {
				return nil, fmt.Errorf("%s", message)
			}
			// The unreadable-reference warning already explains how to proceed.
			if !ref.unobservable {
				plan.AddWarning(ref.ref, "--write-secrets skipped "+message)
			}
			continue
		}
		// Konnect resolves the reference. The plan stores only the public expression.
		writes[ref.ref] = append(writes[ref.ref], SecretWriteIntent{
			Field:      ref.field,
			Expression: tags.SecretExpression{Parts: []tags.SecretPart{{Literal: &ref.value}}},
		})
	}
	return writes, nil
}

func prepareProviderVaultWritePaths(
	change *PlannedChange, refs []providerVaultReference, writes []SecretWriteIntent, secretOnly bool,
) {
	for _, ref := range refs {
		if ref.ref != change.ResourceRef {
			continue
		}
		if secretOnly ||
			slices.ContainsFunc(writes, func(write SecretWriteIntent) bool { return write.Field == ref.field }) {
			path := decodeJSONPointer(ref.field)
			removeSecretPath(change.Fields, path)
			removeSecretChangedPath(change.ChangedFields, path)
		}
	}
}

func addProviderVaultWriteWarnings(plan *Plan) {
	for _, ref := range plan.providerVaultReferences {
		if !ref.unobservable {
			continue
		}
		change := findPlannedResourceChange(plan, ResourceTypeAIGatewayProvider, ref.ref)
		if change != nil {
			fieldValue := providerVaultStringAt(normalizeAIGatewayJSONMap(change.Fields), decodeJSONPointer(ref.field))
			if fieldValue == ref.value {
				continue
			}
			hasWriteIntent := slices.ContainsFunc(change.SecretWrites, func(write SecretWriteIntent) bool {
				return write.Field == ref.field
			})
			if hasWriteIntent {
				continue
			}
		}
		field := indexedSecretField.ReplaceAllString(pointerToSecretField(ref.field), "[]")
		remedy := fmt.Sprintf("Use --write-secret '%s#%s' to write it.", ref.ref, field)
		if ref.protected {
			remedy = "Unprotect the provider in a separate update before writing it."
		}
		plan.Warnings = append(plan.Warnings, PlanWarning{
			ChangeID: ref.ref,
			Code:     WarningUnverifiedProviderVaultReference,
			Message: fmt.Sprintf(
				"AI Gateway model provider %q field %s has a vault reference that Konnect omits from reads. "+
					"No write is planned for this field. %s",
				ref.ref, field, remedy,
			),
		})
	}
}
