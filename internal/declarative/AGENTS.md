# kongctl Declarative Guidelines

## Identifier Constants

- Declarative resource type identifiers live in
  `internal/declarative/resources`. Planner and executor compatibility aliases
  live in `internal/declarative/planner`.
- Plan field identifiers live in `internal/declarative/planner`. Use `Field*`
  constants for plan `Fields`, `References`, required fields, and executor field
  access.
- Do not introduce new string literals for resource types, plan fields,
  tableview parent types, child loader keys, or navigator resource selectors.
- Keep user-facing help text, table headers, command aliases, API payload keys,
  JSON/YAML tags, and external schema field names as literals unless they are
  also used as an internal contract identifier.

## Declarative Defaults

- Required API fields must be explicitly stated in declarative manifests.
- `SetDefaults()` must not derive a required field from `ref`, `name`, or
  another user-supplied field.
- Only documented, literal API defaults may be applied automatically. Hidden
  cross-field defaults are prohibited.
- Existing `name`-from-`ref` fallbacks are legacy behavior, not a pattern to
  copy. Changes to those fallbacks require separately scoped compatibility
  work.
