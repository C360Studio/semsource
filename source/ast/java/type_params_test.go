package java

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// TestParseFile_TypeVariablesNeverBind pins #718: a type variable a method, a
// constructor or an enclosing generic class declares gets no edge, even beside
// a class of that name, while the same name used where no type variable of it
// is in scope keeps its edge. The oracle is the declared class T's own entity ID.
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_TypeVariablesNeverBind(t *testing.T) {
	root := t.TempDir()
	code := `package a;

class Base {}

class T {}

class Box<T> {
    T v;
    T[] arr;
    Box(T init) {}
    <U> U id(U x) { return x; }
    T get() { return v; }
    T real(a.T t) { return null; }
    class Inner {
        T w;
        T peek() { return null; }
    }
}

class Gen {
    <C> Gen(C c) {}
    <T> T identity(T x) { return x; }
    T plain() { return null; }
    <U> U realU(T x) { return null; }
    <S extends Base> S bounded(S s) { return s; }
}
`
	path := filepath.Join(root, "a", "A.java")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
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
	name := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if id == tDef.ID {
				id = "T"
			}
			out = append(out, id)
		}
		return out
	}
	none := []string{}
	tests := []struct {
		key              string
		refs, params, rs []string
	}{
		{key: "var:v", refs: none, params: none, rs: none},
		{key: "var:arr", refs: none, params: none, rs: none},
		{key: "method:Box", refs: none, params: none, rs: none},
		{key: "method:id", refs: none, params: none, rs: none},
		{key: "method:get", refs: none, params: none, rs: none},
		{key: "method:real", refs: none, params: []string{"external:a.T"}, rs: none},
		{key: "var:w", refs: none, params: none, rs: none},
		{key: "method:peek", refs: none, params: none, rs: none},
		{key: "method:Gen", refs: none, params: none, rs: none},
		{key: "method:identity", refs: none, params: none, rs: none},
		{key: "method:plain", refs: none, params: none, rs: []string{"T"}},
		{key: "method:realU", refs: none, params: []string{"T"}, rs: none},
		{key: "method:bounded", refs: none, params: none, rs: none},
	}
	for _, tc := range tests {
		e := byKey[tc.key]
		if e == nil {
			t.Errorf("%s: not emitted", tc.key)
			continue
		}
		if got := name(e.References); !reflect.DeepEqual(got, tc.refs) {
			t.Errorf("%s references = %v, want %v", tc.key, got, tc.refs)
		}
		if got := name(e.Parameters); !reflect.DeepEqual(got, tc.params) {
			t.Errorf("%s parameters = %v, want %v", tc.key, got, tc.params)
		}
		if got := name(e.Returns); !reflect.DeepEqual(got, tc.rs) {
			t.Errorf("%s returns = %v, want %v", tc.key, got, tc.rs)
		}
	}
}
