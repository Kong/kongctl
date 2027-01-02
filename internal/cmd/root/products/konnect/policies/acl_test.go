package policies

import (
	"testing"

	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

const testID = "2121ca4c-9f5a-408d-9d05-90a370443868"

func TestPolicyACLReadCommands(t *testing.T) {
	for _, verb := range []verbs.VerbValue{verbs.Get, verbs.List} {
		root := NewDirectCmd(verb)
		for _, name := range []string{"acl", "acls"} {
			command, _, err := root.Find([]string{name})
			require.NoError(t, err)
			require.Equal(t, "acl", command.Name())
			require.NoError(t, command.Args(command, nil))
			if verb == verbs.Get {
				require.NoError(t, command.Args(command, []string{testID}))
			} else {
				require.Error(t, command.Args(command, []string{testID}))
			}
		}
	}
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{[]string{"acl", "my-name"}, "--display-name"},
		{[]string{"acl", testID, "--effect", "deny"}, "list filter"},
		{[]string{"acls", "--effect", "permit"}, "--effect"},
		{[]string{"acls", "--anchor-type", "team"}, "--anchor-type"},
		{[]string{"acls", "--anchor-id", "malformed"}, "--anchor-id"},
		{[]string{"acls", "--display-name", ""}, "must not be empty"},
		{[]string{"acls", "--label", "env"}, "key=value"},
		{[]string{"acls", "--label", "env=dev", "--label", "env=prod"}, "duplicate"},
	} {
		root := NewCmd(verbs.Get, nil, nil)
		root.SilenceUsage, root.SilenceErrors = true, true
		root.SetArgs(tc.args)
		require.ErrorContains(t, root.Execute(), tc.message, tc.args)
	}
}

func TestPolicyACLFilters(t *testing.T) {
	opts := listOptions{
		name: "Duplicate name", effect: "allow", anchorType: "user", anchorID: testID,
		labels: []string{"owner=dev", "tier=one"},
	}
	filter, labels, err := opts.filters()
	require.NoError(t, err)
	require.Equal(t, opts.name, *filter.DisplayName.Eq)
	require.Equal(t, opts.anchorType, *filter.AnchorType.Eq)
	require.Equal(t, testID, *filter.AnchorID.Eq)
	require.Equal(t, opts.effect, *filter.Effect.Eq)
	require.False(t, matchesLabels(map[string]string{"owner": "dev"}, labels))
	require.True(t, matchesLabels(map[string]string{"owner": "dev", "tier": "one", "env": "test"}, labels))
}

func TestPolicyACLSubjectDisplay(t *testing.T) {
	item := state.PolicyACL{ID: testID, Type: "raw"}
	require.Equal(t, "-", display(item).Anchor)
	item.Type, item.Effect = "definition", new("deny")
	require.Equal(t, "organization", display(item).Anchor)
	item.Anchor = &resources.PolicyACLAnchor{Type: "group"}
	require.Equal(t, "group:*", display(item).Anchor)
	item.Anchor.ID = new(testID)
	require.Equal(t, "group:"+testID, display(item).Anchor)
	item.Response = map[string]any{"anchor": map[string]any{"display_name": "Reviewers"}}
	row := display(item)
	require.Equal(t, "group:Reviewers", row.Anchor)
	require.Equal(t, "deny", row.Effect)
}
