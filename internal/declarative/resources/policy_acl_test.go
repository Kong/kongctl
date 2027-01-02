package resources

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPolicyACLDefinitions(t *testing.T) {
	const id = "0adbdbf6-ccaa-4ff6-a124-103bba61d52b"
	const directory = "2bbf98b0-8a0b-420b-bfc4-949adb8dbd93"
	model := PolicyACLTarget{Type: "Model", ModelID: new("meta-llama/llama-*"), Provider: new("provider")}
	config := PolicyACLConfig{
		Type: "definition", DisplayName: "Limit models", Effect: new("allow"),
		Resources: []PolicyACLTarget{model, {Type: "Model", ModelID: new("*")}},
		Labels:    map[string]string{"env": "e2e-test"},
	}
	require.NoError(t, config.Validate())
	for _, kind := range []string{"group", "user", "agent", "project", "principal"} {
		config.Anchor = &PolicyACLAnchor{Type: kind}
		require.NoError(t, config.Validate())
		config.Anchor.ID = new(id)
		require.ErrorContains(t, config.Validate(), "together")
		config.Anchor.DirectoryID = new(directory)
		require.NoError(t, config.Validate())
	}
	config.Anchor = nil
	server := PolicyACLTarget{Type: "McpServer", Name: new("tool-server"), Tools: []string{"list-*", `\*literal`}}
	config.Resources = []PolicyACLTarget{server}
	require.NoError(t, config.Validate())
	config.Resources = append(config.Resources, model)
	require.ErrorContains(t, config.Validate(), "same type")
	config.Resources = []PolicyACLTarget{model}
	config.Effect = new("permit")
	require.ErrorContains(t, config.Validate(), "effect")
	config.Effect = new("deny")
	config.Labels = map[string]string{"kongctl-ref": "manual"}
	require.ErrorContains(t, config.Validate(), "label")
	config.Labels = map[string]string{"env": "bad value"}
	require.ErrorContains(t, config.Validate(), "label")
	config.Labels = nil
	config.CedarPolicy = new("inline")
	require.ErrorContains(t, config.Validate(), "cedar_policy")
}

func TestPolicyACLInvalidTargets(t *testing.T) {
	for _, target := range []PolicyACLTarget{
		{Type: "Model"},
		{Type: "Model", ModelID: new("*suffix")},
		{Type: "Model", ModelID: new("model"), Provider: new("*")},
		{Type: "Model", ModelID: new("model"), Name: new("server")},
		{Type: "Model", ModelID: new(strings.Repeat("a", 256))},
		{Type: "McpServer", Name: new("partial-*")},
		{Type: "McpServer", Name: new("*"), ModelID: new("model")},
		{Type: "McpServer", Name: new("*"), Tools: []string{}},
		{Type: "McpServer", Name: new("*"), Tools: []string{"*"}},
		{Type: "McpServer", Name: new("*"), Tools: make([]string, 65)},
		{Type: "unknown"},
	} {
		require.Error(t, target.validate(), target)
	}
}

func TestPolicyACLRawCedar(t *testing.T) {
	body := "forbid(principal, action, resource);\n"
	config := PolicyACLConfig{DisplayName: "Deny", Type: "raw", CedarPolicy: &body}
	require.NoError(t, config.Validate())
	payload, err := config.PayloadMap()
	require.NoError(t, err)
	require.Equal(t, body, payload["cedar_policy"])
	config.Anchor = &PolicyACLAnchor{Type: "user"}
	require.Error(t, config.Validate())
	config.Anchor = nil
	config.Resources = []PolicyACLTarget{}
	require.Error(t, config.Validate())
	config.Resources = nil
	config.CedarPolicy = new("  ")
	require.Error(t, config.Validate())
}
