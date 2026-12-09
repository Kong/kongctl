package tags

// We need gopkg.in/yaml.v3 for custom YAML tag support which sigs.k8s.io/yaml doesn't provide
//nolint:gomodguard_v2 // yaml.v3 required for custom tag processing
import "gopkg.in/yaml.v3"

const (
	// TagEnv identifies environment-backed values.
	TagEnv = "!env"
	// TagExternal identifies planner-time external lookups.
	TagExternal = "!external"
	// TagFile identifies file-backed values.
	TagFile = "!file"
	// TagOAS identifies extracted OpenAPI content with expanded references.
	TagOAS = "!oas"
	// TagCSV identifies a principal collection loaded from a bounded local CSV.
	TagCSV = "!csv"
	// TagLookup identifies the alias for planner-time external lookups.
	TagLookup = "!lookup"
	// TagRef identifies declarative resource references.
	TagRef = "!ref"
	// TagSecret identifies a sensitive value assembled from deferred sources.
	TagSecret = "!secret"
)

// TagResolver processes custom YAML tags
type TagResolver interface {
	// Tag returns the YAML tag this resolver handles (e.g., "!file")
	Tag() string

	// Resolve processes a YAML node with this tag and returns the resolved value
	Resolve(node *yaml.Node) (any, error)
}

// FileRef represents a file reference with optional value extraction
type FileRef struct {
	Path    string `yaml:"path"`    // Path to the file to load
	Extract string `yaml:"extract"` // Optional: path to extract value (e.g., "info.title")
}

// EnvRef represents an environment variable reference with optional value extraction.
type EnvRef struct {
	Var     string `yaml:"var"`     // Environment variable to read
	Extract string `yaml:"extract"` // Optional: path to extract value from YAML/JSON content
}

// ResolvedValue represents a value that was resolved from a tag
type ResolvedValue struct {
	Value  any    // The resolved value
	Source string // Source information for error reporting
}
