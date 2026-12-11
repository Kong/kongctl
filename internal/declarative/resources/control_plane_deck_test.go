package resources

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestControlPlaneValidateDeckConfig(t *testing.T) {
	cp := ControlPlaneResource{
		Name: "cp",
		Ref:  "cp",
		Deck: &DeckConfig{Files: []string{"gateway-service.yaml"}},
	}

	require.NoError(t, cp.Validate())
}
