package common

import (
	"fmt"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/util"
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
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}
	f := c.Flags().Lookup(ControlPlaneIDFlagName)
	err = cfg.BindFlag(ControlPlaneIDConfigPath, f)
	if err != nil {
		return err
	}
	f = c.Flags().Lookup(ControlPlaneNameFlagName)
	err = cfg.BindFlag(ControlPlaneNameConfigPath, f)
	if err != nil {
		return err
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

// Workspace returns the registered command scope, including its default.
func Workspace(helper cmd.Helper) (string, error) {
	value, err := helper.GetCmd().Flags().GetString(WorkspaceFlagName)
	if err != nil {
		return "", fmt.Errorf("read workspace flag: %w", err)
	}
	if value == "" {
		return "", fmt.Errorf("workspace must be non-empty")
	}
	if err := util.ValidateWorkspaceName(value); err != nil {
		return "", err
	}
	return value, nil
}

func ValidateWorkspace(helper cmd.Helper) error {
	_, err := Workspace(helper)
	return err
}
