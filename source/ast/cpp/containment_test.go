package cpp

import (
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestMembersDeclareTheirEnclosingParent(t *testing.T) {
	// The containment rule judges a symbol only through its declared parent
	// (#458), so a C++ member must name its namespace or class, and that parent
	// must list it (#595). Expected parents are read off the source by hand;
	// "" is the file.
	type want struct {
		name   string
		typ    ast.CodeEntityType
		parent string
	}
	for _, tc := range []struct {
		label, src string
		want       []want
	}{
		{
			label: "issue reproduction: out-of-line method inside the namespace",
			src:   "namespace n { class A { public: void m(); int x; }; void A::m() {} struct B {}; }\nint f() { return 1; }\n",
			want: []want{
				{"n", ast.TypeType, ""},
				{"f", ast.TypeFunction, ""},
				{"A", ast.TypeClass, "n"},
				{"B", ast.TypeStruct, "n"},
				{"m", ast.TypeMethod, "A"},
				{"x", ast.TypeVar, "A"},
			},
		},
		{
			label: "out-of-line method at file scope for a class this file defines",
			src:   "class R { void s(); };\nvoid R::s() {}\n",
			want:  []want{{"R", ast.TypeClass, ""}, {"s", ast.TypeMethod, "R"}},
		},
		{
			label: "out-of-line method of a class defined in another file",
			src:   "int Radio::send(const char *m) { return 0; }\nint g() { return 0; }\n",
			want:  []want{{"send", ast.TypeMethod, ""}, {"g", ast.TypeFunction, ""}},
		},
		{
			// The usual .cpp shape: the class is declared in a header, its
			// method defined here inside the reopened namespace.
			label: "out-of-line method in a namespace for a class defined in another file",
			src:   "namespace n { int Radio::send(const char *m) { return 0; } }\n",
			want:  []want{{"n", ast.TypeType, ""}, {"send", ast.TypeMethod, "n"}},
		},
		{
			// Sibling classes three namespaces deep share the enclosing scope
			// chain's backing array; each member must keep its own class, not
			// the last sibling's.
			label: "sibling classes three namespaces deep",
			src:   "namespace a { namespace b { namespace c { class X { int x1; }; class Y { int y1; }; } } }\n",
			want: []want{
				{"a", ast.TypeType, ""},
				{"b", ast.TypeType, "a"},
				{"c", ast.TypeType, "b"},
				{"X", ast.TypeClass, "c"},
				{"Y", ast.TypeClass, "c"},
				{"x1", ast.TypeVar, "X"},
				{"y1", ast.TypeVar, "Y"},
			},
		},
		{
			// The anonymous namespace still scopes its members (so a callable
			// there is a method, as before this change), but it is no entity.
			label: "anonymous namespace is no entity, so its members belong to the file",
			src:   "namespace { int hidden() { return 0; } }\n",
			want:  []want{{"hidden", ast.TypeMethod, ""}},
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			res := parse(t, "c.cpp", tc.src)
			byID := map[string]*ast.CodeEntity{}
			for _, e := range res.Entities {
				byID[e.ID] = e
			}
			if len(res.Entities)-1 != len(tc.want) {
				t.Errorf("got %d symbols, want %d", len(res.Entities)-1, len(tc.want))
			}
			for _, w := range tc.want {
				e := find(res, w.name, w.typ)
				if e == nil {
					t.Errorf("%s %s not extracted", w.typ, w.name)
					continue
				}
				parent := byID[e.ContainedBy]
				if parent == nil {
					t.Errorf("%s: declared parent %q is not in the parse", w.name, e.ContainedBy)
					continue
				}
				got := parent.Name
				if parent == res.FileEntity {
					got = ""
				}
				if got != w.parent {
					t.Errorf("%s: parent %q, want %q", w.name, got, w.parent)
				}
				if !slices.Contains(parent.Contains, e.ID) {
					t.Errorf("%s: parent %q does not list it", w.name, got)
				}
			}
		})
	}
}
