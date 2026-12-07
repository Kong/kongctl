package common

import (
	"testing"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceFlagErrorsDoNotSelectDefault(t *testing.T) {
	for _, mode := range []string{"missing", "wrong-type", "empty", "whitespace", "default", "finance"} {
		t.Run(mode, func(t *testing.T) {
			command := &cobra.Command{Use: "read"}
			switch mode {
			case "missing":
			case "wrong-type":
				command.Flags().Bool(WorkspaceFlagName, false, "")
			default:
				AddWorkspaceFlag(command)
				if mode != "default" {
					value := map[string]string{"empty": "", "whitespace": " finance ", "finance": "finance"}[mode]
					require.NoError(t, command.Flags().Set(WorkspaceFlagName, value))
				}
			}
			value, err := Workspace(&cmd.CommandHelper{Cmd: command})
			if mode == "default" || mode == "finance" {
				require.NoError(t, err)
				require.Equal(t, mode, value)
			} else {
				require.Error(t, err)
				require.Empty(t, value)
			}
		})
	}
}
