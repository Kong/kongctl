package resources

import "github.com/kong/kongctl/internal/declarative/fieldcontracts"

func portalExplainNode(_ ExplainBuildContext) (*ExplainNode, error) {
	node, err := autoExplainConcreteNode[PortalResource](defaultExplainHints(ResourceTypePortal))
	if err != nil {
		return nil, err
	}
	ai := node.propIndex["ai"].Node
	features := ai.propIndex["features"].Node
	features.rejectLoadField("mcp_server", fieldcontracts.PortalMCPUnsupported)
	explainRemoveField(features, "mcp_server")
	ai.Nullable = false
	ai.propIndex["enabled"].Node.Nullable = false
	ai.propIndex["enabled"].Required = true
	ai.propIndex["features"].Required = true
	features.propIndex["ai_search"].Required = true
	features.propIndex["ai_search"].Node.propIndex["enabled"].Required = true
	features.propIndex["ai_search"].Node.propIndex["enabled"].Node.Nullable = false
	return node, nil
}
