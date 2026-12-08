package oas

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/pb33f/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func extractFixture(t *testing.T, files map[string]string, selector string) (any, error) {
	t.Helper()
	root := t.TempDir()
	return Extract(filepath.Join(root, "spec.yaml"), selector, func(path string) ([]byte, error) {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil, err
		}
		data, exists := files[filepath.ToSlash(rel)]
		if !exists {
			return nil, fmt.Errorf("file not found: %s", rel)
		}
		return []byte(data), nil
	})
}

func TestExtractOperation(t *testing.T) {
	files := map[string]string{
		"spec.yaml": `openapi: 3.1.0
paths:
  /widgets: {$ref: './paths/widgets.yaml'}
components:
  schemas:
    Unused: {$ref: '#/components/schemas/Missing'}
    Recursive: {properties: {child: {$ref: '#/components/schemas/Recursive'}}}
`,
		"paths/widgets.yaml": `get:
  parameters:
    - $ref: '../components/parameters.json#/TraceId'
      description: Local description
    - $ref: '../components/parameters.json#/TraceId'
  requestBody:
    content:
      application/json:
        schema: {$ref: '../schemas.yaml#/Widget'}
        examples:
          sample:
            $ref: '../examples.yaml#/Sample'
  responses:
    '200':
      description: OK
      content:
        application/json:
          schema: {$ref: '../schemas.yaml#/Widget'}
  x-custom: {$ref: literal}
`,
		"components/parameters.json": `{"TraceId": {
 "name": "X-Trace-Id", "in": "header", "schema": {"$ref": "./schema.yaml#/trace"}
}}`,
		"components/schema.yaml": `trace: {$ref: '#/string'}
string: {type: string}`,
		"schemas.yaml": `Widget:
  type: object
  properties:
    id: {type: integer}
    '$ref': {type: string}
  example: {$ref: literal}
  default: {$ref: literal}
`,
		"examples.yaml": `Sample:
  value: {$ref: literal}
`,
	}
	result, err := extractFixture(t, files, "paths./widgets.get")
	require.NoError(t, err)
	operation := result.(map[string]any)
	parameters := operation["parameters"].([]any)
	require.Equal(t, map[string]any{
		"name": "X-Trace-Id", "in": "header", "description": "Local description",
		"schema": map[string]any{"type": "string"},
	}, parameters[0])
	require.NotContains(t, parameters[1], "description")
	require.Equal(t, map[string]any{"$ref": "literal"}, operation["x-custom"])
	content := operation["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	require.Equal(
		t,
		map[string]any{"sample": map[string]any{"value": map[string]any{"$ref": "literal"}}},
		content["examples"],
	)
	schema := content["schema"].(map[string]any)
	require.Equal(t, map[string]any{"$ref": "literal"}, schema["example"])
	require.Equal(t, map[string]any{"$ref": "literal"}, schema["default"])
	require.Equal(t, map[string]any{"type": "string"}, schema["properties"].(map[string]any)["$ref"])
	response := operation["responses"].(map[string]any)["200"].(map[string]any)
	responseContent := response["content"].(map[string]any)["application/json"].(map[string]any)
	responseSchema := responseContent["schema"]
	require.Equal(t, schema, responseSchema)
	// Extraction can navigate a referenced ancestor without visiting other operations.
	files["paths/widgets.yaml"] += "post: {parameters: [{$ref: './missing.yaml'}]}\n"
	result, err = extractFixture(t, files, "paths./widgets.get.parameters.0.schema.type")
	require.NoError(t, err)
	require.Equal(t, "string", result)
}

func TestSchemaSiblingsPreserveConstraints(t *testing.T) {
	for _, version := range []string{"3.0.4", "3.1.1"} {
		t.Run(version, func(t *testing.T) {
			files := map[string]string{"spec.yaml": "openapi: " + version + `
components:
  schemas:
    Base: {type: string, minLength: 2, maxLength: 8}
    Short:
      $ref: '#/components/schemas/Base'
      minLength: 1
      maxLength: 3
      allOf: [{pattern: '^a'}]
`}
			result, err := extractFixture(t, files, "components.schemas.Short")
			require.NoError(t, err)
			data, err := json.Marshal(result)
			require.NoError(t, err)
			var schema openapi3.Schema
			require.NoError(t, json.Unmarshal(data, &schema))
			require.NoError(t, schema.VisitJSON("abc"))
			if version == "3.0.4" {
				require.NoError(t, schema.VisitJSON("bbbb"))
				require.Equal(
					t,
					map[string]any{"type": "string", "minLength": float64(2), "maxLength": float64(8)},
					result,
				)
			} else {
				require.Error(t, schema.VisitJSON("a"))
				require.Error(t, schema.VisitJSON("abcd"))
				require.Error(t, schema.VisitJSON("bbb"))
			}
		})
	}
}

func TestSchemaUnevaluatedPropertiesScope(t *testing.T) {
	result, err := extractFixture(t, map[string]string{"spec.yaml": `openapi: 3.1.0
components:
  schemas:
    Base: {type: object, properties: {id: {type: integer}}}
    Closed: {$ref: '#/components/schemas/Base', unevaluatedProperties: false}
`}, "components.schemas.Closed")
	require.NoError(t, err)
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	require.NoError(t, compiler.AddResource("https://example.com/expanded.json", result))
	schema, err := compiler.Compile("https://example.com/expanded.json")
	require.NoError(t, err)
	require.NoError(t, schema.Validate(map[string]any{"id": float64(1)}))
	require.Error(t, schema.Validate(map[string]any{"id": float64(1), "extra": true}))
}

func TestReferencePointers(t *testing.T) {
	files := map[string]string{"spec.yaml": `openapi: 3.1.0
components:
  schemas:
    Escaped: {$ref: '#/keys/a~1b~0c%20d'}
    Array: {$ref: '#/array/0'}
    Whole: {$ref: './whole.json'}
    Boolean: {$ref: '#/boolean'}
keys:
  'a/b~c d': {type: boolean}
array: [{type: integer}]
boolean: false
`, "whole.json": `{"type":"object"}`}
	for name, expected := range map[string]any{
		"Escaped": map[string]any{"type": "boolean"}, "Array": map[string]any{"type": "integer"},
		"Whole": map[string]any{"type": "object"}, "Boolean": false,
	} {
		result, err := extractFixture(t, files, "components.schemas."+name)
		require.NoError(t, err)
		require.Equal(t, expected, result)
	}
}

func TestExtractErrors(t *testing.T) {
	tests := []struct{ name, content, selector, want string }{
		{"version", `openapi: 3.2.0`, "paths", "unsupported OpenAPI version"},
		{"not OpenAPI", `value: hello`, "value", "unsupported OpenAPI version"},
		{"bad YAML", `openapi: [`, "paths", "parse OpenAPI file"},
		{"missing selector", `openapi: 3.1.0`, "", "requires an extract path"},
		{"missing field", `openapi: 3.1.0`, "paths", "path not found"},
		{"dialect", `openapi: 3.1.0
jsonSchemaDialect: custom`, "paths", "unsupported jsonSchemaDialect"},
		{"self cycle", `openapi: 3.1.0
components: {schemas: {A: {$ref: '#/components/schemas/A'}}}`, "components.schemas.A", "circular OpenAPI $ref"},
		{"nested cycle", `openapi: 3.1.0
components:
  schemas:
    A: {properties: {child: {$ref: '#/components/schemas/A'}}}
`, "components.schemas.A", "circular OpenAPI $ref"},
		{"external cycle", `openapi: 3.1.0
components: {schemas: {A: {$ref: './other.yaml#/A'}}}`, "components.schemas.A", "circular OpenAPI $ref"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := extractFixture(
				t,
				map[string]string{
					"spec.yaml":  tt.content,
					"other.yaml": `A: {$ref: './spec.yaml#/components/schemas/A'}`,
				},
				tt.selector,
			)
			require.ErrorContains(t, err, tt.want)
		})
	}
	for _, tt := range []struct{ ref, want string }{
		{"#/missing", "path not found"},
		{"./missing.yaml", "file not found"},
		{"https://example.com/spec.yaml", "only local"},
		{"//example.com/spec.yaml", "only local"},
		{"/spec.yaml", "only local"},
		{"file:spec.yaml", "only local"},
		{"spec.yaml?", "only local"},
		{"#named", "anchors are not supported"},
		{"#/bad~2escape", "invalid JSON Pointer escape"},
		{"#/array/01", "invalid array index"},
		{"#/array/-1", "invalid array index"},
		{"#/scalar", "must resolve to an object"},
	} {
		t.Run(tt.ref, func(t *testing.T) {
			content := "openapi: 3.1.0\ncomponents: {schemas: {A: {$ref: '" + tt.ref + "'}}}\narray: [{}]\nscalar: hello"
			_, err := extractFixture(t, map[string]string{"spec.yaml": content}, "components.schemas.A")
			require.ErrorContains(t, err, tt.want)
			require.ErrorContains(t, err, "spec.yaml")
		})
	}
	for _, key := range []string{"$id", "$anchor", "$dynamicRef", "$dynamicAnchor", "$schema"} {
		t.Run(key, func(t *testing.T) {
			content := "openapi: 3.1.0\ncomponents: {schemas: {A: {" + key + ": unsupported}}}"
			_, err := extractFixture(t, map[string]string{"spec.yaml": content}, "components.schemas.A")
			require.ErrorContains(t, err, "unsupported schema")
		})
	}
}

func TestExpansionLimits(t *testing.T) {
	nested := strings.Repeat("[", maxDepth+1) + "0" + strings.Repeat("]", maxDepth+1)
	_, err := extractFixture(t, map[string]string{"spec.yaml": "openapi: 3.1.0\nx-data: " + nested}, "x-data")
	require.ErrorContains(t, err, "expansion limit")
	values := "[" + strings.Repeat("0,", maxValues) + "0]"
	_, err = extractFixture(t, map[string]string{"spec.yaml": "openapi: 3.1.0\nx-data: " + values}, "x-data")
	require.ErrorContains(t, err, "expansion limit")
}

func TestHeaderAndSchemaContexts(t *testing.T) {
	result, err := extractFixture(t, map[string]string{"spec.yaml": `openapi: 3.1.0
paths:
  /widgets:
    get:
      responses:
        '200':
          description: OK
          headers:
            Trace:
              $ref: '#/components/headers/Trace'
              description: Local header
components:
  headers:
    Trace:
      description: Shared header
      schema:
        type: object
        additionalProperties: {$ref: '#/components/schemas/Item'}
        unevaluatedProperties: {$ref: '#/components/schemas/Item'}
        properties:
          nested:
            prefixItems: [{$ref: '#/components/schemas/Item'}]
            if: {$ref: '#/components/schemas/Item'}
            then: {const: {$ref: literal}}
        enum: [{$ref: literal}]
  schemas:
    Item: {type: integer}
`}, "paths./widgets.get.responses")
	require.NoError(t, err)
	response := result.(map[string]any)["200"].(map[string]any)
	header := response["headers"].(map[string]any)["Trace"].(map[string]any)
	require.Equal(t, "Local header", header["description"])
	schema := header["schema"].(map[string]any)
	require.Equal(t, map[string]any{"type": "integer"}, schema["additionalProperties"])
	require.Equal(t, map[string]any{"type": "integer"}, schema["unevaluatedProperties"])
	nested := schema["properties"].(map[string]any)["nested"].(map[string]any)
	require.Equal(t, []any{map[string]any{"type": "integer"}}, nested["prefixItems"])
	require.Equal(t, map[string]any{"type": "integer"}, nested["if"])
	require.Equal(t, map[string]any{"const": map[string]any{"$ref": "literal"}}, nested["then"])
	require.Equal(t, []any{map[string]any{"$ref": "literal"}}, schema["enum"])
}

func TestReferenceMetadataVersions(t *testing.T) {
	for _, version := range []string{"3.0.4", "3.1.0"} {
		result, err := extractFixture(t, map[string]string{"spec.yaml": "openapi: " + version + `
components:
  parameters:
    Shared: {name: trace, in: header, description: Shared, schema: {type: string}}
    Local: {$ref: '#/components/parameters/Shared', description: Local, required: true, summary: Ignored}
`}, "components.parameters.Local")
		require.NoError(t, err)
		object := result.(map[string]any)
		require.NotContains(t, object, "required")
		require.NotContains(t, object, "summary")
		expected := "Shared"
		if version == "3.1.0" {
			expected = "Local"
		}
		require.Equal(t, expected, object["description"])
	}
}

func TestScopedExtractionFailures(t *testing.T) {
	for _, tt := range []struct{ content, selector, want string }{
		{`openapi: 3.1.0
paths: {/widgets: {$ref: '#/components/pathItems/Widgets', summary: Ambiguous}}
components: {pathItems: {Widgets: {get: {parameters: []}}}}`, "paths./widgets.get", "path item $ref siblings"},
		{`openapi: 3.1.0
components:
  schemas:
    A: {$ref: '#/components/schemas/B', maxLength: 3}
    B: {type: string}
`, "components.schemas.A.type", "cannot navigate"},
		{`openapi: 3.1.0
components: {schemas: {A: {$ref: 1}}}`, "components.schemas.A", "must be a string"},
		{`openapi: 3.1.0
components: {schemas: {A: {$ref: '#/container/child'}}}
container: {$id: scoped, child: {type: string}}`, "components.schemas.A", "unsupported schema keyword $id"},
	} {
		_, err := extractFixture(t, map[string]string{"spec.yaml": tt.content}, tt.selector)
		require.ErrorContains(t, err, tt.want)
	}
}

func TestDocumentReadReuse(t *testing.T) {
	reads := 0
	result, err := Extract("spec.yaml", "components.schemas", func(string) ([]byte, error) {
		reads++
		return []byte(`openapi: 3.1.0
components:
  schemas:
    A: {$ref: '#/components/schemas/Base'}
    B: {$ref: '#/components/schemas/Base'}
    Base: {type: string}
`), nil
	})
	require.NoError(t, err)
	require.Equal(t, 1, reads)
	require.Equal(t, map[string]any{
		"A": map[string]any{
			"type": "string",
		}, "B": map[string]any{"type": "string"}, "Base": map[string]any{"type": "string"},
	}, result)
}
