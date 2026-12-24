package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// The requirements' texts, copied as literal oracles.
const (
	wantScriptCallable = "This index links a TypeScript, JavaScript or Svelte function only to calls that name it: f() on " +
		"a function of the same file or one imported from a module in the same tree, ns.f() through a namespace import, and " +
		"this.m() on a method of the class itself. It never links a call on any other value, a call chain, a computed call, " +
		"a call through a re-export past one hop, a function used as a value, or a call through an unresolved package " +
		"import or from another repository (#799)."
	wantScriptType = "This index links a TypeScript, JavaScript or Svelte type only to the classes and interfaces that " +
		"extend or implement it, and to the functions in its own file that take or return it. It never links a new " +
		"expression, a field or variable type, a parameter or return type written in another file (#850), a type argument " +
		"such as Promise<T>, a use inside a body, or a use through an unresolved package import or from another " +
		"repository (#799)."
	wantSvelteComponent = "This index links no use of a Svelte component: a <Component /> in another component's markup is " +
		"not linked (#851)."
	wantScriptOther = "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)."

	wantJavaCallable = "This index links a Java method or constructor only to calls whose receiver it can read from a " +
		"declaration: m() and this.m() in its own class or a subclass, x.m() on a declared parameter, local variable or " +
		"field, Type.m(), and new Type(...). It never links a call made through an interface or superclass method it " +
		"overrides, a call chain, super.m(), a field access such as this.x.m(), a var-declared variable, a method reference, " +
		"a statically imported method, a call in a field initializer or initializer block, or a call inside an anonymous or " +
		"local class (#801)."
	wantJavaType = "This index links a Java type only to the types that extend or implement it, its own methods, and " +
		"the fields, parameters and return types that name it. It never links a type argument such as List<T>, a local " +
		"variable, a new expression, a static call, an annotation, a cast or instanceof, a type written with its package " +
		"name, or a use from another repository (#801)."
	wantJavaOther = "This index links no use of this kind of Java symbol (#801)."

	wantPythonCallable = "This index links a Python function only to calls that name it: f() on a function of the same " +
		"module or one imported from a module in the same tree, and self.m() or cls.m() on a method of the class itself. It " +
		"never links a call on any other object, self.m() on a method a parent class defines, a class instantiation, a " +
		"function used as a value, a call in a parameter default, or a call from another repository (#802)."
	wantPythonType = "This index links a Python class only to its subclasses, its methods, and the parameters, return " +
		"types and module variables annotated with its bare name. It never links an instantiation, an annotation that wraps " +
		"it such as Optional[C], list[C] or C | None, a use inside a body, or a use from another repository (#802)."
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
		"class": wantScriptType, "interface": wantScriptType, "type": wantScriptType, "enum": wantScriptType,
		"const": wantScriptOther, "var": wantScriptOther, "file": wantScriptOther,
	}
	assertSeedNotes(t, "typescript", ts)
	assertSeedNotes(t, "javascript", ts)
	assertSeedNotes(t, "svelte", map[string]string{
		"function":  wantScriptCallable,
		"interface": wantScriptType, "type": wantScriptType,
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
