## ADDED Requirements

### Requirement: TypeScript, JavaScript and Svelte symbols record their string literals

The TS/JS and Svelte script parsers SHALL record on each declaration entity the decoded string and template
literal values of its own source, a class excluding its methods' bodies, and each static part of a template with
substitutions as its own value. Top-level statements other than declarations and imports SHALL be recorded on the
file entity, in Svelte on the component. Values SHALL be bounded as Go's are, outside every text suffix, and no
entity ID SHALL change.

#### Scenario: A constant holds its route

- **GIVEN** `export const TRIPLES_ENDPOINT = "/graph/triples"` in a `.ts` file
- **WHEN** the file is parsed
- **THEN** `TRIPLES_ENDPOINT` records exactly `/graph/triples`

#### Scenario: A template records its static parts

- **GIVEN** a function returning `` `${base}/flowbuilder/flows` `` and another returning `` `plain\n` ``
- **WHEN** the file is parsed
- **THEN** the first records `/flowbuilder/flows` and the second records `plain` followed by a newline

#### Scenario: A method's literals stay on the method

- **GIVEN** class `Api` with field `base = "/api"` and method `load()` using `'/runs'`
- **WHEN** the file is parsed
- **THEN** `Api` records `/api` only and `load` records `/runs` only

#### Scenario: Each destructured binding holds its own default

- **GIVEN** a Svelte script with `let { endpoint = "/runs", title = "Runs" } = $props()`
- **WHEN** the file is parsed
- **THEN** `endpoint` records `/runs` and not `Runs`
- **AND** `title` records `Runs` and not `/runs`

#### Scenario: Top-level script statements go to the component

- **GIVEN** a Svelte component whose script calls `onMount(() => fetch("/x"))` at its top level and imports `"./y"`
- **WHEN** the file is parsed
- **THEN** the component records `/x` and no entity records `./y`
