package util

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateWorkspaceName(t *testing.T) {
	for _, value := range []string{"", "default", "finance"} {
		require.NoError(t, ValidateWorkspaceName(value))
	}
	for _, value := range []string{" ", " finance", "finance\t", "\nfinance"} {
		require.ErrorContains(t, ValidateWorkspaceName(value), "leading or trailing whitespace")
	}
}
