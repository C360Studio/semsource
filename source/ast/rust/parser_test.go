package rust

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

const idPrefix = "acme.test.proj.rust."

// spec: rust-symbol-extraction / Rust sources contribute code symbols
func TestEachConstructBecomesAnEntity(t *testing.T) {
	ix := parseTree(t, tree{"src/q.rs": `/// A queue.
/// Two lines.
#[derive(Debug)]
pub struct Queue;
pub union Bits { a: u8 }
enum Kind { A, B }
/** Drains. */
pub trait Drain { const N: u8; fn drain(&self); fn twice(&self) { } }
impl Queue {
    pub const MAX: usize = 4;
    pub fn new(
        n: usize,
    ) -> Self { fn local() {} Queue }
}
impl Drain for Queue { fn drain(&self) {} }
mod inner { pub(crate) fn f() {} }
pub const LIMIT: usize = 1;
static S: u8 = 0;
type Alias = Queue;
const _: () = ();
mod elsewhere;
extern "C" { fn ffi(); }
macro_rules! m { () => {} }
`})
	// The two impl hashes are the first four bytes of the title's SHA-256.
	type row struct {
		ref, kind, id, parent string
		public                bool
	}
	for _, r := range []row{
		{"src/q.rs#Queue", "struct", "struct.src-q-rs-Queue", "", true},
		{"src/q.rs#Bits", "struct", "struct.src-q-rs-Bits", "", true},
		{"src/q.rs#Kind", "enum", "enum.src-q-rs-Kind", "", false},
		{"src/q.rs#Drain", "trait", "trait.src-q-rs-Drain", "", true},
		{"src/q.rs#drain@8", "method", "method.src-q-rs-Drain-drain", "src/q.rs#Drain", true},
		{"src/q.rs#twice", "method", "method.src-q-rs-Drain-twice", "src/q.rs#Drain", true},
		{"src/q.rs#N", "const", "const.src-q-rs-Drain-N", "src/q.rs#Drain", true},
		{"src/q.rs#impl Queue", "impl", "impl.src-q-rs-impl-Queue-ca60dd3d", "", false},
		{"src/q.rs#MAX", "const", "const.src-q-rs-Queue-MAX", "src/q.rs#impl Queue", true},
		{"src/q.rs#new", "method", "method.src-q-rs-Queue-new", "src/q.rs#impl Queue", true},
		{"src/q.rs#impl Drain for Queue", "impl", "impl.src-q-rs-impl-Drain-for-Queue-32ea87b0", "", false},
		{"src/q.rs#drain@15", "method", "method.src-q-rs-Queue-Drain-drain", "src/q.rs#impl Drain for Queue", false},
		{"src/q.rs#inner", "module", "module.src-q-rs-inner", "", false},
		{"src/q.rs#f", "function", "function.src-q-rs-inner-f", "src/q.rs#inner", false},
		{"src/q.rs#LIMIT", "const", "const.src-q-rs-LIMIT", "", true},
		{"src/q.rs#S", "var", "var.src-q-rs-S", "", false},
		{"src/q.rs#Alias", "type", "type.src-q-rs-Alias", "", false},
	} {
		e := ix.get(r.ref)
		if string(e.Type) != r.kind || e.ID != idPrefix+r.id {
			t.Errorf("%s: kind %s, id %s; want %s, %s", r.ref, e.Type, e.ID, r.kind, idPrefix+r.id)
		}
		if got := e.Visibility == ast.VisibilityPublic; got != r.public {
			t.Errorf("%s: public = %v, want %v", r.ref, got, r.public)
		}
		parent := idPrefix + "file.src-q-rs"
		if r.parent != "" {
			parent = ix.get(r.parent).ID
		}
		if e.ContainedBy != parent {
			t.Errorf("%s: contained by %s, want %s", r.ref, e.ContainedBy, parent)
		}
	}
	// 17 rows and the file: nothing for `_`, `mod elsewhere;`, the foreign
	// function, the macro or the function inside new.
	if len(ix.all) != 18 {
		for _, e := range ix.all {
			t.Log(e.ID)
		}
		t.Errorf("%d entities, want 18", len(ix.all))
	}
	if got := ix.get("src/q.rs#Queue").DocComment; got != "A queue.\nTwo lines." {
		t.Errorf("doc = %q", got)
	}
	if got := ix.get("src/q.rs#Drain").DocComment; got != "Drains." {
		t.Errorf("block doc = %q", got)
	}
	if got := ix.get("src/q.rs#new").Signature; got != "pub fn new( n: usize, ) -> Self" {
		t.Errorf("signature = %q", got)
	}
	if e := ix.get("src/q.rs#new"); e.StartLine != 11 || e.EndLine != 13 {
		t.Errorf("new spans %d-%d, want 11-13", e.StartLine, e.EndLine)
	}
	ix.noDangling()
}

// spec: rust-symbol-extraction / Rust sources contribute code symbols
func TestSyntaxErrorLeavesTheOtherItems(t *testing.T) {
	// The pinned grammar does not know `&raw const`.
	ix := parseTree(t, tree{"a.rs": "fn bad(x: u8) { let p = &raw const x; }\nfn after() { helper(); }\nfn helper() {}\n"})
	ix.get("a.rs#bad")
	ix.wantCalls("a.rs#after", "a.rs#helper")
}

// spec: rust-symbol-extraction / Rust entity IDs separate what Rust separates
func TestEntityIDsSeparateWhatRustSeparates(t *testing.T) {
	ix := parseTree(t, tree{"p.rs": `struct P;
impl Display for P { fn fmt(&self) {} }
impl Debug for P { fn fmt(&self) {} }
impl From<A> for P { fn from(a: A) -> P { P } }
impl From<B> for P { fn from(b: B) -> P { P } }
impl<T> Foo<T> { fn a() {} }
impl<U> Foo<U> { fn b() {} }
impl Foo<u8> { fn c() {} }
mod one { pub struct P; impl P { fn go() {} } }
mod two { pub struct P; impl P { fn go() {} } }
#[cfg(unix)]
fn open() { unix(); }
#[cfg(windows)]
fn open() { windows(); }
fn unix() {}
fn windows() {}
impl !Send for P {}
`})
	seen := map[string]string{}
	for _, e := range ix.all {
		if prev, dup := seen[e.ID]; dup {
			t.Errorf("%s and %s share %s", prev, e.Name, e.ID)
		}
		seen[e.ID] = e.Name
	}
	for ref, id := range map[string]string{
		"p.rs#fmt@2": "method.p-rs-P-Display-fmt",
		"p.rs#fmt@3": "method.p-rs-P-Debug-fmt",
		"p.rs#go@9":  "method.p-rs-one-P-go",
		"p.rs#go@10": "method.p-rs-two-P-go",
		"p.rs#a":     "method.p-rs-Foo-a",
		"p.rs#b":     "method.p-rs-Foo-b",
	} {
		if got := ix.get(ref).ID; got != idPrefix+id {
			t.Errorf("%s: %s, want %s", ref, got, idPrefix+id)
		}
	}
	if ix.get("p.rs#from@4").ID == ix.get("p.rs#from@5").ID {
		t.Error("From<A> and From<B> share a method ID")
	}
	if foo := ix.get("p.rs#impl Foo"); len(foo.Contains) != 2 {
		t.Errorf("split inherent blocks contain %v, want a and b", foo.Contains)
	}
	// cfg twins are one symbol, with the first twin's facts.
	if open := ix.get("p.rs#open"); open.StartLine != 12 || !slices.Equal(open.Calls, []string{idPrefix + "function.p-rs-unix"}) {
		t.Errorf("open: line %d, calls %v", open.StartLine, open.Calls)
	}
	ix.noDangling()
}

// spec: rust-symbol-extraction / Rust entity IDs separate what Rust separates
func TestOperatorImplsStayApart(t *testing.T) {
	ix := parseTree(t, tree{"v.rs": `struct V<T>(T);
impl<T: Copy> Mul<T> for V<T> { fn mul(self, k: T) { scale(); } }
impl<T: Copy> Mul for V<T> { fn mul(self, o: Self) { dot(); } }
fn scale() {}
fn dot() {}
`})
	one, two := ix.get("v.rs#impl Mul<_> for V"), ix.get("v.rs#impl Mul for V")
	if one.ID == two.ID || ix.get("v.rs#mul@2").ID == ix.get("v.rs#mul@3").ID {
		t.Error("the two impls share an ID")
	}
	ix.wantCalls("v.rs#mul@2", "v.rs#scale")
	ix.wantCalls("v.rs#mul@3", "v.rs#dot")
	ix.noDangling()
}

// spec: rust-symbol-extraction / Rust entity IDs separate what Rust separates
func TestImplTitleIgnoresLayoutAndParameterNames(t *testing.T) {
	for _, tt := range []struct{ title, a, b string }{
		{"impl From<(Vec<_>, A)> for P", "impl<T> From<(Vec<T>, A)> for P", "impl<U> From<(\n\tVec<U>, // x\n\tA,\n)> for P"},
		{"impl Visitor<'_> for V", "impl<'de> Visitor<'de> for V", "impl<'a> Visitor< 'a > for V"},
		{"impl Tr<&'_ mut _> for Foo", "impl<'a, T> Tr<&'a mut T> for Foo<'a, T>", "impl<'b, U> Tr<&'b  mut U> for Foo<'b, U>"},
		{"impl Tr for [_; _]", "impl<T, const N: usize> Tr for [T; N]", "impl<U, const M: usize> Tr for [U;M]"},
		{"impl Tr<_::Item> for P", "impl<T: I> Tr<T::Item> for P", "impl<U: I> Tr<U :: Item> for P"},
		{"impl Tr for Box<dyn Fn(u8) -> &'static str + Send>", "impl Tr for Box<dyn Fn(u8) -> &'static str + Send>", "impl Tr for Box<dyn Fn( u8 )->&'static str+Send>"},
	} {
		method := func(header string) string {
			ix := parseTree(t, tree{"p.rs": header + " { fn m() {} }"})
			ix.get("p.rs#" + tt.title)
			return ix.get("p.rs#m").ID
		}
		if a, b := method(tt.a), method(tt.b); a != b {
			t.Errorf("%s: %s and %s", tt.title, a, b)
		}
	}
	// A comment is layout too.
	for _, c := range []string{"/* cached */ ", "// cached\n"} {
		ix := parseTree(t, tree{"p.rs": "impl<K, V> Cache<K, V> { fn a() {} }\nimpl<K, V> Cache<K, " + c + "V> { fn b() {} }\n" +
			"impl Tr<(A)> for P { fn m() {} }\nimpl Tr2<(A, " + c + ")> for P { fn n() {} }"})
		if cache := ix.get("p.rs#impl Cache"); len(cache.Contains) != 2 || ix.get("p.rs#b").ContainedBy != cache.ID {
			t.Errorf("%q: impl Cache contains %v", c, cache.Contains)
		}
		ix.get("p.rs#impl Tr2<(A, )> for P")
	}
	// Not parameters, and not one type.
	ix := parseTree(t, tree{"p.rs": "impl<T> Tr<m::T> for P {}\nimpl Tr<(A,)> for P {}\nimpl Tr<(A)> for P {}"})
	ix.get("p.rs#impl Tr<m::T> for P")
	if ix.get("p.rs#impl Tr<(A, )> for P").ID == ix.get("p.rs#impl Tr<(A)> for P").ID {
		t.Error("a one-element tuple and its element share an ID")
	}
}

// spec: rust-symbol-extraction / Rust test code is marked as test code
func TestTestCodeIsMarked(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml": "[package]\nname = \"app\"\nedition = \"2021\"\n",
		"src/main.rs": `fn plan() {}
#[cfg(test)]
mod tests { #[test] fn plans() {} fn helper() {} mod deeper { fn d() {} } }
#[cfg(test)]
mod checks;
mod used;
#[cfg(all(unix, test))]
fn both() {}
#[cfg(not(test))]
fn prod() {}
#[cfg(any(test, feature = "x"))]
fn either() {}
#[cfg(all(unix, any(x, test, y)))]
fn maybe() {}
#[tokio::test]
async fn aio() {}
#[cfg(test)]
fn twin() {}
#[cfg(not(test))]
fn twin() {}
`,
		"src/checks.rs":       "fn c() {}",
		"src/used.rs":         "fn u() {}",
		"src/inner.rs":        "#![cfg(test)]\nfn i() {}",
		"tests/it.rs":         "mod common;\nfn t() {}",
		"tests/common/mod.rs": "fn shared() {}",
		"tests/stray/x.rs":    "fn stray() {}",
	})
	for ref, want := range map[string]bool{
		"src/main.rs#plan": false, "src/main.rs#tests": true, "src/main.rs#plans": true,
		"src/main.rs#helper": true, "src/main.rs#d": true, "src/main.rs#both": true,
		"src/main.rs#prod": false, "src/main.rs#either": false, "src/main.rs#maybe": false, "src/main.rs#aio": true,
		"src/main.rs#twin": false, "src/checks.rs#c": true, "src/used.rs#u": false,
		"src/inner.rs#i": true, "tests/it.rs#t": true, "tests/common/mod.rs#shared": true,
		"tests/stray/x.rs#stray": true,
	} {
		e := ix.get(ref)
		marked := false
		for _, tr := range e.Triples() {
			marked = marked || tr.Predicate == ast.CodeTest
		}
		if marked != want {
			t.Errorf("%s: test marker %v, want %v", ref, marked, want)
		}
	}
	for _, e := range ix.all {
		if e.Type == ast.TypeFile && e.Test != (e.Path != "src/main.rs" && e.Path != "src/used.rs") {
			t.Errorf("file %s: test = %v", e.Path, e.Test)
		}
	}
}

// spec: rust-symbol-extraction / Rust impl blocks link to their type and trait
func TestImplBlocksLinkTypeAndTrait(t *testing.T) {
	ix := parseTree(t, tree{
		"src/lib.rs": "mod a; mod b;",
		"src/a.rs":   "pub trait Drain {}",
		"src/b.rs": `use crate::a::Drain;
struct Q; struct T;
type R = Q;
impl Drain for Q {}
impl Drain for R {}
impl std::fmt::Display for Q {}
impl<T> Drain for T {}
impl !Drain for Q {}
impl Q {}
impl Drain for Vec<Q> {}
`,
	})
	drain, q := ix.get("src/a.rs#Drain").ID, ix.get("src/b.rs#Q").ID
	for ref, want := range map[string][2][]string{
		"src/b.rs#impl Drain for Q":             {{q}, {drain}},
		"src/b.rs#impl Drain for R":             {{ix.get("src/b.rs#R").ID}, {drain}},
		"src/b.rs#impl std::fmt::Display for Q": {{q}, nil},
		"src/b.rs#impl Drain for _":             {nil, {drain}},
		"src/b.rs#impl !Drain for Q":            {{q}, nil},
		"src/b.rs#impl Q":                       {{q}, nil},
		"src/b.rs#impl Drain for Vec<Q>":        {nil, {drain}},
	} {
		e := ix.get(ref)
		if !slices.Equal(e.References, want[0]) || !slices.Equal(e.Implements, want[1]) {
			t.Errorf("%s: references %v implements %v, want %v", ref, e.References, e.Implements, want)
		}
	}
	ix.noDangling()
}

// FuzzParse checks that no input panics the parser or yields an ID outside the
// graph's per-segment alphabet.
// spec: rust-symbol-extraction / Rust entity IDs separate what Rust separates
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"use a::{self, b as c, d::*}; mod m { impl<'a, T> X<T> for Y<'a> { fn f(&self) { self.g::<u8>(); } } }",
		"fn f() { assert!(g(1), \"{}\", h()); vec![x(); 3]; if let Some(a) = b() && c(a) {} }",
		"impl From<[u8; 4]> for \u00c5 { fn from() {} } type A = B; type B = A; fn z() { A::q(); }",
		"use super::*; use self::x::*; mod x { pub use super::*; } fn y() { super::super::z(); ::w::v(); }",
		"#[path = \"../../etc/passwd\"] mod p; #[cfg_attr(a, path = \"b\")] mod q; extern crate self as me;",
	} {
		f.Add(s)
	}
	segment := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	f.Fuzz(func(t *testing.T, src string) {
		root := t.TempDir()
		path := filepath.Join(root, "main.rs")
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := NewParser(testAuthority, "proj", root).ParseFile(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entities {
			parts := strings.Split(e.ID, ".")
			if len(parts) != 6 {
				t.Fatalf("ID %q has %d parts", e.ID, len(parts))
			}
			for _, p := range parts {
				if !segment.MatchString(p) {
					t.Fatalf("ID %q: segment %q", e.ID, p)
				}
			}
		}
	})
}
