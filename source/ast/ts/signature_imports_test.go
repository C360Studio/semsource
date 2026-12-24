package ts

import (
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// The #850 reproduction: a parameter and a return type imported from another
// file link to the definitions there, with the kinds those definitions declare.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedSignatureTypesResolveToDefiningFile(t *testing.T) {
	ents := parseAll(t, map[string]string{
		"model.ts": "export interface Foo { a: number }\nexport class Bar {}\n",
		"app.ts":   "import { Foo, Bar } from './model';\nexport function use(f: Foo): Bar { return new Bar(); }\n",
	})
	use, foo, bar := ents["use"], ents["Foo"], ents["Bar"]
	if use == nil || foo == nil || bar == nil {
		t.Fatalf("missing entities: %v", ents)
	}
	if len(use.Parameters) != 1 || use.Parameters[0] != foo.ID {
		t.Errorf("parameters = %v, want [%s]", use.Parameters, foo.ID)
	}
	if len(use.Returns) != 1 || use.Returns[0] != bar.ID {
		t.Errorf("returns = %v, want [%s]", use.Returns, bar.ID)
	}
}

// Ordinary variations: an aliased import, a directory index, a type alias and
// an enum, a method signature, an export list and an `import type`.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedSignatureTypeShapes(t *testing.T) {
	ents := parseAll(t, map[string]string{
		"types/index.ts": "export type Id = string;\nexport enum Mode { A, B }\n",
		"model.ts":       "export interface Foo { a: number }\ninterface Hidden {}\nexport { Hidden };\n",
		"svc.ts": "import { Foo as F } from './model';\n" +
			"import type { Id, Mode } from './types';\n" +
			"import { Hidden } from './model';\n" +
			"export class Svc {\n  get(id: Id, m: Mode): F { return null as any; }\n}\n" +
			"export function all(h: Hidden): Promise<F> { return null as any; }\n",
	})
	get, all := ents["get"], ents["all"]
	if get == nil || all == nil {
		t.Fatalf("missing entities: %v", ents)
	}
	want := func(name string) string {
		if e := ents[name]; e != nil {
			return e.ID
		}
		t.Fatalf("no entity %s", name)
		return ""
	}
	if got := strings.Join(get.Parameters, ","); got != want("Id")+","+want("Mode") {
		t.Errorf("get parameters = %v, want [%s %s]", get.Parameters, want("Id"), want("Mode"))
	}
	if len(get.Returns) != 1 || get.Returns[0] != want("Foo") {
		t.Errorf("get returns = %v, want [%s]", get.Returns, want("Foo"))
	}
	// An export list (`export { Hidden }`) of a declared interface resolves too.
	if len(all.Parameters) != 1 || all.Parameters[0] != want("Hidden") {
		t.Errorf("all parameters = %v, want [%s]", all.Parameters, want("Hidden"))
	}
}

// A `$lib` import resolves the same way as a relative one.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSLibAliasSignatureType(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"svelte.config.js":        "export default {};\n",
		"src/lib/graph/model.ts":  "export interface CanonicalGraph { nodes: string[] }\n",
		"src/lib/graph/render.ts": "import type { CanonicalGraph } from '$lib/graph/model';\nexport function render(g: CanonicalGraph): void {}\n",
	})
	var render, graph *ast.CodeEntity
	for _, e := range ents {
		switch e.Name {
		case "render":
			render = e
		case "CanonicalGraph":
			graph = e
		}
	}
	if render == nil || graph == nil {
		t.Fatalf("missing entities")
	}
	if len(render.Parameters) != 1 || render.Parameters[0] != graph.ID {
		t.Errorf("parameters = %v, want [%s]", render.Parameters, graph.ID)
	}
}

// Where the imported file does not establish the kind, the reference stays
// inert: it never targets an entity in the imported file under a guessed kind.
//
// spec: code-reference-resolution / Type-dependency edge kind is inferred from syntactic position
func TestTSImportedSignatureTypeUnknownKindStaysInert(t *testing.T) {
	ents := parseAll(t, map[string]string{
		"model.ts":  "export class Foo {}\n",
		"barrel.ts": "export * from './model';\n",
		"app.ts":    "import { Foo } from './barrel';\nimport { Ext } from 'pkg';\nexport function use(f: Foo, e: Ext): void {}\n",
	})
	use, foo := ents["use"], ents["Foo"]
	if use == nil || foo == nil {
		t.Fatalf("missing entities: %v", ents)
	}
	for _, ref := range use.Parameters {
		if ref == foo.ID || strings.Contains(ref, "barrel-ts") || strings.Contains(ref, "model-ts") {
			t.Errorf("parameter %q guesses a target in another file", ref)
		}
	}
}

// entityAt returns the entity named name that the file rel declares.
func entityAt(t *testing.T, ents []*ast.CodeEntity, name, rel string) *ast.CodeEntity {
	t.Helper()
	for _, e := range ents {
		if e.Name == name && e.Path == rel {
			return e
		}
	}
	t.Fatalf("no entity %s in %s", name, rel)
	return nil
}

// assertSignature checks a function's single parameter and return edges.
func assertSignature(t *testing.T, fn *ast.CodeEntity, want string) {
	t.Helper()
	if len(fn.Parameters) != 1 || fn.Parameters[0] != want {
		t.Errorf("%s parameters = %v, want [%s]", fn.Name, fn.Parameters, want)
	}
	if len(fn.Returns) != 1 || fn.Returns[0] != want {
		t.Errorf("%s returns = %v, want [%s]", fn.Name, fn.Returns, want)
	}
}

// An import resolves to the declaration the module exports under the imported
// name, never to a private declaration that happens to share the local name:
// default exports (declared, referenced or listed), a renamed local export, and
// a renamed default import.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedSignatureTypeFollowsTheExport(t *testing.T) {
	const use = "export function use(x: User): User { return x; }\n"
	cases := map[string]string{
		"export default class":   "interface User {}\nexport default class UserModel {}\n",
		"export default ident":   "interface User {}\nclass UserModel {}\nexport default UserModel;\n",
		"export as default":      "interface User {}\nclass UserModel {}\nexport { UserModel as default };\n",
		"renamed local export":   "interface Other {}\nclass UserModel {}\nexport { UserModel as User };\n",
		"renamed default import": "export default class UserModel {}\n",
	}
	imports := map[string]string{
		"renamed local export": "import { User } from './model';\n",
	}
	for name, model := range cases {
		t.Run(name, func(t *testing.T) {
			imp := "import User from './model';\n"
			if i, ok := imports[name]; ok {
				imp = i
			}
			ents := parseTree(t, map[string]string{"model.ts": model, "app.ts": imp + use})
			assertSignature(t, entityAt(t, ents, "use", "app.ts"), entityAt(t, ents, "UserModel", "model.ts").ID)
		})
	}
}

// A re-export beside a same-named private declaration names the other file's
// type: the edge targets neither the private declaration nor guesses through
// the barrel.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedSignatureTypeSkipsPrivateBesideReExport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"data.ts":  "export class User {}\n",
		"model.ts": "interface User { name: string }\nexport { User } from './data';\n",
		"app.ts":   "import { User } from './model';\nexport function use(x: User): User { return x; }\n",
	})
	use := entityAt(t, ents, "use", "app.ts")
	private := entityAt(t, ents, "User", "model.ts").ID
	for _, ref := range append(append([]string(nil), use.Parameters...), use.Returns...) {
		if ref == private || strings.Contains(ref, "model-ts") || strings.Contains(ref, "data-ts") {
			t.Errorf("edge %q targets a type the import does not establish", ref)
		}
	}
}

// An explicit relative extension resolves: an emitted-JS specifier names its
// TypeScript source (over a competing double-extension file), a `.ts` one
// names the file itself, and a `.js` one with no TypeScript source names the
// JS file.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedSignatureTypeExplicitExtension(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"model.ts":    "export interface Foo { a: number }\n",
		"model.js.ts": "export interface Foo { b: number }\n",
		"user.ts":     "export class User {}\n",
		"legacy.js":   "export class Legacy {}\n",
		"app.ts": "import { Foo } from './model.js';\nimport { User } from './user.ts';\nimport { Legacy } from './legacy.js';\n" +
			"export function useFoo(x: Foo): Foo { return x; }\n" +
			"export function useUser(x: User): User { return x; }\n" +
			"export function useLegacy(x: Legacy): Legacy { return x; }\n",
	})
	assertSignature(t, entityAt(t, ents, "useFoo", "app.ts"), entityAt(t, ents, "Foo", "model.ts").ID)
	assertSignature(t, entityAt(t, ents, "useUser", "app.ts"), entityAt(t, ents, "User", "user.ts").ID)
	assertSignature(t, entityAt(t, ents, "useLegacy", "app.ts"), entityAt(t, ents, "Legacy", "legacy.js").ID)
}

// A confirmed import binding shadows a built-in of the same name, aliased or
// not; an unimported built-in and a type parameter keep their old handling.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedSignatureTypeShadowsBuiltin(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"model.ts": "export class Map {}\nexport class Store {}\n",
		"app.ts":   "import { Map } from './model';\nexport function use(x: Map): Map { return x; }\n",
		"alias.ts": "import { Store as Map } from './model';\nexport function aliased(x: Map): Map { return x; }\n",
		"plain.ts": "export function plain(x: Map<string, number>): Map<string, number> { return x; }\n" +
			"export function generic<Map>(x: Map): Map { return x; }\n",
	})
	assertSignature(t, entityAt(t, ents, "use", "app.ts"), entityAt(t, ents, "Map", "model.ts").ID)
	assertSignature(t, entityAt(t, ents, "aliased", "alias.ts"), entityAt(t, ents, "Store", "model.ts").ID)
	assertSignature(t, entityAt(t, ents, "plain", "plain.ts"), "builtin:Map")
	if g := entityAt(t, ents, "generic", "plain.ts"); len(g.Parameters)+len(g.Returns) != 0 {
		t.Errorf("type parameter got edges: %v %v", g.Parameters, g.Returns)
	}
}

// An `extends` or `implements` target imported through an explicit extension
// keeps the base resolver, which does not resolve it: it stays external, never
// a private namesake beside the export.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSImportedHierarchyTargetFollowsTheExport(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"client.ts": "class Client {}\nexport default class AuthenticatedClient extends Client { login() {} }\n",
		"data.ts":   "export interface User {}\n",
		"model.ts":  "interface User { name: string }\nexport { User } from './data';\n",
		"app.ts": "import Client from './client.js';\nimport { User } from './model.js';\n" +
			"export class ApiClient extends Client { run() { this.login(); } }\n" +
			"export interface Admin extends User {}\n" +
			"export class Account implements User { name = ''; }\n",
	})
	if got := entityAt(t, ents, "ApiClient", "app.ts").Extends; len(got) != 1 || got[0] != "external:Client" {
		t.Errorf("ApiClient extends = %v, want [external:Client]", got)
	}
	if got := entityAt(t, ents, "Admin", "app.ts").Extends; len(got) != 1 || got[0] != "external:User" {
		t.Errorf("Admin extends = %v, want [external:User]", got)
	}
	if got := entityAt(t, ents, "Account", "app.ts").Implements; len(got) != 1 || got[0] != "external:User" {
		t.Errorf("Account implements = %v, want [external:User]", got)
	}
}

// An extensionless `extends` import keeps the base resolver, which does not
// consult the ES export table: CommonJS and `export =` modules still link to
// the parsed base class.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSExtensionlessHierarchyImportKeepsBaseResolver(t *testing.T) {
	cases := []struct{ name, file, src, imp string }{
		{"module.exports", "base.js", "class Base {}\nmodule.exports = Base;\n", "import Base from './base';\n"},
		{"exports.Base", "base.js", "class Base {}\nexports.Base = Base;\n", "import { Base } from './base';\n"},
		{"export = in .ts", "base.ts", "class Base {}\nexport = Base;\n", "import Base from './base';\n"},
		{"export = in .d.ts", "base.d.ts", "declare class Base {}\nexport = Base;\n", "import Base from './base';\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ents := parseTree(t, map[string]string{c.file: c.src, "app.ts": c.imp + "export class Derived extends Base {}\n"})
			want := entityAt(t, ents, "Base", c.file).ID
			if got := entityAt(t, ents, "Derived", "app.ts").Extends; len(got) != 1 || got[0] != want {
				t.Errorf("Derived extends = %v, want [%s]", got, want)
			}
		})
	}
}
