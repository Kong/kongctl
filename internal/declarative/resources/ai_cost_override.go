package resources

import (
	"fmt"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kong/kongctl/internal/declarative/tags"
)

// AICostOverrideExportFields projects a live override into a declaration.
// A past start remains in place on replacement and is invalid on create.
func AICostOverrideExportFields(observed map[string]any) map[string]any {
	fields := AICostWriteFields(ResourceTypeAICostOverride, observed)
	delete(fields, SchemaFieldManagedBy)
	if observed["state"] == "active" {
		if validity, ok := fields["validity"].(map[string]any); ok {
			validity = maps.Clone(validity)
			delete(validity, "starts_at")
			fields["validity"] = validity
		}
	}
	return fields
}

type AICostOverride struct {
	BaseResource         `yaml:",inline" json:",inline"`
	Budget               string `yaml:"budget,omitempty" json:"budget,omitempty"`
	AICostOverrideConfig `yaml:",inline" json:",inline"`
}

type AICostOverrideScope struct {
	Filters []map[string]any `yaml:"filters" json:"filters"`
}

type AICostOverrideConfig struct {
	Effect   string               `yaml:"effect" json:"effect"`
	Scope    *AICostOverrideScope `yaml:"scope" json:"scope"`
	Amount   *AICostMoney         `yaml:"amount,omitempty" json:"amount,omitempty"`
	Limit    *AICostMoney         `yaml:"limit,omitempty" json:"limit,omitempty"`
	Validity map[string]*string   `yaml:"validity" json:"validity"`
	Reason   string               `yaml:"reason" json:"reason"`
	Labels   *map[string]string   `yaml:"labels,omitempty" json:"labels,omitempty"`
}

func init() {
	list, ensure := aiCostSlice(func(cost *AICostManagement) *[]AICostOverride { return &cost.Overrides })
	registerResourceTypeWithSliceAccessors(
		ResourceTypeAICostOverride, list, ensure,
		AutoExplain[AICostOverride](WithExplainAliases("ai.cost_management.overrides")),
		WithNamespace(264, func(r *AICostOverride) NamespaceParticipant {
			return aiCostNamespace(r.GetType(), &r.BaseResource, false)
		}),
		WithManagedBy(ManagedByPolicy{MaxEntries: 5, OwnsLifecycle: true, PersistsRef: true}),
		withCollectionValidation(275, func(rs *ResourceSet) func(*AICostOverride) error {
			seen := make(map[string]bool)
			return func(r *AICostOverride) error {
				if seen[r.Ref] {
					return fmt.Errorf("duplicate budget override ref %q", r.Ref)
				}
				seen[r.Ref] = true
				return validateCollectionResource(rs, r)
			}
		}),
		WithChildSyncScope(ResourceTypeAICostBudget,
			WithEmptyRootCollectionError(171,
				"each override must select a budget; use a nested overrides: [] to clear a budget"),
		),
	)
}

func (r AICostOverride) GetType() ResourceType               { return ResourceTypeAICostOverride }
func (r AICostOverride) GetMoniker() string                  { return r.Ref }
func (r AICostOverride) Protected() bool                     { return r.Kongctl.IsProtected() }
func (r *AICostOverride) SetDefaults()                       {}
func (r *AICostOverride) TryMatchKonnectResource(_ any) bool { return false }
func (r AICostOverride) GetKonnectMonikerFilter() string     { return "" }
func (r AICostOverride) IsExternal() bool                    { return false }
func (r AICostOverride) CostConfig() any                     { return r.AICostOverrideConfig }
func (r AICostOverride) CostMeta() *KongctlMeta              { return r.Kongctl }

func (r AICostOverride) GetParentRef() *ResourceRef {
	return &ResourceRef{Kind: ResourceTypeAICostBudget, Ref: NormalizeResourceRef(r.Budget)}
}

func (r AICostOverride) GetDependencies() []ResourceRef { return []ResourceRef{*r.GetParentRef()} }

func (r *AICostOverride) Validate() error {
	if r.Ref == "" || r.Budget == "" {
		return fmt.Errorf("budget override requires ref and budget")
	}
	if _, field, ok := tags.ParseRefPlaceholder(r.Budget); ok && field != "id" {
		return fmt.Errorf("budget must reference the budget's id")
	}
	return r.AICostOverrideConfig.Validate()
}

func (r AICostOverrideConfig) Validate() error {
	var money *AICostMoney
	switch r.Effect {
	case "add":
		if r.Amount == nil || r.Limit != nil {
			return fmt.Errorf("an add override requires amount and excludes limit")
		}
		money = r.Amount
	case "set":
		if r.Limit == nil || r.Amount != nil {
			return fmt.Errorf("a set override requires limit and excludes amount")
		}
		money = r.Limit
	case "unlimited":
		if r.Amount != nil || r.Limit != nil {
			return fmt.Errorf("an unlimited override excludes amount and limit")
		}
	default:
		return fmt.Errorf("effect must be add, set, or unlimited")
	}
	if money != nil && (money.Value == "" || money.Currency == "") {
		return fmt.Errorf("the override amount or limit requires value and currency")
	}
	if r.Scope == nil || r.Scope.Filters == nil || len(r.Scope.Filters) > 1 {
		return fmt.Errorf("scope.filters must be a list with at most one predicate")
	}
	if strings.TrimSpace(r.Reason) == "" || utf8.RuneCountInString(r.Reason) > 1000 {
		return fmt.Errorf("reason must contain 1 to 1000 characters and include a non-whitespace character")
	}
	if _, ok := r.Validity["ends_at"]; !ok {
		return fmt.Errorf("validity.ends_at is required; use null for a standing override")
	}
	for field, value := range r.Validity {
		if field != "starts_at" && field != "ends_at" {
			return fmt.Errorf("unknown validity field %q", field)
		}
		if value == nil && field == "starts_at" {
			return fmt.Errorf("validity.starts_at must be a timestamp when present")
		}
		if value != nil {
			if _, err := ParseAICostOverrideTime(*value); err != nil {
				return fmt.Errorf("invalid validity.%s: %w", field, err)
			}
		}
	}
	return nil
}

// ParseAICostOverrideTime compares instants while retaining the declared wire format.
func ParseAICostOverrideTime(value string) (time.Time, error) {
	stamp, zone, annotated := strings.Cut(value, "[")
	if annotated {
		if _, err := time.LoadLocation(strings.TrimSuffix(zone, "]")); err != nil || !strings.HasSuffix(zone, "]") {
			return time.Time{}, fmt.Errorf("invalid time zone annotation")
		}
	}
	return time.Parse(time.RFC3339Nano, stamp)
}

func (rs *ResourceSet) NormalizeAICostOverrides() error {
	cost := rs.CostManagement()
	if cost == nil {
		return nil
	}
	for i := range cost.Budgets {
		budget := &cost.Budgets[i]
		if len(budget.Overrides) == 0 {
			continue // An explicit empty list sets scope for the file's default namespace.
		}
		for _, override := range budget.Overrides {
			if override.Budget != "" {
				return fmt.Errorf("nested override %q cannot declare budget", override.Ref)
			}
			override.Budget = budget.Ref
			cost.Overrides = append(cost.Overrides, override)
		}
		budget.Overrides = nil
	}
	return nil
}

func (rs *ResourceSet) CaptureAICostOverrideNamespaces(defaultNamespace string) {
	cost := rs.CostManagement()
	if cost == nil {
		return
	}
	scope := rs.EnsureSyncScope()
	for _, r := range cost.Overrides {
		scope.AddChildNamespace(ResourceTypeAICostOverride, NormalizeResourceRef(r.Budget), GetNamespace(r.Kongctl))
	}
	for _, budget := range cost.Budgets {
		if budget.Overrides != nil && len(budget.Overrides) == 0 {
			scope.AddChildNamespace(ResourceTypeAICostOverride, budget.Ref, defaultNamespace)
		}
	}
}
