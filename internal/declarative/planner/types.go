package planner

import (
	"strings"
	"time"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/kong/kongctl/internal/util"
)

// Plan represents a declarative configuration plan
type Plan struct {
	Metadata PlanMetadata    `json:"metadata"`
	Changes  []PlannedChange `json:"changes"`
	// Legacy execution order for sequential plans; ignored if ExecutionGroups is set
	ExecutionOrder []string `json:"execution_order"`
	// ExecutionGroups is an ordered list of concurrency groups.
	// Changes within a group are safe to execute concurrently; group N+1 must
	// not start until group N is fully complete. Plans without this field
	// (legacy plans or plans with no changes) execute sequentially via ExecutionOrder.
	ExecutionGroups [][]string    `json:"execution_groups,omitempty"`
	Summary         PlanSummary   `json:"summary"`
	Warnings        []PlanWarning `json:"warnings,omitempty"`

	// Namespace plans contribute only changes and warnings to the merged plan.
	skipSummary bool

	providerVaultReferences []providerVaultReference
}

// PlanMode represents the mode of plan generation
type PlanMode string

const (
	PlanModeSync   PlanMode = "sync"
	PlanModeApply  PlanMode = "apply"
	PlanModeDelete PlanMode = "delete"
)

// PlanMetadata contains plan generation information
type PlanMetadata struct {
	Version     string         `json:"version"`
	GeneratedAt time.Time      `json:"generated_at"`
	Generator   string         `json:"generator"`
	Mode        PlanMode       `json:"mode"`
	SyncScope   *PlanSyncScope `json:"sync_scope,omitempty"`
}

// PlanSyncScope records the explicit resource collections used for sync planning.
type PlanSyncScope struct {
	MeshControlPlaneNamespaces   []string                       `json:"mesh_control_plane_namespaces,omitempty"`
	PolicyACLNamespaces          []string                       `json:"policy_acl_namespaces,omitempty"`
	CloudGatewayNamespaces       []string                       `json:"cloud_gateway_namespaces,omitempty"`
	ChildNamespaces              map[string]map[string][]string `json:"child_namespaces,omitempty"`
	ModelNamespaces              map[string][]string            `json:"model_namespaces,omitempty"`
	GatewayNamespaces            []string                       `json:"gateway_namespaces,omitempty"`
	IdentityAuthServerNamespaces []string                       `json:"identity_auth_server_namespaces,omitempty"`
	IdentityDirectoryNamespaces  []string                       `json:"identity_directory_namespaces,omitempty"`
	RootResourceTypes            []string                       `json:"root_resource_types,omitempty"`
	ChildResourceTypes           []PlanSyncChildScope           `json:"child_resource_types,omitempty"`
	RootChildResourceTypes       []string                       `json:"root_child_resource_types,omitempty"`
	OrganizationUsers            bool                           `json:"organization_users,omitempty"`
	OrganizationSystemAccounts   bool                           `json:"organization_system_accounts,omitempty"`
}

// PlanSyncChildScope identifies a child collection scoped under one parent.
type PlanSyncChildScope struct {
	ParentType   string `json:"parent_type"`
	ParentRef    string `json:"parent_ref"`
	ResourceType string `json:"resource_type"`
}

// PlannedChange represents a single resource change
type PlannedChange struct {
	ID           string `json:"id"`
	ResourceType string `json:"resource_type"`
	ResourceRef  string `json:"resource_ref"`
	ResourceID   string `json:"resource_id,omitempty"` // Only for UPDATE/DELETE
	// Human-readable identifiers for resources without config refs
	ResourceMonikers      map[string]string        `json:"resource_monikers,omitempty"`
	Action                ActionType               `json:"action"`
	Fields                map[string]any           `json:"fields"`
	ChangedFields         map[string]FieldChange   `json:"changed_fields,omitempty"`
	PostResolutionTargets []PostResolutionTarget   `json:"post_resolution_targets,omitempty"`
	References            map[string]ReferenceInfo `json:"references,omitempty"`
	PayloadReferences     []PayloadReference       `json:"payload_references,omitempty"`
	LiteralPaths          []string                 `json:"literal_paths,omitempty"`
	Parent                *ParentInfo              `json:"parent,omitempty"`
	ProtectingParent      *ProtectingParentInfo    `json:"protecting_parent,omitempty"`
	Protection            any                      `json:"protection,omitempty"` // bool or ProtectionChange
	Namespace             string                   `json:"namespace"`
	DependsOn             []string                 `json:"depends_on,omitempty"`
	SecretWrites          []SecretWriteIntent      `json:"secret_writes,omitempty"`
	// CreationType pins API-key creation intent for fresh update/delete checks.
	CreationType            string                   `json:"creation_type,omitempty"`
	ForceDelete             bool                     `json:"force_delete,omitempty"`
	IdentityReferenceScopes []IdentityReferenceScope `json:"identity_reference_scopes,omitempty"`
	// MetadataMerge makes principal metadata a patch against fresh execution state.
	// It is client intent and must never be included in an API request body.
	MetadataMerge      bool                `json:"metadata_merge,omitempty"`
	ConsumePolicyOrder *ConsumePolicyOrder `json:"consume_policy_order,omitempty"`
}

// ConsumePolicyOrder is a sibling-scoped ordering operation. Refs identify
// policies created in this plan; names provide lookup for existing policies.
type ConsumePolicyOrder struct {
	ParentID   string   `json:"parent_id,omitempty"`
	ParentName string   `json:"parent_name,omitempty"`
	ParentRef  string   `json:"parent_ref,omitempty"`
	Names      []string `json:"names"`
	Refs       []string `json:"refs,omitempty"`
}

// IdentityReferenceScope retains the explicitly observed collections whose
// associations must be rechecked before deleting a referenced resource.
type IdentityReferenceScope struct {
	DirectoryID string `json:"directory_id"`
	PrincipalID string `json:"principal_id"`
}

// PayloadReference binds an explicit payload expression to its declaration.
// Path is a JSON Pointer into Fields, separate from legacy dotted references.
type PayloadReference struct {
	Path         string `json:"path"`
	ResourceType string `json:"resource_type"`
	Ref          string `json:"ref"`
	Selector     string `json:"selector"`
	ID           string `json:"id,omitempty"`
}

// SecretWriteIntent records a write-only field and its deferred value expression.
type SecretWriteIntent struct {
	Field      string                `json:"field"`
	Expression tags.SecretExpression `json:"expression"`
}

// PostResolutionTarget represents a resource that must be resolved after a change executes.
type PostResolutionTarget struct {
	Workspace        string                `json:"workspace,omitempty"`
	ResourceType     string                `json:"resource_type"`
	ResourceRef      string                `json:"resource_ref"`
	ControlPlaneRef  string                `json:"control_plane_ref,omitempty"`
	ControlPlaneID   string                `json:"control_plane_id,omitempty"`
	ControlPlaneName string                `json:"control_plane_name,omitempty"`
	Selector         *ExternalToolSelector `json:"selector,omitempty"`
}

// ReferenceInfo tracks reference resolution
type ReferenceInfo struct {
	// Existing fields for single references
	Ref          string            `json:"ref,omitempty"`
	ID           string            `json:"id,omitempty"`            // May be "[unknown]" for resources in same plan
	LookupFields map[string]string `json:"lookup_fields,omitempty"` // Resource-specific identifying fields

	// New fields for array references
	Refs         []string            `json:"refs,omitempty"`          // Array of reference strings
	ResolvedIDs  []string            `json:"resolved_ids,omitempty"`  // Array of resolved UUIDs
	LookupArrays map[string][]string `json:"lookup_arrays,omitempty"` // Array lookup fields
	IsArray      bool                `json:"is_array,omitempty"`      // Flag to indicate array reference
}

// HasID reports whether the reference carries any ID value.
func (r ReferenceInfo) HasID() bool {
	return strings.TrimSpace(r.ID) != ""
}

// IsUnknownID reports whether the reference ID is the unresolved placeholder.
func (r ReferenceInfo) IsUnknownID() bool {
	return strings.TrimSpace(r.ID) == resources.UnknownReferenceID
}

// HasResolvedID reports whether the reference has a concrete, non-placeholder ID.
func (r ReferenceInfo) HasResolvedID() bool {
	return r.HasID() && !r.IsUnknownID()
}

// ParentInfo tracks parent relationships
type ParentInfo struct {
	Ref string `json:"ref"`
	ID  string `json:"id"` // May be "[unknown]" for parents in same plan
}

// ProtectingParentInfo identifies the top-level managed resource whose protection applies to a child change.
type ProtectingParentInfo struct {
	ResourceType string `json:"resource_type,omitempty"`
	ResourceRef  string `json:"resource_ref,omitempty"`
	ResourceID   string `json:"resource_id,omitempty"`
	ResourceName string `json:"resource_name,omitempty"`
}

// ProtectionChange tracks protection status changes
type ProtectionChange struct {
	Old bool `json:"old"`
	New bool `json:"new"`
}

// FieldChange represents a single field modification (for UPDATE)
type FieldChange struct {
	Old any `json:"old"`
	New any `json:"new"`
}

// ActionType represents the type of change
type ActionType string

const (
	ActionCreate       ActionType = "CREATE"
	ActionUpdate       ActionType = "UPDATE"
	ActionDelete       ActionType = "DELETE"
	ActionExternalTool ActionType = "EXTERNAL_TOOL"
)

// PlanSummary provides overview statistics
type PlanSummary struct {
	TotalChanges      int                                 `json:"total_changes"`
	ByAction          map[ActionType]int                  `json:"by_action"`
	ByResource        map[string]int                      `json:"by_resource"`
	ByExternalTools   map[string][]ExternalToolDependency `json:"by_external_tools,omitempty"`
	ProtectionChanges *ProtectionSummary                  `json:"protection_changes,omitempty"`
	SecretWrites      int                                 `json:"secret_writes,omitempty"`
}

// ProtectionSummary tracks protection changes
type ProtectionSummary struct {
	Protecting   int `json:"protecting"`
	Unprotecting int `json:"unprotecting"`
}

// PlanWarningCode identifies warnings that need special handling when displayed.
type PlanWarningCode string

// WarningUnverifiedProviderVaultReference identifies a provider vault reference
// that Konnect omits from reads and that the plan will not write.
const WarningUnverifiedProviderVaultReference PlanWarningCode = "unverified_provider_vault_reference"

// PlanWarning represents a warning about the plan.
type PlanWarning struct {
	ChangeID string          `json:"change_id"`
	Message  string          `json:"message"`
	Code     PlanWarningCode `json:"code,omitempty"`
}

// ExternalToolDependency captures external tool execution requirements for summary output.
type ExternalToolDependency struct {
	ControlPlaneRef  string                      `json:"control_plane_ref,omitempty"`
	ControlPlaneID   string                      `json:"control_plane_id,omitempty"`
	ControlPlaneName string                      `json:"control_plane_name,omitempty"`
	GatewayServices  []ExternalToolGatewayTarget `json:"gateway_services,omitempty"`
	Files            []string                    `json:"files,omitempty"`
	Flags            []string                    `json:"flags,omitempty"`
	DeckBaseDir      string                      `json:"deck_base_dir,omitempty"`
}

// ExternalToolGatewayTarget represents a gateway service selector tied to a deck run.
type ExternalToolGatewayTarget struct {
	Workspace string                `json:"workspace,omitempty"`
	Ref       string                `json:"ref"`
	Selector  *ExternalToolSelector `json:"selector,omitempty"`
}

// ExternalToolSelector represents selector match fields for external tool dependencies.
type ExternalToolSelector struct {
	MatchFields map[string]string `json:"matchFields"`
}

// NewPlan creates a new plan with metadata
func NewPlan(version, generator string, mode PlanMode) *Plan {
	return &Plan{
		Metadata: PlanMetadata{
			Version:     version,
			GeneratedAt: time.Now().UTC(),
			Generator:   generator,
			Mode:        mode,
		},
		Changes:        []PlannedChange{},
		ExecutionOrder: []string{},
		Summary: PlanSummary{
			ByAction:   make(map[ActionType]int),
			ByResource: make(map[string]int),
		},
		Warnings: []PlanWarning{},
	}
}

// AddChange adds a change to the plan
func (p *Plan) AddChange(change PlannedChange) {
	p.Changes = append(p.Changes, change)
	if !p.skipSummary {
		p.UpdateSummary()
	}
}

// HasChange returns true if the plan already contains a change for the given resource type and ref.
func (p *Plan) HasChange(resourceType, resourceRef string) bool {
	for i := range p.Changes {
		change := &p.Changes[i]
		if change.ResourceType == resourceType && change.ResourceRef == resourceRef {
			return true
		}
	}
	return false
}

// SetExecutionOrder sets the calculated execution order
func (p *Plan) SetExecutionOrder(order []string) {
	p.ExecutionOrder = order
}

// SetExecutionGroups sets the concurrency groups computed during dependency
// resolution. Each group holds change IDs that are safe to run concurrently;
// groups must be executed one at a time in order.
func (p *Plan) SetExecutionGroups(groups [][]string) {
	p.ExecutionGroups = groups
}

// AddWarning adds a warning to the plan
func (p *Plan) AddWarning(changeID, message string) {
	p.Warnings = append(p.Warnings, PlanWarning{
		ChangeID: changeID,
		Message:  message,
	})
}

// HasWarningCode reports whether the plan has a warning with the given code.
func (p *Plan) HasWarningCode(code PlanWarningCode) bool {
	for _, warning := range p.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

// UpdateSummary recalculates plan statistics
func (p *Plan) UpdateSummary() {
	p.Summary.TotalChanges = len(p.Changes)

	// Reset counts
	p.Summary.ByAction = make(map[ActionType]int)
	p.Summary.ByResource = make(map[string]int)
	p.Summary.ByExternalTools = nil
	p.Summary.SecretWrites = 0
	protectionSummary := &ProtectionSummary{}
	var externalTools map[string][]ExternalToolDependency

	// Count by action and resource type
	for _, change := range p.Changes {
		p.Summary.ByAction[change.Action]++
		p.Summary.ByResource[change.ResourceType]++
		p.Summary.SecretWrites += len(change.SecretWrites)
		if change.Action == ActionExternalTool {
			dependency := externalToolDependencyFromChange(change)
			if externalTools == nil {
				externalTools = make(map[string][]ExternalToolDependency)
			}
			externalTools[change.ResourceType] = append(externalTools[change.ResourceType], dependency)
		}

		// Track protection changes
		switch v := change.Protection.(type) {
		case bool:
			if v && change.Action == ActionCreate {
				protectionSummary.Protecting++
			}
		case ProtectionChange:
			if !v.Old && v.New {
				protectionSummary.Protecting++
			} else if v.Old && !v.New {
				protectionSummary.Unprotecting++
			}
		}
	}

	if protectionSummary.Protecting > 0 || protectionSummary.Unprotecting > 0 {
		p.Summary.ProtectionChanges = protectionSummary
	}

	if len(externalTools) > 0 {
		p.Summary.ByExternalTools = externalTools
	}
}

func externalToolDependencyFromChange(change PlannedChange) ExternalToolDependency {
	fields := change.Fields
	dependency := ExternalToolDependency{
		ControlPlaneRef:  stringFromField(fields, FieldControlPlaneRef),
		ControlPlaneID:   stringFromField(fields, FieldControlPlaneID),
		ControlPlaneName: stringFromField(fields, FieldControlPlaneName),
		GatewayServices:  gatewayTargetsFromPostResolutionTargets(change.PostResolutionTargets),
		Files:            stringSliceFromField(fields, FieldFiles),
		Flags:            stringSliceFromField(fields, FieldFlags),
		DeckBaseDir:      stringFromField(fields, FieldDeckBaseDir),
	}

	if len(dependency.GatewayServices) == 0 {
		dependency.GatewayServices = gatewayTargetsFromFields(fields)
	}

	return dependency
}

func gatewayTargetsFromPostResolutionTargets(targets []PostResolutionTarget) []ExternalToolGatewayTarget {
	if len(targets) == 0 {
		return nil
	}

	out := make([]ExternalToolGatewayTarget, 0, len(targets))
	for _, target := range targets {
		if strings.TrimSpace(target.ResourceRef) == "" {
			continue
		}
		if target.ResourceType != "" && target.ResourceType != ResourceTypeGatewayService {
			continue
		}
		out = append(out, ExternalToolGatewayTarget{
			Ref:       target.ResourceRef,
			Workspace: target.Workspace,
			Selector:  cloneExternalToolSelector(target.Selector),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func gatewayTargetsFromFields(fields map[string]any) []ExternalToolGatewayTarget {
	if len(fields) == 0 {
		return nil
	}

	raw, ok := fields[FieldGatewayServices]
	if !ok || raw == nil {
		return nil
	}

	switch v := raw.(type) {
	case []ExternalToolGatewayTarget:
		return v
	case []map[string]any:
		out := make([]ExternalToolGatewayTarget, 0, len(v))
		for _, entry := range v {
			ref, _ := entry["ref"].(string)
			selector := selectorFromEntry(entry)
			if ref == "" {
				continue
			}
			workspace, _ := entry[FieldWorkspace].(string)
			out = append(out, ExternalToolGatewayTarget{Ref: ref, Selector: selector, Workspace: workspace})
		}
		return out
	case []any:
		out := make([]ExternalToolGatewayTarget, 0, len(v))
		for _, item := range v {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			ref, _ := entry["ref"].(string)
			selector := selectorFromEntry(entry)
			if ref == "" {
				continue
			}
			workspace, _ := entry[FieldWorkspace].(string)
			out = append(out, ExternalToolGatewayTarget{Ref: ref, Selector: selector, Workspace: workspace})
		}
		return out
	}

	return nil
}

func selectorFromEntry(entry map[string]any) *ExternalToolSelector {
	if len(entry) == 0 {
		return nil
	}
	if name, ok := entry["selector_name"].(string); ok && name != "" {
		return &ExternalToolSelector{MatchFields: map[string]string{FieldName: name}}
	}
	raw, ok := entry["selector"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case ExternalToolSelector:
		return cloneExternalToolSelector(&v)
	case *ExternalToolSelector:
		return cloneExternalToolSelector(v)
	case map[string]any:
		return selectorFromSelectorMap(v)
	case map[string]string:
		matchFields := selectorFromMatchFieldsMap(v)
		if matchFields == nil {
			return nil
		}
		return &ExternalToolSelector{MatchFields: matchFields}
	default:
		return nil
	}
}

func cloneExternalToolSelector(selector *ExternalToolSelector) *ExternalToolSelector {
	if selector == nil {
		return nil
	}
	matchFields := selectorFromMatchFieldsMap(selector.MatchFields)
	if matchFields == nil {
		return nil
	}
	return &ExternalToolSelector{MatchFields: matchFields}
}

func selectorFromSelectorMap(selector map[string]any) *ExternalToolSelector {
	raw := selector["matchFields"]
	if raw == nil {
		raw = selector["match_fields"]
	}

	switch v := raw.(type) {
	case map[string]string:
		matchFields := selectorFromMatchFieldsMap(v)
		if matchFields == nil {
			return nil
		}
		return &ExternalToolSelector{MatchFields: matchFields}
	case map[string]any:
		matchFields := selectorMatchFieldsFromAny(v)
		if matchFields == nil {
			return nil
		}
		return &ExternalToolSelector{MatchFields: matchFields}
	default:
		return nil
	}
}

func selectorFromMatchFieldsMap(matchFields map[string]string) map[string]string {
	if len(matchFields) == 0 {
		return nil
	}
	clone := make(map[string]string, len(matchFields))
	for key, value := range matchFields {
		if value == "" {
			continue
		}
		clone[key] = value
	}
	if len(clone) == 0 {
		return nil
	}
	return clone
}

func selectorMatchFieldsFromAny(matchFields map[string]any) map[string]string {
	if len(matchFields) == 0 {
		return nil
	}
	converted := make(map[string]string, len(matchFields))
	for key, value := range matchFields {
		str, ok := value.(string)
		if !ok || str == "" {
			continue
		}
		converted[key] = str
	}
	if len(converted) == 0 {
		return nil
	}
	return converted
}

func stringFromField(fields map[string]any, key string) string {
	if len(fields) == 0 {
		return ""
	}
	if value, ok := fields[key].(string); ok {
		return value
	}
	return ""
}

func stringSliceFromField(fields map[string]any, key string) []string {
	if len(fields) == 0 {
		return nil
	}
	value, ok := fields[key]
	if !ok {
		return nil
	}
	items, ok := util.StringSliceFromAny(value)
	if !ok {
		return nil
	}
	clone := make([]string, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item) == "" {
			continue
		}
		clone = append(clone, item)
	}
	if len(clone) == 0 {
		return nil
	}
	return clone
}

// IsEmpty returns true if plan has no changes
func (p *Plan) IsEmpty() bool {
	return len(p.Changes) == 0
}

// ContainsDeletes returns true if plan contains any DELETE operations
func (p *Plan) ContainsDeletes() bool {
	for _, change := range p.Changes {
		if change.Action == ActionDelete {
			return true
		}
	}
	return false
}
