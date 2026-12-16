package golang

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

const genericIDs = "acme.test-platform.proj.golang."

// TestParseFile_GenericMethodNamedByItsType pins #759: a method of a generic
// type has the ID form and the receiver edge a plain type's method has, with
// no type parameter in either. Every expected ID is a literal.
// spec: entity-identity-safety / One entity ID per declaration within a parse pass
func TestParseFile_GenericMethodNamedByItsType(t *testing.T) {
	const types = `package a

type A[T any] struct{ v T }

type B[T any] struct{ v T }

type Pair[K comparable, V any] struct{ m map[K]V }

type P struct{}

`
	for _, tc := range []struct{ decl, id, receiver string }{
		{"func (p *P) Get() {}", "method.a-go-P-Get", "struct.a-go-P"},
		{"func (a *A[T]) Get() {}", "method.a-go-A-Get", "struct.a-go-A"},
		{"func (a *A[Renamed]) Get() {}", "method.a-go-A-Get", "struct.a-go-A"},
		{"func (A[_]) Get() {}", "method.a-go-A-Get", "struct.a-go-A"},
		{"func (b B[T]) Get() {}", "method.a-go-B-Get", "struct.a-go-B"},
		{"func (p *Pair[K, V]) Get() {}", "method.a-go-Pair-Get", "struct.a-go-Pair"},
		{"func (p Pair[_, V]) Get() {}", "method.a-go-Pair-Get", "struct.a-go-Pair"},
		{"func (p (P)) Get() {}", "method.a-go-P-Get", "struct.a-go-P"},
		{"func (a *(A[T])) Get() {}", "method.a-go-A-Get", "struct.a-go-A"},
		{"func (p (*Pair[K, V])) Get() {}", "method.a-go-Pair-Get", "struct.a-go-Pair"},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			root := writeModule(t, map[string]string{"a.go": types + tc.decl + "\n"})
			res, err := NewParser(testAuthority("acme"), "proj", root).ParseFile(context.Background(), filepath.Join(root, "a.go"))
			if err != nil {
				t.Fatal(err)
			}
			var got []*ast.CodeEntity
			for _, e := range res.Entities {
				if e.Type == ast.TypeMethod {
					got = append(got, e)
				}
			}
			if len(got) != 1 {
				t.Fatalf("methods = %d, want 1", len(got))
			}
			if got[0].ID != genericIDs+tc.id {
				t.Errorf("ID = %s, want %s", got[0].ID, genericIDs+tc.id)
			}
			if got[0].Receiver != genericIDs+tc.receiver {
				t.Errorf("receiver = %s, want %s", got[0].Receiver, genericIDs+tc.receiver)
			}
		})
	}
}

// TestTypeCheck_SameNamedGenericMethodsKeepTheirOwnCalls is #759's example,
// type-checked: each Get has its own caller and its own callee.
// spec: entity-identity-safety / One entity ID per declaration within a parse pass
func TestTypeCheck_SameNamedGenericMethodsKeepTheirOwnCalls(t *testing.T) {
	needGo(t)
	root := writeModule(t, map[string]string{
		"go.mod": "module example.com/g\n\ngo 1.22\n",
		"a.go": `package g

type A[T any] struct{ v T }

type B[T any] struct{ v T }

func onlyA() {}

func onlyB() {}

func (a *A[T]) Get() T { onlyA(); return a.v }

func (b *B[T]) Get() T { onlyB(); return b.v }

func callsA(a *A[int]) int { return a.Get() }

func callsB(b *B[int]) int { return b.Get() }
`,
	})
	results := parseModule(t, root)
	if f := checkModule(t, root, results); len(f) != 0 {
		t.Fatalf("failures = %v, want none", f)
	}
	calls := map[string][]string{}
	for _, r := range results {
		for _, e := range r.Entities {
			if len(e.Calls) > 0 {
				calls[e.ID] = e.Calls
			}
		}
	}
	want := map[string][]string{
		genericIDs + "method.a-go-A-Get":    {genericIDs + "function.a-go-onlyA"},
		genericIDs + "method.a-go-B-Get":    {genericIDs + "function.a-go-onlyB"},
		genericIDs + "function.a-go-callsA": {genericIDs + "method.a-go-A-Get"},
		genericIDs + "function.a-go-callsB": {genericIDs + "method.a-go-B-Get"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
}
