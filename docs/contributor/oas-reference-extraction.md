# OpenAPI extraction implementation notes

Issue: [#2942](https://github.com/Kong/kongctl/issues/2942).
User interface and supported subset: [file values](../declarative/files.md).

## Library experiments

The repository already depends indirectly on kin-openapi v0.153.0 and
libopenapi v0.44.0. An executable probe used a small OpenAPI 3.1 document with a
valid operation and an unrelated schema referencing a missing component.

- kin-openapi `Loader.LoadFromData` failed resolving the unrelated component.
- libopenapi `BuildV3Model` also failed on that component and emitted an error
  through its default logger.
- A kin-openapi `SchemaRef` JSON round trip preserved the probe's `maxLength`
  sibling and literal example payload, but retained the reference itself.
- libopenapi's documented ordinary inline bundling is insufficient by itself:
  local references can remain in the result.

Neither full-document loading entry point directly provides scoped extraction
with the required error behavior. The implementation uses kin-openapi's model
as structural context and a focused extraction adapter over raw YAML/JSON
values. The model identifies reference-capable objects, schema children, and
literal payloads. The adapter owns extraction, bounded file reads, JSON Pointer
lookup, cycle detection, and version-specific expansion. It does not call the
library's eager full-document loader or full-document validator.

Raw values preserve explicit fields and examples without normalization through
model serialization. The model adapter handles reference wrappers, embedded
Header/Parameter fields, map-like Paths/Responses/Callbacks, and boolean/schema
unions. Changes to the pinned library should retain the context tests.

## Verification and rule decisions

Focused tests cover referenced Path Item ancestors, multi-file component
chains, local references, escaped pointers, arrays, whole-file references,
boolean schemas, shared targets, and preservation of literal `$ref` keys in
examples, defaults, enums, const values, and extensions. Unrelated missing
components and recursive schemas do not block extraction. An integration test
loads MCP parameters, request bodies, and responses through manifest validation
and create/update SDK payload mapping without making API calls.

OpenAPI 3.0 Reference Object siblings are ignored. OpenAPI 3.1 Reference Object
metadata is applied only when the target object supports that field. Schema
siblings retain their original scope, with the expanded target appended to
`allOf`. Tests check conflicting length constraints and existing composition
using a schema evaluator. The pinned kin-openapi evaluator did not enforce
`unevaluatedProperties` in the probe. That regression test instead uses the
already pinned pb33f/jsonschema Draft 2020-12 evaluator to verify that properties
from the expanded target are accepted and unevaluated properties are rejected.

Path Item references with siblings are rejected because their combination is
ambiguous. Navigating below a 3.1 schema reference with siblings is rejected;
selecting the containing schema preserves both sets of constraints instead.
Schema identifiers, anchors, dynamic references, and custom dialects are
explicitly unsupported in this first version. Unsupported schema scope on an
ancestor of a pointer target is checked before extracting that target.

The file adapter reuses existing directory and symlink checks and bounded
regular-file reading. Tests exercise traversal, symlink escapes, oversized
files, and directories. There is no default library filesystem or HTTP reader,
so extraction cannot scan directories or initiate network requests.

Each extraction caches parsed documents by resolved path. Repeated references
read a document once; independent extractions have independent state. Input
bytes, document count, reference/nesting depth, and visited values are bounded.
Tests exercise nesting and work limits, cycles, missing targets, and malformed
references. Shared targets are expanded into independent output values.

This is `$ref` expansion, not a general OpenAPI bundler or schema simplifier.
Other URI-valued fields such as Link `operationRef` and discriminator mappings
are not rewritten. AllOf compositions remain compositions; they are not merged
into a single schema. Swagger 2.0 and OpenAPI 3.2 remain outside this change.

## Sources

- [OpenAPI 3.1 reference rules][oas]
- [libopenapi bundling documentation][bundling]
- [kin-openapi Loader API][loader]

[oas]: https://spec.openapis.org/oas/v3.1.0.html#reference-object
[bundling]: https://pb33f.io/libopenapi/bundling/
[loader]: https://pkg.go.dev/github.com/getkin/kin-openapi/openapi3#Loader
