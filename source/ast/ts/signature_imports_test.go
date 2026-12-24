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
// an enum, a method signature, a Promise wrapper, an export list and an
// `import type`.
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
