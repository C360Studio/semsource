# Code graph: a type-parameter name never binds to another declaration

Approved-by:
Track: quick (fixes four parsers to meet an existing Requirement of one capability, `code-reference-resolution`;
adds no Requirement, exported surface, boot or durability path, or gate file).

## Why

#718, from the owner's ruling "#655: option C" (PR #691). A name bound as a type parameter resolves to an unrelated
declaration of the same name, which breaks "Unresolvable references never produce a wrong edge" and blocks #655's
`parameter_of`/`returned_by`. Reproduced at `8cf9331` with each parser's `ParseFile`, beside a declared `T`:

- Go: `type Box[T any] struct{ v T }` stores `Box references struct T` (walked by `code_impact` today);
  `func Identity[T any](v T) T` stores `parameter` and `returns` to `struct T`.
- Java: `<T> T identity(T x)` stores both to `class T`; inside `class Box<T>`, field `T v` and `T get()` do too.
- TypeScript: `function identity<T>(x: T): T` and a method of `class Box<T>` store both to `class T`.
- Python: `def identity[T](x: T) -> T` and a method of `class Box[T]` store both to `class T`.

## What Changes

- Each parser keeps the type-parameter names in scope while it extracts a declaration: Go a function's and a
  receiver's (`func (b Box[U])`) and a generic type's for its fields and underlying type; Java a method's or
  constructor's plus every enclosing class, interface or record's; TypeScript a function's, method's or arrow
  function's plus an enclosing class or interface's; Python a PEP 695 `def`'s plus an enclosing `class`'s.
- A reference (field, parameter, result, alias) whose written base name is in scope gets no edge: it is dropped,
  not turned into an inert marker. `[]T`, `*T`, `List<T>`, `T[]` and `list[T]` go through the same base name.
- A genuine use of the same name keeps its edge: a declared `T` used where no binder named `T` is in scope,
  including inside a generic function whose binder has another name (`func Real[U any](v T) U`).
- A constraint or bound (`[T Stringer]`, `<T extends Base>`) keeps its own edges, if it has them today.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A type-parameter use gives no edge, not an inert marker.** Today an unbound-elsewhere `U` stores
  `parameter -> golang.type.a-go-U`, which the engine drops as dangling. Dropping it at extraction is the same
  answer with less stored. Recommended. The alternative keeps the dangling target, which a later declaration of
  `U` in the file would turn into a wrong edge again.
- **Existing stores are corrected by a clean reseed at beta.18 (#674), not in place.** Identity is unchanged, so
  an in-place upgrade republishes every file, but the first index after a restart does not reconcile, and
  SemEngine replaces a predicate the payload carries while keeping one it omits (beta.13 note, "Why an in-place
  upgrade is not enough"). So `Box`, whose only `references` was `T`, keeps the wrong edge until a later edit of
  its file; an entity with another genuine edge of that predicate loses it on first boot. Recommended: #674's
  release note says the upgrade needs the beta.13-style reset (remove only `nats-data`, reboot, wait for ready),
  and the mini moves to beta.18 that way; this PR posts that requirement on #674. The alternative upgrades in
  place and leaves some wrong edges until each file changes.
- **Old-style Python `T = TypeVar("T")` is out of scope.** It is a real module variable, and the resolver builds a
  class ID for it, which matches no entity, so it stays inert today. Recommended; reopen only if a corpus shows a
  wrong edge from it.

## Non-goals

No traversal change: `parameter_of` and `returned_by` resume in #655. No Go call-edge change (calls on a value of
type-parameter type). No checker or type-checked provider (#712 is the Go one). No C/C++ or Rust change. No
generic receiver edge (Go generic receivers store none today).

## Consumers

`code_impact` and `code_context` readers of `references`; #655's `parameter_of`/`returned_by`; the beta.18 regrade.
