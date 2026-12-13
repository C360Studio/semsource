package golang

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// TestParseFile_TypeParametersNeverBind pins #718: a name a function, a
// receiver or a generic type binds as a type parameter gets no edge, even when
// the package declares a type of that name, while the same name used where no
// binder of it is in scope keeps its edge to the declaration. The oracle is the
// declared T's own entity ID, as the parser emits it for the definition.
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_TypeParametersNeverBind(t *testing.T) {
	root := t.TempDir()
	code := `package a

type Stringer interface{ String() string }

type T struct{}

type Box[T any] struct {
	v T
	p *T
	s []T
}

type List[T any] []T

type Pair[K comparable, V any] struct {
	k K
	v V
	t T
}

func Identity[T any](v T) T { return v }

func (b Box[U]) Echo(v U) U { return v }

func (b *Box[T]) Ptr(v T) *T { return nil }

func Real[U any](v T) U {
	var z U
	return z
}

func Plain(v T) T { return v }

func Bounded[S Stringer](s S) S { return s }

func (b (Box[T])) ParenEcho(x T) T { return x }

func (b *(Box[T])) StarParen(x T) T { return x }

func (b Box[(T)]) IndexParen(x T) T { return x }

func (p *(Pair[(T), V])) Multi(x T, y V) (T, V) { return x, y }
`
	path := filepath.Join(root, "a.go")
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
	if tDef == nil || tDef.Type != ast.TypeStruct {
		t.Fatalf("struct T not emitted: %+v", tDef)
	}
	// name renders an edge target: the declared T as "T", anything else verbatim.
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
	tests := []struct {
		entity           string
		refs, params, rs []string
	}{
		{entity: "Box", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "List", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "Pair", refs: []string{"T"}, params: []string{}, rs: []string{}},
		{entity: "Identity", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "Echo", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "Ptr", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "Real", refs: []string{}, params: []string{"T"}, rs: []string{}},
		{entity: "Plain", refs: []string{}, params: []string{"T"}, rs: []string{"T"}},
		{entity: "Bounded", refs: []string{}, params: []string{}, rs: []string{}},
		// Parentheses around the receiver type, its star operand or an index
		// still bind (review round 1, finding 1), in both index forms.
		{entity: "ParenEcho", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "StarParen", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "IndexParen", refs: []string{}, params: []string{}, rs: []string{}},
		{entity: "Multi", refs: []string{}, params: []string{}, rs: []string{}},
	}
	for _, tc := range tests {
		e := byName[tc.entity]
		if e == nil {
			t.Errorf("%s: not emitted", tc.entity)
			continue
		}
		if got := name(e.References); !reflect.DeepEqual(got, tc.refs) {
			t.Errorf("%s references = %v, want %v", tc.entity, got, tc.refs)
		}
		if got := name(e.Parameters); !reflect.DeepEqual(got, tc.params) {
			t.Errorf("%s parameters = %v, want %v", tc.entity, got, tc.params)
		}
		if got := name(e.Returns); !reflect.DeepEqual(got, tc.rs) {
			t.Errorf("%s returns = %v, want %v", tc.entity, got, tc.rs)
		}
	}
}
