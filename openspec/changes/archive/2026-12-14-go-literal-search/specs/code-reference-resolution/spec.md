## ADDED Requirements

### Requirement: Go symbols record their string literals and struct tags

The Go parser SHALL record on each function, method, type, `var` and `const` entity the string literals of its own
declaration, field tags excluded, and on a struct type each field tag key as `key:"name"` with options cut, skipping
`-` and empty names. Values SHALL be deduplicated after normalization, then bounded once in source order to 1-200
bytes and 64 per symbol, outside every text suffix. A multi-name `var` or `const` name SHALL take only its own
initializer. No entity ID SHALL change.

#### Scenario: A function's literals are recorded once each

- **GIVEN** a function body using `"a.b"` twice and the raw string `` `c d` ``
- **WHEN** the file is parsed
- **THEN** the function records exactly `a.b` and `c d`

#### Scenario: Long and excess literals are left out

- **GIVEN** a function with a 201-byte literal and 70 distinct short literals
- **WHEN** the file is parsed
- **THEN** it records the first 64 short literals in source order and not the 201-byte one

#### Scenario: Struct tags are recorded per key, never raw

- **GIVEN** a struct field tagged `json:"index_interval,omitempty" schema:"type:string"` and another tagged `json:"-"`
- **WHEN** the file is parsed
- **THEN** the struct records exactly `json:"index_interval"` and `schema:"type:string"`
- **AND** neither the raw composite tag nor `json:"-"` is recorded

#### Scenario: Each name keeps its own initializer

- **GIVEN** `var a, b = "x", "y"`
- **WHEN** the file is parsed
- **THEN** `a` records `x` only and `b` records `y` only

#### Scenario: A method's literals stay on the method

- **GIVEN** method `(T) M` using `"m"` and type `T` holding no literal
- **WHEN** the file is parsed
- **THEN** `M` records `m` and `T` records nothing
