# Reusing OpenAPI definitions with `!oas`

`!oas` extracts values from an OpenAPI document and expands the references
needed by the selected section. It works wherever a declarative field accepts
the extracted value's shape; scalar metadata and structured definitions are
both supported.

This example sources a gateway description and a tool description from
OpenAPI metadata. Its MCP tool also reuses parameters, a request body, and
responses. MCP tools are one application of the tag, not a restriction on it.

## Files and reference paths

- `kongctl.yaml` is the declarative manifest to pass to kongctl.
- `openapi.yaml` is the OpenAPI 3.1 entry document. It contains a local
  `#/components/schemas/Widget` reference and references external components.
- `components/parameters.yaml` defines the shared trace header. Its schema
  reference resolves relative to that file, not the manifest.
- `components/schemas.json` defines the shared string and widget schemas.
  The widget's name uses another reference within the JSON file.

The manifest shows both supported forms:

```yaml
description: !oas ./openapi.yaml#info.description
```

```yaml
request_body: !oas
  path: ./openapi.yaml
  extract: paths./widgets.post.requestBody
```

The `#` selector uses dot-separated fields; `$ref` targets use JSON Pointers.
Expansion is automatic for `!oas`. Use `!file` when references should remain
unchanged. See [file values and OpenAPI extraction][files] for version support,
sibling behavior, path boundaries, and unsupported reference features.

## Run

Configure an authenticated Konnect profile with AI Gateway access, then run
these commands from this directory:

```sh
kongctl plan -f kongctl.yaml --mode apply --output-file plan.json
kongctl apply --plan plan.json --auto-approve
kongctl plan -f kongctl.yaml --mode apply
```

The final plan should contain no changes. Pass `kongctl.yaml` explicitly;
the OpenAPI and component files are source data, not additional manifests.
Planning reads Konnect state; applying creates a gateway and an MCP server.
The upstream URL is illustrative, so this example demonstrates configuration
reuse rather than a running widget service.

Change `String.minLength` in `components/schemas.json` from `1` to `2` and
repeat the commands. The plan updates the tool's header, request schema, and
response schema without changing `kongctl.yaml`.

Remove the example resources when finished:

```sh
kongctl delete -f kongctl.yaml --auto-approve
```

[files]: ../../../declarative/files.md#extracting-openapi-content-with-oas
