//go:build e2e

package scenario

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const patCleanupFixture = `#!/usr/bin/env python3
import json, os, pathlib, sys
p=pathlib.Path(os.environ['CLEANUP_STATE'])
args=sys.argv[1:]
fault=os.environ.get('PAT_FAULT','')
if args[0]=='fail': sys.exit(1)
tokens=json.loads((p/'tokens.json').read_text())
if args[:2]==['get','pat']:
    if fault=='read-error': sys.exit(1)
    if fault=='null': tokens=None
    if fault=='duplicate': tokens=tokens+tokens
    if fault=='missing-id': tokens=[dict(t,id='') for t in tokens]
    print(json.dumps(tokens))
elif args[:2]==['delete','pat']:
    if fault=='delete-once' and not (p/'retried').exists():
        (p/'retried').touch()
        sys.exit(1)
    ident=args[2]
    with (p/'deleted').open('a') as f: f.write(ident+'\n')
    (p/'tokens.json').write_text(json.dumps([t for t in tokens if t['id']!=ident]))
    print('{}')
else: raise RuntimeError('unexpected command')
`

func TestPATCleanupAfterFailedScenario(t *testing.T) {
	cli, dir := cleanupFixtureCLI(t)
	//nolint:gosec // Executable local CLI fixture.
	require.NoError(t, os.WriteFile(cli.BinPath, []byte(patCleanupFixture), 0o700))
	cli.WithEnv(map[string]string{"PAT_FAULT": "delete-once"})
	variables := []string{"pat", "token_format", "env_format"}
	generated := map[string]bool{}
	for attempt := range 2 {
		t.Run(fmt.Sprint(attempt), func(t *testing.T) {
			vars := map[string]any{}
			require.NoError(t, registerPersonalAccessTokenCleanup(t, cli, variables, vars))
			tokens := []map[string]string{
				{"id": uuid.NewString(), "name": "e2e-pat"},
				{"id": uuid.NewString(), "name": "kongctl-e2e-pat-" + uuid.NewString()},
			}
			for _, variable := range variables {
				name := vars[variable].(string)
				require.True(t, strings.HasPrefix(name, "kongctl-e2e-pat-"))
				require.NotContains(t, generated, name, "attempts must not share names")
				generated[name] = true
				tokens = append(tokens, map[string]string{"id": uuid.NewString(), "name": name})
			}
			data, err := json.Marshal(tokens)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "tokens.json"), data, 0o600))
			s := Scenario{Vars: vars, Steps: []Step{{
				Name: "failure", SkipInputs: true,
				Commands: []Command{{Name: "fail", Run: []string{"fail"}}},
			}}}
			diagnostics := newScenarioDiagnostics(filepath.Join(dir, "diagnostics.json"), "pat-cleanup")
			require.Error(t, executeScenario(t, "pat-cleanup", s, cli, diagnostics))
		})
		data, err := os.ReadFile(filepath.Join(dir, "tokens.json"))
		require.NoError(t, err)
		var remaining []map[string]string
		require.NoError(t, json.Unmarshal(data, &remaining))
		require.Len(t, remaining, 2)
		require.Equal(t, "e2e-pat", remaining[0]["name"], "pre-existing PATs must survive")
	}
	deleted, err := os.ReadFile(filepath.Join(dir, "deleted"))
	require.NoError(t, err)
	require.Len(t, strings.Fields(string(deleted)), 6)
}

func TestPATCleanupRejectsIncompleteInventory(t *testing.T) {
	for _, fault := range []string{"read-error", "null", "duplicate", "missing-id"} {
		t.Run(fault, func(t *testing.T) {
			cli, dir := cleanupFixtureCLI(t)
			//nolint:gosec // Executable local CLI fixture.
			require.NoError(t, os.WriteFile(cli.BinPath, []byte(patCleanupFixture), 0o700))
			cli.WithEnv(map[string]string{"PAT_FAULT": fault})
			require.NoError(t, os.WriteFile(filepath.Join(dir, "tokens.json"),
				[]byte(`[{"id":"c0b37b67-06c8-49fb-b51b-2c8f49b20fb1","name":"owned"}]`), 0o600))
			require.Error(t, cleanupPersonalAccessTokens(t.Context(), cli, map[string]bool{"owned": true}))
			require.NoFileExists(t, filepath.Join(dir, "deleted"))
		})
	}
}

func TestPATCleanupAlreadyDeleted(t *testing.T) {
	cli, dir := cleanupFixtureCLI(t)
	//nolint:gosec // Executable local CLI fixture.
	require.NoError(t, os.WriteFile(cli.BinPath, []byte(patCleanupFixture), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tokens.json"), []byte(`[]`), 0o600))
	require.NoError(t, cleanupPersonalAccessTokens(t.Context(), cli, map[string]bool{"owned": true}))
	require.NoFileExists(t, filepath.Join(dir, "deleted"))
}

func TestPATCleanupConfiguration(t *testing.T) {
	for _, variables := range [][]string{{""}, {"pat", "pat"}, {"taken"}} {
		require.Error(t, registerPersonalAccessTokenCleanup(t, nil, variables, map[string]any{"taken": "existing"}))
	}
	require.NoError(t, registerPersonalAccessTokenCleanup(t, nil, nil, nil))
}
