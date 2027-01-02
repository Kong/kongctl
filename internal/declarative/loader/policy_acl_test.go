package loader

import (
	"strings"
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/require"
)

func TestPolicyACLAnchorReferences(t *testing.T) {
	const input = `
_defaults:
  kongctl: {namespace: operations}
identity:
  directories:
    - ref: people
      _external: {id: 4078f559-063b-4f10-9098-9e6553b21d9b}
      groups:
        - ref: reviewers
          name: Reviewers
          type: group
      principals:
        - ref: robot
          type: agent
    - ref: other
      name: other-directory
policies:
  acls:
    - ref: rule
      display_name: Policy
      type: definition
      anchor:
        type: group
        id: !ref reviewers#id
        directory_id: !ref people#id
      effect: deny
      resources:
        - type: Model
          model_id: chat-*
`
	rs, err := New().LoadFile(writeLoaderTestFile(t, input))
	require.NoError(t, err)
	require.Len(t, rs.Policies.ACLs, 1)
	rule := rs.Policies.ACLs[0]
	require.Equal(t, "operations", resources.GetNamespace(rule.Kongctl))
	require.ElementsMatch(t, []resources.ResourceRef{
		{Kind: resources.ResourceTypeIdentityDirectory, Ref: "people"},
		{Kind: resources.ResourceTypeIdentityGroup, Ref: "reviewers"},
	}, rule.GetDependencies())
	for _, tc := range []struct{ old, replacement string }{
		{"!ref people#id", "!ref other#id"},
		{"!ref reviewers#id", "!ref people#id"},
		{"!ref people#id", "!ref reviewers#id"},
		{"!ref reviewers#id", "!ref reviewers#name"},
		{"!ref reviewers#id", "!ref absent#id"},
		{"!ref reviewers#id", "null"},
		{"!ref reviewers#id", "!ref robot#id"},
		{"type: group\n        id: !ref reviewers#id", "type: user\n        id: !ref robot#id"},
	} {
		invalid := strings.Replace(input, tc.old, tc.replacement, 1)
		_, err := New().LoadFile(writeLoaderTestFile(t, invalid))
		require.Error(t, err, tc)
	}
}

func TestPolicyACLSyncPresenceAndNamespace(t *testing.T) {
	for _, tc := range []struct {
		doc      string
		expected []string
	}{
		{"policies: {}", nil},
		{"policies: {acls: []}", []string{"first"}},
		{`policies:
  acls:
    - ref: rule
      kongctl: {namespace: other}
      display_name: Example
      type: raw
      cedar_policy: example
      resources: null`, []string{"other"}},
	} {
		rs, err := New().LoadFile(writeLoaderTestFile(t, "_defaults:\n  kongctl: {namespace: first}\n"+tc.doc))
		require.NoError(t, err)
		require.Equal(t, len(tc.expected) != 0, rs.SyncScope.RootInScope(resources.ResourceTypePolicyACL))
		require.Len(t, rs.SyncScope.PolicyACLNamespaces, len(tc.expected))
		for _, ns := range tc.expected {
			require.Contains(t, rs.SyncScope.PolicyACLNamespaces, ns)
		}
	}
}

func TestPolicyACLRejectsInvalidInput(t *testing.T) {
	const prefix = "policies: {acls: [{ref: rule, display_name: Example, "
	const definition = "type: definition, effect: deny, resources: [{type: Model, model_id: m}], "
	for _, fields := range []string{
		"type: raw, cedar_policy: text, managed_by: {tool: user}",
		"type: raw, cedar_policy: text, anchor: {type: group}",
		"type: raw, cedar_policy: text, effect: deny",
		"type: definition, effect: deny, resources: [{type: Model, model_id: m, provider: null}]",
		"type: definition, effect: deny, resources: [{type: McpServer, name: m, tools: null}]",
		definition + "anchor: null",
		definition + "anchor: {type: group, id: null}",
		definition + "anchor: {type: group, display_name: team}",
		definition + "cedar_policy: text",
		definition + "invalid_field: value",
	} {
		_, err := New().LoadFile(writeLoaderTestFile(t, prefix+fields+"}]}"))
		require.Error(t, err, fields)
	}
}

func TestPolicyACLSchemaAndStarter(t *testing.T) {
	for _, path := range []string{"policies", resources.PolicyACLCollection} {
		subject, err := resources.ResolveExplainSubject(path)
		require.NoError(t, err)
		text := resources.RenderExplainText(subject, true)
		require.Contains(t, text, "type=definition")
		require.Contains(t, text, "type=raw")
		require.NotContains(t, text, "policies[]")
		yaml, err := resources.RenderScaffoldYAML(subject)
		require.NoError(t, err)
		require.Contains(t, yaml, "!ref my-group#id")
		rs, err := New().LoadFile(writeLoaderTestFile(t, yaml))
		require.NoError(t, err)
		require.Len(t, rs.Policies.ACLs, 1)
		require.Equal(t, "definition", rs.Policies.ACLs[0].Type)
	}
}
