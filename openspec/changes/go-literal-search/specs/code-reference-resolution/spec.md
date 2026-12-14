## ADDED Requirements

### Requirement: Go symbols record their string literals and struct tags

The Go parser SHALL record on each function, method, type, `var` and `const` entity the distinct string literals
inside its own declaration, unquoted, each of 1-200 bytes, at most 64 per symbol in source order; and on a struct
type, per field tag key, `key:"name"` with tag options cut, skipping the name `-`. Each value SHALL be stored under
the literal predicate of its hash bucket. A literal inside a method SHALL belong to the method, not its receiver.
No entity ID SHALL change.

#### Scenario: A function's literals are recorded once each

- **GIVEN** a function body using `"a.b"` twice and the raw string `` `c d` ``
- **WHEN** the file is parsed
- **THEN** the function records exactly `a.b` and `c d`

#### Scenario: Long and excess literals are left out

- **GIVEN** a function with a 201-byte literal and 70 distinct short literals
- **WHEN** the file is parsed
- **THEN** it records the first 64 short literals in source order and not the 201-byte one

#### Scenario: Struct tags are recorded per key without options

- **GIVEN** a struct field tagged `json:"index_interval,omitempty" schema:"type:string"` and another tagged `json:"-"`
- **WHEN** the file is parsed
- **THEN** the struct records `json:"index_interval"` and `schema:"type:string"` and nothing for `json:"-"`
