package oas

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-openapi/jsonpointer"
)

// parseModel lets the library parse the selected subtree, including its typed
// reference wrappers. Raw values remain the source of output and pointer lookup.
// No loader, reference fetcher, or whole-document validator is invoked.
func parseModel(value, context any, route []string) (any, error) {
	var model any
	switch context.(type) {
	case *openapi3.T:
		model = new(openapi3.T)
	case *openapi3.PathItem:
		model = new(openapi3.PathItem)
	case *openapi3.SchemaRef, *openapi3.Schema:
		model = new(openapi3.SchemaRef)
	case *openapi3.ParameterRef:
		model = new(openapi3.ParameterRef)
	case *openapi3.HeaderRef:
		model = new(openapi3.HeaderRef)
	case *openapi3.RequestBodyRef:
		model = new(openapi3.RequestBodyRef)
	case *openapi3.ResponseRef:
		model = new(openapi3.ResponseRef)
	case *openapi3.ExampleRef:
		model = new(openapi3.ExampleRef)
	case *openapi3.LinkRef:
		model = new(openapi3.LinkRef)
	case *openapi3.CallbackRef:
		model = new(openapi3.CallbackRef)
	case *openapi3.SecuritySchemeRef:
		model = new(openapi3.SecuritySchemeRef)
	default:
		return nil, fmt.Errorf("unsupported OpenAPI reference context %T", context)
	}
	data, err := json.Marshal(projectRoute(value, route))
	if err != nil {
		return nil, fmt.Errorf("encode OpenAPI selection: %w", err)
	}
	if err := json.Unmarshal(data, model); err != nil {
		return nil, fmt.Errorf("parse OpenAPI selection as %T: %w", model, err)
	}
	return model, nil
}

// A projection excludes unrelated fields before typed decoding. References stop
// projection: the extractor follows them in their owning file before continuing.
func projectRoute(value any, route []string) any {
	if len(route) == 0 {
		return value
	}
	switch value := value.(type) {
	case map[string]any:
		if _, ok := value["$ref"].(string); ok {
			return value
		}
		if child, ok := value[route[0]]; ok {
			return map[string]any{route[0]: projectRoute(child, route[1:])}
		}
		return map[string]any{}
	case []any:
		index, err := strconv.Atoi(route[0])
		if err != nil || index < 0 || index >= len(value) {
			return []any{}
		}
		result := make([]any, index+1)
		result[index] = projectRoute(value[index], route[1:])
		return result
	default:
		return value
	}
}

func isSchemaModel(model any) bool {
	switch model.(type) {
	case *openapi3.Schema, *openapi3.SchemaRef:
		return true
	default:
		return false
	}
}

func isPathItemModel(model any) bool { _, ok := model.(*openapi3.PathItem); return ok }

func isReference(model any) bool {
	switch model.(type) {
	case *openapi3.PathItem, *openapi3.Schema, *openapi3.SchemaRef,
		*openapi3.ParameterRef, *openapi3.HeaderRef, *openapi3.RequestBodyRef,
		*openapi3.ResponseRef, *openapi3.ExampleRef, *openapi3.LinkRef,
		*openapi3.CallbackRef, *openapi3.SecuritySchemeRef:
		return true
	default:
		return false
	}
}

// modelValue uses actual library fields. Wrapper/union layout changes now fail
// at compile time rather than silently changing reference recognition.
func modelValue(model any) any {
	switch model := model.(type) {
	case *openapi3.SchemaRef:
		return model.Value
	case *openapi3.ParameterRef:
		return model.Value
	case *openapi3.HeaderRef:
		return model.Value
	case *openapi3.RequestBodyRef:
		return model.Value
	case *openapi3.ResponseRef:
		return model.Value
	case *openapi3.ExampleRef:
		return model.Value
	case *openapi3.LinkRef:
		return model.Value
	case *openapi3.CallbackRef:
		return model.Value
	case *openapi3.SecuritySchemeRef:
		return model.Value
	default:
		return model
	}
}

func referenceHasMetadata(model any, key string) bool {
	switch model.(type) {
	case *openapi3.ExampleRef:
		return key == "summary" || key == "description"
	case *openapi3.ParameterRef, *openapi3.HeaderRef, *openapi3.RequestBodyRef,
		*openapi3.ResponseRef, *openapi3.LinkRef, *openapi3.SecuritySchemeRef:
		return key == "description"
	default:
		return false
	}
}

// Preserve reference wrappers where JSONLookup intentionally flattens them to
// openapi3.Ref. All other traversal is delegated to the library's JSON lookup.
func childModel(model any, token string) (any, error) {
	model = modelValue(model)
	switch typed := model.(type) {
	case openapi3.Schemas:
		return typed[token], nil
	case openapi3.ParametersMap:
		return typed[token], nil
	case openapi3.Headers:
		return typed[token], nil
	case openapi3.RequestBodies:
		return typed[token], nil
	case openapi3.ResponseBodies:
		return typed[token], nil
	case openapi3.Examples:
		return typed[token], nil
	case openapi3.Links:
		return typed[token], nil
	case openapi3.Callbacks:
		return typed[token], nil
	case openapi3.SecuritySchemes:
		return typed[token], nil
	case *openapi3.Paths:
		if !strings.HasPrefix(token, "x-") {
			return typed.Value(token), nil
		}
	case *openapi3.Responses:
		if !strings.HasPrefix(token, "x-") {
			return typed.Value(token), nil
		}
	case *openapi3.Callback:
		if !strings.HasPrefix(token, "x-") {
			return typed.Value(token), nil
		}
	case openapi3.Parameters:
		index, err := strconv.Atoi(token)
		if err == nil && index >= 0 && index < len(typed) {
			return typed[index], nil
		}
	case openapi3.SchemaRefs:
		index, err := strconv.Atoi(token)
		if err == nil && index >= 0 && index < len(typed) {
			return typed[index], nil
		}
	}
	value, _, err := jsonpointer.GetForToken(model, token)
	if errors.Is(err, jsonpointer.ErrPointer) {
		// The raw field exists, but the library has no typed child for it.
		// Literal/extension payloads still come from the raw value.
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup OpenAPI model field %q: %w", token, err)
	}
	if ref, ok := value.(*openapi3.Ref); ok {
		// These model types flatten only SchemaRef children. Other occurrences
		// must be handled explicitly above rather than silently treated as data.
		switch model.(type) {
		case *openapi3.Schema, *openapi3.Parameter, *openapi3.Header, *openapi3.MediaType:
			return &openapi3.SchemaRef{Ref: ref.Ref}, nil
		default:
			return nil, fmt.Errorf("unhandled OpenAPI reference context %T at %q", model, token)
		}
	}
	return value, nil
}
