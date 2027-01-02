//go:build integration

package declarative_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/executor"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/stretchr/testify/require"
)

func TestOASTagMCPToolPayload(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"manifest.yaml": `ai_gateways:
  - ref: example-gateway
    name: example-gateway
    display_name: Example gateway
    min_runtime_version: '2.1'
ai_gateway_mcp_servers:
  - ref: widget-tools
    ai_gateway: example-gateway
    name: widget-tools
    display_name: Widget tools
    type: conversion-only
    config:
      url: https://example.com
    tools:
      - name: create-widget
        description: Create a widget
        method: POST
        path: /widgets
        parameters: !oas ./openapi.yaml#paths./widgets.post.parameters
        request_body: !oas
          path: ./openapi.yaml
          extract: paths./widgets.post.requestBody
        responses: !oas ./openapi.yaml#paths./widgets.post.responses
`,
		"openapi.yaml": `openapi: 3.1.0
info: {title: Widgets, version: '1.0'}
paths:
  /widgets:
    post:
      parameters:
        - $ref: './parameters.yaml#/TraceId'
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Widget'}
      responses:
        '200':
          description: Created
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Widget'}
components:
  schemas:
    Widget: {type: object, properties: {id: {type: integer}}}
    Unused: {$ref: './missing.yaml'}
`,
		"parameters.yaml": `TraceId:
  name: X-Trace-Id
  in: header
  schema: {type: string}
`,
	}
	for name, data := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600))
	}
	set, err := loader.New().LoadFile(filepath.Join(dir, "manifest.yaml"))
	require.NoError(t, err)
	require.Len(t, set.AIGatewayMCPServers, 1)
	server := set.AIGatewayMCPServers[0]
	fields, err := server.MutablePayloadMap()
	require.NoError(t, err)
	fields[planner.FieldAIGatewayID] = "gateway-id"
	adapter := executor.NewAIGatewayMCPServerAdapter(nil)
	var create kkComps.CreateAIGatewayMCPServerRequest
	require.NoError(t, adapter.MapCreateFields(t.Context(), nil, fields, &create))
	var update kkComps.UpdateAIGatewayMCPServerRequest
	require.NoError(t, adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil))
	for _, payload := range []any{server, create, update} {
		encoded, err := json.Marshal(payload)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), `"$ref"`)
		var object map[string]any
		require.NoError(t, json.Unmarshal(encoded, &object))
		tool := object["tools"].([]any)[0].(map[string]any)
		require.Equal(
			t,
			[]any{map[string]any{"name": "X-Trace-Id", "in": "header", "schema": map[string]any{"type": "string"}}},
			tool["parameters"],
		)
		body := tool["request_body"].(map[string]any)
		schema := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"]
		require.Equal(
			t,
			map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "integer"}}},
			schema,
		)
		response := tool["responses"].(map[string]any)["200"].(map[string]any)
		require.Equal(t, schema, response["content"].(map[string]any)["application/json"].(map[string]any)["schema"])
	}
}
