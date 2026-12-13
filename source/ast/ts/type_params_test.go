package ts

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// TestParseFile_TypeParametersNeverBind pins #718: a type parameter a
// function, an arrow function, a method or an enclosing generic class declares
// gets no edge, even beside a class of that name, while the same name used
// where no type parameter of it is in scope keeps its edge. The oracle is the
// declared class T's own entity ID.
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_TypeParametersNeverBind(t *testing.T) {
	root := t.TempDir()
	code := `export class T {}

export function identity<T>(x: T): T { return x; }
export function arr<T>(xs: T[]): T[] { return xs; }
export function real<U>(x: T): U { return null as any; }
export function plain(x: T): T { return x; }
export const arrow = <T>(x: T): T => x;
export const arrowReal = <U>(x: T): U => null as any;

export class Box<T> {
  get(x: T): T { return x; }
  id<U>(x: U): U { return x; }
}

export class Gen {
  plainM(x: T): T { return x; }
}
`
	path := filepath.Join(root, "a.ts")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := NewParser(testAuthority("acme"), "proj", root).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*ast.CodeEntity{}
	for _, e := range res.Entities {
		byName[e.Name] = e
	}
	tDef := byName["T"]
	if tDef == nil || tDef.Type != ast.TypeClass {
		t.Fatalf("class T not emitted: %+v", tDef)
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
		entity     string
		params, rs []string
	}{
		{entity: "identity", params: none, rs: none},
		{entity: "arr", params: none, rs: none},
		{entity: "real", params: []string{"T"}, rs: none},
		{entity: "plain", params: []string{"T"}, rs: []string{"T"}},
		{entity: "arrow", params: none, rs: none},
		{entity: "arrowReal", params: []string{"T"}, rs: none},
		{entity: "get", params: none, rs: none},
		{entity: "id", params: none, rs: none},
		{entity: "plainM", params: []string{"T"}, rs: []string{"T"}},
	}
	for _, tc := range tests {
		e := byName[tc.entity]
		if e == nil {
			t.Errorf("%s: not emitted", tc.entity)
			continue
		}
		if got := name(e.Parameters); !reflect.DeepEqual(got, tc.params) {
			t.Errorf("%s parameters = %v, want %v", tc.entity, got, tc.params)
		}
		if got := name(e.Returns); !reflect.DeepEqual(got, tc.rs) {
			t.Errorf("%s returns = %v, want %v", tc.entity, got, tc.rs)
		}
	}
}
