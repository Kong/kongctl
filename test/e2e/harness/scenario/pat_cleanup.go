//go:build e2e

package scenario

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kong/kongctl/internal/util"
	"github.com/kong/kongctl/test/e2e/harness"
)

// Reserve names before commands run so even token/env output and failed creates
// with unknown outcomes can be cleaned up without touching other runs' tokens.
func registerPersonalAccessTokenCleanup(t *testing.T, cli *harness.CLI, variables []string, vars map[string]any) error {
	t.Helper()
	seen := make(map[string]bool, len(variables))
	for _, variable := range variables {
		if strings.TrimSpace(variable) == "" || seen[variable] || vars[variable] != nil {
			return fmt.Errorf("invalid or already defined PAT name variable %q", variable)
		}
		seen[variable] = true
	}
	if len(variables) == 0 {
		return nil
	}
	names := make(map[string]bool, len(variables))
	for _, variable := range variables {
		name := "kongctl-e2e-pat-" + uuid.NewString()
		vars[variable] = name
		names[name] = true
	}
	t.Cleanup(func() {
		cli.ObserveHTTP = nil
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var err error
		for attempt := range 3 {
			err = cleanupPersonalAccessTokens(ctx, cli, names)
			if err == nil || ctx.Err() != nil {
				break
			}
			if attempt < 2 {
				select {
				case <-ctx.Done():
				case <-time.After(time.Second << attempt):
				}
			}
		}
		if err != nil {
			t.Errorf("cleanup scenario PATs: %v", err)
		}
	})
	return nil
}

func cleanupPersonalAccessTokens(ctx context.Context, cli *harness.CLI, names map[string]bool) error {
	var tokens []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	cli.OverrideNextOutput("json")
	if _, err := cli.RunJSON(ctx, &tokens, "get", "pat"); err != nil {
		return fmt.Errorf("list PATs for cleanup: %w", err)
	}
	if tokens == nil {
		return fmt.Errorf("missing PAT inventory before cleanup")
	}
	selected := make(map[string]string, len(names))
	for _, token := range tokens {
		if !names[token.Name] {
			continue
		}
		if !util.IsValidUUID(token.ID) || selected[token.Name] != "" {
			return fmt.Errorf("invalid or ambiguous PAT fixture %q", token.Name)
		}
		selected[token.Name] = token.ID
	}
	for _, id := range selected {
		cli.OverrideNextOutput("json")
		if _, err := cli.Run(ctx, "delete", "pat", id, "--auto-approve"); err != nil {
			return fmt.Errorf("delete scenario PAT %s: %w", id, err)
		}
	}
	return nil
}
