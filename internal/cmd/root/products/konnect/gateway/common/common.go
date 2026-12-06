package common

import (
	"fmt"
	"strings"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/spf13/cobra"
)

const (
	WorkspaceFlagName          = "workspace"
	ControlPlaneNameFlagName   = "control-plane-name"
	ControlPlaneIDFlagName     = "control-plane-id"
	ControlPlaneNameConfigPath = "konnect.gateway.control-plane.name"
	ControlPlaneIDConfigPath   = "konnect.gateway.control-plane.id"
)

func BindControlPlaneFlags(c *cobra.Command, args []string) error {
	helper := cmd.BuildHelper(c, args)
	cfg, e := helper.GetConfig()
	if e != nil {
		return e
	}
	f := c.Flags().Lookup(ControlPlaneIDFlagName)
	e = cfg.BindFlag(ControlPlaneIDConfigPath, f)
	if e != nil {
		return e
	}
	f = c.Flags().Lookup(ControlPlaneNameFlagName)
	e = cfg.BindFlag(ControlPlaneNameConfigPath, f)
	if e != nil {
		return e
	}
	return nil
}

func AddControlPlaneFlags(c *cobra.Command) {
	// ---- CP Identifiers, mutually exclusive
	c.Flags().String(ControlPlaneIDFlagName, "",
		fmt.Sprintf(`The ID of the control plane to use for a gateway control-plane child command.
- Config path: [ %s ]`, ControlPlaneIDConfigPath))

	c.Flags().String(ControlPlaneNameFlagName, "",
		fmt.Sprintf(`The name of the control plane to use for a gateway control-plane child command.
- Config path: [ %s ]`, ControlPlaneNameConfigPath))
	c.MarkFlagsMutuallyExclusive(ControlPlaneIDFlagName, ControlPlaneNameFlagName)
}

// AddWorkspaceFlag selects scope explicitly without a profile-wide default.
func AddWorkspaceFlag(c *cobra.Command) {
	c.Flags().String(WorkspaceFlagName, "default", "Gateway workspace name to read.")
}

// Workspace returns explicit command scope, or the legacy default.
func Workspace(helper cmd.Helper) string {
	value, err := helper.GetCmd().Flags().GetString(WorkspaceFlagName)
	if err != nil {
		return "default"
	}
	return value
}

func ValidateWorkspace(helper cmd.Helper) error {
	value := Workspace(helper)
	if value == "" || value != strings.TrimSpace(value) {
		return fmt.Errorf("workspace must be non-empty without leading or trailing whitespace")
	}
	return nil
}
