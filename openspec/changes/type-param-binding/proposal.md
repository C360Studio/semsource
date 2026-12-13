# Code graph: a type-parameter name never binds to another declaration

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:cdd9d86b60d9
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
  function's plus an enclosing class or interface's; Python a PEP 695 `def`'s plus an enclosing `class`'s, and an
  active module-level TypeVar (decision three). Binders are read at the declaration and its enclosing scopes.
- A reference (field, parameter, result, alias) whose written base name is in scope gets no edge: it is dropped,
  not turned into an inert marker. `[]T`, `*T`, `List<T>`, `T[]` and `list[T]` go through the same base name.
- A genuine use of the same name keeps its edge: a declared `T` used where no binder named `T` is in scope,
  including inside a generic function whose binder has another name (`func Real[U any](v T) U`). A constraint or
  bound (`[T Stringer]`, `<T extends Base>`) keeps whatever edges it has today.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A type-parameter use gives no edge, not an inert marker.** Today `U` stores a dangling
  `parameter -> golang.type.a-go-U`. Recommended. The alternative keeps it, which a later declaration of `U` in
  the file would turn into a wrong edge again.
- **Existing stores are corrected by a clean reseed at beta.18 (#674), not in place.** Identity is unchanged, but
  the first index after a restart does not reconcile, and SemEngine keeps a predicate the payload omits (beta.13
  note, "Why an in-place upgrade is not enough"): `Box`, whose only `references` was `T`, keeps the wrong edge
  until its file is edited. Recommended: #674's release note names the beta.13 procedure (remove only
  `nats-data`, keep retained sources in the mounted config, reboot, wait for ready, re-resolve saved handles),
  the mini moves that way, and this PR posts it on #674. The alternative leaves some wrong edges in place.
- **A direct module-level `typing` TypeVar binding counts as a binder while it is active.** With
  `T = TypeVar("T")`, `def identity(x: T) -> T`, then a later `class T`, the bare name builds the file's class
  ID (`source/ast/python/parser.go:831-834`) and no import binding stops it, so both edges hit the later class.
  For `T = TypeVar(...)` with `TypeVar` imported from `typing` (or `typing.TypeVar`), signature edges to `T` are
  suppressed from that assignment until a later `class T` rebinds it, in the existing source-order walk; tested
  with `identity` and a later `real` together. Recommended (judge ruling, PR #719). No file-wide blacklist, which
  would lose `real`, and no general evaluator: aliases and re-exports of `TypeVar` stay out of scope.

## Non-goals

No traversal change (`parameter_of`/`returned_by` resume in #655), Go call-edge change, checker or type-checked
provider (#712 is Go's), C/C++ or Rust change, or generic receiver edge (Go generic receivers store none today).

## Consumers

`code_impact` and `code_context` readers of `references`; #655's `parameter_of`/`returned_by`; the beta.18 regrade.
