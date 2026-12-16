# The entity ID of a generic type's method names the type

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:d1f6988dbb24

Track: design (an identity break; changes `entity-identity-safety` and adds a scenario to `fusion-gateway`).

## Why

#759: a Go method's ID contains its type's name, so `P.Get` and `Q.Get` in one file differ. When the type is generic the
name is left out. Two generic types in one file that each have a `Get` then share one ID: the second method is
dropped, and its callers are shown as callers of the first. Every method of a generic type, clash or not, also has no
link to its type.

Reproduced at 8231ca4. Files with a clash: none in semsource, none in semengine at our pin, but two in Go's own source
tree, and others in OpenTelemetry's metric SDK (16 shared IDs across its modules), the MCP Go SDK (4) and
`golang.org/x/net` (2). All 83 methods of semengine's generic types lack the link to their type.

## What Changes

- A method of a generic type gets the ID a plain type's method has: `...golang.method.<file>-<Type>-<Method>`. Type
  parameters are not part of it.
- It gets the link to its type that a plain type's method gets, so `code_impact` on the type lists its methods, and a document that writes
  `View.Run` can link to that method.
- No other ID changes. With a trial change, the clashes in all the code above went to zero and no new one appeared.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Use the type's bare name (recommended).** Renaming a type parameter keeps the ID. Every method of a generic type
  gets a new ID, not only those that clash, so adding a second type to a file never changes the first one's IDs.
- **Break identity once, at the next release, with a fresh store (recommended).** Whoever upgrades must stop the stack,
  delete SemSource's NATS storage and let it index again. Sources added at runtime must first be put in the config
  file, and saved entity IDs must be looked up again, because a fresh store changes all of them.
- **An upgrade without the reset is unsupported but not blocked (recommended).** It starts with no error, and the old
  entities stay beside the new ones. In a source indexed once, as in the default example config, nothing marks them:
  each such method shows up twice, the old copy looks current, and a document's link to it can disappear because the
  name now matches two methods. In a watched or re-indexed source the old copies are marked as removed at the next
  sweep (a minute by default, up to half an hour), but some caller lists and impact counts still include them.
  Refusing to start on an old store would be a new mechanism for a one-time event.
- **Change nothing else (recommended).** Methods of generic types in Go, Java, TypeScript, Python and C++ were checked
  for the same fault, and only Go has it. No other Go declaration in the code above shares an ID within a file. A receiver written in parentheses, `func (p (P)) M()`, has it too. It never
  occurs in about 34,000 files and `gofmt` removes it, but the same few lines cover it, so it is included.

## What #755 will need

Nothing more on identity, and no second reset. The ID it must link to is the one a plain type's method already gets. It
has to list generic types' methods in what a repository publishes for others, which skips them today. After this change
such a link cannot credit the wrong type's method.

## Non-goals

- Callers from other repositories (#755), and the sentence in the answer's note about them.
- Links from parameters, results and fields that use a generic type in code the type checker could not check.
- Aliasing or rewriting old IDs; a check that refuses an old store.
- `code_changes` mixing up same-named methods of different types in one file, which it already does for plain types (#761).

## Consumers

SemTeams and SemDragon agents through the MCP read tools. No payload, setting, tool or SemEngine change.
