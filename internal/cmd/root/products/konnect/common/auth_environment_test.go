package common

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestApplyAuthDefaultsKeepsEffectiveBaseURL(t *testing.T) {
	for _, baseURL := range []string{
		TechBaseURLDefault, TechGlobalBaseURL, "https://eu.api.konghq.tech",
	} {
		t.Run(baseURL, func(t *testing.T) {
			cfg, values := newTestConfig(map[string]string{
				BaseURLConfigPath: baseURL,
				RegionConfigPath:  "au",
			})
			command := &cobra.Command{}
			require.NoError(t, ApplyEnvironmentDefaults(command, cfg))
			require.Equal(t, baseURL, values[BaseURLConfigPath], "inference must not rewrite the API URL")
			require.Equal(t, TechGlobalBaseURL, values[AuthBaseURLConfigPath])
			require.Equal(t, TechMachineClientID, values[MachineClientIDConfigPath])
			identity, err := ResolveIdentityBaseURL(command, cfg)
			require.NoError(t, err)
			require.Equal(t, TechIdentityBaseURLDefault, identity)
		})
	}
}
