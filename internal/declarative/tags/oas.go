package tags

import (
	"fmt"
	"strings"

	"github.com/kong/kongctl/internal/declarative/oas"
	"gopkg.in/yaml.v3" //nolint:gomodguard_v2 // yaml.v3 required for custom tag processing
)

// OASTagResolver extracts OpenAPI values with semantic references expanded.
type OASTagResolver struct {
	files     *FileTagResolver
	extractor *oas.Extractor
}

// NewOASTagResolver shares the local file policy of the generic file resolver.
func NewOASTagResolver(files *FileTagResolver) *OASTagResolver {
	return &OASTagResolver{files: files, extractor: oas.NewExtractor(func(path string) ([]byte, error) {
		if err := files.validateResolvedPath(path, path); err != nil {
			return nil, err
		}
		return readLocalFile(path)
	})}
}

// Tag returns the YAML tag handled by this resolver.
func (*OASTagResolver) Tag() string { return TagOAS }

// Resolve loads a selected OpenAPI fragment. Generic !file behavior is unchanged.
func (r *OASTagResolver) Resolve(node *yaml.Node) (any, error) {
	var ref FileRef
	switch node.Kind {
	case yaml.ScalarNode:
		ref.Path, ref.Extract, _ = strings.Cut(node.Value, "#")
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			if key := node.Content[i].Value; key != "path" && key != "extract" {
				return nil, fmt.Errorf("unknown !oas field %q", key)
			}
		}
		if err := node.Decode(&ref); err != nil {
			return nil, fmt.Errorf("invalid !oas mapping: %w", err)
		}
	case yaml.DocumentNode, yaml.SequenceNode, yaml.AliasNode:
		return nil, fmt.Errorf("!oas requires a string or mapping")
	default:
		return nil, fmt.Errorf("!oas requires a string or mapping")
	}
	if ref.Path == "" {
		return nil, fmt.Errorf("!oas requires a path")
	}
	if err := r.files.validatePath(ref.Path); err != nil {
		return nil, err
	}
	return r.extractor.Extract(r.files.resolvePath(ref.Path), ref.Extract)
}
