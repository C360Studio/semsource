package python

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// parseTypeParamFixture parses code as a.py and returns its entities by
// "<type>:<name>", failing when the class named T is missing.
func parseTypeParamFixture(t *testing.T, code string) (map[string]*ast.CodeEntity, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "a.py")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := NewParser(testAuthority("acme"), "proj", root).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]*ast.CodeEntity{}
	for _, e := range res.Entities {
		byKey[string(e.Type)+":"+e.Name] = e
	}
	tDef := byKey["class:T"]
	if tDef == nil {
		t.Fatalf("class T not emitted")
	}
	return byKey, tDef.ID
}

type typeParamCase struct {
	key        string
	params, rs []string
}

// checkTypeParamCases compares each entity's parameter and return edges, the
// declared class T rendered as "T".
func checkTypeParamCases(t *testing.T, byKey map[string]*ast.CodeEntity, tID string, cases []typeParamCase) {
	t.Helper()
	name := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if id == tID {
				id = "T"
			}
			out = append(out, id)
		}
		return out
	}
	for _, tc := range cases {
		e := byKey[tc.key]
		if e == nil {
			t.Errorf("%s: not emitted", tc.key)
			continue
		}
		if got := name(e.Parameters); !reflect.DeepEqual(got, tc.params) {
			t.Errorf("%s parameters = %v, want %v", tc.key, got, tc.params)
		}
		if got := name(e.Returns); !reflect.DeepEqual(got, tc.rs) {
			t.Errorf("%s returns = %v, want %v", tc.key, got, tc.rs)
		}
	}
}

// TestParseFile_TypeParametersNeverBind pins #718 for PEP 695: a type
// parameter a function or an enclosing generic class declares gets no edge,
// even beside a class of that name, while the same name used where no type
// parameter of it is in scope keeps its edge to the class.
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_TypeParametersNeverBind(t *testing.T) {
	byKey, tID := parseTypeParamFixture(t, `class T:
    pass

def identity[T](x: T) -> T:
    return x

def quoted[T](x: "T") -> "T":
    return x

def variadic[*Ts, **P, B: int](x: Ts, y: P) -> B:
    return x

def real[U](x: T) -> U:
    return x

def plain(x: T) -> T:
    return x

class Box[T]:
    def get(self, x: T) -> T:
        return x

    def ident[U](self, x: U) -> U:
        return x

class Gen:
    def plain_m(self, x: T) -> T:
        return x
`)
	none := []string{}
	self := []string{"builtin:any"}
	checkTypeParamCases(t, byKey, tID, []typeParamCase{
		{key: "function:identity", params: none, rs: none},
		{key: "function:quoted", params: none, rs: none},
		{key: "function:variadic", params: none, rs: none},
		{key: "function:real", params: []string{"T"}, rs: none},
		{key: "function:plain", params: []string{"T"}, rs: []string{"T"}},
		{key: "method:get", params: self, rs: none},
		{key: "method:ident", params: self, rs: none},
		{key: "method:plain_m", params: []string{"builtin:any", "T"}, rs: []string{"T"}},
	})
}

// TestParseFile_TypingTypeVarBindsUntilAClassRebinds pins #718's module-level
// TypeVar case (judge ruling, PR #719): `T = TypeVar("T")` makes T a type
// variable for the functions after it, so `identity` gets no edge, until a
// later `class T` rebinds the name, after which `real` gets both edges to that
// class. `typing.TypeVar` binds the same way; a TypeVar from another module
// does not.
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_TypingTypeVarBindsUntilAClassRebinds(t *testing.T) {
	byKey, tID := parseTypeParamFixture(t, `import typing
from typing import TypeVar
import mylib

T = TypeVar("T")

value: T

def identity(x: T) -> T:
    return x

class Holder:
    def take(self, x: T) -> T:
        return x

class T:
    def own(self, x: T) -> T:
        return x

after: T

def real(x: T) -> T:
    return x

V = typing.TypeVar("V")

def via_module(x: V) -> V:
    return x

W = mylib.TypeVar("W")

def foreign(x: W) -> W:
    return x
`)
	none := []string{}
	wID := byKey["function:foreign"]
	if wID == nil || len(wID.Parameters) != 1 || len(wID.Returns) != 1 {
		t.Fatalf("foreign: want one parameter and one return edge (W is no typing TypeVar), got %+v", wID)
	}
	// Annotated module variables follow the same binding as the functions
	// beside them (review round 1, finding 2): before the class, no edge;
	// after it, the class.
	for key, want := range map[string][]string{"var:value": nil, "var:after": {tID}} {
		if e := byKey[key]; e == nil {
			t.Errorf("%s not emitted", key)
		} else if !reflect.DeepEqual(e.References, want) {
			t.Errorf("%s references = %v, want %v", key, e.References, want)
		}
	}
	checkTypeParamCases(t, byKey, tID, []typeParamCase{
		{key: "function:identity", params: none, rs: none},
		{key: "method:take", params: []string{"builtin:any"}, rs: none},
		{key: "function:real", params: []string{"T"}, rs: []string{"T"}},
		// Inside class T's own body the name still means the TypeVar: the class
		// statement rebinds T only once it completes (review round 1, finding 2).
		{key: "method:own", params: []string{"builtin:any"}, rs: none},
		{key: "function:via_module", params: none, rs: none},
	})
}

// TestParseFile_TypeVarSpellingsBind pins review round 2, finding 2: a typing
// TypeVar binds however its assignment is grouped or spaced, and an annotation
// without a value (`T: TypeVar`) leaves it bound. In each variant `value`,
// `f`'s parameter and `f`'s return name the TypeVar (no edge) and `real`,
// after `class T`, names the class. A TypeVar from another module is an ordinary
// assignment, so `class T` binds the name a second time and nothing gets an
// edge, `real` included (the control; nearest-scope-type-binding).
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_TypeVarSpellingsBind(t *testing.T) {
	const tmpl = `import typing
import mylib
from typing import TypeVar
%s
value: T

def f(x: T) -> T:
    return x

class T:
    pass

def real(x: T) -> T:
    return x
`
	tests := []struct {
		name, binding string
		bound         bool
	}{
		{"annotation-only keeps the binding", "T = TypeVar(\"T\")\nT: TypeVar", true},
		{"parenthesized call", "T = (TypeVar(\"T\"))", true},
		{"parenthesized target", "(T) = TypeVar(\"T\")", true},
		{"parenthesized callee", "T = (TypeVar)(\"T\")", true},
		{"parenthesized module", "T = (typing).TypeVar(\"T\")", true},
		{"comment inside the parentheses", "T = (  # a type variable\n    TypeVar(\"T\")\n)", true},
		{"spaced attribute", "T = typing . TypeVar(\"T\")", true},
		{"foreign factory", "T = mylib.TypeVar(\"T\")", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			byKey, tID := parseTypeParamFixture(t, fmt.Sprintf(tmpl, tc.binding))
			var before []string
			if e := byKey["var:value"]; e == nil {
				t.Fatalf("var:value not emitted")
			} else if !reflect.DeepEqual(e.References, before) {
				t.Errorf("value references = %v, want %v", e.References, before)
			}
			f, after := byKey["function:f"], byKey["function:real"]
			if f == nil || after == nil {
				t.Fatalf("f or real not emitted")
			}
			if !reflect.DeepEqual(f.Parameters, before) || !reflect.DeepEqual(f.Returns, before) {
				t.Errorf("f parameters/returns = %v / %v, want %v", f.Parameters, f.Returns, before)
			}
			var want []string
			if tc.bound {
				want = []string{tID}
			}
			if !reflect.DeepEqual(after.Parameters, want) || !reflect.DeepEqual(after.Returns, want) {
				t.Errorf("real parameters/returns = %v / %v, want %v", after.Parameters, after.Returns, want)
			}
		})
	}
}
