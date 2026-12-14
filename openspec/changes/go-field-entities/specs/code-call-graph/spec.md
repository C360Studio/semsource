## ADDED Requirements

### Requirement: Exported Go struct fields are entities

The Go parser SHALL mint one `field` entity for each exported, named field of a top-level struct type declaration:
title the field's name, signature `Name Type`, its doc or line comment, its file as container, and the ID
`<authority>.<system>.golang.field.<path>-<Struct>-<Field>`. Blank, embedded and unexported fields, and fields of a
nested anonymous struct type, SHALL get none. Other entities' IDs and edges SHALL be unchanged.

#### Scenario: A config field

- **GIVEN** `config/config.go` declaring `type Config` with the fields `SourceRoots []string` (tagged
  `json:"source_roots"`), `secret string`, an embedded `Base`, `_ int`, and `Inner struct{ X int }`
- **THEN** the file yields field entities `SourceRoots` and `Inner` and no other; `SourceRoots` has an ID ending
  `golang.field.config-config-go-Config-SourceRoots` and signature `SourceRoots []string`

#### Scenario: Existing IDs and edges are unchanged

- **THEN** every entity the file yielded before this change has the same ID and the same edges

## MODIFIED Requirements

### Requirement: Checked Go edges target only indexed declarations

A checked edge SHALL target only a package-level declaration or method mapping to a minted entity by file, start
line and name, or a field whose origin name's file, line and column match a field entity; an unmatched field gets no
edge. Another indexed repository's declaration SHALL map as calls do, except a field. No checked edge SHALL target
a local, parameter, builtin or unindexed module; a pair linked by `references` or `embeds` SHALL get no `uses`
edge; IDs SHALL NOT change.

#### Scenario: Nothing outside the index

- **GIVEN** a checked function that reads a local, a parameter, an unexported struct field, `len` and a
  standard-library constant
- **THEN** it gains no checked edge for any of them, and every entity ID equals the hand pass's

#### Scenario: Reads and writes of an exported field

- **GIVEN** a checked package where `mcpConfig` reads `cfg.SourceRoots`, `newConfig` builds
  `Config{SourceRoots: r}`, `wrap` reads `w.SourceRoots` through an embedded `Config`, and `box` reads `b.Val` of a
  `Box[string]` whose generic declaration has the exported field `Val`
- **THEN** `mcpConfig`, `newConfig` and `wrap` each have a `code.relationship.uses` edge to the `SourceRoots` field
  entity, and `box` to the `Val` field entity

#### Scenario: A field sharing a line and name with another declaration

- **GIVEN** a checked package declaring `type T struct{ T int }`, `func read(x T) int { return x.T }`, and on one
  line `type Outer struct{ X int; Inner struct{ X int } }` with `func get(o Outer) int { return o.X + o.Inner.X }`
- **THEN** `read` has a `uses` edge to the field `T.T` and still references the type `T`, and `get` has a `uses`
  edge to the field `Outer.X` and none for the inner `X`

#### Scenario: A field in a package that does not type-check

- **GIVEN** a package with a type error whose function reads an exported field
- **THEN** the field entity exists and no edge targets it

