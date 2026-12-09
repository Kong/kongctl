// Package oas extracts self-contained values from local OpenAPI documents.
package oas

import (
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	k8syaml "sigs.k8s.io/yaml"
)

const (
	maxDepth     = 256
	maxValues    = 100000
	maxDocuments = 128
	maxBytes     = 32 * 1024 * 1024
)

// ReadFile must enforce the caller's directory, symlink, and file size policy.
// Paths passed to it are absolute. Extract never performs network access.
type ReadFile func(path string) ([]byte, error)

type document struct {
	value any
	size  int
}

// Extractor shares bounded, immutable source documents across selections.
// Create one per loading scope so files cannot leak between commands or policies.
type Extractor struct {
	read      ReadFile
	mu        sync.Mutex
	documents map[string]document
	order     []string
	bytes     int
}

// NewExtractor creates an extractor using the caller's bounded local reader.
func NewExtractor(read ReadFile) *Extractor {
	return &Extractor{read: read, documents: make(map[string]document)}
}

type extraction struct {
	extractor *Extractor
	documents map[string]any
	remaining int
	bytes     int
	version31 bool
}

type location struct {
	value  any
	source string
	model  any
	chain  []string
}

// Extract loads an OpenAPI 3.0/3.1 document and expands semantic references
// reachable from a dot-separated extraction path. Literal payloads are preserved.
func Extract(path, selector string, read ReadFile) (any, error) {
	return NewExtractor(read).Extract(path, selector)
}

// Extract returns an independent expanded value. Cached documents are read-only;
// expansion limits and cycle state are fresh for every selection.
func (x *Extractor) Extract(path, selector string) (any, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if selector == "" {
		return nil, fmt.Errorf("!oas requires an extract path")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve OpenAPI path: %w", err)
	}
	e := extraction{extractor: x, documents: make(map[string]any), remaining: maxValues}
	document, err := e.document(absolute)
	if err != nil {
		return nil, err
	}
	root, ok := document.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("OpenAPI source must be an object: %s", path)
	}
	version, _ := root["openapi"].(string)
	parts := strings.Split(version, ".")
	if len(parts) != 3 || parts[0] != "3" || (parts[1] != "0" && parts[1] != "1") {
		return nil, fmt.Errorf("unsupported OpenAPI version %q in %s; expected 3.0.x or 3.1.x", version, path)
	}
	if _, err := strconv.ParseUint(parts[2], 10, 32); err != nil {
		return nil, fmt.Errorf("invalid OpenAPI version %q in %s", version, path)
	}
	e.version31 = parts[1] == "1"
	if dialect, ok := root["jsonSchemaDialect"]; ok && !supportedDialect(dialect) {
		return nil, fmt.Errorf("unsupported jsonSchemaDialect %q in %s", dialect, path)
	}
	route := strings.Split(selector, ".")
	if len(route) > maxDepth {
		return nil, fmt.Errorf("OpenAPI extraction path depth limit exceeded")
	}
	model, err := parseModel(document, new(openapi3.T), route)
	if err != nil {
		return nil, fmt.Errorf("extract %q from %s: %w", selector, path, err)
	}
	current := location{value: document, source: absolute, model: model}
	for i, part := range route {
		current, err = e.head(current, 0, route[i:])
		if err != nil {
			return nil, err
		}
		current, err = selectChild(current, part)
		if err != nil {
			return nil, fmt.Errorf("extract %q from %s: %w", selector, path, err)
		}
	}
	result, err := e.expand(current, 0)
	if err != nil {
		return nil, fmt.Errorf("extract %q from %s: %w", selector, path, err)
	}
	return result, nil
}

func (e *extraction) document(path string) (any, error) {
	if document, ok := e.documents[path]; ok {
		return document, nil
	}
	if len(e.documents) >= maxDocuments {
		return nil, fmt.Errorf("OpenAPI reference document limit exceeded")
	}
	doc, err := e.extractor.document(path)
	if err != nil {
		return nil, err
	}
	e.bytes += doc.size
	if e.bytes > maxBytes {
		return nil, fmt.Errorf("OpenAPI reference input size limit exceeded")
	}
	e.documents[path] = doc.value
	return doc.value, nil
}

func (x *Extractor) document(path string) (document, error) {
	if doc, ok := x.documents[path]; ok {
		return doc, nil
	}
	data, err := x.read(path)
	if err != nil {
		return document{}, fmt.Errorf("read OpenAPI file %s: %w", path, err)
	}
	if len(data) > maxBytes {
		return document{}, fmt.Errorf("OpenAPI reference input size limit exceeded")
	}
	var value any
	if err := k8syaml.Unmarshal(data, &value); err != nil {
		return document{}, fmt.Errorf("parse OpenAPI file %s: %w", path, err)
	}
	// FIFO eviction bounds retained data without sharing per-extraction budgets.
	for len(x.documents) >= maxDocuments || x.bytes+len(data) > maxBytes {
		oldest := x.order[0]
		x.order = x.order[1:]
		x.bytes -= x.documents[oldest].size
		delete(x.documents, oldest)
	}
	doc := document{value: value, size: len(data)}
	x.documents[path] = doc
	x.order = append(x.order, path)
	x.bytes += doc.size
	return doc, nil
}

func selectChild(parent location, token string) (location, error) {
	child := location{source: parent.source, chain: parent.chain}
	switch value := parent.value.(type) {
	case map[string]any:
		var ok bool
		child.value, ok = value[token]
		if !ok {
			return child, fmt.Errorf("path not found at %q", token)
		}
	case []any:
		index, err := strconv.Atoi(token)
		if err != nil || index < 0 || index >= len(value) || strconv.Itoa(index) != token {
			return child, fmt.Errorf("invalid array index %q", token)
		}
		child.value = value[index]
	default:
		return child, fmt.Errorf("cannot traverse value at %q", token)
	}
	model, err := childModel(parent.model, token)
	if err != nil {
		return child, err
	}
	child.model = model
	return child, nil
}

func (e *extraction) check(current location, depth int) error {
	e.remaining--
	if depth > maxDepth || len(current.chain) > maxDepth || e.remaining < 0 {
		return fmt.Errorf("OpenAPI reference expansion limit exceeded in %s", current.source)
	}
	if !isSchemaModel(current.model) {
		return nil
	}
	object, ok := current.value.(map[string]any)
	if !ok {
		return nil
	}
	for _, keyword := range []string{"$id", "$anchor", "$dynamicRef", "$dynamicAnchor"} {
		if _, exists := object[keyword]; exists {
			return fmt.Errorf("unsupported schema keyword %s in %s", keyword, current.source)
		}
	}
	if dialect, ok := object["$schema"]; ok && !supportedDialect(dialect) {
		return fmt.Errorf("unsupported schema dialect %q in %s", dialect, current.source)
	}
	return nil
}

// head resolves references on the extraction route without visiting other children.
// Siblings requiring composition are expanded only when the object is selected.
func (e *extraction) head(current location, depth int, route []string) (location, error) {
	if err := e.check(current, depth); err != nil {
		return current, err
	}
	object, ok := current.value.(map[string]any)
	if !ok || !isReference(current.model) {
		return current, nil
	}
	raw, exists := object["$ref"]
	if !exists {
		return current, nil
	}
	if isSchemaModel(current.model) && e.version31 && len(object) > 1 {
		return current, fmt.Errorf(
			"cannot navigate through a schema $ref with sibling constraints; extract its containing schema",
		)
	}
	target, err := e.target(current, raw, route)
	if err != nil {
		return current, err
	}
	target, err = e.head(target, depth+1, route)
	if err != nil {
		return current, err
	}
	return e.metadata(current, target)
}

func (e *extraction) target(current location, raw any, route []string) (location, error) {
	ref, ok := raw.(string)
	if !ok {
		return current, fmt.Errorf("$ref in %s must be a string", current.source)
	}
	path, pointer, err := referenceTarget(current.source, ref)
	if err != nil {
		return current, fmt.Errorf("$ref %q in %s: %w", ref, current.source, err)
	}
	key := path + "#" + pointer
	if slices.Contains(current.chain, key) {
		return current, fmt.Errorf(
			"circular OpenAPI $ref: %s",
			strings.Join(append(slices.Clone(current.chain), key), " -> "),
		)
	}
	document, err := e.document(path)
	if err != nil {
		return current, fmt.Errorf("$ref %q in %s: %w", ref, current.source, err)
	}
	value, err := referencePointer(document, pointer)
	if err != nil {
		return current, fmt.Errorf("$ref %q in %s: %w", ref, current.source, err)
	}
	schema := isSchemaModel(current.model)
	if _, ok := value.(map[string]any); !ok {
		if _, boolean := value.(bool); !boolean || !schema || !e.version31 {
			return current, fmt.Errorf("$ref %q in %s must resolve to an object", ref, current.source)
		}
	}
	model, err := parseModel(value, current.model, route)
	if err != nil {
		return current, fmt.Errorf("$ref %q in %s: %w", ref, current.source, err)
	}
	// Retain the reference wrapper so chains in component fragments are followed.
	return location{
		value: value, source: path, model: model,
		chain: append(slices.Clone(current.chain), key),
	}, nil
}

func (e *extraction) metadata(original, target location) (location, error) {
	object := original.value.(map[string]any)
	if isPathItemModel(original.model) && len(object) > 1 {
		return original, fmt.Errorf("path item $ref siblings are ambiguous in %s; remove siblings", original.source)
	}
	if !e.version31 || isSchemaModel(original.model) {
		return target, nil
	}
	expanded, ok := target.value.(map[string]any)
	if !ok {
		return target, nil
	}
	var result map[string]any
	for _, key := range []string{"summary", "description"} {
		if value, exists := object[key]; exists && referenceHasMetadata(original.model, key) {
			if result == nil {
				result = maps.Clone(expanded)
			}
			result[key] = value
		}
	}
	if result != nil {
		target.value = result
	}
	return target, nil
}

func (e *extraction) expand(current location, depth int) (any, error) {
	if err := e.check(current, depth); err != nil {
		return nil, err
	}
	switch value := current.value.(type) {
	case map[string]any:
		if raw, exists := value["$ref"]; exists && isReference(current.model) {
			target, err := e.target(current, raw, nil)
			if err != nil {
				return nil, err
			}
			expanded, err := e.expand(target, depth+1)
			if err != nil {
				return nil, err
			}
			if isSchemaModel(current.model) && e.version31 && len(value) > 1 {
				// Evaluate the target through allOf while leaving sibling constraints
				// at their original level (including unevaluatedProperties).
				siblings := maps.Clone(value)
				delete(siblings, "$ref")
				local := current
				local.value = siblings
				local.model, err = parseModel(siblings, current.model, nil)
				if err != nil {
					return nil, err
				}
				siblingResult, err := e.expand(local, depth+1)
				if err != nil {
					return nil, err
				}
				result := siblingResult.(map[string]any)
				var allOf []any
				if existing, ok := result["allOf"]; ok {
					var valid bool
					allOf, valid = existing.([]any)
					if !valid {
						return nil, fmt.Errorf("schema allOf must be an array in %s", current.source)
					}
				}
				result["allOf"] = append(allOf, expanded)
				return result, nil
			}
			target.value = expanded
			target, err = e.metadata(current, target)
			return target.value, err
		}
		result := make(map[string]any, len(value))
		for key, child := range value {
			model, err := childModel(current.model, key)
			if err != nil {
				return nil, err
			}
			expanded, err := e.expand(location{
				value: child, source: current.source,
				model: model, chain: current.chain,
			}, depth+1)
			if err != nil {
				return nil, err
			}
			result[key] = expanded
		}
		return result, nil
	case []any:
		result := make([]any, len(value))
		for i, child := range value {
			model, err := childModel(current.model, strconv.Itoa(i))
			if err != nil {
				return nil, err
			}
			expanded, err := e.expand(location{
				value: child, source: current.source,
				model: model, chain: current.chain,
			}, depth+1)
			if err != nil {
				return nil, err
			}
			result[i] = expanded
		}
		return result, nil
	default:
		return current.value, nil
	}
}

func referenceTarget(source, ref string) (string, string, error) {
	uri, err := url.Parse(ref)
	if err != nil {
		return "", "", fmt.Errorf("invalid reference URI: %w", err)
	}
	if uri.IsAbs() || uri.Host != "" || uri.RawQuery != "" || uri.ForceQuery ||
		filepath.IsAbs(uri.Path) || strings.Contains(uri.Path, "\\") {
		return "", "", fmt.Errorf("only local and relative-file references are supported")
	}
	target := source
	if uri.Path != "" {
		target = filepath.Join(filepath.Dir(source), uri.Path)
	}
	return filepath.Clean(target), uri.Fragment, nil
}

func referencePointer(document any, pointer string) (any, error) {
	if pointer == "" {
		return document, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("unsupported JSON Pointer %q (anchors are not supported)", pointer)
	}
	current := location{value: document}
	for token := range strings.SplitSeq(pointer[1:], "/") {
		// An identifier on an ancestor changes reference scope. Reject it even
		// when the selected target is below that scope in a component fragment.
		if object, ok := current.value.(map[string]any); ok {
			if _, exists := object["$id"].(string); exists {
				return nil, fmt.Errorf("unsupported schema keyword $id on reference target ancestor")
			}
			for _, keyword := range []string{"$schema", "jsonSchemaDialect"} {
				if dialect, exists := object[keyword].(string); exists &&
					!supportedDialect(dialect) {
					return nil, fmt.Errorf("unsupported schema dialect %q on reference target ancestor", dialect)
				}
			}
		}
		for i := 0; i < len(token); i++ {
			if token[i] == '~' {
				if i+1 == len(token) || (token[i+1] != '0' && token[i+1] != '1') {
					return nil, fmt.Errorf("invalid JSON Pointer escape in %q", pointer)
				}
				i++
			}
		}
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		var err error
		current, err = selectChild(current, token)
		if err != nil {
			return nil, fmt.Errorf("JSON Pointer %q: %w", pointer, err)
		}
	}
	return current.value, nil
}

func supportedDialect(value any) bool {
	dialect, ok := value.(string)
	if !ok {
		return false
	}
	switch strings.TrimSuffix(dialect, "#") {
	case "https://spec.openapis.org/oas/3.1/dialect/base", "https://json-schema.org/draft/2020-12/schema":
		return true
	default:
		return false
	}
}
