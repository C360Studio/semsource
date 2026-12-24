package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// The requirements' texts, copied as literal oracles.
const (
	wantScriptCallable = "This index links a TypeScript, JavaScript or Svelte function only to calls inside a function's body " +
		"that name it: f() on a function of the same file or one imported from a module in the same tree, " +
		"ns.f() through a namespace import, and this.m() on a method of the class itself. It never links a " +
		"call at a file's or script's top level or in Svelte markup, a call on any other value, a call chain, " +
		"a computed call, a call through a re-export past one hop, a function used as a value, or a call " +
		"through an unresolved package import or from another repository (#799)."
	wantScriptHierarchy = "This index links a TypeScript or JavaScript class only to the classes that extend it, and an " +
		"interface only to the classes that implement it and the interfaces that extend it. It never links a " +
		"parameter or return type, even in its own file, a new expression, a field or variable type, a type " +
		"argument such as Promise<T>, a use inside a body, an extends or implements in a Svelte script, or a " +
		"use through an unresolved package import or from another repository (#799)."
	wantScriptUnlinkedType = "This index links no use of a TypeScript or JavaScript type alias or enum, or of a Svelte interface " +
		"or type alias: an extends or implements naming it, a parameter or return type, a field or variable " +
		"type and a use inside a body are not linked (#799)."
	wantSvelteComponent = "This index links a Svelte component only to the components whose markup renders it as <X /> through " +
		"a default import whose specifier itself ends in .svelte and names its file in the same tree: " +
		"relative, or through $lib or tsconfig or jsconfig paths. It never links an import whose specifier " +
		"does not end in .svelte, even one a paths alias maps to the file, a component from a package, a " +
		"dotted tag such as <UI.Button>, a dynamic component, an import { default as X }, a use outside " +
		"markup such as mount(App), or a use from another repository."
	wantScriptOther  = "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)."
	wantJavaCallable = "This index links a Java method or constructor only to calls whose receiver it can read from a " +
		"declaration: m() and this.m() in its own class or a subclass, x.m() on a declared parameter, local " +
		"variable or field, Type.m(), and new Type(...). It never links a call among overloads that take the " +
		"same number of arguments, a call made through an interface or superclass method it overrides, a call " +
		"chain, super.m(), a field access such as this.x.m(), a var-declared variable, a method reference, a " +
		"statically imported method, a call in a field initializer or initializer block, or a call inside an " +
		"anonymous or local class (#801)."
	wantJavaType = "This index links a Java type to the types that extend or implement it and to its own methods. It " +
		"links a field, parameter or return type naming it only when the type is declared in the same file or " +
		"is a member type in scope. It never links a field, parameter or return type naming a top-level type " +
		"from another file or by its package name, a type argument such as List<T>, a local variable, a new " +
		"expression, a static call, an annotation, a cast or instanceof, or a use from another repository " +
		"(#801)."
	wantJavaOther      = "This index links no use of this kind of Java symbol (#801)."
	wantPythonCallable = "This index links a Python function only to calls inside a function's body that name it: f() on a " +
		"function of the same module or one imported from a module in the same tree, m.f() through an " +
		"imported module or its alias, and self.m() or cls.m() on a method of the class itself. It never " +
		"links a call at a module's top level or in a class body, a call on any other object, self.m() on a " +
		"method a parent class defines, a class instantiation, a function used as a value, a call in a " +
		"parameter default, or a call from another repository (#802)."
	wantPythonType = "This index links a Python class only to its subclasses, its methods, and the parameters, return " +
		"types and module variables annotated with its name, bare or through an imported module or its alias " +
		"(m.C). It never links an instantiation, an annotation that wraps it such as Optional[C], list[C] or " +
		"C | None, a use inside a body, or a use from another repository (#802)."
	wantPythonOther = "This index links no use of this kind of Python symbol (#802)."
)

// assertSeedNotes checks, for each kind, that a seed of domain and kind with no
// dependents carries complete false and want through code_impact, and that a
// failed neighbors read keeps want after the read-failed sentence.
func assertSeedNotes(t *testing.T, domain string, kinds map[string]string) {
	t.Helper()
	for kind, want := range kinds {
		t.Run(domain+"/"+kind, func(t *testing.T) {
			seed := depPrefix + "github-com-acme-app." + domain + "." + kind + ".src-store-Store"
			g := fusiontest.NewMemGraph()
			g.AddEntity(seed, map[string]any{ast.DcTitle: "Store", ast.CodeType: kind, ast.CodePath: "src/store"})
			g.SetResolve("Store", seed)

			c := newTestComponent("code", g, fusiontest.NewMemStore())
			var got struct {
				Dependents map[string]dependents `json:"dependents"`
			}
			if err := json.Unmarshal(mustServe(t, c, "impact", []byte(`{"query":"Store","dependents":{}}`)), &got); err != nil {
				t.Fatal(err)
			}
			d := got.Dependents[seed]
			if d.Complete || d.Note != want || len(d.Entries) != 0 {
				t.Errorf("complete %v, entries %d, note %q", d.Complete, len(d.Entries), d.Note)
			}

			ig := &incomingGraph{MemGraph: g, seed: seed, err: errors.New("timeout")}
			resp := fusion.Response{Nodes: []fusion.Node{{Name: "Store", Handle: seed}}}
			failed := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[seed]
			raw, _ := json.Marshal(failed)
			var wire dependents
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Complete || wire.Note != wantReadFailed+" "+want {
				t.Errorf("failed read: complete %v, note %q", wire.Complete, wire.Note)
			}
		})
	}
}

// TestImpactDependentsScriptSeedsCarryNotes: every TypeScript, JavaScript and
// Svelte kind's note is its requirement text, beside complete false, through
// code_impact and on a failed read. A method called only on a value has no
// caller edge, so it lists none.
// spec: fusion-gateway / TypeScript, JavaScript and Svelte dependents disclose what the index omits
func TestImpactDependentsScriptSeedsCarryNotes(t *testing.T) {
	ts := map[string]string{
		"function": wantScriptCallable, "method": wantScriptCallable,
		"class": wantScriptHierarchy, "interface": wantScriptHierarchy, "type": wantScriptUnlinkedType, "enum": wantScriptUnlinkedType,
		"const": wantScriptOther, "var": wantScriptOther, "file": wantScriptOther,
	}
	assertSeedNotes(t, "typescript", ts)
	assertSeedNotes(t, "javascript", ts)
	assertSeedNotes(t, "svelte", map[string]string{
		"function":  wantScriptCallable,
		"interface": wantScriptUnlinkedType, "type": wantScriptUnlinkedType,
		"component": wantSvelteComponent,
		"const":     wantScriptOther, "var": wantScriptOther, "file": wantScriptOther,
	})
}

// TestImpactDependentsJavaSeedsCarryNotes: every Java kind's note is its
// requirement text, beside complete false, through code_impact and on a failed
// read.
// spec: fusion-gateway / Java dependents disclose what the index omits
func TestImpactDependentsJavaSeedsCarryNotes(t *testing.T) {
	assertSeedNotes(t, "java", map[string]string{
		"method": wantJavaCallable,
		"class":  wantJavaType, "interface": wantJavaType, "enum": wantJavaType, "struct": wantJavaType,
		"var": wantJavaOther, "file": wantJavaOther,
	})
}

// TestImpactDependentsPythonSeedsCarryNotes: every Python kind's note is its
// requirement text, beside complete false, through code_impact and on a failed
// read.
// spec: fusion-gateway / Python dependents disclose what the index omits
func TestImpactDependentsPythonSeedsCarryNotes(t *testing.T) {
	assertSeedNotes(t, "python", map[string]string{
		"function": wantPythonCallable, "method": wantPythonCallable,
		"class": wantPythonType, "struct": wantPythonType,
		"const": wantPythonOther, "var": wantPythonOther, "file": wantPythonOther,
	})
}

// TestImpactDependentsJavaTypeFromAnotherFile: a class extended from another
// file lists the subclass, while that file's field, parameter and return
// naming it link to no entity, so they are not listed and the note says so.
// spec: fusion-gateway / Java dependents disclose what the index omits
func TestImpactDependentsJavaTypeFromAnotherFile(t *testing.T) {
	g, ids, _ := parseSources(t, map[string]string{
		"p/C.java":   "package p;\npublic class C {}\n",
		"p/App.java": "package p;\nclass App extends p.C { C field; C run(C x) { return x; } }\n",
	})
	seed := mustID(t, ids, "p/C.java:C")
	c := sigComponent(t, g)
	if got, want := dependentRoles(t, c, seed), []string{"extended_by:App"}; !slices.Equal(got, want) {
		t.Errorf("dependents = %v, want %v", got, want)
	}
	body, _ := json.Marshal(map[string]any{"query": seed, "dependents": map[string]any{}})
	raw, err := c.serve(context.Background(), "impact", body)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Dependents map[string]dependents `json:"dependents"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if d := got.Dependents[seed]; d.Complete || d.Note != wantJavaType {
		t.Errorf("complete %v, note %q", d.Complete, d.Note)
	}
}

// TestImpactDependentsSvelteComponentRenderedByAnother: a component another
// component renders through a default import of its .svelte file lists that
// component, beside complete false and the component text.
// spec: fusion-gateway / TypeScript, JavaScript and Svelte dependents disclose what the index omits
func TestImpactDependentsSvelteComponentRenderedByAnother(t *testing.T) {
	g, ids, _ := parseSources(t, map[string]string{
		"Button.svelte": "<script>export let label;</script>\n<button>{label}</button>\n",
		"App.svelte":    "<script>import Button from './Button.svelte';</script>\n<Button label=\"x\" />\n",
	})
	seed := mustID(t, ids, "Button.svelte:Button")
	c := sigComponent(t, g)
	if got, want := dependentRoles(t, c, seed), []string{"referenced_by:App"}; !slices.Equal(got, want) {
		t.Errorf("dependents = %v, want %v", got, want)
	}
	body, _ := json.Marshal(map[string]any{"query": seed, "dependents": map[string]any{}})
	raw, err := c.serve(context.Background(), "impact", body)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Dependents map[string]dependents `json:"dependents"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if d := got.Dependents[seed]; d.Complete || d.Note != wantSvelteComponent {
		t.Errorf("complete %v, note %q", d.Complete, d.Note)
	}
}

// TestImpactDependentsSvelteComponentThroughPathsAlias: a paths alias links a
// rendered component only when the import specifier itself ends in .svelte,
// from a tsconfig.json or a jsconfig.json, and the note says so either way.
// spec: fusion-gateway / TypeScript, JavaScript and Svelte dependents disclose what the index omits
func TestImpactDependentsSvelteComponentThroughPathsAlias(t *testing.T) {
	const button = "<script>export let label;</script>\n<button>{label}</button>\n"
	app := func(spec string) string {
		return "<script>import Button from '" + spec + "';</script>\n<Button label=\"x\" />\n"
	}
	for _, tc := range []struct {
		name, config, paths, spec string
		want                      []string
	}{
		{"jsconfig wildcard to a .svelte specifier", "jsconfig.json", `{"@ui/*":["./*"]}`, "@ui/Button.svelte", []string{"referenced_by:App"}},
		{"tsconfig alias naming the file", "tsconfig.json", `{"@button":["./Button.svelte"]}`, "@button", []string{}},
		{"jsconfig alias naming the file", "jsconfig.json", `{"@button":["./Button.svelte"]}`, "@button", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, ids, _ := parseSources(t, map[string]string{
				tc.config:       `{"compilerOptions":{"baseUrl":".","paths":` + tc.paths + `}}`,
				"Button.svelte": button,
				"App.svelte":    app(tc.spec),
			})
			seed := mustID(t, ids, "Button.svelte:Button")
			c := sigComponent(t, g)
			if got := dependentRoles(t, c, seed); !slices.Equal(got, tc.want) {
				t.Errorf("dependents = %v, want %v", got, tc.want)
			}
			body, _ := json.Marshal(map[string]any{"query": seed, "dependents": map[string]any{}})
			raw, err := c.serve(context.Background(), "impact", body)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Dependents map[string]dependents `json:"dependents"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if d := got.Dependents[seed]; d.Complete || d.Note != wantSvelteComponent {
				t.Errorf("complete %v, note %q", d.Complete, d.Note)
			}
		})
	}
}
