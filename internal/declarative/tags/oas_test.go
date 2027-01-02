package tags

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOASTagResolver(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "spec.yaml"), []byte(`openapi: 3.1.0
components:
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B: {type: string}
`), 0o600))
	registry := NewResolverRegistry()
	files := NewFileTagResolver(dir, dir)
	registry.Register(files)
	resolver := NewOASTagResolver(files)
	require.Equal(t, TagOAS, resolver.Tag())
	registry.Register(resolver)
	for _, tag := range []string{
		"!oas spec.yaml#components.schemas.A",
		"!oas {path: spec.yaml, extract: components.schemas.A}",
	} {
		result, err := registry.Process([]byte("value: " + tag))
		require.NoError(t, err)
		require.Equal(t, "value:\n  type: string\n", string(result))
	}
	result, err := registry.Process([]byte("value: !file spec.yaml#components.schemas.A"))
	require.NoError(t, err)
	require.Contains(t, string(result), "$ref:")
	for _, tag := range []string{
		"!oas spec.yaml", "!oas {extract: components.schemas.A}",
		"!oas {path: spec.yaml, extract: components.schemas.A, dereference: true}",
		"!oas [spec.yaml]", "!oas /spec.yaml#components.schemas.A",
		"!oas {path: !env SPEC, extract: components.schemas.A}",
	} {
		_, err := registry.Process([]byte("value: " + tag))
		require.Error(t, err, tag)
	}
}

func TestOASFileBoundaries(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	require.NoError(t, os.Mkdir(root, 0o700))
	outside := filepath.Join(parent, "outside.yaml")
	require.NoError(t, os.WriteFile(outside, []byte("type: string"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "escape.yaml")))
	require.NoError(
		t,
		os.WriteFile(filepath.Join(root, "large.yaml"), []byte(strings.Repeat("x", MaxFileSize+1)), 0o600),
	)
	for _, tt := range []struct{ ref, want string }{
		{"../outside.yaml", "outside base dir"},
		{"escape.yaml", "outside base dir"},
		{"large.yaml", "limit"},
		{".", "regular file"},
	} {
		t.Run(tt.ref, func(t *testing.T) {
			content := "openapi: 3.1.0\ncomponents: {schemas: {A: {$ref: '" + tt.ref + "'}}}"
			require.NoError(t, os.WriteFile(filepath.Join(root, "spec.yaml"), []byte(content), 0o600))
			registry := NewResolverRegistry()
			registry.Register(NewOASTagResolver(NewFileTagResolver(root, root)))
			_, err := registry.Process([]byte("value: !oas spec.yaml#components.schemas.A"))
			require.ErrorContains(t, err, tt.want)
		})
	}
}
