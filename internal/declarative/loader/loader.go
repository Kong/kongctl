package loader

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/tags"
	"sigs.k8s.io/yaml"
)

// temporaryParseResult holds the raw parsed YAML including defaults
// This is used internally during parsing to capture both resources and file-level defaults
type temporaryParseResult struct {
	Defaults              *resources.FileDefaults `json:"_defaults,omitempty" yaml:"_defaults,omitempty"`
	resources.ResourceSet ` yaml:",inline"`
}

// Loader handles loading declarative configuration from files
type Loader struct {
	// baseDir is the base directory for resolving relative file paths in tags
	baseDir string
	// tagRootDir is the boundary directory for !file tag resolution
	tagRootDir string
	// urlFetchOptions controls remote URL source fetching
	urlFetchOptions URLFetchOptions
	stdin           io.Reader
}

// WithStdin supplies the reader for stdin sources. Without it, the loader uses os.Stdin.
func (l *Loader) WithStdin(reader io.Reader) *Loader {
	l.stdin = reader
	return l
}

type preparationMode uint8

const (
	prepareForLoad preparationMode = iota
	prepareForLint
)

// New creates a new configuration loader
func New() *Loader {
	return &Loader{
		baseDir: ".", // Default to current directory
	}
}

// NewWithPath creates a new configuration loader with a root path (deprecated, for backward compatibility)
func NewWithPath(path string) *Loader {
	return NewWithBaseDir(path)
}

// NewWithBaseDir creates a new configuration loader with a base directory for !file boundaries
func NewWithBaseDir(baseDir string) *Loader {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "."
	}
	return &Loader{
		baseDir:    baseDir,
		tagRootDir: baseDir,
	}
}

// WithURLFetchOptions configures remote URL source fetching.
func (l *Loader) WithURLFetchOptions(options URLFetchOptions) *Loader {
	if l == nil {
		return nil
	}
	l.urlFetchOptions = options
	return l
}

func (l *Loader) resolveSourceRoot(source Source) string {
	if strings.TrimSpace(l.tagRootDir) != "" {
		return l.tagRootDir
	}

	switch source.Type {
	case SourceTypeFile:
		return filepath.Dir(source.Path)
	case SourceTypeDirectory:
		return source.Path
	case SourceTypeSTDIN:
		return l.baseDir
	case SourceTypeURL:
		return l.baseDir
	default:
		return ""
	}
}

// LoadFromSources loads configuration from multiple sources
func (l *Loader) LoadFromSources(sources []Source, recursive bool) (*resources.ResourceSet, error) {
	return l.LoadFromSourcesWithContext(context.Background(), sources, recursive)
}

// LoadFromSourcesWithContext loads configuration from multiple sources with context support
func (l *Loader) LoadFromSourcesWithContext(ctx context.Context, sources []Source,
	recursive bool,
) (*resources.ResourceSet, error) {
	var allResources resources.ResourceSet
	refIndex := make(map[string]resources.ResourceType)

	preparedDocuments, err := l.prepareSourceDocuments(ctx, sources, recursive, prepareForLoad)
	if err != nil {
		return nil, err
	}
	for i, prepared := range preparedDocuments {
		prepared.hasEnvTags = prepared.hasEnvTags ||
			strings.Contains(string(prepared.content), tags.EnvPlaceholderPrefix)
		rs, err := l.parsePreparedYAML(prepared)
		if err != nil {
			return nil, err
		}
		if err := l.appendResourcesWithDuplicateCheck(&allResources, rs, prepared.sourcePath, refIndex); err != nil {
			return nil, err
		}
		preparedDocuments[i] = nil
	}

	if err := l.normalizeContentMetadata(&allResources); err != nil {
		return nil, err
	}

	// Apply SDK defaults to merged resources.
	// Note: Only namespace defaults are applied per-file in parseYAML.
	l.applyDefaults(&allResources)

	// Reference resolution must happen after all files are loaded but before validation.
	// This order is critical for cross-file references to work correctly.
	if err := ResolveReferences(ctx, &allResources); err != nil {
		return nil, fmt.Errorf("resolving references: %w", err)
	}

	// Validate merged resources
	if err := l.validateResourceSet(&allResources); err != nil {
		return nil, err
	}

	return &allResources, nil
}

// prepareSourceDocuments reads the sources, converts tags to placeholders and
// expands templates across all documents.
func (l *Loader) prepareSourceDocuments(
	ctx context.Context,
	sources []Source,
	recursive bool,
	mode preparationMode,
) ([]*preparedYAML, error) {
	documents, err := l.readSourceDocuments(ctx, sources, recursive)
	if err != nil {
		return nil, err
	}
	preparedDocuments := make([]*preparedYAML, 0, len(documents))
	templateDocuments := make([]*configTemplateDocument, 0, len(documents))
	for i, document := range documents {
		if mode == prepareForLint {
			if err := validateExpansionDocument(document.content, document.sourcePath); err != nil {
				return nil, err
			}
		}
		prepared, err := l.prepareYAMLWithMode(document.content, document.sourcePath, document.rootDir, mode)
		if err != nil {
			return nil, err
		}
		preparedDocuments = append(preparedDocuments, prepared)
		templateDocuments = append(templateDocuments, &configTemplateDocument{
			content: prepared.content, sourcePath: prepared.sourcePath, allowFragment: mode == prepareForLint,
		})
		prepared.content = nil
		documents[i].content = nil
	}
	if err := expandConfigTemplateDocuments(templateDocuments); err != nil {
		return nil, fmt.Errorf("failed to expand templates: %w", err)
	}
	for i, prepared := range preparedDocuments {
		prepared.content = templateDocuments[i].content
		prepared.templateDefinitions = templateDocuments[i].usedTemplates
		templateDocuments[i] = nil
	}
	return preparedDocuments, nil
}

// Load loads configuration from the default current directory (deprecated)
func (l *Loader) Load() (*resources.ResourceSet, error) {
	sources := []Source{{Path: ".", Type: SourceTypeDirectory}}
	return l.LoadFromSources(sources, true) // Keep recursive for backward compatibility
}

// LoadFile loads configuration from a single YAML file (deprecated, for backward compatibility)
func (l *Loader) LoadFile(path string) (*resources.ResourceSet, error) {
	var rs resources.ResourceSet
	refIndex := make(map[string]resources.ResourceType)
	if err := l.loadSingleFile(path, filepath.Dir(path), &rs, refIndex); err != nil {
		return nil, err
	}

	if err := l.normalizeContentMetadata(&rs); err != nil {
		return nil, err
	}

	// Apply defaults
	l.applyDefaults(&rs)

	// Validate for backward compatibility
	if err := l.validateResourceSet(&rs); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	return &rs, nil
}

// loadSingleFile loads configuration from a single YAML file
func (l *Loader) loadSingleFile(
	path string,
	rootDir string,
	accumulated *resources.ResourceSet,
	refIndex map[string]resources.ResourceType,
) error {
	// Validate YAML extension
	if !ValidateYAMLFile(path) {
		return fmt.Errorf("file %s does not have .yaml or .yml extension", path)
	}

	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open file %s: %w", path, err)
	}
	defer file.Close()

	rs, err := l.parseYAML(file, path, rootDir)
	if err != nil {
		return err
	}

	// Append resources with duplicate checking
	return l.appendResourcesWithDuplicateCheck(accumulated, rs, path, refIndex)
}

type preparedYAML struct {
	content             []byte
	sourcePath          string
	baseDir             string
	tagRootDir          string
	hasEnvTags          bool
	templateDefinitions map[string]configTemplate
}

// parseYAML parses YAML content into ResourceSet.
func (l *Loader) parseYAML(r io.Reader, sourcePath string, rootDir string) (*resources.ResourceSet, error) {
	rawContent, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("failed to read content from %s: %w", sourcePath, err)
	}
	prepared, err := l.prepareYAML(rawContent, sourcePath, rootDir)
	if err != nil {
		return nil, err
	}
	templateDocument := &configTemplateDocument{content: prepared.content, sourcePath: sourcePath}
	if err := expandConfigTemplateDocuments([]*configTemplateDocument{templateDocument}); err != nil {
		return nil, fmt.Errorf("failed to expand templates in %s: %w", sourcePath, err)
	}
	prepared.content = templateDocument.content
	prepared.templateDefinitions = templateDocument.usedTemplates
	prepared.hasEnvTags = prepared.hasEnvTags || strings.Contains(string(prepared.content), tags.EnvPlaceholderPrefix)
	return l.parsePreparedYAML(prepared)
}

func (l *Loader) prepareYAML(rawContent []byte, sourcePath string, rootDir string) (*preparedYAML, error) {
	return l.prepareYAMLWithMode(rawContent, sourcePath, rootDir, prepareForLoad)
}

func (l *Loader) prepareYAMLWithMode(
	rawContent []byte, sourcePath string, rootDir string, mode preparationMode,
) (*preparedYAML, error) {
	hasEnvTags := strings.Contains(string(rawContent), "!env")
	if hasEnvTags && mode == prepareForLoad {
		if err := validateEnvTagStringFields(rawContent); err != nil {
			return nil, fmt.Errorf("failed to parse deferred !env tags in %s: %w", sourcePath, err)
		}
	}

	// Update base directory based on source file location
	baseDir := l.baseDir
	if sourcePath != "stdin" && sourcePath != "" {
		if isURLSourcePath(sourcePath) {
			if strings.TrimSpace(rootDir) != "" {
				baseDir = rootDir
			}
		} else {
			baseDir = filepath.Dir(sourcePath)
		}
	}

	tagRootDir := strings.TrimSpace(l.tagRootDir)
	if tagRootDir == "" {
		tagRootDir = strings.TrimSpace(rootDir)
	}

	// Build the placeholder-preserving representation first. Schema validation
	// runs against this representation so resolved environment values cannot be
	// included in validation errors.
	fileResolver := tags.NewFileTagResolver(baseDir, tagRootDir)
	var csvParents map[principalCSVLocation]string
	if strings.Contains(string(rawContent), tags.TagCSV) {
		var err error
		csvParents, err = principalCSVLocations(rawContent)
		if err != nil {
			return nil, fmt.Errorf("invalid principal CSV source in %s: %w", sourcePath, err)
		}
	}
	refResolver := tags.NewRefTagResolver(baseDir)
	placeholderRegistry := tags.NewResolverRegistry()
	placeholderRegistry.Register(fileResolver)
	placeholderRegistry.Register(tags.NewOASTagResolver(fileResolver))
	placeholderRegistry.Register(&principalCSVResolver{files: fileResolver, parents: csvParents})
	placeholderRegistry.Register(refResolver)
	placeholderRegistry.Register(tags.NewExternalTagResolver(tags.TagExternal))
	placeholderRegistry.Register(tags.NewExternalTagResolver(tags.TagLookup))
	placeholderRegistry.Register(tags.NewEnvTagResolver(tags.EnvTagModePlaceholder))
	placeholderRegistry.Register(tags.NewSecretTagResolverWithFileScope(baseDir, tagRootDir))

	placeholderContent, err := placeholderRegistry.Process(rawContent)
	if err != nil {
		return nil, fmt.Errorf("failed to process placeholder tags in %s: %w", sourcePath, err)
	}
	return &preparedYAML{
		content:    placeholderContent,
		sourcePath: sourcePath,
		baseDir:    baseDir,
		tagRootDir: tagRootDir,
		hasEnvTags: hasEnvTags,
	}, nil
}

func (l *Loader) parsePreparedYAML(prepared *preparedYAML) (*resources.ResourceSet, error) {
	var temp temporaryParseResult
	var placeholderTemp temporaryParseResult

	placeholderContent := prepared.content
	sourcePath := prepared.sourcePath
	// A template from another source can introduce stored tags into this document.
	prepared.hasEnvTags = prepared.hasEnvTags || strings.Contains(string(placeholderContent), tags.TagEnv)
	if prepared.hasEnvTags {
		var err error
		placeholderContent, err = resolveStoredEnvContent(placeholderContent)
		if err != nil {
			return nil, withTemplateDefinitionContext(
				fmt.Errorf("failed to load stored environment values in %s: %w", sourcePath, err),
				prepared.templateDefinitions,
			)
		}
	}
	if prepared.hasEnvTags {
		if err := validateEnvTagStringFields(placeholderContent); err != nil {
			return nil, withTemplateDefinitionContext(
				fmt.Errorf("failed to parse deferred !env tags in %s: %w", sourcePath, err),
				prepared.templateDefinitions,
			)
		}
	}
	if err := validateDeclarativeDocumentShape(placeholderContent, sourcePath); err != nil {
		return nil, withTemplateDefinitionContext(err, prepared.templateDefinitions)
	}

	// Decode the placeholder representation twice. The execution representation
	// resolves ordinary !env values below, after resource paths are known, while
	// preserving bare !env on reviewed secret fields for compatibility.
	parseErr := yaml.UnmarshalStrict(placeholderContent, &temp)
	placeholderErr := yaml.UnmarshalStrict(placeholderContent, &placeholderTemp)

	if parseErr != nil {
		if prepared.hasEnvTags && isDeferredEnvStringOnlyError(placeholderErr) {
			return nil, withTemplateDefinitionContext(
				fmt.Errorf(
					"failed to parse deferred !env tags in %s: "+
						"!env currently supports string-typed fields only: %w",
					sourcePath,
					placeholderErr,
				),
				prepared.templateDefinitions,
			)
		}
		return nil, withTemplateDefinitionContext(
			formatYAMLParseError(l, sourcePath, parseErr),
			prepared.templateDefinitions,
		)
	}

	if placeholderErr != nil {
		if prepared.hasEnvTags && isDeferredEnvStringOnlyError(placeholderErr) {
			return nil, withTemplateDefinitionContext(
				fmt.Errorf(
					"failed to parse deferred !env tags in %s: "+
						"!env currently supports string-typed fields only: %w",
					sourcePath,
					placeholderErr,
				),
				prepared.templateDefinitions,
			)
		}
		return nil, fmt.Errorf("failed to parse deferred !env tags in %s: %w", sourcePath, placeholderErr)
	}

	// Decode aliases and merges before resolving ownership metadata. Resolve in
	// both representations so ordinary fields sharing an anchor stay deferred.
	if err := resolveNamespaceEnvPlaceholders(&temp, &placeholderTemp); err != nil {
		return nil, fmt.Errorf("failed to resolve namespace environment values in %s: %w", sourcePath, err)
	}

	// Extract the clean ResourceSet
	rs := temp.ResourceSet
	placeholderRS := placeholderTemp.ResourceSet
	if err := captureSyncScope(placeholderContent, &rs); err != nil {
		return nil, fmt.Errorf("failed to inspect sync scope in %s: %w", sourcePath, err)
	}
	if err := resolveDefaultEnvPlaceholders(temp.Defaults); err != nil {
		return nil, fmt.Errorf("failed to resolve !env tags in defaults in %s: %w", sourcePath, err)
	}

	for _, set := range []*resources.ResourceSet{&rs, &placeholderRS} {
		if err := set.NormalizeAICostRules(); err != nil {
			return nil, err
		}
		if err := set.NormalizeAICostOverrides(); err != nil {
			return nil, err
		}
	}

	// Apply file-level namespace and protected defaults
	if err := l.applyNamespaceDefaults(&rs, temp.Defaults); err != nil {
		return nil, fmt.Errorf("failed to apply namespace defaults: %w", err)
	}
	if err := l.applyNamespaceDefaults(&placeholderRS, placeholderTemp.Defaults); err != nil {
		return nil, fmt.Errorf("failed to apply namespace defaults: %w", err)
	}
	modelDefaultNamespace := "default"
	if temp.Defaults != nil && temp.Defaults.Kongctl != nil && temp.Defaults.Kongctl.Namespace != nil {
		modelDefaultNamespace = *temp.Defaults.Kongctl.Namespace
	}
	rs.CaptureAIGatewayNamespaceScopes(modelDefaultNamespace)
	rs.CaptureAICostNamespaces(modelDefaultNamespace)
	rs.CaptureAICostOverrideNamespaces(modelDefaultNamespace)
	rs.CapturePolicyACLNamespaces(modelDefaultNamespace)
	rs.CaptureCloudGatewayNamespaces(modelDefaultNamespace)

	// Extract nested child resources to root level first
	l.extractNestedResources(&rs)
	l.extractNestedResources(&placeholderRS)
	if err := restoreReferenceLiterals(&rs); err != nil {
		return nil, fmt.Errorf("failed to restore literal values: %w", err)
	}
	if err := resolveOrdinaryEnvPlaceholders(&rs); err != nil {
		return nil, fmt.Errorf("failed to resolve !env tags in %s: %w", sourcePath, err)
	}
	// Resolve deck config paths relative to the source file.
	if err := l.resolveDeckConfigPaths(&rs, prepared.baseDir, prepared.tagRootDir); err != nil {
		return nil, fmt.Errorf("failed to resolve deck config paths in %s: %w", sourcePath, err)
	}

	if err := l.collectDeferredEnvSources(&rs, &placeholderRS); err != nil {
		return nil, fmt.Errorf("failed to process deferred !env tags in %s: %w", sourcePath, err)
	}
	if err := l.collectSecretSources(&rs, &placeholderRS); err != nil {
		return nil, fmt.Errorf("failed to process !secret tags in %s: %w", sourcePath, err)
	}

	// Note: We don't validate here when called from loadDirectory
	// because cross-references might be in other files.
	// loadDirectory will validate the merged result.

	return &rs, nil
}

func withTemplateDefinitionContext(err error, definitions map[string]configTemplate) error {
	context := templateDefinitionContext(definitions)
	if err == nil || context == "" {
		return err
	}
	return fmt.Errorf("%w (%s)", err, context)
}

func isDeferredEnvStringOnlyError(err error) bool {
	if err == nil {
		return false
	}

	msg := err.Error()
	return strings.Contains(msg, tags.EnvPlaceholderPrefix) && strings.Contains(msg, "cannot unmarshal")
}

func formatYAMLParseError(l *Loader, sourcePath string, err error) error {
	if err == nil {
		return nil
	}

	// Try to provide a more helpful error message for unknown fields.
	errMsg := err.Error()
	if msg := dashboardUnionParseError(sourcePath, errMsg); msg != "" {
		return fmt.Errorf("%s: %w", msg, err)
	}
	if strings.Contains(errMsg, "unknown field") {
		// Error format: "error unmarshaling JSON: while decoding JSON: json: unknown field \"fieldname\""
		if match := regexp.MustCompile(`unknown field "(\w+)"`).FindStringSubmatch(errMsg); len(match) > 1 {
			fieldName := match[1]
			suggestion := l.suggestFieldName(fieldName)
			if suggestion != "" {
				return fmt.Errorf("unknown field '%s' in %s. Did you mean '%s'?",
					fieldName, sourcePath, suggestion)
			}
			return fmt.Errorf("unknown field '%s' in %s. Please check the field name against the schema",
				fieldName, sourcePath)
		}
	}

	return fmt.Errorf("failed to parse YAML in %s: %w", sourcePath, err)
}

func dashboardUnionParseError(sourcePath string, errMsg string) string {
	switch {
	case strings.Contains(errMsg, "into any supported union types for Query"):
		return fmt.Sprintf(
			"failed to parse YAML in %s: invalid analytics dashboard tile query.datasource; "+
				"expected one of api_usage, llm_usage, agentic_usage, platform_usage",
			sourcePath,
		)
	case strings.Contains(errMsg, "into any supported union types for Chart"):
		return fmt.Sprintf(
			"failed to parse YAML in %s: invalid analytics dashboard tile chart.type; "+
				"expected one of donut, timeseries_line, timeseries_bar, horizontal_bar, vertical_bar, "+
				"single_value, choropleth_map, top_n",
			sourcePath,
		)
	case strings.Contains(errMsg, "into any supported union types for TimeRange"):
		return fmt.Sprintf(
			"failed to parse YAML in %s: invalid analytics dashboard tile query.time_range.type; "+
				"expected one of relative, absolute",
			sourcePath,
		)
	default:
		return ""
	}
}

// appendResourcesWithDuplicateCheck appends resources from source to accumulated with global duplicate checking.
// The refIndex is a running index maintained across all files for O(1) duplicate lookups.
func (l *Loader) appendResourcesWithDuplicateCheck(
	accumulated, source *resources.ResourceSet,
	sourcePath string,
	refIndex map[string]resources.ResourceType,
) error {
	// Check for duplicate refs
	// We need to check both:
	// 1. Duplicates within the source file itself
	// 2. Duplicates between source and accumulated (using refIndex)
	seenRefs := make(map[string]resources.ResourceType, source.ResourceCount())
	var duplicateErr error

	source.ForEachResource(func(r resources.Resource) bool {
		ref := r.GetRef()
		resourceType := r.GetType()

		// Check for duplicate within the same source file
		if existingType, exists := seenRefs[ref]; exists {
			duplicateErr = fmt.Errorf("duplicate ref '%s' found in %s (already defined as %s)",
				ref, sourcePath, existingType)
			return false
		}
		seenRefs[ref] = resourceType

		// Check for duplicate against accumulated resources - O(1) lookup using running index
		if existingType, exists := refIndex[ref]; exists {
			duplicateErr = fmt.Errorf("duplicate ref '%s' found in %s (already defined as %s)",
				ref, sourcePath, existingType)
			return false
		}
		return true
	})

	if duplicateErr != nil {
		return duplicateErr
	}

	// Append all resources from source to accumulated using the registry
	accumulated.AppendAll(source)
	appendOrganizationUsers(accumulated, source)
	appendOrganizationSystemAccounts(accumulated, source)
	accumulated.MergeSyncScope(source)

	// Update the running index with newly added refs
	maps.Copy(refIndex, seenRefs)

	// Retain declared defaults for enforcement without expanding sync deletion
	// namespaces for files containing only external resources.
	if source.DefaultNamespace != "" {
		if !slices.Contains(accumulated.NamespaceEnforcementDefaults, source.DefaultNamespace) {
			accumulated.NamespaceEnforcementDefaults = append(
				accumulated.NamespaceEnforcementDefaults, source.DefaultNamespace,
			)
		}
		parentCount := 0
		_ = source.ForEachNamespaceParticipant(func(resources.NamespaceParticipant) error {
			parentCount++
			return nil
		})

		if parentCount == 0 {
			accumulated.AddDefaultNamespace(source.DefaultNamespace)
		}
	}

	accumulated.MergeEnvSources(source)
	for ref, paths := range source.LiteralSources {
		for path, value := range paths {
			accumulated.AddLiteralSource(ref, path, value)
		}
	}
	accumulated.MergeSecretSources(source)

	return nil
}

func appendOrganizationUsers(accumulated, source *resources.ResourceSet) {
	if source == nil || source.Organization == nil || len(source.Organization.Users) == 0 {
		return
	}
	if accumulated.Organization == nil {
		accumulated.Organization = &resources.OrganizationResource{}
	}
	accumulated.Organization.Users = append(accumulated.Organization.Users, source.Organization.Users...)
}

func appendOrganizationSystemAccounts(accumulated, source *resources.ResourceSet) {
	if source == nil || source.Organization == nil || len(source.Organization.SystemAccounts) == 0 {
		return
	}
	if accumulated.Organization == nil {
		accumulated.Organization = &resources.OrganizationResource{}
	}
	accumulated.Organization.SystemAccounts = append(
		accumulated.Organization.SystemAccounts,
		source.Organization.SystemAccounts...,
	)
}

// applyNamespaceDefaults applies file-level namespace and protected defaults to parent resources
func (l *Loader) applyNamespaceDefaults(rs *resources.ResourceSet, fileDefaults *resources.FileDefaults) error {
	// Determine the effective namespace default
	defaultNamespace := "default"
	namespaceDefault := &defaultNamespace
	var protectedDefault *bool
	hasFileNamespaceDefault := false

	if fileDefaults != nil && fileDefaults.Kongctl != nil {
		// Validate that namespace default is not empty
		if fileDefaults.Kongctl.Namespace != nil && *fileDefaults.Kongctl.Namespace == "" {
			return fmt.Errorf("namespace in _defaults.kongctl cannot be empty")
		}
		if fileDefaults.Kongctl.Namespace != nil {
			namespaceDefault = fileDefaults.Kongctl.Namespace
			rs.AddDefaultNamespace(*namespaceDefault)
			hasFileNamespaceDefault = true
		}
		protectedDefault = fileDefaults.Kongctl.Protected
	}

	assignNamespace := func(meta **resources.KongctlMeta, resourceType, resourceRef string) error {
		if *meta == nil {
			*meta = &resources.KongctlMeta{}
		}
		m := *meta

		// Validate that explicit namespace is not empty
		if m.Namespace != nil && *m.Namespace == "" {
			return fmt.Errorf("%s '%s' cannot have an empty namespace", resourceType, resourceRef)
		}

		if m.Namespace != nil {
			m.NamespaceOrigin = resources.NamespaceOriginExplicit
			return nil
		}

		m.Namespace = namespaceDefault
		if hasFileNamespaceDefault {
			m.NamespaceOrigin = resources.NamespaceOriginFileDefault
		} else {
			m.NamespaceOrigin = resources.NamespaceOriginImplicitDefault
		}

		return nil
	}

	applyProtectedDefault := func(m *resources.KongctlMeta) {
		if m.Protected == nil && protectedDefault != nil {
			m.Protected = protectedDefault
		}
		if m.Protected == nil {
			falseVal := false
			m.Protected = &falseVal
		}
	}

	// Apply namespace (and protected, where supported) defaults to every
	// namespace-bearing parent resource. External resources must not carry
	// kongctl metadata.
	return rs.ForEachNamespaceParticipant(func(participant resources.NamespaceParticipant) error {
		if participant.External {
			if *participant.Meta != nil {
				return fmt.Errorf(
					"%s '%s' is marked as external and cannot use kongctl metadata",
					participant.Label, participant.Ref,
				)
			}
			return nil
		}
		if err := assignNamespace(participant.Meta, participant.Label, participant.Ref); err != nil {
			return err
		}
		if participant.SupportsProtected {
			applyProtectedDefault(*participant.Meta)
		}
		return nil
	})
}

// applyDefaults applies SDK default values to all resources in the set.
// Uses the registry to iterate all registered resource types.
func (l *Loader) applyDefaults(rs *resources.ResourceSet) {
	// Apply defaults to all registered resources via registry (zero allocation)
	rs.ForEachResource(func(r resources.Resource) bool {
		r.SetDefaults()
		return true
	})

	// Special case: API Documents are flattened but kept nested under APIs
	// (extractNestedResources reassigns them rather than moving to rs.APIDocuments)
	for i := range rs.APIs {
		for j := range rs.APIs[i].Documents {
			rs.APIs[i].Documents[j].SetDefaults()
		}
	}
}

// extractNestedResources extracts nested child resources to root level with parent references
func (l *Loader) extractNestedResources(rs *resources.ResourceSet) {
	if rs.Identity != nil {
		for i := range rs.Identity.Directories {
			rs.ExtractRegisteredChildren(&rs.Identity.Directories[i])
		}
		for i := range rs.Identity.Principals {
			rs.ExtractRegisteredChildren(&rs.Identity.Principals[i])
		}
		for i := range rs.Identity.Groups {
			rs.ExtractRegisteredChildren(&rs.Identity.Groups[i])
		}
		for i := range rs.Identity.VaultProviders {
			rs.ExtractRegisteredChildren(&rs.Identity.VaultProviders[i])
		}
		for i := range rs.Identity.AuthServers {
			rs.ExtractRegisteredChildren(&rs.Identity.AuthServers[i])
		}
	}
	// Extract analytics nested resources.
	if rs.Analytics != nil {
		rs.Dashboards = append(rs.Dashboards, rs.Analytics.Dashboards...)
		rs.Analytics.Dashboards = nil
	}

	// Extract organization nested resources
	if rs.Organization != nil {
		org := rs.Organization
		// Extract organization teams from organization
		for i := range org.Teams {
			team := org.Teams[i]
			rs.ExtractRegisteredChildren(&team)
			rs.OrganizationTeams = append(rs.OrganizationTeams, team)
		}

		org.Teams = nil

		rs.ExtractRegisteredSelectorChildren(resources.ResourceTypeOrganizationUser)
		rs.ExtractRegisteredSelectorChildren(resources.ResourceTypeOrganizationSystemAccount)
	}

	for i := range rs.ControlPlanes {
		rs.ExtractRegisteredChildren(&rs.ControlPlanes[i])
	}

	for i := range rs.AIGateways {
		rs.ExtractRegisteredChildren(&rs.AIGateways[i])
	}

	for i := range rs.AIGatewayConfigStores {
		rs.ExtractRegisteredChildren(&rs.AIGatewayConfigStores[i])
	}

	// Secret sources are collected before the ResourceSet-wide defaults pass, so
	// establish default secret refs before indexing their source metadata.
	for i := range rs.AIGatewayConfigStoreSecrets {
		rs.AIGatewayConfigStoreSecrets[i].SetDefaults()
	}

	for i := range rs.APIs {
		rs.ExtractRegisteredChildren(&rs.APIs[i])
	}
	rs.FlattenRootAPIDocuments()

	for i := range rs.Portals {
		rs.ExtractRegisteredChildren(&rs.Portals[i])
	}

	// Extract Event Gateway children before indexing deferred values by child ref.
	for i := range rs.EventGatewayControlPlanes {
		rs.ExtractRegisteredChildren(&rs.EventGatewayControlPlanes[i])
	}

	for i := range rs.AIGatewayConsumers {
		rs.ExtractRegisteredChildren(&rs.AIGatewayConsumers[i])
	}
}

// suggestFieldName suggests a correct field name for a misspelled field
func (l *Loader) suggestFieldName(fieldName string) string {
	// Common field names that users might misspell
	knownFields := map[string][]string{
		// Portal fields
		"labels":        {"lables", "label", "labeles", "lablels"},
		"name":          {"nam", "nme", "name"},
		"description":   {"desc", "description", "descriptin", "descrption"},
		"ref":           {"reference", "id", "key"},
		"kongctl":       {"kong_ctl", "kong-ctl", "kongcontrol"},
		"namespace":     {"namspace", "namesapce", "ns"},
		"protected":     {"protect", "potected", "proteced"},
		"is_public":     {"public", "ispublic", "is-public"},
		"custom_domain": {"domain", "customdomain", "custom-domain"},
		"customization": {"customize", "custom", "theme"},
		"integrations":  {"integration"},
		"pages":         {"page", "content"},
		"snippets":      {"snippet", "code"},
		"email_config":  {"email_configs", "email-config", "email"},

		// API fields
		"versions":        {"version", "api_versions", "api-versions"},
		"publications":    {"publication", "publish", "published"},
		"implementations": {"implementation", "impl", "service"},
		"service":         {"service_reference", "service-reference"},
		"control_plane":   {"control_plane_reference", "control-plane-reference"},

		// Auth strategy fields
		"strategy_type": {"type", "auth_type", "strategy-type", "strategytype"},
		"configs":       {"config", "configuration", "settings"},
		"display_name":  {"displayname", "display-name", "title"},

		// Common across resources
		"created_at": {"created", "createdat", "created-at"},
		"updated_at": {"updated", "updatedat", "updated-at"},
	}

	fieldLower := strings.ToLower(fieldName)

	// Check if the misspelled field matches any known misspellings
	for correct, misspellings := range knownFields {
		if slices.Contains(misspellings, fieldLower) {
			return correct
		}
	}

	// Simple Levenshtein distance check for close matches
	// This is a simplified version - just check if it's very close
	for correct := range knownFields {
		if levenshteinClose(fieldLower, correct) {
			return correct
		}
	}

	return ""
}

// levenshteinClose checks if two strings are close enough (simple heuristic)
func levenshteinClose(s1, s2 string) bool {
	// Very simple heuristic: if lengths differ by more than 2, not close
	diff := len(s1) - len(s2)
	if diff > 2 || diff < -2 {
		return false
	}

	// Check if one is substring of the other
	if strings.Contains(s1, s2) || strings.Contains(s2, s1) {
		return true
	}

	// Check if they share most characters
	matches := 0
	for i := 0; i < len(s1) && i < len(s2); i++ {
		if s1[i] == s2[i] {
			matches++
		}
	}

	// If more than 70% characters match in order, consider it close
	minLen := min(len(s2), len(s1))
	return float64(matches)/float64(minLen) > 0.7
}
