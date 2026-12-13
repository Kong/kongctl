package planner

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/tags"
)

// DependencyResolver calculates execution order for plan changes
type DependencyResolver struct{}

// NewDependencyResolver creates a new resolver
func NewDependencyResolver() *DependencyResolver {
	return &DependencyResolver{}
}

// ResolveDependencies builds dependency graph and calculates execution order
func (d *DependencyResolver) ResolveDependencies(changes []PlannedChange) ([]string, error) {
	graph := d.buildGraph(changes, false)
	if len(changes) == 0 {
		return []string{}, nil
	}
	order, _, err := graph.order(changes, slices.Sort)
	return order, err
}

// DependencyResolutionResult holds the results of a full dependency resolution run.
type DependencyResolutionResult struct {
	// ExecutionOrder is a flat topological ordering of all change IDs (same semantics as ResolveDependencies).
	ExecutionOrder []string
	// ExecutionGroups groups change IDs by Kahn level; changes within a group are safe
	// to execute concurrently. Groups must be executed sequentially in order.
	ExecutionGroups [][]string
	// FullDepsMap maps each change ID to the complete set of direct dependency IDs,
	// including both explicit DependsOn entries and all implicit edges discovered during
	// graph construction. The planner uses this to persist implicit edges back to
	// PlannedChange.DependsOn so the plan is the single source of truth for ordering.
	FullDepsMap map[string][]string
}

// ResolveDependenciesWithGroups builds the dependency graph, computes a flat
// topological execution order, and additionally computes Kahn-level concurrency
// groups. Changes within the same group are guaranteed to have no dependencies
// on each other and are safe to execute concurrently.
func (d *DependencyResolver) ResolveDependenciesWithGroups(
	changes []PlannedChange,
) (*DependencyResolutionResult, error) {
	graph := d.buildGraph(changes, true)
	if err := graph.serializeAIGatewayChildren(changes); err != nil {
		return nil, err
	}
	order, groups, err := graph.order(changes, slices.Sort)
	if err != nil {
		return nil, err
	}

	fullDeps := make(map[string][]string, len(graph.dependencies))
	for id, deps := range graph.dependencies {
		fullDeps[id] = slices.Sorted(maps.Keys(deps))
	}
	return &DependencyResolutionResult{
		ExecutionOrder:  order,
		ExecutionGroups: groups,
		FullDepsMap:     fullDeps,
	}, nil
}

type dependencyGraph struct {
	dependencies map[string]map[string]bool
	dependents   map[string][]string
}

func (g dependencyGraph) addEdge(id, dep string) {
	if g.dependencies[id] == nil {
		g.dependencies[id] = make(map[string]bool)
	}
	if !g.dependencies[id][dep] {
		g.dependencies[id][dep] = true
		g.dependents[dep] = append(g.dependents[dep], id)
	}
}

func (d *DependencyResolver) buildGraph(changes []PlannedChange, ignoreEmpty bool) dependencyGraph {
	graph := dependencyGraph{
		dependencies: make(map[string]map[string]bool, len(changes)),
		dependents:   make(map[string][]string, len(changes)),
	}
	creates := indexCreates(changes)
	for i := range changes {
		change := &changes[i]
		add := func(dep string) {
			if dep != "" || !ignoreEmpty {
				graph.addEdge(change.ID, dep)
			}
		}
		for _, dep := range change.DependsOn {
			add(dep)
		}
		creates.visitReferences(change, add)
		if parent := change.Parent; parent != nil && unresolvedReferenceID(parent.ID) {
			key := parentKey{d.getParentType(change.ResourceType), parent.Ref}
			if dep := creates.byParent[key]; dep != "" {
				add(dep)
			}
		}
	}
	return graph
}

// Serialize siblings in dependency order. Using raw plan order can reverse
// deletion dependencies and introduce cycles.
func (g dependencyGraph) serializeAIGatewayChildren(changes []PlannedChange) error {
	parents := make(map[string]string)
	previous := make(map[string]string)
	shared := false
	for i := range changes {
		change := &changes[i]
		key := aiGatewayChildSerializationParentKey(change)
		if key == "" {
			continue
		}
		parents[change.ID] = key
		if _, seen := previous[key]; seen {
			shared = true
		}
		previous[key] = change.ID
	}
	if !shared {
		return nil
	}

	// Preserve plan order among changes at the same topological level.
	positions := make(map[string]int, len(changes))
	for i := range changes {
		positions[changes[i].ID] = i
	}
	order, _, err := g.order(changes, func(level []string) {
		slices.SortFunc(level, func(a, b string) int {
			return cmp.Compare(positions[a], positions[b])
		})
	})
	if err != nil {
		return err
	}
	clear(previous)
	for _, id := range order {
		if key := parents[id]; key != "" {
			if dep := previous[key]; dep != "" {
				g.addEdge(id, dep)
			}
			previous[key] = id
		}
	}
	return nil
}

// Kahn's algorithm processes one level at a time. Only changes in the plan
// can become ready, so a missing dependency still causes an error.
func (g dependencyGraph) order(
	changes []PlannedChange, sortLevel func([]string),
) ([]string, [][]string, error) {
	inDegree := make(map[string]int, len(changes))
	for i := range changes {
		id := changes[i].ID
		inDegree[id] = len(g.dependencies[id])
	}
	var level []string
	for id, degree := range inDegree {
		if degree == 0 {
			level = append(level, id)
		}
	}
	var order []string
	if len(changes) > 0 {
		order = make([]string, 0, len(changes))
	}
	var groups [][]string
	for len(level) > 0 {
		sortLevel(level)
		groups = append(groups, level)
		order = append(order, level...)
		var next []string
		for _, id := range level {
			for _, dependent := range g.dependents[id] {
				inDegree[dependent]--
				if inDegree[dependent] == 0 {
					next = append(next, dependent)
				}
			}
		}
		level = next
	}
	if len(order) != len(changes) {
		return nil, nil, fmt.Errorf("circular dependency detected in plan: %s", g.cycleDetails(changes, inDegree))
	}
	return order, groups, nil
}

func aiGatewayChildSerializationParentKey(change *PlannedChange) string {
	switch change.ResourceType {
	case ResourceTypeAIGatewayProvider,
		ResourceTypeAIGatewayAuthStrategy,
		ResourceTypeAIGatewayCustomPolicy,
		ResourceTypeAIGatewayPolicy,
		ResourceTypeAIGatewayAgent,
		ResourceTypeAIGatewayConsumer,
		ResourceTypeAIGatewayConsumerCredential,
		ResourceTypeAIGatewayConsumerGroup,
		ResourceTypeAIGatewayModel,
		ResourceTypeAIGatewayMCPServer,
		ResourceTypeAIGatewayConfigStore,
		ResourceTypeAIGatewayConfigStoreSecret,
		ResourceTypeAIGatewayVault,
		ResourceTypeAIGatewayDatastore,
		ResourceTypeAIGatewayDataPlaneCertificate:
	default:
		return ""
	}

	if change.ResourceType == ResourceTypeAIGatewayConsumerCredential {
		if key := aiGatewayChildSerializationReferenceKey(change); key != "" {
			return key
		}
	}

	if change.Parent != nil {
		if change.Parent.Ref != "" {
			return "ref:" + change.Parent.Ref
		}
		if !unresolvedReferenceID(change.Parent.ID) {
			return "id:" + change.Parent.ID
		}
	}

	return aiGatewayChildSerializationReferenceKey(change)
}

func aiGatewayChildSerializationReferenceKey(change *PlannedChange) string {
	refInfo, ok := change.References[FieldAIGatewayID]
	if !ok {
		return ""
	}
	if refInfo.Ref != "" {
		return "ref:" + refInfo.Ref
	}
	if !unresolvedReferenceID(refInfo.ID) {
		return "id:" + refInfo.ID
	}
	return ""
}

type parentKey struct {
	resourceType string
	ref          string
}

type createIndex struct {
	byRef    map[string]string
	byParent map[parentKey]string
}

func indexCreates(changes []PlannedChange) createIndex {
	index := createIndex{
		byRef:    make(map[string]string),
		byParent: make(map[parentKey]string),
	}
	// Reverse traversal keeps the first CREATE for each lookup, as a forward
	// scan would. Only parent lookups also match the resource type.
	for i := len(changes) - 1; i >= 0; i-- {
		change := &changes[i]
		if change.Action == ActionCreate {
			index.byRef[change.ResourceRef] = change.ID
			index.byParent[parentKey{change.ResourceType, change.ResourceRef}] = change.ID
		}
	}
	return index
}

func (index createIndex) visitReferences(change *PlannedChange, add func(string)) {
	addRef := func(ref string) {
		if id, ok := index.byRef[ref]; ok {
			add(id)
		}
	}
	for _, info := range change.References {
		if info.IsArray {
			for _, value := range info.Refs {
				if ref, _, ok := tags.ParseRefPlaceholder(value); ok {
					addRef(ref)
				}
			}
		} else if ref, _, ok := tags.ParseRefPlaceholder(info.Ref); ok {
			addRef(ref)
		} else if !tags.IsRefPlaceholder(info.Ref) && unresolvedReferenceID(info.ID) {
			addRef(info.Ref)
		}
	}
}

func (d *DependencyResolver) findImplicitDependencies(change PlannedChange, allChanges []PlannedChange) []string {
	var deps []string
	indexCreates(allChanges).visitReferences(&change, func(id string) {
		deps = append(deps, id)
	})
	return deps
}

func unresolvedReferenceID(id string) bool {
	trimmed := strings.TrimSpace(id)
	return trimmed == "" || trimmed == resources.UnknownReferenceID
}

// getParentType determines parent resource type from child type
func (d *DependencyResolver) getParentType(childType string) string {
	switch childType {
	case ResourceTypeIdentityVaultProviderCredential:
		return ResourceTypeIdentityVaultProvider
	case ResourceTypeIdentityGroupMembership, ResourceTypeIdentityGroupAPIKey:
		return ResourceTypeIdentityGroup
	case ResourceTypeIdentityPrincipalIdentity, ResourceTypeIdentityBasicAuth, ResourceTypeIdentityPrincipalAPIKey:
		return ResourceTypeIdentityPrincipal
	case ResourceTypeIdentityPrincipal,
		ResourceTypeIdentityGroup,
		ResourceTypeIdentityVaultKey,
		ResourceTypeIdentityVaultProvider,
		ResourceTypeIdentityTrustedIDP:
		return ResourceTypeIdentityDirectory
	case ResourceTypeIdentityAuthServerClient:
		return ResourceTypeIdentityAuthServer
	case ResourceTypeAPIVersion, ResourceTypeAPIPublication, ResourceTypeAPIImplementation, ResourceTypeAPIDocument:
		return ResourceTypeAPI
	case ResourceTypePortalPage:
		return ResourceTypePortal
	case ResourceTypeAIGatewayProvider,
		ResourceTypeAIGatewayAuthStrategy,
		ResourceTypeAIGatewayCustomPolicy,
		ResourceTypeAIGatewayPolicy,
		ResourceTypeAIGatewayAgent,
		ResourceTypeAIGatewayConsumer,
		ResourceTypeAIGatewayConsumerGroup,
		ResourceTypeAIGatewayModel,
		ResourceTypeAIGatewayMCPServer,
		ResourceTypeAIGatewayConfigStore,
		ResourceTypeAIGatewayVault,
		ResourceTypeAIGatewayDatastore,
		ResourceTypeAIGatewayDataPlaneCertificate:
		return ResourceTypeAIGateway
	case ResourceTypeAIGatewayConsumerCredential:
		return ResourceTypeAIGatewayConsumer
	case ResourceTypeAIGatewayConfigStoreSecret:
		return ResourceTypeAIGatewayConfigStore
	default:
		return ""
	}
}

// contains checks if string is in slice
func contains(slice []string, item string) bool {
	return slices.Contains(slice, item)
}

func (g dependencyGraph) cycleDetails(changes []PlannedChange, inDegree map[string]int) string {
	changeDetails := make(map[string]string, len(changes))
	var cycleNodes []string
	for i := range changes {
		change := &changes[i]
		changeDetails[change.ID] = fmt.Sprintf("%s:%s:%s", change.Action, change.ResourceType, change.ResourceRef)
		if inDegree[change.ID] > 0 {
			cycleNodes = append(cycleNodes, change.ID)
		}
	}

	if len(cycleNodes) == 0 {
		return "unable to determine cycle participants"
	}

	// Build detailed message
	var details strings.Builder
	fmt.Fprintf(&details, "The following resources form a circular dependency (%d resources):\n", len(cycleNodes))
	for _, node := range cycleNodes {
		resourceInfo := changeDetails[node]

		// Find what this node is waiting for (incoming edges)
		var waitingFor []string
		for _, dep := range slices.Sorted(maps.Keys(g.dependencies[node])) {
			if depInfo, ok := changeDetails[dep]; ok {
				waitingFor = append(waitingFor, fmt.Sprintf("%s (%s)", dep, depInfo))
			} else {
				waitingFor = append(waitingFor, dep)
			}
		}

		fmt.Fprintf(&details, "  - %s (%s) is waiting for: %v\n", node, resourceInfo, waitingFor)
	}

	// Try to find a specific cycle path using DFS
	cyclePath := g.findCyclePath(cycleNodes[0], make(map[string]bool), nil)
	if len(cyclePath) > 0 {
		var pathDetails []string
		for _, node := range cyclePath {
			if info, ok := changeDetails[node]; ok {
				pathDetails = append(pathDetails, fmt.Sprintf("%s (%s)", node, info))
			} else {
				pathDetails = append(pathDetails, node)
			}
		}
		fmt.Fprintf(&details, "\nDetected cycle: %s", strings.Join(pathDetails, " → "))
	}

	return details.String()
}

func (g dependencyGraph) findCyclePath(start string, visited map[string]bool, path []string) []string {
	visited[start] = true
	path = append(path, start)
	for _, dep := range g.dependents[start] {
		if visited[dep] {
			if i := slices.Index(path, dep); i >= 0 {
				return append(path[i:], dep)
			}
			continue
		}
		if cycle := g.findCyclePath(dep, visited, path); len(cycle) > 0 {
			return cycle
		}
	}
	return nil
}
