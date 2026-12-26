package cpp

import (
	"sort"
	"strings"
	"testing"
)

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestMembersDeclareTheirEnclosingParent(t *testing.T) {
	// The containment rule judges a symbol only through its declared parent
	// (#458), so a C++ member must name its namespace or class, and that parent
	// alone must list it (#595). Each case maps every emitted entity, by ID
	// instance, to its parent's ("" is the file). Parents are read off the
	// source by hand. The ID instances are those the parser at 0734071 (before
	// #595) emits for the same source, so the table also pins identity.
	const prefix = "acme.test-platform.proj.cpp."
	for _, tc := range []struct {
		label, src string
		parent     map[string]string
	}{
		{
			label: "issue reproduction: out-of-line method inside the namespace",
			src:   "namespace n { class A { public: void m(); int x; }; void A::m() {} struct B {}; }\nint f() { return 1; }\n",
			parent: map[string]string{
				"type.c-cpp-n":              "",
				"function.c-cpp-f-2e38e7":   "",
				"class.c-cpp-n-A":           "type.c-cpp-n",
				"struct.c-cpp-n-B":          "type.c-cpp-n",
				"method.c-cpp-n-A-m-2e38e7": "class.c-cpp-n-A", // prototype and definition, folded
				"var.c-cpp-n-A-x":           "class.c-cpp-n-A",
			},
		},
		{
			label: "out-of-line method at file scope for a class this file defines",
			src:   "class R { void s(); };\nvoid R::s() {}\n",
			parent: map[string]string{
				"class.c-cpp-R":           "",
				"method.c-cpp-R-s-2e38e7": "class.c-cpp-R",
			},
		},
		{
			label: "out-of-line method of a class defined in another file",
			src:   "int Radio::send(const char *m) { return 0; }\nint g() { return 0; }\n",
			parent: map[string]string{
				"method.c-cpp-Radio-send-385e3c": "",
				"function.c-cpp-g-2e38e7":        "",
			},
		},
		{
			// The usual .cpp shape: the class is declared in a header, its
			// method defined here inside the reopened namespace.
			label: "out-of-line method in a namespace for a class defined in another file",
			src:   "namespace n { int Radio::send(const char *m) { return 0; } }\n",
			parent: map[string]string{
				"type.c-cpp-n":                     "",
				"method.c-cpp-n-Radio-send-385e3c": "type.c-cpp-n",
			},
		},
		{
			// Sibling classes three namespaces deep share the enclosing scope
			// chain's backing array; each member must keep its own class.
			label: "sibling classes three namespaces deep",
			src:   "namespace a { namespace b { namespace c { class X { int x1; }; class Y { int y1; }; } } }\n",
			parent: map[string]string{
				"type.c-cpp-a":         "",
				"type.c-cpp-a-b":       "type.c-cpp-a",
				"type.c-cpp-a-b-c":     "type.c-cpp-a-b",
				"class.c-cpp-a-b-c-X":  "type.c-cpp-a-b-c",
				"class.c-cpp-a-b-c-Y":  "type.c-cpp-a-b-c",
				"var.c-cpp-a-b-c-X-x1": "class.c-cpp-a-b-c-X",
				"var.c-cpp-a-b-c-Y-y1": "class.c-cpp-a-b-c-Y",
			},
		},
		{
			// The anonymous namespace still scopes its members (a callable
			// there is a method, as before #595), but it is no entity.
			label:  "anonymous namespace is no entity, so its members belong to the file",
			src:    "namespace { int hidden() { return 0; } }\n",
			parent: map[string]string{"method.c-cpp-e3b0c442-hidden-2e38e7": ""},
		},
		{
			// A .cpp file's private class, defined out of line below the
			// unnamed namespace, belongs to that class (clang++ accepts it).
			label: "out-of-line method of a class in an unnamed namespace",
			src:   "namespace { class Impl { void run(); }; }\nvoid Impl::run() {}\n",
			parent: map[string]string{
				"class.c-cpp-e3b0c442-Impl":             "",
				"method.c-cpp-e3b0c442-Impl-run-2e38e7": "class.c-cpp-e3b0c442-Impl",
				"method.c-cpp-Impl-run-2e38e7":          "class.c-cpp-e3b0c442-Impl",
			},
		},
		{
			// Legal: only a use of A would be ambiguous. Each A keeps its own
			// members.
			label: "same-named classes inside and beside an unnamed namespace",
			src:   "namespace { class A { void m(); }; }\nclass A { void k(); };\n",
			parent: map[string]string{
				"class.c-cpp-A":                    "",
				"class.c-cpp-e3b0c442-A":           "",
				"method.c-cpp-A-k-2e38e7":          "class.c-cpp-A",
				"method.c-cpp-e3b0c442-A-m-2e38e7": "class.c-cpp-e3b0c442-A",
			},
		},
		{
			// A leading :: names the global scope even inside namespace net.
			label: "leading global qualifier inside the namespace",
			src:   "namespace net { struct Client { void start(); }; void ::net::Client::start() {} }\n",
			parent: map[string]string{
				"type.c-cpp-net":                                    "",
				"struct.c-cpp-net-Client":                           "type.c-cpp-net",
				"method.c-cpp-net-Client-start-2e38e7":              "struct.c-cpp-net-Client",
				"method.c-cpp-net-e3b0c442-net-Client-start-2e38e7": "struct.c-cpp-net-Client",
			},
		},
		{
			// client.hpp declares net::Client; this file has a private
			// Client of its own. A definition inside namespace net cannot
			// belong to a Client outside net, so with net::Client absent it
			// falls back to net (clang++ accepts this with the header).
			label: "header-declared class beside a private same-named class",
			src:   "#include \"client.hpp\"\nnamespace { struct Client { void log() {} }; }\nnamespace net { void Client::start() {} }\n",
			parent: map[string]string{
				"type.c-cpp-net":                          "",
				"struct.c-cpp-e3b0c442-Client":            "",
				"method.c-cpp-e3b0c442-Client-log-2e38e7": "struct.c-cpp-e3b0c442-Client",
				"method.c-cpp-net-Client-start-2e38e7":    "type.c-cpp-net",
			},
		},
		{
			// net::Impl names the class in net's unnamed namespace, the one
			// match through it.
			label: "private class in a named namespace's unnamed namespace",
			src:   "namespace net { namespace { struct Impl { void start(); }; } }\nvoid net::Impl::start() {}\n",
			parent: map[string]string{
				"type.c-cpp-net":                              "",
				"struct.c-cpp-net-e3b0c442-Impl":              "type.c-cpp-net",
				"method.c-cpp-net-e3b0c442-Impl-start-2e38e7": "struct.c-cpp-net-e3b0c442-Impl",
				"method.c-cpp-net-Impl-start-2e38e7":          "struct.c-cpp-net-e3b0c442-Impl",
			},
		},
		{
			// Spacing inside template arguments is insignificant: the
			// definition belongs to the specialization, not the primary.
			label: "specialization spelled with different spacing",
			src:   "template<class T, class U> struct Serializer {};\ntemplate<> struct Serializer<int, double> { void write(); };\nvoid Serializer<int,double>::write() {}\n",
			parent: map[string]string{
				"struct.c-cpp-Serializer":                                    "",
				"struct.c-cpp-Serializer-int--double--d683cae1":              "",
				"method.c-cpp-Serializer-int--double--d683cae1-write-2e38e7": "struct.c-cpp-Serializer-int--double--d683cae1",
				"method.c-cpp-Serializer-int-double--7b586ad2-write-2e38e7":  "struct.c-cpp-Serializer-int--double--d683cae1",
			},
		},
		{
			// A qualified name is looked up from the innermost enclosing
			// namespace outward, so n::A inside namespace n is the same A
			// (clang++ -std=c++17 -fsyntax-only accepts this source).
			label: "redundant namespace qualification inside a reopened namespace",
			src:   "namespace n { class A { void m(); }; }\nnamespace n { void n::A::m() {} }\n",
			parent: map[string]string{
				"type.c-cpp-n":                "",
				"class.c-cpp-n-A":             "type.c-cpp-n",
				"method.c-cpp-n-A-m-2e38e7":   "class.c-cpp-n-A",
				"method.c-cpp-n-n-A-m-2e38e7": "class.c-cpp-n-A",
			},
		},
		{
			// A definition qualified differently from its container still
			// belongs to it (clang++ -std=c++17 -fsyntax-only accepts this
			// source). The separate declaration and definition IDs predate
			// #595: Box<T>, a::b::X and ::net spell distinct ID scopes.
			label: "out-of-line definitions qualified differently from their container",
			src: `template<class T> class Box {
public:
  void reset();
};
template<class T> void Box<T>::reset() {}
template<> class Box<int> {
public:
  void reset();
};
void Box<int>::reset() {}
namespace a::b {
struct X {
  void run();
};
}
void a::b::X::run() {}
namespace net {
class Client {
  void start();
};
template<class T> class Cache {
  void clear();
};
template<class T> void Cache<T>::clear() {}
}
void ::net::Client::start() {}
`,
			parent: map[string]string{
				"class.c-cpp-Box":                                 "",
				"method.c-cpp-Box-reset-2e38e7":                   "class.c-cpp-Box",
				"method.c-cpp-Box-T--2dc5c222-reset-2e38e7":       "class.c-cpp-Box", // primary template
				"class.c-cpp-Box-int--29a8248a":                   "",
				"method.c-cpp-Box-int--29a8248a-reset-2e38e7":     "class.c-cpp-Box-int--29a8248a", // the specialization, not the primary
				"type.c-cpp-a--b-78f0be89":                        "",
				"struct.c-cpp-a--b-78f0be89-X":                    "type.c-cpp-a--b-78f0be89",
				"method.c-cpp-a--b-78f0be89-X-run-2e38e7":         "struct.c-cpp-a--b-78f0be89-X",
				"method.c-cpp-a-b-X-run-2e38e7":                   "struct.c-cpp-a--b-78f0be89-X", // C++17 namespace a::b
				"type.c-cpp-net":                                  "",
				"class.c-cpp-net-Client":                          "type.c-cpp-net",
				"method.c-cpp-net-Client-start-2e38e7":            "class.c-cpp-net-Client",
				"method.c-cpp-e3b0c442-net-Client-start-2e38e7":   "class.c-cpp-net-Client", // leading ::
				"class.c-cpp-net-Cache":                           "type.c-cpp-net",
				"method.c-cpp-net-Cache-clear-2e38e7":             "class.c-cpp-net-Cache",
				"method.c-cpp-net-Cache-T--f37e0b67-clear-2e38e7": "class.c-cpp-net-Cache", // template inside a namespace
			},
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			res := parse(t, "c.cpp", tc.src)
			instance := func(id string) string {
				if id == res.FileEntity.ID {
					return ""
				}
				return strings.TrimPrefix(id, prefix)
			}
			listedBy := map[string][]string{}
			var got []string
			for _, e := range res.Entities {
				for _, c := range e.Contains {
					listedBy[c] = append(listedBy[c], instance(e.ID))
				}
				if e != res.FileEntity {
					got = append(got, instance(e.ID))
				}
			}
			var want []string
			for id := range tc.parent {
				want = append(want, id)
			}
			sort.Strings(got)
			sort.Strings(want)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("emitted IDs differ from the pre-#595 IDs:\ngot  %v\nwant %v", got, want)
			}
			for _, e := range res.Entities {
				if e == res.FileEntity {
					continue
				}
				id := instance(e.ID)
				wantParent := tc.parent[id]
				if p := instance(e.ContainedBy); e.ContainedBy == "" || p != wantParent {
					t.Errorf("%s: declared parent %q, want %q", id, p, wantParent)
				}
				if l := listedBy[e.ID]; len(l) != 1 || l[0] != wantParent {
					t.Errorf("%s: listed by %q, want only %q", id, l, wantParent)
				}
			}
		})
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestNormalizeSpacingKeepsOnlyTokenBoundaries(t *testing.T) {
	// Placement keys must agree across spellings of one name, or a member
	// defined out of line lands on the wrong parent (#595). Expected values
	// are the canonical spellings, written by hand.
	for in, want := range map[string]string{
		"Serializer<int, double>": "Serializer<int,double>",
		"Serializer<int,double>":  "Serializer<int,double>",
		"A< B< C > >":             "A<B<C>>",
		"Box<unsigned  int>":      "Box<unsigned int>",
		"Box<const T *>":          "Box<const T*>",
		"  Plain ":                "Plain",
	} {
		if got := normalizeSpacing(in); got != want {
			t.Errorf("normalizeSpacing(%q) = %q, want %q", in, got, want)
		}
	}
}
