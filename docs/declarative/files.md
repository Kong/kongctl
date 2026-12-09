# File values and path boundaries

[Declarative configuration](../declarative.md)

Read this page when loading text or structured values with `!file`, or resolving
file paths and base directory errors.

## Loading File Content to YAML Fields

Load the entire content of a file as a string:

```yaml
apis:
  - ref: users-api
    name: "Users API"
    description: !file ./docs/api-description.md
```
All file paths are resolved relative to the directory containing the
configuration file:

```
project/
├── config.yaml          # Main config file
├── specs/
│   ├── users-api.yaml
│   └── products-api.yaml
└── docs/
    └── descriptions.txt
```

In `config.yaml`:

```yaml
apis:
  - ref: users-api
    name: !file ./specs/users-api.yaml#info.title
    description: !file ./docs/descriptions.txt
```

Supported file types: Any text file (`.txt`, `.md`, `.yaml`, `.json`, etc.)

### Security Features

**Path Traversal Prevention**: Absolute paths are blocked. Relative paths may
include `..`, but the resolved path must stay within the base directory
boundary. By default, the boundary is the root of each `-f` source (file: its
parent dir, dir: the directory itself). For stdin and URL sources, the boundary
defaults to the current working directory. Set the base directory with
`--base-dir` or `konnect.declarative.base-dir`
(`KONGCTL_<PROFILE>_KONNECT_DECLARATIVE_BASE_DIR`, for example
`KONGCTL_DEFAULT_KONNECT_DECLARATIVE_BASE_DIR`). When URL sources are loaded
with `--remote-file-save-dir`, subsequent relative paths are resolved like
normal file sources from the save directory.

```yaml
# ❌ These will fail with security errors
description: !file /etc/passwd
```

```yaml
# ❌ This will fail if it resolves outside the base directory
config: !file ../../../sensitive/file.yaml
```

```yaml
# ✅ These are allowed (if they stay within the base directory)
description: !file ../docs/description.txt
config: !file ./config/settings.yaml
```

**File Size Limits**: Files are limited to 10MB.

### Performance Features

**File Caching**: Files are cached during a single execution to improve
performance:

```yaml
apis:
  - ref: api-1
    name: !file ./common.yaml#api.name        # File loaded and cached
    description: !file ./common.yaml#api.desc # Uses cached version
  - ref: api-2
    description: !file ./common.yaml#api.desc       # Uses cached version
```

### Value Extraction

You can extract specific values from structured data loaded from the `file` tag
with this hash (`#`) notation:

```yaml
apis:
  - ref: users-api
    name: !file ./specs/openapi.yaml#info.title # loads info.title field from the openapi.yaml file
    description: !file ./specs/openapi.yaml#info.description
    version: !file ./specs/openapi.yaml#info.version

    versions:
      - ref: v1
        spec: !file ./specs/openapi.yaml
```

Alternatively values can be extracted using this map format:

```yaml
apis:
  - ref: products-api
    name: !file
      path: ./specs/products.yaml
      extract: info.title
    labels:
      contact: !file
        path: ./specs/products.yaml
        extract: info.contact.email
```

### Extracting OpenAPI content with `!oas`

Use `!oas` to extract OpenAPI definitions for MCP tool `parameters`,
`request_body`, and `responses`, expanding the references they need:

```yaml
ai_gateway_mcp_servers:
  - ref: widget-tools
    ai_gateway: example-gateway
    name: widget-tools
    display_name: Widget tools
    type: conversion-only
    config:
      url: https://example.com
    tools:
      - name: list-widgets
        method: GET
        path: /widgets
        parameters: !oas ./openapi.yaml#paths./widgets.get.parameters
        responses: !oas
          path: ./openapi.yaml
          extract: paths./widgets.get.responses
```

A runnable [OpenAPI extraction example][oas-example] includes shared YAML and
JSON components and commands for planning, applying, and updating them.

[oas-example]: ../examples/declarative/oas/README.md

Both forms require a path and extraction selector. `!oas` supports OpenAPI
3.0.x and 3.1.x entry documents in YAML or JSON. It parses the source but does
not perform full-document OpenAPI validation. Only selected content and
references on its extraction route are expanded; unrelated broken references
and recursive schemas do not block extraction. The resulting kongctl manifest
still undergoes normal declarative validation. `!file` keeps its existing
behavior and does not expand references.

The `extract` selector uses dot-separated field names and numeric array
indexes. Field names containing dots cannot be selected with this syntax.
References use URI/JSON Pointer syntax, such as
`#/components/parameters/TraceId` or `./parameters.yaml#/TraceId`. Pointer
segments use `/`; `~1` escapes `/`, `~0` escapes `~`, and URI percent escapes
are supported. References can select array elements or entire component files.
External component files may contain YAML or JSON without an OpenAPI header;
they are interpreted using the entry document's version.

Relative references resolve from the file containing each reference. All
files must remain within the configured base directory, including symlink
targets, and be regular files of at most 10MB. Absolute paths and remote
references are rejected. Parsed source documents are reused across `!oas` tags
in the same manifest.
The cache retains at most 128 documents and 32MB of source input, evicting older
entries when necessary. Returned values are independent copies. The processor
does not scan directories or fetch URLs. Each extraction is limited to
128 documents, 32MB of total input, 256 nesting/reference levels, and 100,000
visited values.

OpenAPI structure determines which `$ref` values are expanded. Literal data
inside examples, defaults, enums, and extension payloads is preserved. An
Example Object reference is expanded, but `$ref` inside its `value` is literal.
For OpenAPI 3.0 Reference Objects, sibling fields are ignored. For 3.1 Reference
Objects, applicable `summary` and `description` fields override the target;
other siblings are ignored. For 3.1 schemas, sibling constraints are preserved
and the expanded target is added to `allOf`, rather than overwriting fields.
Path Item references with siblings are rejected because their combination is
ambiguous. To navigate through a 3.1 schema reference with siblings, select its
containing schema instead.

This initial implementation supports file-relative JSON Pointer references, not
schema `$id` base changes, anchors, or dynamic references. Encountering `$id`,
`$anchor`, `$dynamicRef`, or `$dynamicAnchor` in selected schemas fails
explicitly. Custom schema dialects are rejected; the standard OpenAPI 3.1 and
JSON Schema 2020-12 dialects are accepted. Swagger 2.0 and OpenAPI 3.2 are not
supported.

Missing files or targets, malformed pointers, and reference cycles cause clear
loading errors. Cycle errors include the reference chain. Recursive schemas
reachable from the extraction are rejected because they cannot be fully
inlined. Nested kongctl tags inside loaded OpenAPI files are not evaluated.

<a id="principal-csv"></a>

## Principal collections from CSV

Use `!csv` for a directory's `principals` collection, or grouped
`identity.principals`. Its mapping requires `path` and an explicit
`metadata_mode: merge` or `sync`:

```yaml
identity:
  directories:
    - ref: default-directory
      _external:
        selector:
          matchFields:
            name: default
      principals: !csv
        path: principals.csv
        metadata_mode: merge
```

CSV rows declare managed principals and supported children using normal
ownership and sync rules. Paths follow the same boundaries as `!file`. Blank
cells preserve fields; JSON cells express maps and child collections. Embedded
YAML tags, templates and deferred sources are rejected. This does not execute
the platform's org-chart importer or construct its reporting hierarchy.
Validate locally with `kongctl inspect id principal csv --help`; see the
[CSV example][identity-csv] for the manifest and input file.

[identity-csv]: ../examples/declarative/identity/principal-csv.yaml
