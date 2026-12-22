# Code edges by language — what `code_impact` can actually answer

`code_impact` answers *"what breaks if I change this?"* That is the highest-value
question an agent asks of a codebase it did not write, and it is a large part of
why SemSource exists. It is also the capability that varies most by language, and
the variation is invisible from the outside: a language with no edges returns a
clean, confident, **empty** answer.

This page tracks that variation so the gap is a known quantity rather than a
discovery. Derived from the parsers in `source/ast/*`, verified against a live
stack — not from intent.

## The matrix

Relationship fields each parser populates. A field only produces a graph edge when
its value is a resolvable **entity ID**; a raw name dangles and is dropped.

| Language | Calls | Extends | Implements | Embeds | References | Returns / Params / Receiver | Resolution strategy |
| --- | :-: | :-: | :-: | :-: | :-: | :-: | --- |
| **Go** | ✅ | — | partial | ✅ | ✅ | ✅ | `typeNameToEntityID` — package ↔ directory is deterministic; method calls and implementers partial, see below |
| **Java** | ✅ | ✅ | ✅ | — | ✅ | ✅ | declared receiver types + `resolveClass`; ancestor walk for inherited methods |
| **Python** | ✅ | ✅ | — | — | ✅ | ✅ | `typeNameToEntityID` — module ↔ file is deterministic |
| **TypeScript/JS** | ❌ | ✅ | ✅ | — | ❌ | ✅ | `hierarchyRefID` via import specifiers |
| **Svelte** | ❌ | — | — | — | ❌ | — | none — components, not a symbol graph |
| **Rust** | partial | — | ✅ (impl blocks) | — | impl blocks | ❌ | module tree and `use` lookup per crate, see below |
| **C++** | ❌ | ✅ | — | — | ❌ | ❌ | `ResolveTypeRefs` — **post-parse index**, see below |
| **C** | ❌ | n/a | n/a | n/a | ❌ | ❌ | none — no inheritance to resolve |

**Read the Calls column carefully.** Go, Python, and now Java emit call edges.
**TypeScript, C, and C++ still do not** — for those three, `code_impact` answers
from *type hierarchy alone*: a method called by fifty others reports the callers
it inherits from, not the callers that invoke it. That is a much narrower question
than the tool's name suggests, and it remains the largest gap in this table.

## How Go resolves calls, and what it drops

A call to a package function resolves by name: in the same package (any file of the
directory) or, through an import, in another package of the same source root. Anything
imported from outside the root stays an `external:` marker. The import is matched by its
local name (an alias, else the path's last segment), so a package whose declared name
differs from its path, a blank import sharing that segment, or a nested module can still
receive a wrong function edge; these pre-date method edges and are tracked in #562.

A **method** call resolves only when its receiver's type is written down where the
parser can read it (`go-method-call-edges`, #532):

- the receiver starts at the enclosing method's receiver or at a parameter with a written
  named type (`c.M()`, `deps.M()`), function-literal parameters included, or at a
  short-declared local typed by its initializer (`go-local-receiver-call-edges`, #577):
  - a call to a package function, of the same package (`c, err := NewClient(url)`) or of an
    in-repo import (`c, err := natsclient.NewClient(url)`), whose declared result at the
    local's position is a named type, in production files and in the package's own (internal)
    tests; a `package x_test` file types no local, even from a production constructor. The function must be
    declared once, in a file every build compiles, and not be generic; an imported one
    needs exactly one import of the caller's file binding its qualifier;
  - in a test file of the package's own (internal) tests only, a field declared directly on
    an explicitly typed parameter's type (`c := tc.c`). Such a test file also sees its
    package's internal test helpers and struct types for these two lookups and for the
    same-package field steps that follow; production files, other packages and external
    `p_test` packages never do, and the final method always comes from production
    declarations;
- it may then go through struct fields declared directly on each type, in the same
  package or an in-repo import (`c.natsClient.RequestClassified()`,
  `deps.Manager.Started()`), an embedded field named explicitly (`w.Client.M()`) included;
- the method must be declared directly on the final type.

Everything else is dropped, never guessed: other locals (`var kv = New()`, `kv := &KVStore{}`,
`new(T)`, a method's result, a type assertion, `range`, a channel receive, a type switch, a
function of another module), promoted methods (`s.Close()` where `Close` comes from an embedded struct), calls through
interfaces, type parameters, external types, and anything inside a generic function or a
method of a generic type. So are calls whose target is not certain: a method or type
declared in competing build-variant files or in any build-constrained file (`//go:build`,
a GOOS/GOARCH file name, or `import "C"`), a type name shadowed inside a function or declared by an
external test package, a qualifier that binds only through a blank or dot import (an
unaliased import binds the package's declared name, not its path), a package in a nested
module, a package the source walk skips (excluded, hidden, under a nested git root, or
behind a linked directory), and a file whose symbols the source does not publish (the
per-file symbol cap, the minified-asset guard, or the file-ID collision fold). A sweep republishes a
caller whose resolved targets moved even when its own bytes did not, so a dependency edit
reaches the graph on the next periodic index. `code_impact` on a Go method therefore lists the callers that
hold the concrete type in a receiver, parameter, field or such a local; zero callers is not proof of
none, and the tool description says so. One known gap remains open: two files whose paths
fold to one file ID can still attribute a caller to the surviving package (#562).

## How Go links another indexed repository

A use of another indexed repository's declaration links by import path and name to the ID that repository's last index
published, not to the version the using module pins. The name must be declared once there, outside build-constrained
and test files, and the using module must not be under a `go.work` or replace the import.

- A plain function call, generic functions included, and a method call resolved as above link with or without a type
  check. The result of a generic call types no local.
- Types, interfaces, constants, variables and functions used as values link as `uses` only from a file that was
  type-checked (`link-cross-repo-go-uses`, #731). A file under a build tag the check does not load is hand-resolved.
- A vendored dependency links to the repository indexed under its import path. The copy under `vendor/`, where a source
  indexes it, is the target of checked uses only while no indexed repository serves that import.
- A call to a method of a generic type links, and the method used as a value links as `uses`, only from a file that was
  type-checked (#755). This covers calls through an embedded generic type and through an alias of an instantiation. The
  hand resolver follows no generic type, in this repository or another, so a call from a hand-resolved file gets no
  method edge.
- A call on a type that the pinned version declares as an interface, and the other repository now declares as a concrete
  type, gets no method link from a file that was type-checked (#765), but can be linked to the concrete method from a
  file that was not (#767).
- Struct fields, and types that implement the interface without naming it (#740), do not link.

## How Go finds interface implementers, and what it drops

Go never declares `implements`, so the parser matches declarations
(`go-interface-implementers`, #533). A type gets an `implements` edge to an interface when:

- the type is a non-generic, non-interface named type declared once, in a file every build
  compiles, and each method of the interface is declared directly on it (value or pointer
  receiver), in such a file;
- the interface is non-generic, declared the same way in a published file, has at least
  one method, and consists only of explicitly declared methods;
- the interface lives in the type's own package or in an in-repo package that some file of
  the type's package imports;
- every parameter and result type compares equal, read in each declaration's own file:
  a named type declared once in its package, a predeclared type, a type behind an explicit
  alias or an in-repo package's declared name, or a slice of one of those.

Everything else gives no edge: promoted methods, an interface that embeds another or has a
type-set element (`~int | string`), an unexported method across packages, generics, build
variants, and any other signature form — pointers, maps, arrays, channels, functions,
variadics, and types behind an unaliased external import such as `context.Context`. So a
`component.LifecycleComponent` implementer, whose `Start(ctx context.Context)` names
`context` unaliased, carries no edge. `implemented_by` is therefore partial; zero
implementers is not proof of none, and the `code_impact` description says so.

A package-qualified type (`natsclient.Client` in a field, `var`, alias, embed, parameter or
result) resolves to its in-repo definition only when the qualifier binds the same strict way
and the package declares the name once, in a published file every build compiles; otherwise
the reference is exactly what base produced (an `external:` marker, or the raw `q.N` when the
qualifier is no import key). The periodic sweep republishes a file when its implements or
reference targets move, so an interface that gains a method drops its stale edges on the next
index; a watch edit to another file (the interface, a sibling declaring the type's methods, the
package's imports) waits for that sweep, and a source with no `index_interval` waits for an edit
to the file itself. #562 bounds these edges as it does method calls.

## How Java resolves calls, and how well

Java needs no type inference: it *declares* types. A per-method table built from
class fields, parameters, and locals types the receiver of `x.foo()`; the type
resolves to a file through the same import/same-package machinery type references
use; and an edge is emitted only once that file is confirmed to declare the
method. When it does not, the `extends`/`implements` chain is walked to the
nearest ancestor that does.

Measured on OSH Core (`opensensorhub/osh-core`, 1,932 files, 313k LOC), where
71,262 call sites break down as:

| receiver shape | share |
| --- | ---: |
| typed variable (`x.foo()`) | 46.0% |
| bare / `this.` | 19.9% |
| chained (`a().b()`) | 17.2% |
| identifier that is not a variable (static call) | 10.4% |
| field access, `super.`, literals, casts | 6.5% |

Result: **23,566 resolved call edges, 0 dangling**, on 54.3% of all callables.
8,363 further callees are `external:` markers (third-party APIs), of which 157
(1.9%) still name an in-repo package. Parse wall-clock for the tree went from
1.46s to ~8.4s — the cost is parsing each referenced file to confirm the callee,
which is small next to the embedding pass that dominates ingest.

Verified on a live stack (`lib-ogc/swe-common-core`, 6,317 entities), where
`code_impact` previously returned a confident empty answer:

- `addToProcessorTree` → **11 callers across 10 files**, plus its own two callees.
- `errorLocationString`, whose four calls all target `javax.xml.stream` types →
  the `callee` relation is **absent entirely**. The fail-inert boundary holds
  end-to-end: `external:` markers dangle and are dropped rather than fabricating
  an in-tree edge.

The parser counts 61 *declarations* calling `addToProcessorTree` where the graph
shows 11 *entities*, and the gap is not an error — it is the overload collision in
debt item 2 made visible. `BinaryDataParser` alone declares six `visit` overloads
that share one entity ID, so ten files' `visit` plus one `visitRange` is exactly
11.

Everything unconfirmable emits **nothing**: chained calls, `super.`, `var`
receivers, static imports, a receiver name declared with two different types in
one method, a type name matching several files, and — importantly — enum and
record members, which have no member entities at all, so naming one would dangle.

**Which ancestor's method a call links to follows Java's inheritance rules**
(#813). The receiver's own declaration wins; then the nearest superclass method
it inherits (a private one never, a package-private one only within its
package); then an interface's, an interface's parents included, unless a more
specific interface overrides it. Two declarations are one override only when
each parameter names the same type, as resolved in its own file; when that is
unknown, as for a name imported with a wildcard compared across two packages, the
call gives no edge, and so do two distinct same-arity overloads. Two unrelated
interface declarations of one signature give no edge at any distance.

**A call through an override of a generic parent's method links to the
override** (#824). Each ancestor carries the type arguments its child wrote
(`Repo<User>` binds `T` to `User`), through superclass and interface chains and
through a child's own variable. Where a parameter's type variable is replaced,
the parent is hidden only when the child's signature matches the parent's so
adapted, or is its erasure; equal erasures alone are not an override, so
`save(List<Integer>)` beside `Repo<List<String>>.save(T)` gives no edge. A raw
supertype keeps the parent erased. Only proof hides the parent; anything
uncertain gives no edge. A name proves its type only from a binding established
where it was written (a member type in scope, a type of its file, a single-type
import, the eponymous file of its package), or by the same spelling in the same
file where no member type can shadow it. An unresolved name in two files proves
nothing, `java.lang` names included: on osh-core this gives up one call `main`
links, `AbstractResponseWriter.writeXMLResponse` to its own three-argument
overload, whose `String` is written in two files. A type variable's bound proves
its erasure only as a direct concrete bound read in the header declaring it; a
bound that is a variable or carries an annotation proves nothing. A supertype
outside the index makes a name unproved unless it is a JDK type whose member
types are listed (`Map` declares `Entry`, `Predicate` none). Type-argument names
are read by syntax node kind, never by spelling. A qualifying type with type
arguments (`Container<String>.Entry`), a dotted name the shared occurrence
binding below does not prove, a type variable inside type arguments, and a child
method with its own type parameters prove nothing. A dotted name, and a name a
single-type import binds, read that same binding (#828), so `lib.Bus.Event`,
an imported `Event` and `Event` inside `Bus` prove one type here too. A
A name spelled like a `java.lang` type binds by the same rule as any name
(#834): a member type in scope, a type of its file, a single-type import or a
type of its package wins, so `import api.Error` hides `java.lang.Error` and a
package's own `Boolean` is that `Boolean`. Only an explicit import or a
qualified name proves `java.lang`. A bare `String` that resolves nowhere is not
proved `java.lang.String` across lookup contexts, since a same-package type on
the class path would shadow it: on osh-core this gives up 152 override links
whose parameters are bare built-in names. Two such misses bind alike only in one
source root, never by a shared package or wildcard import alone. A type variable
compares by its bound where the bound was written: an implicit bound is
`java.lang.Object`, a class variable's bound is read in its header (so `Base<T
extends Error>` beside a nested `Base.Error` means the package's `Error`), and a
bound forwarded through another variable proves nothing. A nearer type variable
or unread ancestor that could supply such a name withholds it and any farther
match, and while it is looked up an unresolved bare ancestor (a bare
`Exception`) stays unread. `builtin:` on a parent only displays a spelling
nothing binds; a withheld one gets none.

**A type written `Outer.Inner` binds as Java binds it** (#825), as a parent and
as the type a call's receiver is declared with. A full name keeps its exact
lookup: when a file under a source root declares it (`a/b/Node.java`), it
links. Otherwise `Outer` is a type only where it is proved at the occurrence,
nearest scope first. In a method, its own type variable named `Outer`, or in its
body a local type of that name anywhere, gives no edge. Then, at each enclosing
type, a member type it declares itself binds; its type variable, a supertype
outside the index that could declare `Outer`, or a member inherited twice gives
no edge; one inherited once binds. Then the file's type, a single-type import
or the eponymous file of the package. No edge leaves only the `external:`
marker as written; the name is never then tried as a package.
Each later segment is a member type of the one before, declared or inherited,
by the strict lookup: an unread ancestor before the match gives no edge. An
outer outside the tree keeps its marker (`Map.Entry`); an in-tree outer whose
member is inherited from outside (`JdkMap.Entry`) gives neither edge nor marker.
A full name through a nested type (`p.Outer.Inner`, #828) binds when its first
segment, lower-case, names no type in scope by the rule above: it is a package,
and the longest prefix of two or more segments that names an in-tree file's
top-level type (`p/Outer.java`) binds, then the rest by the strict lookup. A
matched outer whose member is unproved gives neither edge nor marker; a full
name no in-tree file declares keeps its marker. Override comparison reads this
binding too, so `p.Outer.Inner` and `Inner` written inside `Outer` are one type.
Field, parameter and return types written `Outer.Inner` are unchanged. On osh-core the
rule gives up 17 constructor and method calls that the earlier unconditional
rule linked: each is written in a class extending a type outside the index
(Vaadin, servlet, gson), which could supply its own outer type.

**A bare name imported as a nested type binds as that outer does** (#826).
When a single-type or static import names no file of its own
(`import lib.Events.Listener`), it is resolved as the longest prefix naming an
in-tree file's top-level type (`lib/Events.java`), then its member types by the
strict lookup. The bare name then binds by the occurrence rule above, before
any `java.lang` reading, so an imported `lib.Response.Error` is not
`java.lang.Error`. Doubt, or a member the strict lookup cannot prove, gives
neither edge nor marker; an import leaving the tree keeps its marker, and a
prefix found under several source roots gives neither. On-demand imports and
signature types are unchanged. Override comparison reads the same binding of
each parameter type, carried with its proof: one the occurrence rule or the
strict member walk withheld proves nothing, so neither its spelling, its
package and imports, nor a `java.lang` namesake can make two overloads equal.

**A call on a record or enum links to the method it declares or inherits**
(#819). What Java supplies with no declaration gives no edge: a record's
accessors and implicit canonical constructor, an enum's `values()` and
`valueOf`, and what `java.lang.Record` or `java.lang.Enum` declares (`name()`,
`ordinal()`, `compareTo`, `equals`, `hashCode`, `toString` …). Such a member
also hides an interface method of the same signature, as Java does, while a
declaration of that signature wins over it. A compact constructor is the
record's canonical constructor. An interface constant, own or inherited, and a
record component type a receiver like a field and win over a type imported
under the same name. A receiver that is an array (a field, constant, component,
parameter, varargs parameter or local) or an enum constant gives no edge: its
name stops the lookup, so neither the element type nor an import answers. A
method parameter takes precedence for the whole body. Each other declaration a
body makes (a local, loop variable, resource, catch parameter, lambda parameter
or pattern variable) counts once: a sole one types its name, or gives no target
when it has no type. A name declared twice, or declared beside a field,
component or enclosing name, gives no edge, not even to an imported type of
that name, since the parser does not track block scope; the exception is when
every declaration resolves to one known type (`ReentrantLock lock =
this.lock;`), which links through it. A local type's header and body are its
own scope. A nested type keeps the enclosing
type's variable names with no target, so a bare name there never falls through
to a type import. An enum constant's own body is an anonymous class and stays
inert; the constants are not entities.

### Multi-module repos

Gradle and Maven give each module its own source root, and resolution originally
probed only the referrer's own. On OSH Core's 15 source roots that left 4,682 call
targets marked `external:` despite naming an in-repo package. Sibling roots of the
same layout are now probed too; a name found under exactly one resolves, and a
name found under several is **ambiguous, not external**, so it emits nothing.

A module also splits one package across its source sets. A same-package name with
no import binds in its own directory first, then in the same package under its own
module's roots that its set compiles against: `test` sees `main` and `testFixtures`,
`testFixtures` sees `main`, `main` sees none (#808). One match binds; two, a match
under another set (`integrationTest`), or one an enclosing type's unread ancestor or
type variable could shadow gives no edge.

This repaired pre-existing hierarchy edges as well — `extends`/`implements`
resolution on the same corpus went from **53.9% to 70.0%** (+339 edges), a defect
that predated call edges and was only visible once something measured it.

## How Rust resolves calls, and what it drops

A call links where its path names the function: `f()`, `module::f()`, `Type::f()`,
`Self::f()`, and `self.m()` on a method of the type itself. The parser follows `mod`
declarations from each crate root, then `use` declarations, globs, re-exports, type
aliases and visibility, and crosses crates only through a `path` dependency in
`Cargo.toml`. A name with two possible definitions gets no edge. Type arguments are never
compared, so `new` on both `Buffer<u8>` and `Buffer<u16>` is two definitions. A method of a type with type
parameters gets no edge when a trait may give the type the same name, `self.m()` included (#822). The arguments of the
standard assertion and printing macros are read as expressions; no macro is expanded.

A call on any other value (`x.m()`), a trait method, a call in another macro and a
function used as a value give nothing, and every Rust seed's note says so (#800).

Counted by `TestCorpusCounts` (`source/ast/rust/corpus_test.go`), which reads and parses
only, with no edge to an ID nothing emitted:

| Repository | Linked call sites | Calls on a value | Other calls not linked |
| --- | --- | --- | --- |
| `C360Studio/semembed` at `ac52a62` (1 file) | 29 | 306 | 138 |
| `BurntSushi/ripgrep` at `3e85c6c` (105 files) | 4,110 | 10,123 | 3,196 |

The last column is mostly the standard library, other crates and tuple constructors. On
`semembed` 11 of the calls on a value reach its own methods.

## Why C++ resolves differently from everything else

Go, Java, and Python share a property that makes resolution easy: **a name implies
a path.** `org.sensorhub.api.ISensorHub` is `org/sensorhub/api/ISensorHub.java`.
A parser can therefore build a definition's entity ID while looking only at the
file in front of it.

C++ has no such convention. Which header defines `class Foo` depends on what was
`#include`d, and that depends on include paths and the preprocessor — neither of
which SemSource runs (see the `c-family-symbol-extraction` spec). Measured on
Meshtastic firmware, **85% of inheritance references name a base defined in
another file**, so per-file resolution would capture almost nothing:

| base class defined in | share of 393 references |
| --- | --- |
| the same file | 4% |
| **another file** | **85%** |
| not in the corpus | 11% |

The way out is that C++ class names are nearly unique in practice: only **3%** of
the 565 class names in that corpus are defined in more than one file. So an index
built over the whole watch path resolves the large majority without guessing.

`cpp.ResolveTypeRefs` runs at the point in `processor/ast-source` where the entire
watch path has been parsed. It is order-independent — the index is complete before
any rewriting — which matters because entity IDs must be intrinsic and
reproducible. **A name matching more than one definition is dropped, not guessed**:
a wrong inheritance edge would make `code_impact` report a dependent no compiler
agrees with, which is worse than reporting none.

Measured result on Meshtastic: **350 of 393 references (89%) resolve to real
entity IDs**; the remaining 11% are bases outside the corpus (Arduino/SDK types)
and are correctly dropped.

## Against the MVP goal

The A/B asks an agent to *"create a Meshtastic driver"* and *"create a MAVLink
driver"*. Judged against that:

| Capability | Status |
| --- | --- |
| Find a C/C++ symbol by name or description | ✅ `code_search`, `code_context` |
| Read its signature, doc comment, location | ✅ |
| Navigate file → symbols | ✅ containment |
| **"What derives from this?"** (C++) | ✅ 89% of inheritance resolved |
| **"Who calls this?"** (Java) | ✅ **new** — 22,976 edges on OSH Core, 0 dangling |
| **"Who calls this?"** (C++, C, TS) | ❌ **no call edges emitted** |
| "What derives from this?" (C) | n/a — C has no inheritance |

So the honest MVP position: **Java now answers "who calls this?"; C, C++, and
TypeScript still do not.** Call-graph coverage is three of seven languages.

## Known debt, in priority order

1. **Call edges for TypeScript, C++, and C.** Still the largest gap in the table
   and the one most likely to be mistaken for a working feature, because
   `code_impact` returns a confident empty answer rather than saying it cannot
   answer. Go, Python, and Java now show the shape; TypeScript is closest, since
   it has import specifiers and declared types.
2. **Java method entity IDs collide on overloads.** 1,164 of 16,356 method
   declarations in OSH Core (7.1%) share a `(class, name)` pair, so overloaded
   methods already share one entity ID — the same defect PR #121 fixed for C++
   with a parameter-type discriminator. It is *not* fixed here, deliberately:
   adding a discriminator would require real overload resolution at every call
   site to choose a target, which is the type inference this design excludes. A
   call currently resolves to "some overload", the honest answer available
   without inference. Fixing identity later must treat call edges as a consumer.
3. **Chained calls are 17.2% of Java call sites** and need return-type
   propagation — the single biggest remaining recall item for Java.
4. **C++ has no `References`** (field/parameter/return type usage), so
   "what uses this type?" is unanswerable there even though Java and Go answer it.
5. **`ResolveTypeRefs` only resolves within one watch path.** A base class in a
   different repo of a multi-repo corpus will not resolve. Acceptable today —
   inheritance rarely crosses repos — but it is a boundary, not a guarantee.
6. **Ambiguity is silent.** Dropped references are not counted or surfaced
   anywhere at runtime; the figures above came from offline probes. A counter
   would make the honesty measurable in production rather than in a one-off
   measurement. This now spans Java too.
7. **Svelte contributes no symbol edges at all** and is listed here so that is a
   recorded decision rather than an oversight.

## Keeping this page true

It is derived from code, so it goes stale silently. When adding a language or an
edge kind, update the matrix in the same change — and prefer proving a row with a
live query (`code_impact` against a known symbol, with a language that *does*
have edges as a control) over reading the parser and assuming.

The control matters: during the C/C++ acceptance run, C++ and C both reported
0 dependents, and only running the same query against Java — which returned 9 —
established that the machinery worked and the gap was the parser's.
