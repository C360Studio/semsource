package rust

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/source/ast"
)

const cargo2021 = "[package]\nname = \"app\"\nedition = \"2021\"\n"

// spec: code-call-graph / Rust calls link only where the path names the function
func TestNamedCallsLink(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml": cargo2021,
		"src/main.rs": `mod plan; mod q; mod ops; mod deep;
use plan::split as cut;
fn run() { cut(); plan::join(); crate::plan::join(); self::local(); cut(); }
fn local() { r#match(); }
fn r#match() {}
fn make() { q::Q::new(); }
fn path_vals() { deep::down::bottom(); deep::shown(); }
static INIT: u8 = local();
`,
		"src/plan.rs": "pub fn split() {}\npub fn join() {}",
		"src/q.rs":    "pub struct Q;",
		"src/ops.rs": `use crate::q::Q;
impl Q {
    pub fn new() -> Self { Self::zero() }
    fn zero() -> Self { Q }
    fn go(&self) { self.step(); [1].map(|x| self.step()); }
    fn step(&self) {}
    fn noself() {}
    fn wrong(&self) { self.noself(); }
}
impl Clone for Q { fn clone(&self) -> Self { self.step(); Self::new() } }
`,
		"src/deep/mod.rs":  "pub mod down;\npub use down::bottom as shown;",
		"src/deep/down.rs": "pub fn bottom() { super::super::plan::join(); super::shown(); }",
	})
	ix.wantCalls("src/main.rs#run", "src/plan.rs#split", "src/plan.rs#join", "src/main.rs#local")
	ix.wantCalls("src/main.rs#local", "src/main.rs#match")
	ix.wantCalls("src/main.rs#make", "src/ops.rs#new")
	ix.wantCalls("src/main.rs#path_vals", "src/deep/down.rs#bottom")
	ix.wantCalls("src/main.rs#INIT", "src/main.rs#local")
	ix.wantCalls("src/ops.rs#new", "src/ops.rs#zero")
	ix.wantCalls("src/ops.rs#go", "src/ops.rs#step")
	ix.wantCalls("src/ops.rs#wrong")
	ix.wantCalls("src/ops.rs#clone", "src/ops.rs#step", "src/ops.rs#new")
	ix.wantCalls("src/deep/down.rs#bottom", "src/plan.rs#join", "src/deep/down.rs#bottom")
	ix.noDangling()
}

// A module and the function it re-exports share one name in two namespaces.
// spec: code-call-graph / Rust calls link only where the path names the function
func TestModuleAndFunctionOfOneName(t *testing.T) {
	ix := parseTree(t, tree{
		"lib.rs":         "mod flags;\nfn run() { flags::parse(); crate::flags::parse::raw(); }",
		"flags/mod.rs":   "pub(crate) use crate::flags::{parse::parse};\npub(crate) mod parse;",
		"flags/parse.rs": "pub(crate) fn parse() {}\npub(crate) fn raw() {}",
	})
	ix.wantCalls("lib.rs#run", "flags/parse.rs#parse", "flags/parse.rs#raw")
}

// spec: code-call-graph / Rust calls link only where the path names the function
func TestTypeArgumentsAndAliases(t *testing.T) {
	ix := parseTree(t, tree{"a.rs": `struct B<T>(T);
impl<T> B<T> { fn new() {} }
type I = B<u8>;
type J = I;
fn conv<T>() {}
fn one() { B::<u8>::new(); }
fn two() { J::new(); }
fn three() { conv::<u8>(); }
`})
	ix.wantCalls("a.rs#one", "a.rs#new")
	ix.wantCalls("a.rs#two", "a.rs#new")
	ix.wantCalls("a.rs#three", "a.rs#conv")
}

// spec: code-call-graph / Rust calls link only where the path names the function
func TestGlobImports(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml": cargo2021,
		"src/lib.rs": `mod other; mod a; mod b;
use std::fmt::*;
fn plan() -> u8 { 1 }
fn hidden() {}
fn run() { use crate::other::*; open(); closed(); }
mod nearer { use crate::other::*; fn open() {} fn own() { open(); } }
fn cyc() { a::deep(); a::nothing(); }
#[cfg(test)]
mod tests {
    use super::*;
    use proptest::prelude::*;
    #[test] fn t() { assert_eq!(plan(), 1); }
}
`,
		"src/other.rs": "pub fn open() {}\nfn closed() {}",
		"src/a.rs":     "pub use crate::b::*;",
		"src/b.rs":     "pub use crate::a::*;\npub fn deep() {}",
	})
	ix.wantCalls("src/lib.rs#t", "src/lib.rs#plan")
	ix.wantCalls("src/lib.rs#run", "src/other.rs#open") // closed is private to other
	ix.wantCalls("src/lib.rs#own", "src/lib.rs#open")
	ix.wantCalls("src/lib.rs#cyc", "src/b.rs#deep")
}

// spec: code-call-graph / Rust calls link only where the path names the function
func TestMacroArguments(t *testing.T) {
	ix := parseTree(t, tree{
		"a.rs": `fn f() -> u8 { 1 }
fn g(x: u8) -> u8 { x }
fn h() {}
fn asserts() { assert_eq!(f(), 1, "n {}", g(2)); }
fn named() { std::println!("{a}", a = f()); }
fn list() { vec![f(), g(1)]; }
fn repeat() { vec![f(); 3]; }
fn nested() { format!("{}", vec![g(1)].len()); }
fn other() { tokio::join!(f(), g(1)); my!(f()); info!("{}", f()); ext::format!("{}", f()); }
fn shadowed() { let f = || 1; assert!(f() == 1); }
fn bad() { assert!(f() => 1); }
`,
		"b.rs": "macro_rules! assert { ($x:expr) => {} }\nfn f() {}\nfn own() { assert!(f()); }",
	})
	ix.wantCalls("a.rs#asserts", "a.rs#f", "a.rs#g")
	ix.wantCalls("a.rs#named", "a.rs#f")
	ix.wantCalls("a.rs#list", "a.rs#f", "a.rs#g")
	ix.wantCalls("a.rs#repeat", "a.rs#f")
	ix.wantCalls("a.rs#nested", "a.rs#g")
	for _, none := range []string{"a.rs#other", "a.rs#shadowed", "a.rs#bad", "b.rs#own"} {
		ix.wantCalls(none)
	}
}

// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestUncertainCallsGiveNoEdge(t *testing.T) {
	ix := parseTree(t, tree{"a.rs": `struct Q; struct G; struct W(u8); enum E { V(u8) }
trait Drain { fn drain(&self) {} fn dflt(&self) { self.drain(); Self::make(); } fn make() {} }
impl Q { fn step(&self) {} fn set(&self) {} fn pin(self: Pin<&mut Self>) { self.set(); } }
impl Drop for G { fn drop(&mut self) {} }
impl Default for G { fn default() -> G { G } }
impl Drain for G {}
fn value(q: &Q) { q.step(); Q.step(); (q).step(); }
fn traits(x: Q, g: G) { drop(x); G::default(); <G as Drain>::drain(&g); Drain::drain(&g); G::drain(&g); }
fn ctor() { W(1); E::V(2); Some(1); }
struct T; impl T { fn make() {} }
fn generic<T: Drain>() { T::make(); }
impl Q { fn on_other(&self, o: &Q) { o.step(); self.0.step(); } }
fn missing() { nowhere(); no::where_(); }
`})
	for _, from := range []string{"dflt", "pin", "value", "traits", "ctor", "generic", "on_other", "missing"} {
		ix.wantCalls("a.rs#" + from)
	}
}

// Each shadowing form hides the function load; `clear` shows where its scope ends.
// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestLocalsShadowFunctions(t *testing.T) {
	for name, body := range map[string]string{
		"let":            "let load = || 1; load();",
		"let else":       "let Some(load) = x else { return }; load();",
		"tuple":          "let (a, load) = x; load();",
		"struct pattern": "let S { load, .. } = x; load();",
		"field pattern":  "let S { f: load } = x; load();",
		"closure":        "x.map(|load| load());",
		"typed closure":  "x.map(|load: F| load());",
		"match arm":      "match x { Some(load) => load(), _ => {} }",
		"match guard":    "match x { load if load() => {} _ => {} }",
		"binding":        "match x { load @ 1..=2 => load(), _ => {} }",
		"if let":         "if let Some(load) = x { load(); }",
		"if let chain":   "if let Some(load) = x && load() {}",
		"while let":      "while let Some(load) = x { load(); }",
		"for":            "for load in x { load(); }",
		"outer block":    "let load = 1; { load(); }",
		"nested fn":      "fn load() {} load();",
		"block use":      "use std::fs::load; load();",
		"external glob":  "use std::fs::*; load();",
		"unknown alias":  "use nothere::x as load; load();",
		"missing import": "use self::gone as load; load();",
	} {
		t.Run(name, func(t *testing.T) {
			ix := parseTree(t, tree{"a.rs": "fn load() {}\nfn run(x: X) { " + body + " }\n"})
			ix.wantCalls("a.rs#run")
		})
	}
	for name, src := range map[string]string{
		"own value":       "fn run() { let load = load(); }",
		"block ended":     "fn run() { { let load = 1; } load(); }",
		"arm ended":       "fn run(x: X) { match x { load => {} } load(); }",
		"else of if let":  "fn run(x: X) { if let Some(load) = x {} else { load(); } }",
		"for iterable":    "fn run() { for load in load() {} }",
		"let else branch": "fn run(x: X) { let Some(load) = x else { load() }; }",
		"nested function": "fn run(load: u8) { fn inner() { load(); } }",
		"field name":      "fn run(x: X) { let S { load: y } = x; load(); }",
		"enum glob":       "enum E { A } fn run() { use E::*; load(); }",
	} {
		t.Run(name, func(t *testing.T) {
			ix := parseTree(t, tree{"a.rs": "fn load() {}\n" + src + "\n"})
			ix.wantCalls("a.rs#run", "a.rs#load")
		})
	}
	t.Run("parameter", func(t *testing.T) {
		ix := parseTree(t, tree{"a.rs": "fn load() {}\nfn run(load: fn()) { load(); }\n"})
		ix.wantCalls("a.rs#run")
	})
	t.Run("block use of an indexed function", func(t *testing.T) {
		ix := parseTree(t, tree{"a.rs": "mod m { pub fn load() {} }\nfn load() {}\nfn run() { use m::load; load(); }\n"})
		ix.wantCalls("a.rs#run", "a.rs#load@1")
	})
}

// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestMoreThanOneDefinitionGivesNoEdge(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml": cargo2021,
		"src/main.rs": `#[cfg(unix)] #[path = "unix.rs"] mod sys;
#[cfg(windows)] #[path = "windows.rs"] mod sys;
#[path = "one.rs"] mod single;
#[cfg_attr(unix, path = "unix.rs")] mod maybe;
mod gone;
mod shared;
#[cfg(unix)] use shared::pick as choose;
#[cfg(windows)] use shared::other as choose;
#[cfg(unix)] use shared::pick as half;
#[cfg(windows)] use winapi::pick as half;
fn twins() { sys::open(); }
fn one() { single::open(); }
fn doubtful() { maybe::open(); gone::open(); }
fn cfg_use() { choose(); half(); }
struct G<T>(T);
impl G<u8> { fn n() {} }
impl G<u16> { fn n() {} }
fn spec() { G::n(); }
`,
		"src/unix.rs": "pub fn open() {}", "src/windows.rs": "pub fn open() {}",
		"src/one.rs": "pub fn open() {}", "src/maybe.rs": "pub fn open() {}",
		"src/shared.rs": "pub fn pick() {}\npub fn other() {}\npub fn up() { crate::twins(); crate::only(); crate::both(); }",
		// The library holds shared.rs too; crate::twins is only in the binary and
		// crate::both only in the library.
		"src/lib.rs": "mod shared;\npub fn both() {}\n",
	})
	ix.wantCalls("src/main.rs#twins")
	ix.wantCalls("src/main.rs#one", "src/one.rs#open")
	ix.wantCalls("src/main.rs#doubtful")
	ix.wantCalls("src/main.rs#cfg_use")
	ix.wantCalls("src/main.rs#spec")
	ix.wantCalls("src/shared.rs#up", "src/main.rs#twins", "src/lib.rs#both")
}

// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestTwoCratesThatDisagreeGiveNoEdge(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml":    cargo2021,
		"src/main.rs":   "mod shared;\nfn both() {}\n",
		"src/lib.rs":    "mod shared;\nfn both() {}\n",
		"src/shared.rs": "fn up() { crate::both(); }",
	})
	ix.wantCalls("src/shared.rs#up")
}

// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestUnpublishedFilesAreNotTargets(t *testing.T) {
	root := t.TempDir()
	tree{"lib.rs": "mod big; mod hid;\nfn run() { big::f(); hid::f(); }", "big.rs": "pub fn f() {}\nfn g() {}",
		"hid/mod.rs": "pub fn f() {}"}.write(t, root)
	p := NewParser(testAuthority, "proj", root)
	ix := parseAll(t, p, root, false)
	ix.wantCalls("lib.rs#run", "big.rs#f", "hid/mod.rs#f")

	p.SetFileAdmission(func(_ string, symbols int) bool { return symbols < 2 })
	p.SetDirAdmission(func(dir string) bool { return dir != "hid" })
	ix = parseAll(t, p, root, false)
	ix.wantCalls("lib.rs#run")
}

// spec: code-call-graph / Rust calls link between crates of one watch path
func TestWorkspaceCrates(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml": `[workspace]
members = ["*"]
[workspace.dependencies]
shared-lib = { path = "shared" }
`,
		"core/Cargo.toml":   "[package]\nname = \"core-lib\"\nedition = \"2021\"\n",
		"core/src/lib.rs":   "pub fn run() {}\npub struct C;\nimpl C { pub fn new() {} }\npub(crate) fn own() {}",
		"shared/Cargo.toml": "[package]\nname = \"shared-lib\"\nedition = \"2021\"\n[lib]\nname = \"sharing\"\npath = \"root.rs\"\n",
		"shared/root.rs":    "pub fn s() {}",
		"cli/Cargo.toml": `[package]
name = "my-cli"
edition = "2021"
[dependencies]
core-lib = { path = "../core" }
shared-lib = { workspace = true }
renamed = { path = "../core", package = "core-lib" }
outside = { path = "../../outside" }
`,
		"cli/src/main.rs": `use tokio::prelude::*;
use core_lib::C;
fn main() { core_lib::run(); C::new(); }
fn ws() { sharing::s(); }
fn package_name() { shared_lib::s(); }
fn ren() { renamed::run(); }
fn own_lib() { my_cli::api(); }
fn private() { core_lib::own(); outside::x(); }
mod renames { use serde as core_lib; fn serde_run() { core_lib::run(); } }
mod plain { use core_lib; fn plain_run() { core_lib::run(); } }
fn hidden() { let core_lib = 1; core_lib::run(); }
`,
		"cli/src/lib.rs":  "pub fn api() {}",
		"cli/tests/it.rs": "#[test] fn it() { my_cli::api(); }",
		"reg/Cargo.toml":  "[package]\nname = \"reg\"\nedition = \"2021\"\n[dependencies]\ncore-lib = \"1.2\"\n",
		"reg/src/main.rs": "fn main() { core_lib::run(); }",
	})
	ix.wantCalls("cli/src/main.rs#main", "core/src/lib.rs#run", "core/src/lib.rs#new")
	ix.wantCalls("cli/src/main.rs#ws", "shared/root.rs#s")
	ix.wantCalls("cli/src/main.rs#package_name") // the library has its own name
	ix.wantCalls("cli/src/main.rs#ren", "core/src/lib.rs#run")
	ix.wantCalls("cli/src/main.rs#own_lib", "cli/src/lib.rs#api")
	ix.wantCalls("cli/src/main.rs#private")
	ix.wantCalls("cli/src/main.rs#hidden", "core/src/lib.rs#run") // a value does not hide a crate
	ix.wantCalls("cli/src/main.rs#serde_run")                     // an import hides a crate name
	ix.wantCalls("cli/src/main.rs#plain_run", "core/src/lib.rs#run")
	ix.wantCalls("cli/tests/it.rs#it", "cli/src/lib.rs#api")
	ix.wantCalls("reg/src/main.rs#main")
	ix.noDangling()
}

// spec: code-call-graph / Rust calls link only where the path names the function
func TestEdition2015UsePathsStartAtTheRoot(t *testing.T) {
	src := tree{
		"src/lib.rs":  "extern crate dep as d;\nmod a; mod util;",
		"src/a.rs":    "use util::go;\nfn run() { go(); ::util::go(); }",
		"src/util.rs": "pub fn go() {}",
	}
	src["Cargo.toml"] = "[package]\nname = \"old\"\n"
	ix := parseTree(t, src)
	ix.wantCalls("src/a.rs#run", "src/util.rs#go")
	src["Cargo.toml"] = cargo2021
	ix = parseTree(t, src)
	ix.wantCalls("src/a.rs#run")
}

// spec: code-call-graph / Rust calls link only where the path names the function
func TestResolutionIsOrderFreeAndSeesEdits(t *testing.T) {
	root := t.TempDir()
	tree{"main.rs": "mod a;\nfn run() { a::one(); a::two(); }", "a.rs": "pub fn one() {}"}.write(t, root)
	p := NewParser(testAuthority, "proj", root)
	first := parseAll(t, p, root, false)
	first.wantCalls("main.rs#run", "a.rs#one")
	parseAll(t, NewParser(testAuthority, "proj", root), root, true).wantCalls("main.rs#run", "a.rs#one")

	// A file edited after the walk read it resolves against what it says now.
	ctx := ast.WithWalkScope(context.Background())
	if _, err := p.ParseFile(ctx, filepath.Join(root, "main.rs")); err != nil {
		t.Fatal(err)
	}
	tree{"a.rs": "// moved\npub fn one() {}\nmod m { fn go() { super::one(); } }"}.write(t, root)
	moved, err := p.ParseFile(ctx, filepath.Join(root, "a.rs"))
	if err != nil {
		t.Fatal(err)
	}
	(index{t: t, all: moved.Entities}).wantCalls("a.rs#go", "a.rs#one")

	// The same parser, as a watch edit uses it: no walk scope.
	tree{"a.rs": "pub fn two() {}"}.write(t, root)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, "a.rs"), later, later); err != nil {
		t.Fatal(err)
	}
	res, err := p.ParseFile(context.Background(), filepath.Join(root, "main.rs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entities {
		if e.Name == "run" && !slices.Equal(e.Calls, []string{idPrefix + "function.a-rs-two"}) {
			t.Errorf("after the edit run calls %v", e.Calls)
		}
	}
}

// A macro can declare a module, which no macro expansion here sees. Its file's
// own items still link; names of the crate around it do not.
// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestFileDeclaredInsideAMacro(t *testing.T) {
	ix := parseTree(t, tree{
		"Cargo.toml": "[package]\nname = \"app\"\nedition = \"2021\"\n",
		"src/lib.rs": "cfg_if::cfg_if! { if #[cfg(unix)] { mod unix; } }\npub fn open() {}\npub trait Tr {}",
		"src/unix/mod.rs": "mod fs;\nuse libc::close;\nuse crate::open as outer;\npub fn open() {}\npub trait Tr {}\nstruct S;\n" +
			"impl crate::Tr for S {}\nfn local() {}\nfn shut() { close(1); }\nfn both() { local(); fs::flush(); }\nfn reopen() { crate::open(); outer(); }",
		"src/unix/fs.rs": "pub fn close() {}\npub fn flush() {}\nfn local() {}",
	})
	ix.wantCalls("src/unix/mod.rs#shut")
	ix.wantCalls("src/unix/mod.rs#reopen")
	ix.wantCalls("src/unix/mod.rs#both", "src/unix/mod.rs#local", "src/unix/fs.rs#flush")
	if e := ix.get("src/unix/mod.rs#impl crate::Tr for S"); len(e.Implements) != 0 {
		t.Errorf("crate::Tr linked to %v", e.Implements)
	}
}

// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestSelfInALocalImplIsTheLocalType(t *testing.T) {
	ix := parseTree(t, tree{"lib.rs": "struct S;\nimpl S { const fn zero() -> u8 { 0 }\n" +
		"fn m(&self) { struct L; impl L { const X: u8 = Self::zero(); const fn zero() -> u8 { 1 } } Self::zero(); }\n" +
		"fn n(&self) { struct L; impl L { const X: u8 = Self::zero(); const fn zero() -> u8 { 1 } } } }"})
	ix.wantCalls("lib.rs#m", "lib.rs#zero")
	ix.wantCalls("lib.rs#n")
}

// Type arguments are never compared. On a type with type or const parameters a
// method links only when it is the one inherent function of its name and no
// trait may give the name. The fixture is written to compile as a library.
// spec: code-call-graph / Methods of generic Rust types link only when certain
// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestGenericTypesMethods(t *testing.T) {
	ix := parseTree(t, tree{
		"lib.rs": `mod other;
pub trait Reset { fn reset(&mut self); }
pub struct Session;

// Two blocks, one name.
pub struct Buffer<T>(T);
impl Buffer<u8> { fn new() -> Self { Buffer(0) } fn only() {} fn reset(&mut self) {} }
impl Buffer<u16> { fn new() -> Self { Buffer(0) } }
impl Reset for Buffer<u16> { fn reset(&mut self) {} }
impl<T> Buffer<T> { fn any(&self) { self.every(); } fn any_type(&self) { Self::every(self); } }
impl<U> Buffer<U> { fn every(&self) {} }
type Bytes = Buffer<u8>;
fn new_u8() -> Buffer<u8> { Buffer::<u8>::new() }
fn new_u16() -> Buffer<u16> { Buffer::<u16>::new() }
fn new_alias() -> Bytes { Bytes::new() }
fn clear(b: &mut Buffer<u16>) { Buffer::<u16>::reset(b); }
fn only_u8() { Buffer::<u8>::only(); }
fn only_alias() { Bytes::only(); }
fn only_inferred() { Buffer::only(); }

// Two blocks, one of the two functions taking self.
struct Meter<T>(T);
impl Meter<u8> { fn read(&self) {} fn poll(&self) { self.read(); } }
impl Meter<u16> { fn read() {} }

// A bound decides whether the block applies.
struct Cache<T>(T);
impl<T: Default> Cache<T> { fn reset(&mut self) { self.0 = T::default(); } fn same_block(&mut self) { self.reset(); } }
impl<T: Default> Cache<T> { fn again(&mut self) { self.reset(); } fn again_type(&mut self) { Self::reset(self); } }
impl Reset for Cache<Session> { fn reset(&mut self) { self.0 = Session; } }
impl Cache<Session> { fn cache_self(&mut self) { self.reset(); } fn cache_type(&mut self) { Self::reset(self); } }
type Sessions = Cache<Session>;
fn cache_session(c: &mut Cache<Session>) { Cache::<Session>::reset(c); }
fn cache_u32(c: &mut Cache<u32>) { Cache::<u32>::reset(c); }
fn cache_alias(c: &mut Sessions) { Sessions::reset(c); }
fn cache_macro(c: &mut Sessions) { dbg!(Sessions::reset(c)); }
struct Pool<T>(T);
impl<T> Pool<T> where T: Default { fn reset(&mut self) {} }
impl Reset for Pool<Session> { fn reset(&mut self) {} }
fn pool(p: &mut Pool<Session>) { Pool::<Session>::reset(p); }

// A default fixes an argument the block does not write.
struct Local;
struct Remote;
struct Store<T, S = Local>(T, S);
impl<T> Store<T> { fn reset(&mut self) {} }
impl<T> Reset for Store<T, Remote> { fn reset(&mut self) {} }
impl<T> Store<T, Remote> { fn store_self(&mut self) { self.reset(); } fn store_type(&mut self) { Self::reset(self); } }
type RemoteStore = Store<u32, Remote>;
fn store_direct(s: &mut Store<u32, Remote>) { Store::<u32, Remote>::reset(s); }
fn store_alias(s: &mut RemoteStore) { RemoteStore::reset(s); }
fn store_macro(s: &mut RemoteStore) { dbg!(RemoteStore::reset(s)); }
struct Table<T, const N: usize = 8>([T; N]);
impl<T> Table<T> { fn reset(&mut self) {} }
impl<T> Reset for Table<T, 16> { fn reset(&mut self) {} }
fn table(t: &mut Table<u8, 16>) { Table::<u8, 16>::reset(t); }
struct Dial<T = u64>(T);
impl Dial { fn reset(&mut self) {} }
impl Reset for Dial<u16> { fn reset(&mut self) {} }
fn dial(d: &mut Dial<u16>) { Dial::<u16>::reset(d); }

// So does an implicit Sized bound, and an alias the block is written on.
struct View<T: ?Sized>(T);
trait Inspect { fn inspect(&self); }
impl<T> View<T> { fn inspect(&self) {} }
impl Inspect for View<str> { fn inspect(&self) {} }
fn view(v: &View<str>) { View::<str>::inspect(v); }
struct Ring<T>(T);
type Pairs<X> = Ring<(X, X)>;
impl<X> Pairs<X> { fn reset(&mut self) {} }
impl Reset for Ring<u8> { fn reset(&mut self) {} }
fn ring(r: &mut Ring<u8>) { Ring::<u8>::reset(r); }

// A block for every argument follows the same rule.
struct Sure<'a, T, const N: usize>(&'a [T; N]);
impl<'a, T, const N: usize> Sure<'a, T, N> { fn reset(&mut self) {} }
impl<'a, const N: usize> Reset for Sure<'a, u8, N> { fn reset(&mut self) {} }
fn sure(s: &mut Sure<u8, 4>) { Sure::<u8, 4>::reset(s); }

// One function and no trait that may give its name.
type UserId = u64;
struct Key<T = u64>(T);
impl Key<u64> { fn make(id: u64) -> Self { Key(id) } }
type UserKey = Key<UserId>;
type DefaultKey = Key;
fn key_argument() -> UserKey { Key::<UserId>::make(42) }
fn key_alias() -> UserKey { UserKey::make(42) }
fn key_default() -> DefaultKey { DefaultKey::make(42) }
fn key_direct() -> UserKey { Key::<u64>::make(42) }

// A type with no parameters: its own method always wins.
struct Plain;
impl Plain { fn reset(&mut self) {} fn plain_self(&mut self) { self.reset(); } }
impl Reset for Plain { fn reset(&mut self) {} }
fn plain(p: &mut Plain) { Plain::reset(p); }
`,
		"other.rs": "fn only_elsewhere() { crate::Buffer::<u8>::only(); }",
	})
	const (
		only  = idPrefix + "method.lib-rs-Buffer-u8--980c9100-only"
		every = idPrefix + "method.lib-rs-Buffer-every"
		made  = idPrefix + "method.lib-rs-Key-u64--6e83d48e-make"
		own   = idPrefix + "method.lib-rs-Plain-reset"
	)
	for _, tt := range []struct{ caller, target string }{
		{"new_u8", ""}, {"new_u16", ""}, {"new_alias", ""}, {"clear", ""}, {"poll", ""},
		{"only_u8", only}, {"only_alias", only}, {"only_inferred", only}, {"only_elsewhere", only},
		{"any", every}, {"any_type", every},
		{"same_block", ""}, {"again", ""}, {"again_type", ""}, {"cache_self", ""}, {"cache_type", ""},
		{"cache_session", ""}, {"cache_u32", ""}, {"cache_alias", ""}, {"cache_macro", ""}, {"pool", ""},
		{"store_self", ""}, {"store_type", ""}, {"store_direct", ""}, {"store_alias", ""}, {"store_macro", ""},
		{"table", ""}, {"dial", ""}, {"view", ""}, {"ring", ""}, {"sure", ""},
		{"key_argument", made}, {"key_alias", made}, {"key_default", made}, {"key_direct", made},
		{"plain", own}, {"plain_self", own},
	} {
		file := "lib.rs#"
		if tt.caller == "only_elsewhere" {
			file = "other.rs#"
		}
		var want []string
		if tt.target != "" {
			want = []string{tt.target}
		}
		if got := ix.get(file + tt.caller).Calls; !slices.Equal(got, want) {
			t.Errorf("%s calls %v, want %v", tt.caller, got, want)
		}
	}
	ix.noDangling()
}

// A trait can give a type a method its impl does not write, through a blanket
// or a reference, or from another crate of the workspace.
// spec: code-call-graph / Uncertain Rust calls never produce an edge
func TestWhereATraitsMethodComesFrom(t *testing.T) {
	cache := "pub struct Cache<T>(T);\nimpl<T: Default> Cache<T> { pub fn reset(&self) {} pub fn size(&self) {} }\npub struct Session;\n"
	for name, rest := range map[string]string{
		"default method":    "trait Reset { fn reset(&self) {} }\nimpl Reset for Cache<Session> {}",
		"blanket":           "trait Reset { fn reset(&self); }\nimpl<T> Reset for T { fn reset(&self) {} }",
		"blanket reference": "trait Reset { fn reset(&self); }\nimpl<T> Reset for &T { fn reset(&self) {} }",
		"reference":         "trait Reset { fn reset(&self); }\nimpl<'a> Reset for &'a Cache<Session> { fn reset(&self) {} }",
		"alias":             "trait Reset { fn reset(&self); }\ntype S = Cache<Session>;\nimpl Reset for S { fn reset(&self) {} }",
		"outside trait":     "impl std::fmt::Display for Cache<Session> { fn reset(&self) {} }",
	} {
		ix := parseTree(t, tree{"lib.rs": cache + rest + "\nimpl Cache<Session> { fn go(&self) { self.reset(); Self::reset(self); self.size(); } }"})
		if got := ix.get("lib.rs#go").Calls; !slices.Equal(got, []string{ix.get("lib.rs#size").ID}) {
			t.Errorf("%s: go calls %v, want size alone", name, got)
		}
	}

	// The methods of a trait from outside the source are not written anywhere
	// in it. A common one gives a known few; any other can give any.
	for name, tt := range map[string]struct {
		rest string
		size bool
		made bool
	}{
		"deref":    {"impl std::ops::Deref for Cache<Session> { fn deref(&self) {} }", false, true},
		"iterator": {"impl Iterator for Cache<Session> { fn next(&mut self) {} }", false, true},
		"unknown":  {"impl digest::Digest for Cache<Session> {}", false, false},
		"debug":    {"impl<T> std::fmt::Debug for Cache<T> { fn fmt(&self) {} }", true, true},
		"none":     {"", true, true},
	} {
		ix := parseTree(t, tree{"lib.rs": cache + tt.rest + "\nimpl<T: Default> Cache<T> { fn new() {} }\nfn go() { Cache::<Session>::size(c); }\nfn make() { Cache::<Session>::new(); }"})
		if got := len(ix.get("lib.rs#go").Calls) == 1; got != tt.size {
			t.Errorf("%s: link to size is %v, want %v", name, got, tt.size)
		}
		if got := len(ix.get("lib.rs#make").Calls) == 1; got != tt.made {
			t.Errorf("%s: link to new is %v, want %v", name, got, tt.made)
		}
	}
	ix := parseTree(t, tree{"lib.rs": "#[derive(Clone, std::fmt::Debug)]\nstruct D<T>(T);\n" +
		"impl D<u8> { fn clone(&self) {} fn into(self) {} fn own(&self) {} }\nfn go() { D::<u16>::clone(d); D::<u16>::into(d); D::<u8>::own(d); }"})
	ix.wantCalls("lib.rs#go", "lib.rs#own")

	manifest := func(name string, deps ...string) string {
		s := "[package]\nname = \"" + name + "\"\nedition = \"2021\"\n[dependencies]\n"
		for _, d := range deps {
			s += d + " = { path = \"../" + d + "\" }\n"
		}
		return s
	}
	ix = parseTree(t, tree{
		"store/Cargo.toml":  manifest("store"),
		"store/src/lib.rs":  cache,
		"ext/Cargo.toml":    manifest("ext", "store"),
		"ext/src/lib.rs":    "pub trait Reset { fn reset(&self); }\nimpl Reset for store::Cache<store::Session> { fn reset(&self) {} }",
		"facade/Cargo.toml": manifest("facade", "ext"),
		"facade/src/lib.rs": "pub use ext::Reset;",
		"app/Cargo.toml":    manifest("app", "store", "facade"),
		"app/src/main.rs":   "use facade::Reset;\nfn main() { store::Cache::<store::Session>::reset(c); store::Cache::<u8>::size(c); }",
		"free/Cargo.toml":   manifest("free", "store"),
		"free/src/main.rs":  "fn main() { store::Cache::<u8>::reset(c); }",
	})
	ix.wantCalls("app/src/main.rs#main", "store/src/lib.rs#size")
	// No trait this crate can use gives the name.
	ix.wantCalls("free/src/main.rs#main", "store/src/lib.rs#reset")
}

// The first name of a block's import is looked up from the block.
// spec: code-call-graph / Rust calls link only where the path names the function
func TestBlockImportStartsAtTheBlock(t *testing.T) {
	ix := parseTree(t, tree{"lib.rs": `mod api { pub fn load() -> u8 { 0 } }
mod mock { pub fn load() -> u16 { 1 }
pub mod deep { pub fn load() {} } }
mod m1 {} mod m2 {} mod m3 {} mod m4 {} mod m5 {} mod m6 {} mod m7 {} mod m8 {} mod m9 {}
fn named() { use crate::mock as api; use api::load; load(); }
fn glob() { use crate::mock as api; use api::*; load(); }
fn outer() { use crate::mock as api; { use api::deep::load; load(); } }
fn plain() { use api::load; load(); }
fn itself() { use api::load as api; api(); }
fn same_name() { use api::{self}; api::load(); }
fn item() { mod api { pub fn load() {} } use api::load; load(); }
fn local() { let api = 1; use api::load; load(); }
fn top() {}
fn renamed(top: u8) { use top as t; t(); }
mod prelude { pub use crate::mock as api; }
fn sibling() { use prelude::*; use api::*; load(); }
fn many() { use m1::*; use m2::*; use m3::*; use m4::*; use m5::*; use m6::*; use m7::*; use m8::*; use m9::*; use api::*; load(); }
`})
	ix.wantCalls("lib.rs#named", "lib.rs#load@2")
	ix.wantCalls("lib.rs#glob", "lib.rs#load@2")
	ix.wantCalls("lib.rs#outer", "lib.rs#load@3")
	for _, f := range []string{"plain", "itself", "same_name", "local"} {
		ix.wantCalls("lib.rs#"+f, "lib.rs#load@1")
	}
	ix.wantCalls("lib.rs#item")
	ix.wantCalls("lib.rs#renamed", "lib.rs#top")
	ix.wantCalls("lib.rs#sibling", "lib.rs#load@2")
	ix.wantCalls("lib.rs#many", "lib.rs#load@1")
}

// The walk never descends a linked directory, so nothing is linked there.
// spec: code-call-graph / Rust calls link only where the path names the function
func TestLinkedDirectoryIsNotSource(t *testing.T) {
	root := t.TempDir()
	tree{
		"Cargo.toml":        "[package]\nname = \"app\"\nedition = \"2021\"\n[dependencies]\ndep = { path = \"dep\" }\n",
		"src/lib.rs":        "mod shared;\nmod file;\n#[path = \"shared/in/deep.rs\"] mod deep;\nfn init() { shared::load(); dep::run(); file::f(); deep::g(); }\nimpl shared::Tr for shared::S {}",
		"common/mod.rs":     "pub fn load() {}\npub trait Tr {}\npub struct S;",
		"common/one.rs":     "pub fn f() {}",
		"common/in/deep.rs": "pub fn g() {}",
		"real/Cargo.toml":   "[package]\nname = \"dep\"\nedition = \"2021\"\n",
		"real/src/lib.rs":   "pub fn run() {}",
	}.write(t, root)
	for link, to := range map[string]string{"src/shared": "../common", "dep": "real", "src/file.rs": "../common/one.rs"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	linked := filepath.Join(t.TempDir(), "root")
	if err := os.Symlink(root, linked); err != nil {
		t.Fatal(err)
	}
	ix := parseAll(t, NewParser(testAuthority, "proj", root), root, false)
	ix.wantCalls("src/lib.rs#init", "src/file.rs#f")
	ix.noDangling()

	// A root that is itself a link is the source.
	p := NewParser(testAuthority, "proj", linked)
	res, err := p.ParseFile(context.Background(), filepath.Join(linked, "src/lib.rs"))
	if err != nil {
		t.Fatal(err)
	}
	if got := (index{t: t, all: res.Entities}).get("src/lib.rs#init").Calls; len(got) != 1 {
		t.Errorf("through a linked root, init calls %v", got)
	}
}
