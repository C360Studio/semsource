package codecontext

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/exactint"
	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Dependents page bounds (mcp-read-tool-contract D3).
const (
	defaultDependentsLimit = 25
	maxDependentsLimit     = 100
	// hydrateBatchSize bounds one batch hydration. A batch reply carries whole
	// entity states, measured on the dogfood corpus at 9.6 KB each on average,
	// 19.7 KB at p95 and 110 KB at most (#732), so 50 usually stays near half
	// of NATS's default 1 MB max_payload but not always: splitBatchClient
	// splits a batch whose reply is refused as too large.
	hydrateBatchSize = 50
)

// errDependentsPage is a dependents page outside its bounds, or one sent with a
// verb other than impact: a caller error, refused before any graph read.
var errDependentsPage = errors.New("dependents page: offset must be an integer >= 0, limit an integer 1-100, and only on impact")

// request is the gateway request (fusion.Request plus repository) and the
// dependents page. The engine receives only the embedded fusion.Request.
type request struct {
	gatewayRequest
	// Dependents asks an impact request to page each returned seed's direct
	// dependents (D3). An omitted key keeps the reply byte-identical to the
	// engine's.
	Dependents pageField `json:"dependents"`
	// page is Dependents once checkPage has accepted it.
	page *dependentsPage
}

// pageRequest is the dependents page as sent. Each field records whether its
// key was present, so an omitted key takes its default while an explicit 0 or
// null is checked as sent. A page that is not an object, or a field that is not
// an exact integer, is recorded rather than failing the decode, so checkPage
// refuses it as invalid_request like any other bad page.
type pageRequest struct {
	Offset pageNumber `json:"offset"`
	Limit  pageNumber `json:"limit"`
	bad    bool
}

// UnmarshalJSON records a page sent as anything but an object.
func (p *pageRequest) UnmarshalJSON(data []byte) error {
	type fields pageRequest
	var f fields
	if err := json.Unmarshal(data, &f); err != nil {
		p.bad = true
		return nil
	}
	*p = pageRequest(f)
	return nil
}

// pageField records whether the dependents key was sent at all, so an explicit
// null is refused as a bad page rather than read as an omitted one.
type pageField struct {
	sent bool
	page pageRequest
}

// UnmarshalJSON runs only when the key is present, null included.
func (f *pageField) UnmarshalJSON(data []byte) error {
	f.sent = true
	if string(bytes.TrimSpace(data)) == "null" {
		f.page.bad = true
		return nil
	}
	return f.page.UnmarshalJSON(data)
}

// pageNumber is one page field: sent says the key was present, value is nil
// when it was sent as null or as anything but an exact int.
type pageNumber struct {
	sent  bool
	value *int
}

// UnmarshalJSON runs only when the key is present, null included. It reads the
// number token exactly, never through a float.
func (n *pageNumber) UnmarshalJSON(data []byte) error {
	n.sent = true
	n.value = nil
	if v, ok := exactint.Parse(data); ok && int64(int(v)) == v {
		i := int(v)
		n.value = &i
	}
	return nil
}

// or is the field's value, def when the key was omitted, and false when it was
// sent as null or as anything but an exact int.
func (n pageNumber) or(def int) (int, bool) {
	if !n.sent {
		return def, true
	}
	if n.value == nil {
		return 0, false
	}
	return *n.value, true
}

// dependentsPage is an accepted page: offset and limit within bounds.
type dependentsPage struct {
	Offset int
	Limit  int
}

// checkPage accepts the request's dependents page, applying the defaults to
// omitted fields only, and refuses a null or out-of-range field, or a page on
// a verb other than impact, before any graph read.
func (r *request) checkPage(verb string) error {
	if !r.Dependents.sent {
		return nil
	}
	p := r.Dependents.page
	if p.bad {
		return errDependentsPage
	}
	offset, okOffset := p.Offset.or(0)
	limit, okLimit := p.Limit.or(defaultDependentsLimit)
	if verb != "impact" || !okOffset || !okLimit || offset < 0 || limit < 1 || limit > maxDependentsLimit {
		return errDependentsPage
	}
	r.page = &dependentsPage{Offset: offset, Limit: limit}
	return nil
}

// reply is the engine's response plus, on a paged impact request, the dependents
// keyed by seed handle. Dependents is omitted only when nil, so a reply without
// a page marshals byte-identically to the fusion.Response it embeds, and a paged
// reply with no seed (a miss, a deferral) still carries "dependents":{}.
type reply struct {
	fusion.Response
	Dependents map[string]*dependents `json:"dependents,omitzero"`
	// UnlinkedMentions lists, per passage node of a doc answer with relations,
	// the mentions that did not link (doc-code-links D4).
	UnlinkedMentions map[string]*unlinkedMentions `json:"unlinked_mentions,omitzero"`
}

// dependents is one seed's page of direct dependents. Complete is true only when
// the seed's coverage row says the index records every use of its language and
// kind and no read left a dependent out: the neighbors read failed or reported
// damaged entities, or a dependent did not hydrate (#711, #709 D1). Note names
// the dependent classes the index never records, or may withhold, for the
// seed's kind; it comes from the same row. When a read left something out, the
// note opens by saying so, whatever the seed's language (#732).
type dependents struct {
	Entries    []dependent `json:"entries"`
	Total      int         `json:"total"`
	Offset     int         `json:"offset"`
	NextOffset *int        `json:"next_offset,omitempty"`
	Complete   bool        `json:"complete"`
	Note       string      `json:"note,omitempty"`
	// kindNote is the seed's coverage-row note, which a Go seed's Note
	// follows its provider sentences with.
	kindNote string
	goSeed   bool
	// What the reads left out: the neighbors read failed, the damaged entities
	// it reported, and the distinct dependents that did not hydrate.
	readFailed bool
	damaged    int
	unread     int
}

// discloseReads opens the note with what the reads left out, ahead of every
// other sentence; a seed whose reads left nothing out keeps its note. Call it
// once, after setProvider and page.
func (d *dependents) discloseReads() {
	var said []string
	if d.readFailed {
		said = append(said, "The read of this symbol's dependents failed, so entries and total do not count them.")
	}
	if d.unread > 0 {
		said = append(said, fmt.Sprintf("Dependents that could not be read, so they are missing from entries and total: %d.", d.unread))
	}
	if d.damaged > 0 {
		said = append(said, fmt.Sprintf("The index reported %d damaged entities on this read, so dependents may be missing from entries and total.", d.damaged))
	}
	if len(said) == 0 {
		return
	}
	if d.Note != "" {
		said = append(said, d.Note)
	}
	d.Note = strings.Join(said, " ")
}

// goInterfaceNote is what a Go interface's dependents can leave out by
// construction (go-interface-dependents-disclosed D2, #575; narrowed by
// go-test-implementers D4, #588): only internal, unconstrained test files are
// scanned for implementers, implementers are matched only in the interface's
// own and importing packages (test types also in their importers) and never
// among interfaces, and references come from type and package-level variable
// declarations, never from function signatures or bodies (go-type-uses-disclosed
// D3, #637).
const goInterfaceNote = "In hand-resolved packages, this index can omit implementers declared in external test packages or build-constrained " +
	"files, implementers outside the interface's own package and its importing packages, other interfaces with the " +
	"same or a larger method set, and references in function signatures and bodies."

// goTypeUseNote is what a Go struct's or named type's dependents can leave out
// by construction in a hand-resolved package (go-type-uses-disclosed, #637;
// type-param-binding D4, #718; go-type-checked-uses-trial D4):
// a type is linked by struct fields, embedding, named types, package-level
// var/const types and plain parameter, result and receiver types within one
// module; bodies record calls only, extractTypeName reduces map, chan and func
// types to their kind and gives a generic instantiation or a variadic parameter
// nothing, and a bare name that cannot bind to one declaration across build
// variants or test packages gets no edge (localTypeTarget).
const goTypeUseNote = "In hand-resolved packages, this index links a Go type from type declarations, package-level variable and constant " +
	"types, and function signatures and receivers in the same module, so it can omit functions that build or " +
	"convert it in their bodies, map, channel, function, generic and variadic types that use it, uses it cannot " +
	"bind to one declaration across build variants or test packages, and references from another module."

// goValueUseNote is what a Go function's or method's dependents can leave out
// by construction (go-function-value-uses-disclosed, #605): calls are
// extracted only from function and method bodies and only where the symbol is
// the callee, so a use as a value (Factory: CreateX, a handler argument, a
// table entry) and a call in a package-level var initializer have no edge.
const goValueUseNote = "In hand-resolved packages, this index links only calls made inside function and method bodies, so it can omit " +
	"uses as a value (a struct field, an argument, a map or slice entry) and calls in package-level variable " +
	"initializers."

// goCrossRepoNote is which Go callers the index withholds rather than guess
// (go-cross-repository-call-edges, round-6 ruling 7533520338; widened by
// go-local-fallback-honours-replace D2, #641): a caller under a go.work, or
// whose module replaces the import's module or a parent, gets no edge into
// another module, the same repository's nested modules included, whether or
// not another repository is indexed; a cross-repository caller whose own
// package could not be inspected gets none either.
const goCrossRepoNote = "Go callers in another module, including a module in the same repository, may be missing " +
	"when the caller is in a Go workspace or its module has a replacement covering the import. Cross-repository " +
	"callers may also be missing when the caller's local package could not be inspected."

// goOneShotNote is which cross-repository Go callers a source indexed once can
// still lack (one-shot-relationship-links D3, #660): a frozen caller whose walk
// began before the target's view existed is re-linked only when the inputs its
// re-link consumes match its seed's, so a changed checkout keeps the gap. The
// sentence is the judge's ruling text, verbatim.
const goOneShotNote = "A caller indexed once may be missing if its walk began before the target repository’s " +
	"declarations were available and its original checkout could not be verified for re-linking."

// goOtherRepoNote is when a checked use of a Go type, constant or variable from
// another repository has no edge (link-cross-repo-go-uses D3, #731). Unlike the
// kind sentences after it, it is not scoped to hand-resolved packages.
const goOtherRepoNote = "Whatever the provider, a use from another repository can be missing when the using module is " +
	"in a Go workspace or has a replacement covering the import, when the using file is under a build constraint, " +
	"when that repository was last indexed before this one, or when this symbol is declared more than once or in a " +
	"build-constrained file."

// goOtherRepoImplementerNote: interfaces are matched only with types of their
// own repository (link-cross-repo-go-uses D4; #740 would widen it).
const goOtherRepoImplementerNote = "A type in another repository that implements this interface without naming it is not linked."

// goConstNote is what a Go constant's or variable's dependents can leave out
// in hand-resolved packages: the hand resolver links no use of either
// (go-type-checked-uses-trial D4, #703).
const goConstNote = "In hand-resolved packages, this index links no use of a Go constant or variable."

// goFieldNote is what a Go struct field's dependents leave out: only the type
// checker links a field's uses, and only from the field's own repository
// (go-field-entities D3, D4).
const goFieldNote = "In hand-resolved packages, this index links no use of a Go struct field, and it links no use " +
	"from another repository."

// The sentences every Go seed's note opens with (go-type-checked-uses-trial
// D4): which provider resolved the seed's package, that dependents can come
// from either, and that an importer not re-checked can keep a wrong target.
const (
	goCheckedLead = "This symbol's package was type-checked, so uses from type-checked packages, functions used as " +
		"values included, are linked by the type checker."
	goHandLead       = "This symbol's package was not type-checked and uses the hand resolver."
	goEitherProvider = "Dependents can come from either provider; the limits below apply only to dependents in " +
		"hand-resolved packages."
	goStaleImporter = "An importer not re-checked since this symbol changed can still point to the wrong live target " +
		"until it is edited or reindexed."
)

// goNote is a Go seed's note for its provider: the provider sentence, the
// either-provider and stale-importer sentences, then its kind's sentences.
// Any provider other than checked, none included, reads as hand.
func goNote(provider, kindNote string) string {
	lead := goHandLead
	if provider == ast.ProviderChecked {
		lead = goCheckedLead
	}
	note := lead + " " + goEitherProvider + " " + goStaleImporter
	if kindNote != "" {
		note += " " + kindNote
	}
	return note
}

// setProvider writes a Go seed's note for provider; other seeds keep theirs.
func (d *dependents) setProvider(provider string) {
	if d.goSeed {
		d.Note = goNote(provider, d.kindNote)
	}
}

// coverageKey is a seed's language domain and symbol kind, the 4th and 5th
// parts of its entity ID.
type coverageKey struct{ domain, kind string }

// coverageRow is what the index records for one language and kind.
type coverageRow struct {
	// note names the uses the index never records, or may withhold.
	note string
	// recordsEveryUse lets a healthy read say complete: true. Set it only
	// with a test showing the index records every use of the kind.
	recordsEveryUse bool
	// test names the test showing the row's claim, in this package.
	test string
}

// goCallableNote is a Go function's or method's note: goValueUseNote,
// goCrossRepoNote and goOneShotNote, one space apart
// (go-function-value-uses-disclosed D4, one-shot-relationship-links D3).
const goCallableNote = goValueUseNote + " " + goCrossRepoNote + " " + goOneShotNote

// The Rust notes: what the hand resolver never links, by kind (rust-parser,
// #681). #800, closed 2026-12-29 as not planned, proposed a type-checked index;
// #822, closed with it, a link for the generic-method case.
const (
	rustCallableNote = "This index links a Rust function only to calls whose path names it: f(), module::f(), " +
		"Type::f(), Self::f(), and self.m() on a method of the type itself. It never links a call on any other " +
		"value, a trait method, a function used as a value, a call inside a macro other than the standard " +
		"assertion and printing macros, or a call from another repository (#800). On a type with type parameters it " +
		"also omits a method whose name another impl block or a trait may give (#822)."
	rustTypeNote = "This index links a Rust type or trait only to its impl blocks. It never links a derive, a " +
		"field, parameter or return type, a supertrait, a use inside a body, or a use from another repository (#800)."
	rustOtherNote = "This index links no use of this kind of Rust symbol (#800)."
)

// rustNotesTest shows every Rust row's claim.
const rustNotesTest = "TestImpactDependentsRustSeedsCarryNotes"

// The TypeScript, JavaScript and Svelte notes, one set for all three: a Svelte
// script runs the TS resolver (language-coverage-notes D1). #799, closed
// 2026-12-29 as not planned, proposed a type-checked index.
const (
	scriptCallableNote = "This index links a TypeScript, JavaScript or Svelte function only to calls inside a function's body " +
		"that name it: f() on a function of the same file or one imported from a module in the same tree, " +
		"ns.f() through a namespace import, and this.m() on a method of the class itself. It never links a " +
		"call at a file's or script's top level or in Svelte markup, a call on any other value, a call chain, " +
		"a computed call, a call through a re-export past one hop, a function used as a value, or a call " +
		"through an unresolved package import or from another repository (#799)."
	scriptHierarchyNote = "This index links a TypeScript or JavaScript class only to the classes that extend it, and an " +
		"interface only to the classes that implement it and the interfaces that extend it. It never links a " +
		"parameter or return type, even in its own file, a new expression, a field or variable type, a type " +
		"argument such as Promise<T>, a use inside a body, an extends or implements in a Svelte script, or a " +
		"use through an unresolved package import or from another repository (#799)."
	scriptUnlinkedTypeNote = "This index links no use of a TypeScript or JavaScript type alias or enum, or of a Svelte interface " +
		"or type alias: an extends or implements naming it, a parameter or return type, a field or variable " +
		"type and a use inside a body are not linked (#799)."
	svelteComponentNote = "This index links a Svelte component only to the components whose markup renders it as <X /> through " +
		"a default import whose specifier itself ends in .svelte and names its file in the same tree: " +
		"relative, or through $lib or tsconfig or jsconfig paths. It never links an import whose specifier " +
		"does not end in .svelte, even one a paths alias maps to the file, a component from a package, a " +
		"dotted tag such as <UI.Button>, a dynamic component, an import { default as X }, a use outside " +
		"markup such as mount(App), or a use from another repository."
	scriptOtherNote = "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)."
	scriptNotesTest = "TestImpactDependentsScriptSeedsCarryNotes"
)

// The Java notes (language-coverage-notes D1). #801, closed 2026-12-29
// as not planned, proposed a type-checked index.
const (
	javaCallableNote = "This index links a Java method or constructor only to calls whose receiver it can read from a " +
		"declaration: m() and this.m() in its own class or a subclass, x.m() on a declared parameter, local " +
		"variable or field, Type.m(), and new Type(...). It never links a call among overloads that take the " +
		"same number of arguments, a call made through an interface or superclass method it overrides, a call " +
		"chain, super.m(), a field access such as this.x.m(), a var-declared variable, a method reference, a " +
		"statically imported method, a call in a field initializer or initializer block, or a call inside an " +
		"anonymous or local class (#801)."
	javaTypeNote = "This index links a Java type to the types that extend or implement it and to its own methods. It " +
		"links a field, parameter or return type naming it only when the type is declared in the same file or " +
		"is a member type in scope. It never links a field, parameter or return type naming a top-level type " +
		"from another file or by its package name, a type argument such as List<T>, a local variable, a new " +
		"expression, a static call, an annotation, a cast or instanceof, or a use from another repository " +
		"(#801)."
	javaOtherNote = "This index links no use of this kind of Java symbol (#801)."
	javaNotesTest = "TestImpactDependentsJavaSeedsCarryNotes"
)

// The Python notes (language-coverage-notes D1). #802, closed 2026-12-29
// as not planned, proposed a type-checked index.
const (
	pythonCallableNote = "This index links a Python function only to calls inside a function's body that name it: f() on a " +
		"function of the same module or one imported from a module in the same tree, m.f() through an " +
		"imported module or its alias, and self.m() or cls.m() on a method of the class itself. It never " +
		"links a call at a module's top level or in a class body, a call on any other object, self.m() on a " +
		"method a parent class defines, a class instantiation, a function used as a value, a call in a " +
		"parameter default, or a call from another repository (#802)."
	pythonTypeNote = "This index links a Python class only to its subclasses, its methods, and the parameters, return " +
		"types and module variables annotated with its name, bare or through an imported module or its alias " +
		"(m.C). It never links an instantiation, an annotation that wraps it such as Optional[C], list[C] or " +
		"C | None, a use inside a body, or a use from another repository (#802)."
	pythonOtherNote = "This index links no use of this kind of Python symbol (#802)."
	pythonNotesTest = "TestImpactDependentsPythonSeedsCarryNotes"
)

// coverage is the coverage table (#711, #709 D1 A). A seed whose language and
// kind has no row, or a row without recordsEveryUse, is never complete. No row
// records every use yet: every row's note names uses the index skips. C and C++
// have no rows.
var coverage = map[coverageKey]coverageRow{
	{"golang", string(ast.TypeInterface)}: {note: goOtherRepoNote + " " + goOtherRepoImplementerNote + " " + goInterfaceNote, test: "TestImpactDependentsGoInterfaceCarriesNote"},
	// #670, the table's first row.
	{"golang", string(ast.TypeStruct)}:   {note: goOtherRepoNote + " " + goTypeUseNote, test: "TestImpactDependentsGoTypesCarryTypeUseNote"},
	{"golang", string(ast.TypeType)}:     {note: goOtherRepoNote + " " + goTypeUseNote, test: "TestImpactDependentsGoTypesCarryTypeUseNote"},
	{"golang", string(ast.TypeFunction)}: {note: goCallableNote, test: "TestImpactDependentsGoCallablesCarryValueUseNote"},
	{"golang", string(ast.TypeMethod)}:   {note: goCallableNote, test: "TestImpactDependentsGoCallablesCarryValueUseNote"},
	{"golang", string(ast.TypeConst)}:    {note: goOtherRepoNote + " " + goConstNote, test: "TestImpactDependentsGoNotesNameTheProvider"},
	{"golang", string(ast.TypeVar)}:      {note: goOtherRepoNote + " " + goConstNote, test: "TestImpactDependentsGoNotesNameTheProvider"},
	{"golang", string(ast.TypeField)}:    {note: goFieldNote, test: "TestImpactDependentsGoFieldListsCheckedUsers"},

	{"rust", string(ast.TypeFunction)}: {note: rustCallableNote, test: rustNotesTest},
	{"rust", string(ast.TypeMethod)}:   {note: rustCallableNote, test: rustNotesTest},
	{"rust", string(ast.TypeStruct)}:   {note: rustTypeNote, test: rustNotesTest},
	{"rust", string(ast.TypeEnum)}:     {note: rustTypeNote, test: rustNotesTest},
	{"rust", string(ast.TypeTrait)}:    {note: rustTypeNote, test: rustNotesTest},
	{"rust", string(ast.TypeType)}:     {note: rustTypeNote, test: rustNotesTest},
	{"rust", string(ast.TypeImpl)}:     {note: rustOtherNote, test: rustNotesTest},
	{"rust", string(ast.TypeModule)}:   {note: rustOtherNote, test: rustNotesTest},
	{"rust", string(ast.TypeConst)}:    {note: rustOtherNote, test: rustNotesTest},
	{"rust", string(ast.TypeVar)}:      {note: rustOtherNote, test: rustNotesTest},
	{"rust", string(ast.TypeFile)}:     {note: rustOtherNote, test: rustNotesTest},

	{"typescript", string(ast.TypeFunction)}:  {note: scriptCallableNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeMethod)}:    {note: scriptCallableNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeClass)}:     {note: scriptHierarchyNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeInterface)}: {note: scriptHierarchyNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeType)}:      {note: scriptUnlinkedTypeNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeEnum)}:      {note: scriptUnlinkedTypeNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeConst)}:     {note: scriptOtherNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeVar)}:       {note: scriptOtherNote, test: scriptNotesTest},
	{"typescript", string(ast.TypeFile)}:      {note: scriptOtherNote, test: scriptNotesTest},

	{"javascript", string(ast.TypeFunction)}:  {note: scriptCallableNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeMethod)}:    {note: scriptCallableNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeClass)}:     {note: scriptHierarchyNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeInterface)}: {note: scriptHierarchyNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeType)}:      {note: scriptUnlinkedTypeNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeEnum)}:      {note: scriptUnlinkedTypeNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeConst)}:     {note: scriptOtherNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeVar)}:       {note: scriptOtherNote, test: scriptNotesTest},
	{"javascript", string(ast.TypeFile)}:      {note: scriptOtherNote, test: scriptNotesTest},

	{"svelte", string(ast.TypeFunction)}:  {note: scriptCallableNote, test: scriptNotesTest},
	{"svelte", string(ast.TypeInterface)}: {note: scriptUnlinkedTypeNote, test: scriptNotesTest},
	{"svelte", string(ast.TypeType)}:      {note: scriptUnlinkedTypeNote, test: scriptNotesTest},
	{"svelte", string(ast.TypeComponent)}: {note: svelteComponentNote, test: scriptNotesTest},
	{"svelte", string(ast.TypeConst)}:     {note: scriptOtherNote, test: scriptNotesTest},
	{"svelte", string(ast.TypeVar)}:       {note: scriptOtherNote, test: scriptNotesTest},
	{"svelte", string(ast.TypeFile)}:      {note: scriptOtherNote, test: scriptNotesTest},

	{"java", string(ast.TypeMethod)}:    {note: javaCallableNote, test: javaNotesTest},
	{"java", string(ast.TypeClass)}:     {note: javaTypeNote, test: javaNotesTest},
	{"java", string(ast.TypeInterface)}: {note: javaTypeNote, test: javaNotesTest},
	{"java", string(ast.TypeEnum)}:      {note: javaTypeNote, test: javaNotesTest},
	{"java", string(ast.TypeStruct)}:    {note: javaTypeNote, test: javaNotesTest},
	{"java", string(ast.TypeVar)}:       {note: javaOtherNote, test: javaNotesTest},
	{"java", string(ast.TypeFile)}:      {note: javaOtherNote, test: javaNotesTest},

	{"python", string(ast.TypeFunction)}: {note: pythonCallableNote, test: pythonNotesTest},
	{"python", string(ast.TypeMethod)}:   {note: pythonCallableNote, test: pythonNotesTest},
	{"python", string(ast.TypeClass)}:    {note: pythonTypeNote, test: pythonNotesTest},
	{"python", string(ast.TypeStruct)}:   {note: pythonTypeNote, test: pythonNotesTest},
	{"python", string(ast.TypeConst)}:    {note: pythonOtherNote, test: pythonNotesTest},
	{"python", string(ast.TypeVar)}:      {note: pythonOtherNote, test: pythonNotesTest},
	{"python", string(ast.TypeFile)}:     {note: pythonOtherNote, test: pythonNotesTest},
}

// newDependents is a seed's empty page before any read, carrying its coverage
// row's note and complete only when that row records every use.
// A Go seed's note reads as hand until its provider is read.
func newDependents(handle string, offset int) *dependents {
	var row coverageRow
	goSeed := false
	if eid, err := message.ParseEntityID(handle); err == nil {
		row = coverage[coverageKey{eid.Domain, eid.Type}]
		goSeed = eid.Domain == "golang"
	}
	d := &dependents{Entries: []dependent{}, Offset: offset, Complete: row.recordsEveryUse, Note: row.note,
		kindNote: row.note, goSeed: goSeed}
	d.setProvider("")
	return d
}

// dependent is one entity with an incoming impact edge to the seed.
type dependent struct {
	Role       string `json:"role"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Path       string `json:"path"`
	Line       int    `json:"line"`
	Handle     string `json:"handle"`
	Repository string `json:"repository"`
	Test       bool   `json:"test"`
	// LinkedBy says how a caller in another repository was linked: by import
	// path and symbol name against that repository's index, not by the
	// version the caller pins (go-cross-repository-call-edges D4).
	LinkedBy string `json:"linked_by,omitempty"`
	// own marks every entry of a source that is one of the seed's own members
	// (it has a receiver_of edge to the seed); it sorts after the seed's other
	// dependents (#848).
	own bool
}

// linkedByImportPathAndSymbol is the only cross-repository link mechanism:
// a Go call resolved against another indexed repository's admitted package.
const linkedByImportPathAndSymbol = "import_path_and_symbol"

// callerRole is the incoming role of a calls edge (the code lens's
// ast.CodeCalls edge spec).
const callerRole = "caller"

// receiverOfRole is the incoming role of a receiver edge: the source is one
// of the seed's own methods.
const receiverOfRole = "receiver_of"

// impactRoles maps each predicate the lens's impact facet walks to its incoming
// role, the same edge specs the engine's impact closure walks.
func impactRoles(lens fusion.Lens) (preds []string, roles map[string]string) {
	roles = make(map[string]string)
	for _, s := range lens.Edges() {
		if len(s.Facets) > 0 && !slices.Contains(s.Facets, fusion.FacetImpact) {
			continue
		}
		preds = append(preds, s.Predicate)
		roles[s.Predicate] = s.IncomingRole
	}
	return preds, roles
}

// listDependents reads every direct dependent of each seed node in resp: one
// incoming neighbors read per seed over the impact predicates, then the distinct
// sources hydrated in batches of at most hydrateBatchSize, continuing past a
// failed batch. It sorts each seed's dependents production first and returns the
// requested page. Read failures are reported per seed
// through Complete and Note, never as an error: the impact answer itself stands.
func listDependents(ctx context.Context, g fusion.RetrievalClient, lens fusion.Lens, resp fusion.Response, page dependentsPage) map[string]*dependents {
	preds, roles := impactRoles(lens)
	out := make(map[string]*dependents)
	if len(preds) == 0 {
		// A lens whose edges take no part in impact (docs: containment is
		// relations only) has no dependents. Never read: an empty predicate
		// list is an unfiltered read on the wire.
		for _, n := range resp.Nodes {
			if n.Handle != "" {
				out[n.Handle] = newDependents(n.Handle, page.Offset)
			}
		}
		return out
	}
	edges := make(map[string][]dependentEdge)
	var sources, goSeeds []string
	seen := make(map[string]bool)
	for _, n := range resp.Nodes {
		if n.Handle == "" || out[n.Handle] != nil {
			continue
		}
		d := newDependents(n.Handle, page.Offset)
		out[n.Handle] = d
		if d.goSeed {
			goSeeds = append(goSeeds, n.Handle)
		}
		nb, err := g.Neighbors(ctx, n.Handle, preds, fusion.Incoming)
		if err != nil {
			d.Complete = false
			d.readFailed = true
			continue
		}
		if nb.DamagedEntities > 0 {
			d.Complete = false
			d.damaged = nb.DamagedEntities
		}
		dedup := make(map[dependentEdge]bool, len(nb.Edges))
		for _, e := range nb.Edges {
			k := dependentEdge{role: roles[e.Predicate], source: e.Target}
			if dedup[k] {
				continue
			}
			dedup[k] = true
			edges[n.Handle] = append(edges[n.Handle], k)
			if !seen[e.Target] {
				seen[e.Target] = true
				sources = append(sources, e.Target)
			}
		}
	}

	// Go seeds hydrate for their provider (go-type-checked-uses-trial D4) in
	// the same batches, after every dependent, so a healthy read costs no
	// extra query. A batch holding a seed that fails is read again without
	// its seeds, so a seed that cannot hydrate never costs a dependent.
	isSeed := map[string]bool{}
	for _, h := range goSeeds {
		if !seen[h] {
			isSeed[h] = true
			sources = append(sources, h)
		}
	}
	hydrated := hydrate(ctx, g, sources, isSeed)
	for handle, d := range out {
		if seed := hydrated[handle]; seed != nil {
			d.setProvider(seed.First(ast.CodeProvider))
		}
		d.page(lens, systemOf(handle), edges[handle], hydrated, page)
		d.discloseReads()
	}
	return out
}

// hydrate reads sources in batches of at most hydrateBatchSize, continuing
// past a failed batch; a failed batch holding a seed (isSeed) is read again
// without its seeds, so a seed that cannot hydrate never costs a dependent.
func hydrate(ctx context.Context, g fusion.RetrievalClient, sources []string, isSeed map[string]bool) map[string]*fusion.Entity {
	hydrated := make(map[string]*fusion.Entity, len(sources))
	read := func(ids []string) bool {
		h, err := g.Entities(ctx, ids)
		if err != nil {
			return false
		}
		for _, e := range h.Entities {
			hydrated[e.ID] = e
		}
		return true
	}
	for chunk := range slices.Chunk(sources, hydrateBatchSize) {
		if read(chunk) {
			continue
		}
		deps := slices.DeleteFunc(slices.Clone(chunk), func(id string) bool { return isSeed[id] })
		if len(deps) > 0 && len(deps) < len(chunk) {
			read(deps)
		}
	}
	return hydrated
}

// dependentEdge is one distinct (role, source) incoming edge of a seed.
type dependentEdge struct{ role, source string }

// page builds d's entries from the seed's edges whose source hydrated, sorts
// them, and keeps the requested page. A source that did not hydrate makes d
// incomplete and is counted in unread. A source marked symbol_removed is left out, from the total too:
// a caller removed from a file that still exists cannot break when the seed
// changes (#458). Other stale reasons keep their visibility.
func (d *dependents) page(lens fusion.Lens, seedSystem string, edges []dependentEdge, hydrated map[string]*fusion.Entity, page dependentsPage) {
	var all []dependent
	unread := make(map[string]bool)
	own := make(map[string]bool)
	for _, e := range edges {
		if e.role == receiverOfRole {
			own[e.source] = true
		}
	}
	for _, e := range edges {
		ent := hydrated[e.source]
		if ent == nil {
			d.Complete = false
			unread[e.source] = true
			continue
		}
		if isSymbolRemoved(ent) {
			continue
		}
		loc := lens.Location(ent)
		dep := dependent{
			Role:       e.role,
			Name:       lens.Label(ent),
			Kind:       lens.Kind(ent),
			Path:       loc.Path,
			Line:       loc.Lines[0],
			Handle:     ent.ID,
			Repository: systemOf(ent.ID),
			Test:       ent.First(ast.CodeTest) != "",
			own:        own[e.source],
		}
		if e.role == callerRole && dep.Repository != "" && seedSystem != "" && dep.Repository != seedSystem {
			dep.LinkedBy = linkedByImportPathAndSymbol
		}
		all = append(all, dep)
	}
	slices.SortFunc(all, compareDependents)
	d.Total = len(all)
	d.unread = len(unread)
	if page.Offset >= len(all) {
		return
	}
	end := min(page.Offset+page.Limit, len(all))
	d.Entries = all[page.Offset:end]
	if end < len(all) {
		next := end
		d.NextOffset = &next
	}
}

// compareDependents orders production before tests; within each, the seed's
// own members after its other dependents (#848); then repository, path, line,
// role and handle, so pages are stable across reads.
func compareDependents(a, b dependent) int {
	if a.Test != b.Test {
		if !a.Test {
			return -1
		}
		return 1
	}
	if a.own != b.own {
		if !a.own {
			return -1
		}
		return 1
	}
	return cmp.Or(
		cmp.Compare(a.Repository, b.Repository),
		cmp.Compare(a.Path, b.Path),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Role, b.Role),
		cmp.Compare(a.Handle, b.Handle),
	)
}

// isSymbolRemoved reports whether an entity is marked symbol_removed (#458).
// A deleted file's symbols carry a filesystem reason and stay visible, as the
// deletion contract and Tier 0's deleted_query_visibility require.
//
// shortcut: only the dependents page and exact symbol seeds read it; the
// engine's callers/callees relations and impact counts still include such an
// entity. Upgrade when semengine#899 gives the lens an exclusion hook.
func isSymbolRemoved(e *fusion.Entity) bool {
	return e.First(source.EntityLifecycleStale) == graph.LifecycleReasonSymbolRemoved
}
