package ts

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// writeTree materialises {relPath: source} under a fresh root.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// parseTree parses every file in a tree and returns all entities. Files are
// parsed in sorted order so a test's result does not depend on map iteration.
func parseTree(t *testing.T, files map[string]string) []*ast.CodeEntity {
	t.Helper()
	root := writeTree(t, files)
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	return parseRels(t, root, rels)
}

func parseRels(t *testing.T, root string, rels []string) []*ast.CodeEntity {
	t.Helper()
	var all []*ast.CodeEntity
	p := NewParser(testAuthority("acme"), "test", root)
	for _, rel := range rels {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		all = append(all, res.Entities...)
	}
	return all
}

// entityNamed returns the single entity with the given name, failing when it is
// absent or ambiguous — so a test can never silently assert against the wrong
// one.
func entityNamed(t *testing.T, ents []*ast.CodeEntity, name string) *ast.CodeEntity {
	t.Helper()
	var found []*ast.CodeEntity
	for _, e := range ents {
		if e.Name == name {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want exactly one entity named %q, got %d", name, len(found))
	}
	return found[0]
}

func callsOf(t *testing.T, ents []*ast.CodeEntity, name string) []string {
	t.Helper()
	return entityNamed(t, ents, name).Calls
}

func hasCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func assertCalls(t *testing.T, ents []*ast.CodeEntity, caller, calleeName string) {
	t.Helper()
	callee := entityNamed(t, ents, calleeName)
	calls := callsOf(t, ents, caller)
	if !hasCall(calls, callee.ID) {
		t.Errorf("%s calls = %v\n  want it to contain %s definition ID %q", caller, calls, calleeName, callee.ID)
	}
}

// assertCallsExactly pins a caller's entire edge set. Asserting the exact set —
// rather than merely "no edge to a real entity" — is what makes the inert cases
// real guards: emitting a DANGLING target (an ID no entity has) is just as wrong
// as emitting the wrong real one, and only an exact assertion catches it.
func assertCallsExactly(t *testing.T, ents []*ast.CodeEntity, caller string, want ...string) {
	t.Helper()
	got := append([]string(nil), callsOf(t, ents, caller)...)
	sort.Strings(got)
	sorted := append([]string(nil), want...)
	sort.Strings(sorted)
	if len(got) != len(sorted) {
		t.Fatalf("%s calls = %v, want exactly %v", caller, got, sorted)
	}
	for i := range got {
		if got[i] != sorted[i] {
			t.Fatalf("%s calls = %v, want exactly %v", caller, got, sorted)
		}
	}
}

// assertNoCalls is the inert case: not one edge of any kind.
func assertNoCalls(t *testing.T, ents []*ast.CodeEntity, caller string) {
	t.Helper()
	assertCallsExactly(t, ents, caller)
}

// --- same-file resolution ---------------------------------------------------

func TestSameFileFunctionCall(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function helper() {}\nfunction run() { helper(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// A same-file call target can just as well be an arrow-function declarator —
// D3 names both forms explicitly, and parser.go builds an identical TypeFunction
// entity for either, so the two definition shapes must resolve identically.
func TestSameFileArrowFunctionAsCalleeResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "const helper = () => {};\nfunction run() { helper(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// The caller side of the same coin: an arrow function's OWN body must also be
// walked for calls, not just a plain function_declaration's.
func TestArrowFunctionBodyCallsResolve(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function helper() {}\nconst run = () => { helper(); };\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// --- cross-module import resolution -----------------------------------------

func TestCrossModuleNamedImportCallResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "export function helper() {}\n",
		"lib/app.ts":  "import { helper } from './util';\nfunction run() { helper(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

func TestNamespaceImportCallResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "export function helper() {}\n",
		"lib/app.ts":  "import * as util from './util';\nfunction run() { util.helper(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// A member access on an identifier that is NOT a namespace import (just an
// ordinary local value) must stay inert — resolving it would require typing an
// arbitrary expression, exactly the guess D3 forbids.
func TestMemberCallOnNonNamespaceIdentifierStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function run() { const obj = {}; obj.helper(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// --- export-aware confirmation of import targets -----------------------------

// The review finding: `export { helper } from './impl'` is a RE-EXPORT (one
// hop past D3's limit) beside a PRIVATE local `function helper(){}` of the
// same name. The old presence-only confirmation (any top-level function,
// export status ignored) matched the private one and fabricated an edge to
// it — but importers of util's `helper` get impl's helper, never this file's
// private one. Must stay fully inert, not resolve to the private definition.
func TestNamedImportInert_PrivateBesideReExport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/impl.ts": "export function helper() {}\n",
		"lib/util.ts": "function helper() {}\nexport { helper } from './impl';\n",
		"lib/app.ts":  "import { helper } from './util';\nfunction run() { helper(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// An export-wrapped in-place declaration (`export function f(){}`) confirms —
// this is the same shape TestCrossModuleNamedImportCallResolves already pins,
// restated here alongside its siblings for the export-awareness contrast.
func TestNamedImportResolves_ExportedInPlace(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "export function helper() {}\n",
		"lib/app.ts":  "import { helper } from './util';\nfunction run() { helper(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// A LOCAL export-list entry (`function f(){} ... export { f };`, no `from`
// clause) confirms too: f is genuinely defined AND exported by this file, just
// not via the export-wrapped-declaration shorthand.
func TestNamedImportResolves_ExportListOfLocal(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "function helper() {}\nexport { helper };\n",
		"lib/app.ts":  "import { helper } from './util';\nfunction run() { helper(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// An aliased LOCAL export-list entry (`export { helper as h }`) resolves under
// its PUBLIC name — an importer must write `import { h }`, matching what the
// module actually exports it as.
func TestNamedImportResolves_AliasedExportListOfLocal(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "function helper() {}\nexport { helper as h };\n",
		"lib/app.ts":  "import { h } from './util';\nfunction run() { h(); }\n",
	})
	assertCalls(t, ents, "run", "helper")
}

// The namespace-qualified form must inherit the same export-awareness — ns.f()
// must not resolve against a private definition shadowed by a re-export
// either, since both forms share moduleInfo.funcs.
func TestNamespaceImportInert_PrivateBesideReExport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/impl.ts": "export function helper() {}\n",
		"lib/util.ts": "function helper() {}\nexport { helper } from './impl';\n",
		"lib/app.ts":  "import * as util from './util';\nfunction run() { util.helper(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestDefaultImportCallResolves_NamedDeclaration(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/def.ts": "export default function realName() {}\n",
		"lib/app.ts": "import Def from './def';\nfunction run() { Def(); }\n",
	})
	assertCalls(t, ents, "run", "realName")
}

func TestDefaultImportCallResolves_IdentifierReference(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/def.ts": "function realName() {}\nexport default realName;\n",
		"lib/app.ts": "import Def from './def';\nfunction run() { Def(); }\n",
	})
	assertCalls(t, ents, "run", "realName")
}

// An anonymous default export has no name to point an edge at — the local
// import binding name ("Def") is caller-chosen and cannot substitute for it
// (imports.go's own comment documents the same fail-inert choice for renamed
// default imports at the TYPE-reference layer).
func TestDefaultImportCallInert_AnonymousDefaultExport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/def.ts": "export default function() {}\n",
		"lib/app.ts": "import Def from './def';\nfunction run() { Def(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// A default export that resolves to a non-function (a class, here) must stay
// inert too — moduleInfo.funcs is the confirming check, and a class never
// populates it.
func TestDefaultImportCallInert_NonFunctionDefaultExport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/def.ts": "export default class Thing {}\n",
		"lib/app.ts": "import Def from './def';\nfunction run() { Def(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// The review finding: findDefaultExportFunc used to accept ANY named
// `export function f(){}` as the default (the "default" keyword is an
// anonymous grammar token, invisible to a NamedChild-only walk — see
// isDefaultExport's comment), so a module with only NAMED exports would still
// fabricate a default-import edge to an arbitrary one of them.
func TestDefaultImportCallInert_NamedExportsOnlyModule(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "export function helper() {}\nexport function other() {}\n",
		"lib/app.ts":  "import Def from './util';\nfunction run() { Def(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// `export default class` beside an unrelated named function: Def() must stay
// inert (the default IS the class, which findDefaultExportFunc already
// rejects as non-function), never fall through to resolve against the named
// function just because it happens to be present in the same module.
func TestDefaultImportCallInert_DefaultClassBesideNamedFunction(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/def.ts": "export default class Thing {}\nexport function bar() {}\n",
		"lib/app.ts": "import Def from './def';\nfunction run() { Def(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// A genuine default export beside an UNRELATED named export must still
// resolve to the actual default, not the named one — proving the fix is
// precise (rejects the false-positive class case above) without breaking the
// true positive.
func TestDefaultImportCallResolves_DefaultFunctionBesideNamedFunction(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/def.ts": "export default function realDefault() {}\nexport function bar() {}\n",
		"lib/app.ts": "import Def from './def';\nfunction run() { Def(); }\n",
	})
	assertCalls(t, ents, "run", "realDefault")
}

// --- this.-method resolution --------------------------------------------------

func TestThisMethodCallResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "class Foo {\n  bar() {}\n  baz() { this.bar(); }\n}\n",
	})
	assertCalls(t, ents, "baz", "bar")
}

// An inherited method is not in the OWN class's method set (D3: no supers walk
// for TS), so this.-resolution against a subclass must stay inert even though
// the method exists on an ancestor.
func TestThisMethodCallToInheritedMethodStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "class Base {\n  bar() {}\n}\nclass Foo extends Base {\n  baz() { this.bar(); }\n}\n",
	})
	assertNoCalls(t, ents, "baz")
}

// A plain nested function rebinds `this` (e.g. a callback passed to a timer or
// event API) — resolving this.bar() there against the enclosing method's class
// would be a fabricated edge, since at runtime that `this` is something else
// entirely.
func TestThisReboundInNestedFunctionStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "class Foo {\n  bar() {}\n  baz() {\n    setTimeout(function() { this.bar(); }, 0);\n  }\n}\n",
	})
	assertNoCalls(t, ents, "baz")
}

// The converse of the previous case: an ARROW callback does not rebind `this`,
// so this.bar() inside one still resolves against the enclosing method's class.
func TestThisNotReboundInArrowCallbackResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "class Foo {\n  bar() {}\n  baz() {\n    setTimeout(() => { this.bar(); }, 0);\n  }\n}\n",
	})
	assertCalls(t, ents, "baz", "bar")
}

// --- deliberately inert forms ------------------------------------------------

func TestInertPropertyChainCall(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function run() { a.b.c(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestInertComputedCalleeCall(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function run() { const fns = {}; const key = 'x'; fns[key](); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// A bare call to a genuinely undeclared/global name (not a local definition,
// not any kind of import) has nothing to resolve against at all — this is the
// zero-edge inert case, distinct from the "external:" marker an out-of-tree
// IMPORT produces below.
func TestUnknownBareCallStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function run() { console.log('hi'); doSomethingUndeclared(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// --- out-of-tree imports ------------------------------------------------------

// The marker is module-qualified by the SPECIFIER, not the local binding name
// (matching python's dotted external-marker convention) — for an unaliased
// import the two happen to coincide ("helper"), so this alone would not catch
// a regression to the old local-name-only format; the aliased-import test
// below does.
func TestExternalNamedImportCallEmitsExternalMarker(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "import { helper } from 'some-package';\nfunction run() { helper(); }\n",
	})
	assertCallsExactly(t, ents, "run", "external:some-package.helper")
}

// A local alias must not leak into the marker: "t" names nothing in lodash —
// "transform" (the ORIGIN, what lodash actually exports it as) does. This is
// the exact review finding: the marker used to be "external:t".
func TestExternalNamedImportCallUsesOriginNotLocalAlias(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "import { transform as t } from 'lodash';\nfunction run() { t(); }\n",
	})
	assertCallsExactly(t, ents, "run", "external:lodash.transform")
}

// util (the local namespace alias) is deliberately different from the
// specifier "some-package" — proving the marker names the SPEC, not the
// caller's arbitrary local alias for the namespace.
func TestExternalNamespaceImportCallEmitsExternalMarker(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "import * as util from 'some-package';\nfunction run() { util.helper(); }\n",
	})
	assertCallsExactly(t, ents, "run", "external:some-package.helper")
}

func TestExternalDefaultImportCallEmitsExternalMarker(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "import Def from 'some-package';\nfunction run() { Def(); }\n",
	})
	assertCallsExactly(t, ents, "run", "external:some-package")
}

// --- relative specifiers escaping repoRoot -----------------------------------

// The review finding: a relative specifier resolving OUTSIDE repoRoot
// (ast-source's watch root) used to be probed with FileExists anyway — a
// coincidental match against an unrelated file (e.g. a sibling checkout on
// disk) would fabricate a dangling edge, since ast-source never ingests
// anything outside repoRoot. Must be fully inert: not even an "external:"
// marker, since a relative specifier never names a real package.
func TestRelativeNamedImportEscapingRootStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"pkg/app.ts": "import { helper } from '../../outside/util';\nfunction run() { helper(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestRelativeNamespaceImportEscapingRootStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"pkg/app.ts": "import * as util from '../../outside/util';\nfunction run() { util.helper(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestRelativeDefaultImportEscapingRootStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"pkg/app.ts": "import Def from '../../outside/def';\nfunction run() { Def(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// --- local-value shadow suppression (spec: function-typed parameters/locals
// never become callees) -------------------------------------------------------

// The reviewer's motivating shape: `items.map(i => transform(i))` where
// `transform` is a PARAMETER of the enclosing function must not resolve
// against an unrelated module-level function of the same name — that would be
// a call through the parameter's VALUE, not a reference to the definition.
// The inline arrow passed to .map() is not its own entity (it is never
// assigned to a name), so this call site is only ever observed via run's own
// extractCalls walk, which does not stop at the nested-arrow boundary.
// A NESTED function-like node's own parameters shadow too — the call walk
// crosses function boundaries, so a callback param must bind exactly like a
// local (re-review NIT 1: the last wrong-edge path).
func TestNestedCallbackParamShadowStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"function run(items) { items.map((transform) => transform(1)); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestNestedFunctionExpressionParamShadowStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"handlers.ts": "export function handler() {}\n",
		"m.ts": "import { handler } from \"./handlers\";\n" +
			"function run(hs) { hs.forEach(function (handler) { handler(); }); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestNestedDeclarationParamShadowStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function save(x) { return x; }\n" +
			"function run() { function inner(save) { save(); } inner(save); }\n",
	})
	// inner(save) as an ARGUMENT is a reference, not a call; the only call
	// edges would be inner (local decl, suppressed) and the shadowed save.
	assertNoCalls(t, ents, "run")
}

func TestParamShadowsSameFileFunctionStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"function run(items, transform) { items.map(i => transform(i)); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// The control for the previous test: remove the shadowing parameter and the
// identical call shape must resolve — proving the suppression is surgical to
// an actual shadow, not a blanket ban on calls reached through a nested arrow.
func TestNoParamShadowStillResolvesThroughNestedArrow(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"function run(items) { items.map(i => transform(i)); }\n",
	})
	assertCalls(t, ents, "run", "transform")
}

// A local declared MID-BODY (not a parameter) shadows the same way: `const
// transform = ...` inside run rebinds the name to a local value for the rest
// of the function.
func TestLocalConstArrowShadowsModuleFunction(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"function run() {\n" +
			"  const transform = (x) => x * 2;\n" +
			"  transform(5);\n" +
			"}\n",
	})
	assertNoCalls(t, ents, "run")
}

// A destructured parameter binds the same way as a plain one — exercises the
// CollectPatternBindings path inside localValueNames, not just the identifier
// fast path.
func TestDestructuredParamShadowsStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"function run({ transform }) { transform(5); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// The unparenthesized single-identifier arrow shorthand (`x => ...`) exposes
// its parameter under a DIFFERENT tree-sitter field ("parameter", not
// "parameters") — this pins ArrowParamsNode's fallback, without which this
// exact shadow would have silently gone undetected.
func TestShorthandArrowParamShadowsStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"const run = transform => { transform(5); };\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestParamShadowsNamedImportStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "export function transform(x) { return x; }\n",
		"lib/app.ts": "import { transform } from './util';\n" +
			"function run(transform) { transform(5); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// The namespace-head form of the same bug: `ns` shadowed by a parameter must
// not be treated as the namespace-import binding of the same name.
func TestParamShadowsNamespaceImportStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/util.ts": "export function helper() {}\n",
		"lib/app.ts": "import * as util from './util';\n" +
			"function run(util) { util.helper(); }\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestMethodParamShadowsStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "function transform(x) { return x; }\n" +
			"class Foo {\n" +
			"  run(transform) { transform(5); }\n" +
			"}\n",
	})
	assertNoCalls(t, ents, "run")
}

// A parameter shadowing an OUT-OF-TREE import must suppress the "external:"
// marker too, not just a real edge — a shadowed name has nothing to do with
// the import at all, so it must not produce ANY entry in Calls.
func TestParamShadowsBareSpecifierImportSuppressesExternalMarker(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m.ts": "import { transform } from 'some-package';\n" +
			"function run(transform) { transform(5); }\n",
	})
	assertNoCalls(t, ents, "run")
}

// --- shadowing ---------------------------------------------------------------

// A locally-defined function shadows an import of the same name (mirrors
// python/calls.go's documented priority). Ordinary TS/JS syntax forbids the
// exact collision this constructs (a top-level function redeclaring an import
// binding is a SyntaxError under a real type checker), but tree-sitter parses
// each statement independently and the priority rule is worth pinning as a
// resolver-level guarantee regardless.
func TestLocalDefinitionShadowsImport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/other.ts": "export function helper() {}\n",
		"lib/app.ts":   "import { helper } from './other';\nfunction helper() {}\nfunction run() { helper(); }\n",
	})
	// Two entities are named "helper" here (other.ts's and app.ts's own), so
	// entityNamed/assertCalls would be ambiguous — build the expected own-file
	// ID directly instead.
	run := entityNamed(t, ents, "run")
	ownHelper := ast.NewCodeEntity(testAuthority("acme"), "typescript", "test", ast.TypeFunction, "helper", "lib/app.ts")
	if !hasCall(run.Calls, ownHelper.ID) {
		t.Fatalf("run calls = %v, want own-file helper %q (not the imported one)", run.Calls, ownHelper.ID)
	}
	if len(run.Calls) != 1 {
		t.Fatalf("run calls = %v, want exactly one edge (own-file helper only)", run.Calls)
	}
}

// TestNamespaceClassOrValueNamespaceShadowsNamespaceImport pins #341 review
// round 1 finding 1: inside a namespace, a runtime class or a nested namespace
// that declares values, named like a namespace import, is what `Api.send()`
// calls (TypeScript runs the mock and the queued send). Both calls stay inert;
// the module-level call keeps the imported edge. A type-only member of the
// same name (an interface, a namespace of types) does not shadow.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Unresolvable and out-of-scope calls never produce a wrong edge
func TestNamespaceClassOrValueNamespaceShadowsNamespaceImport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"api.ts": "export function send() { return 'live'; }\n",
		"client.ts": "import * as Api from './api';\n" +
			"export function live() { return Api.send(); }\n" +
			"export namespace Mock {\n" +
			"  export class Api { static send() { return 'mock'; } }\n" +
			"  export function mockRun() { return Api.send(); }\n" +
			"}\n" +
			"export namespace Offline {\n" +
			"  export namespace Api { export function send() { return 'queued'; } }\n" +
			"  export function offlineRun() { return Api.send(); }\n" +
			"}\n" +
			"export namespace Local {\n" +
			"  namespace Api { export function send() { return 'local'; } }\n" +
			"  export function localRun() { return Api.send(); }\n" +
			"}\n" +
			"export namespace Typed {\n" +
			"  interface Api { send(): string }\n" +
			"  namespace Api { export type T = string; }\n" +
			"  export function typedRun() { return Api.send(); }\n" +
			"}\n",
	})
	send := ast.NewCodeEntity(testAuthority("acme"), "typescript", "test", ast.TypeFunction, "send", "api.ts").ID
	assertCallsExactly(t, ents, "live", send)
	assertNoCalls(t, ents, "mockRun")
	assertNoCalls(t, ents, "offlineRun")
	assertNoCalls(t, ents, "localRun")
	assertCallsExactly(t, ents, "typedRun", send)
}

// TestModuleValueShadowsTypeOnlyImport pins #341 review round 1 finding 2: a
// module-level value may share its name with a type-only import (the import
// is erased), so a call through that value is a call through the value, never
// an external marker or an in-tree edge for the import. Bare, default-import
// and receiver calls, destructured names included. A confirmed module function or arrow
// keeps its own edge, and an import with no value namesake still resolves.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Unresolvable and out-of-scope calls never produce a wrong edge
func TestModuleValueShadowsTypeOnlyImport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"types.ts": "export function Handler() { return 'x'; }\nexport function Client() {}\nexport function make() {}\nexport default function Def() {}\n",
		"app.ts": "import type { Handler } from '@app/types';\n" +
			"import type * as Schema from './types';\n" +
			"import type { Client } from './types';\n" +
			"import { make } from './types';\n" +
			"import type Def from './types';\n" +
			"const Def = pickDefault();\n" +
			"function getHandler(): Handler { return () => 'custom'; }\n" +
			"const Handler: Handler = getHandler();\n" +
			"const Schema = { make() {} };\n" +
			"const { Client } = deps;\n" +
			"const arrow = () => 1;\n" +
			"export function run() { return Handler(); }\n" +
			"export function viaReceiver() { return Schema.make(); }\n" +
			"export function viaDestructure() { return Client(); }\n" +
			"export function viaDefault() { return Def(); }\n" +
			"export function control() { make(); arrow(); }\n",
	})
	assertNoCalls(t, ents, "run")
	assertNoCalls(t, ents, "viaReceiver")
	assertNoCalls(t, ents, "viaDestructure")
	assertNoCalls(t, ents, "viaDefault")
	assertCallsExactly(t, ents, "control",
		ast.NewCodeEntity(testAuthority("acme"), "typescript", "test", ast.TypeFunction, "make", "types.ts").ID,
		ast.NewCodeEntity(testAuthority("acme"), "typescript", "test", ast.TypeFunction, "arrow", "app.ts").ID)
}

// TestGeneratorDeclarationsShadowImports pins #341 review round 2: a generator
// declaration (sync or async), like a `declare function`, is a runtime
// binding with no entity, so inside a
// namespace or at module level it shadows a same-named import. A direct call,
// a namespace-receiver call through a namespace exporting only a generator,
// and a module generator beside a type-only import all stay inert; the module
// call keeps the imported edge.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Unresolvable and out-of-scope calls never produce a wrong edge
func TestGeneratorDeclarationsShadowImports(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"api.ts": "export function range(n: number) { return [n]; }\nexport function ticks() { return [1]; }\n",
		"client.ts": "import { range, ticks } from './api';\n" +
			"import * as Api from './api';\n" +
			"import type { Handler } from '@app/types';\n" +
			"export function eager() { return range(3); }\n" +
			"export namespace Lazy {\n" +
			"  export function* range(n: number) { yield n; }\n" +
			"  export function first() { return range(3).next().value; }\n" +
			"}\n" +
			"export namespace Stream {\n" +
			"  export async function* ticks() { yield 1; }\n" +
			"  export function firstTick() { return ticks().next(); }\n" +
			"}\n" +
			"export namespace Gen {\n" +
			"  export namespace Api { export function* range(n: number) { yield n; } }\n" +
			"  export function viaReceiver() { return Api.range(3); }\n" +
			"}\n" +
			"export namespace Ambient {\n" +
			"  declare function range(n: number): number[];\n" +
			"  export function ambientRange() { return range(3); }\n" +
			"}\n" +
			"function* Handler() { yield 1; }\n" +
			"export function viaTypeOnly() { return Handler(); }\n",
	})
	rangeID := ast.NewCodeEntity(testAuthority("acme"), "typescript", "test", ast.TypeFunction, "range", "api.ts").ID
	assertCallsExactly(t, ents, "eager", rangeID)
	assertNoCalls(t, ents, "first")
	assertNoCalls(t, ents, "firstTick")
	assertNoCalls(t, ents, "viaReceiver")
	assertNoCalls(t, ents, "viaTypeOnly")
	assertNoCalls(t, ents, "ambientRange")
}
