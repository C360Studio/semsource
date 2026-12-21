package java

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// writeTree materialises {relPath: source} under a fresh root.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// parseTree parses every file in a tree and returns all entities. Files are
// parsed in sorted order so a test's result does not depend on map iteration.
func parseTree(t *testing.T, files map[string]string) []*ast.CodeEntity {
	t.Helper()
	root := writeTree(t, files)
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	return parseRels(t, root, rels)
}

func parseRels(t *testing.T, root string, rels []string) []*ast.CodeEntity {
	t.Helper()
	var all []*ast.CodeEntity
	p := NewParser(testAuthority("acme"), "test", root)
	for _, rel := range rels {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		all = append(all, res.Entities...)
	}
	return all
}

// entityNamed returns the single entity with the given name, failing when it is
// absent or ambiguous — so a test can never silently assert against the wrong one.
func entityNamed(t *testing.T, ents []*ast.CodeEntity, name string) *ast.CodeEntity {
	t.Helper()
	var found []*ast.CodeEntity
	for _, e := range ents {
		if e.Name == name {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want exactly one entity named %q, got %d", name, len(found))
	}
	return found[0]
}

func callsOf(t *testing.T, ents []*ast.CodeEntity, name string) []string {
	t.Helper()
	return entityNamed(t, ents, name).Calls
}

func hasCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func assertCalls(t *testing.T, ents []*ast.CodeEntity, caller, calleeName string) {
	t.Helper()
	callee := entityNamed(t, ents, calleeName)
	calls := callsOf(t, ents, caller)
	if !hasCall(calls, callee.ID) {
		t.Errorf("%s calls = %v\n  want it to contain %s definition ID %q", caller, calls, calleeName, callee.ID)
	}
}

// assertCallsExactly pins a caller's entire edge set. Asserting the exact set —
// rather than merely "no edge to a real entity" — is what makes the inert cases
// real guards: emitting a DANGLING target (an ID no entity has) is just as wrong
// as emitting the wrong real one, and only an exact assertion catches it.
func assertCallsExactly(t *testing.T, ents []*ast.CodeEntity, caller string, want ...string) {
	t.Helper()
	got := append([]string(nil), callsOf(t, ents, caller)...)
	sort.Strings(got)
	sorted := append([]string(nil), want...)
	sort.Strings(sorted)
	if len(got) != len(sorted) {
		t.Fatalf("%s calls = %v, want exactly %v", caller, got, sorted)
	}
	for i := range got {
		if got[i] != sorted[i] {
			t.Fatalf("%s calls = %v, want exactly %v", caller, got, sorted)
		}
	}
}

// assertNoCalls is the inert case: not one edge of any kind.
func assertNoCalls(t *testing.T, ents []*ast.CodeEntity, caller string) {
	t.Helper()
	assertCallsExactly(t, ents, caller)
}

// --- receiver typing -------------------------------------------------------

func TestCallThroughFieldResolvesToDefinition(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Repo.java": "package a;\npublic class Repo { public void load() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  private Repo repo;\n" +
			"  public void run() { repo.load(); }\n}\n",
	})
	assertCalls(t, ents, "run", "load")
}

// The OSH P01 shape (#141): the receiver field is declared on a SUPERCLASS in
// another file (`public final ModulePermissions rootPerm` on ModuleSecurity),
// and the subclass body calls a method on it bare. The inherited field must
// type the receiver exactly like an own field.
func TestCallThroughInheritedFieldResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"  public final Perms rootPerm = new Perms();\n}\n",
		"a/SosSecurity.java": "package a;\npublic class SosSecurity extends BaseSecurity {\n" +
			"  public void setup() { rootPerm.cloneTemplate(); }\n}\n",
	})
	assertCalls(t, ents, "setup", "cloneTemplate")
}

// The P01 shape ACROSS PACKAGES (the review's blocker-2 case): the ancestor
// and the field's type live in package a, the subclass in package b, which
// never imports the field's type. The type name must bind through the
// ANCESTOR file — resolving it from the subclass's file finds nothing (or
// worse, a decoy).
func TestCallThroughInheritedFieldResolvesAcrossPackages(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"  public final Perms rootPerm = new Perms();\n}\n",
		"b/SosSecurity.java": "package b;\nimport a.BaseSecurity;\n" +
			"public class SosSecurity extends BaseSecurity {\n" +
			"  public void setup() { rootPerm.cloneTemplate(); }\n}\n",
	})
	assertCalls(t, ents, "setup", "cloneTemplate")
}

// Same layout plus a DECOY: package b has its own Perms with the same method.
// The inherited field was declared in package a, so its type binds to a.Perms
// — an edge to b.Perms would be a wrong REAL edge, the worst failure class.
func TestInheritedFieldTypeBindsInDeclaringFile(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"b/Perms.java": "package b;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"  public final Perms rootPerm = new Perms();\n}\n",
		"b/SosSecurity.java": "package b;\nimport a.BaseSecurity;\n" +
			"public class SosSecurity extends BaseSecurity {\n" +
			"  public void setup() { rootPerm.cloneTemplate(); }\n}\n",
	})
	calls := callsOf(t, ents, "setup")
	if len(calls) != 1 {
		t.Fatalf("setup calls = %v, want exactly one edge", calls)
	}
	if !strings.Contains(calls[0], "a-Perms-java") || strings.Contains(calls[0], "b-Perms-java") {
		t.Errorf("edge must bind through the declaring file's package (a.Perms), got %q", calls[0])
	}
}

// Package-private ancestor fields cross only within the package: visible to a
// same-package subclass, invisible (inert) to one in another package.
func TestPackagePrivateInheritedFieldRespectsPackage(t *testing.T) {
	files := map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"  final Perms rootPerm = new Perms();\n}\n",
		"a/SamePkg.java": "package a;\npublic class SamePkg extends BaseSecurity {\n" +
			"  public void same() { rootPerm.cloneTemplate(); }\n}\n",
		"b/OtherPkg.java": "package b;\nimport a.BaseSecurity;\n" +
			"public class OtherPkg extends BaseSecurity {\n" +
			"  public void other() { rootPerm.cloneTemplate(); }\n}\n",
	}
	ents := parseTree(t, files)
	assertCalls(t, ents, "same", "cloneTemplate")
	assertCallsExactly(t, ents, "other")
}

// A private ancestor field is invisible to the subclass, so it must not type
// a receiver there: the bare name in the subclass is either a compile error
// or something else entirely — inert, never guessed.
func TestPrivateInheritedFieldStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"  private Perms rootPerm = new Perms();\n}\n",
		"a/SosSecurity.java": "package a;\npublic class SosSecurity extends BaseSecurity {\n" +
			"  public void setup() { rootPerm.cloneTemplate(); }\n}\n",
	})
	assertCallsExactly(t, ents, "setup")
}

// An own field shadows an inherited one: nearest declaration wins, and the
// call resolves against the subclass's own type, not the ancestor's.
func TestOwnFieldShadowsInherited(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/Other.java": "package a;\npublic class Other { public void touch() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"  public Perms rootPerm = new Perms();\n}\n",
		"a/SosSecurity.java": "package a;\npublic class SosSecurity extends BaseSecurity {\n" +
			"  public Other rootPerm = new Other();\n" +
			"  public void setup() { rootPerm.touch(); }\n}\n",
	})
	assertCalls(t, ents, "setup", "touch")
}

func TestCallThroughParameterAndLocal(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Repo.java":   "package a;\npublic class Repo { public void load() {} }\n",
		"a/Helper.java": "package a;\npublic class Helper { public void go() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run(Repo repo) { Helper h = new Helper(); repo.load(); h.go(); }\n}\n",
	})
	assertCalls(t, ents, "run", "load")
	assertCalls(t, ents, "run", "go")
}

func TestGenericAndArrayReceiverTypesResolve(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Repo.java": "package a;\npublic class Repo { public void load() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  private Repo[] repos;\n" +
			"  public void run() { Repo r = repos[0]; r.load(); }\n}\n",
	})
	assertCalls(t, ents, "run", "load")
}

func TestConflictingReceiverTypeIsInert(t *testing.T) {
	// `x` is declared twice with different types in one method. Flattened block
	// scopes cannot tell which is live at the call, so the receiver is dropped.
	ents := parseTree(t, map[string]string{
		"a/Repo.java":  "package a;\npublic class Repo { public void load() {} }\n",
		"a/Other.java": "package a;\npublic class Other { public void load() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run() {\n" +
			"    { Repo x = null; x.load(); }\n" +
			"    { Other x = null; x.load(); }\n" +
			"  }\n}\n",
	})
	assertNoCalls(t, ents, "run")
}

// --- intra-class and static ------------------------------------------------

func TestUnqualifiedAndThisCallsResolve(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void a() { b(); this.c(); }\n" +
			"  public void b() {}\n" +
			"  public void c() {}\n}\n",
	})
	assertCalls(t, ents, "a", "b")
	assertCalls(t, ents, "a", "c")
}

func TestStaticCallToInTreeType(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/b/Util.java": "package a.b;\npublic class Util { public static String slug(String s) { return s; } }\n",
		"x/Svc.java": "package x;\nimport a.b.Util;\npublic class Svc {\n" +
			"  public void run() { Util.slug(\"q\"); }\n}\n",
	})
	assertCalls(t, ents, "run", "slug")
}

func TestDuplicateCalleeEmittedOnce(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void a() { helper(); helper(); helper(); }\n" +
			"  public void helper() {}\n}\n",
	})
	helper := entityNamed(t, ents, "helper")
	n := 0
	for _, c := range callsOf(t, ents, "a") {
		if c == helper.ID {
			n++
		}
	}
	if n != 1 {
		t.Errorf("helper appears %d times in calls, want exactly 1", n)
	}
}

// --- ancestor walk ---------------------------------------------------------

func TestInheritedSuperclassMethodResolvesToDeclarer(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Base.java": "package a;\npublic class Base { public void start() {} }\n",
		"a/Impl.java": "package a;\npublic class Impl extends Base {}\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run(Impl x) { x.start(); }\n}\n",
	})
	// The edge must target Base.start — the declaration — not an Impl.start that
	// does not exist.
	assertCalls(t, ents, "run", "start")
}

func TestInterfaceMethodResolvesToDeclaredType(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/IModule.java": "package a;\npublic interface IModule { void init(); }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run(IModule m) { m.init(); }\n}\n",
	})
	assertCalls(t, ents, "run", "init")
}

func TestAmbiguousAncestorDeclarersAreDropped(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/I1.java": "package a;\npublic interface I1 { void run(); }\n",
		"a/I2.java": "package a;\npublic interface I2 { void run(); }\n",
		"a/C.java":  "package a;\npublic class C implements I1, I2 {}\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void go(C c) { c.run(); }\n}\n",
	})
	assertNoCalls(t, ents, "go")
}

func TestCyclicHierarchyTerminates(t *testing.T) {
	// Not legal Java, but a malformed tree must not hang the parser.
	ents := parseTree(t, map[string]string{
		"a/A.java": "package a;\npublic class A extends B {}\n",
		"a/B.java": "package a;\npublic class B extends A {}\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void go(A a) { a.missing(); }\n}\n",
	})
	assertNoCalls(t, ents, "go")
}

func TestAncestorChainLeavingCorpusIsInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Impl.java": "package a;\nimport org.third.Party;\npublic class Impl extends Party {}\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void go(Impl i) { i.somethingInherited(); }\n}\n",
	})
	assertNoCalls(t, ents, "go")
}

// --- constructors ----------------------------------------------------------

func TestConstructorCallResolvesToConstructorEntity(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Repo.java": "package a;\npublic class Repo { public Repo(String path) {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run() { new Repo(\"/tmp\"); }\n}\n",
	})
	// The Repo constructor entity is named for its class.
	repoCtor := ""
	for _, e := range ents {
		if e.Name == "Repo" && e.Type == ast.TypeMethod {
			repoCtor = e.ID
		}
	}
	if repoCtor == "" {
		t.Fatal("no Repo constructor entity was extracted")
	}
	if calls := callsOf(t, ents, "run"); !hasCall(calls, repoCtor) {
		t.Errorf("run calls = %v, want constructor %q", calls, repoCtor)
	}
}

func TestDefaultConstructorEmitsNoEdge(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Plain.java": "package a;\npublic class Plain { public void x() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run() { new Plain(); }\n}\n",
	})
	assertNoCalls(t, ents, "run")
}

// --- fail-inert boundary ---------------------------------------------------

func TestThirdPartyReceiverStaysExternal(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Svc.java": "package a;\nimport org.slf4j.Logger;\npublic class Svc {\n" +
			"  private Logger logger;\n" +
			"  public void run() { logger.info(\"x\"); }\n}\n",
	})
	calls := callsOf(t, ents, "run")
	if !hasCall(calls, "external:org.slf4j.Logger.info") {
		t.Errorf("run calls = %v, want external:org.slf4j.Logger.info", calls)
	}
}

func TestChainedSuperAndVarReceiversAreInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Repo.java": "package a;\npublic class Repo { public void load() {} }\n",
		"a/Base.java": "package a;\npublic class Base { public void start() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc extends Base {\n" +
			"  public Repo getRepo() { return null; }\n" +
			"  public void run() {\n" +
			"    getRepo().load();\n" +
			"    super.start();\n" +
			"    var r = getRepo(); r.load();\n" +
			"  }\n}\n",
	})
	// getRepo() itself is a legitimate unqualified call and is the ONLY edge that
	// may appear; load()/start() reached through a chained, super, or var
	// receiver must contribute nothing.
	getRepo := entityNamed(t, ents, "getRepo")
	assertCallsExactly(t, ents, "run", getRepo.ID)
}

func TestAmbiguousSimpleNameIsDropped(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Config.java": "package a;\npublic class Config { public void load() {} }\n",
		"b/Config.java": "package b;\npublic class Config { public void load() {} }\n",
		"c/Svc.java": "package c;\npublic class Svc {\n" +
			"  public void run(Config cfg) { cfg.load(); }\n}\n",
	})
	assertNoCalls(t, ents, "run")
}

func TestResolvedTypeWithoutTheMethodIsInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Repo.java": "package a;\npublic class Repo { public void load() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  private Repo repo;\n" +
			"  public void run() { repo.nonexistent(); }\n}\n",
	})
	assertNoCalls(t, ents, "run")
}

// TestEnumMethodIsCallTarget: an enum's method is an entity (#819), so a call
// on an enum receiver links to it by the ID its definition has.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestEnumMethodIsCallTarget(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/E.java": "package a;\npublic enum E { A;\n  public void go() {}\n}\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void run(E e) { e.go(); }\n}\n",
	})
	assertCallsExactly(t, ents, "run", "acme.test-platform.test.java.method.a-E-java-E-go-b33946")
}

// TestCallToClassNestedInInterfaceResolves: a class declared in an interface is
// an entity, so a call to its method from inside the interface links to that
// method, and the same for an annotation inside the interface.
// spec: code-call-graph / Java intra-class and static calls resolve to the declaring type
func TestCallToClassNestedInInterfaceResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{"a/Codec.java": `package a;
public interface Codec {
  class Json { public static void load() {} }
  default void run() { Json.load(); }
  @interface Info {
    class Xml { public static void read() {} }
    class Use { void go() { Xml.read(); } }
  }
}
`})
	assertCallsExactly(t, ents, "run", entityNamed(t, ents, "load").ID)
	assertCallsExactly(t, ents, "go", entityNamed(t, ents, "read").ID)
}

// TestCallOnNestedRecordLinksToIt: a static call on a nested record links to the
// record's method (#819), never to a sibling file's class that shares the
// record's name.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestCallOnNestedRecordLinksToIt(t *testing.T) {
	order := "package a;\nclass Order {\n  record Line(int n) { static void of() {} }\n  void run() { Line.of(); }\n}\n"
	const of = "acme.test-platform.test.java.method.a-Order-java-Order-Line-of-b33946"
	assertCallsExactly(t, parseTree(t, map[string]string{"a/Order.java": order}), "run", of)
	assertCallsExactly(t, parseTree(t, map[string]string{
		"a/Line.java":  "package a;\nclass Line { static void of() {} }\n",
		"a/Order.java": order,
	}), "run", of)
}

// --- multi-module resolution ----------------------------------------------

func TestCrossModuleCallResolves(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/core/src/main/java/a/Repo.java": "package a;\npublic class Repo { public void load() {} }\n",
		"app/src/main/java/x/Svc.java": "package x;\nimport a.Repo;\npublic class Svc {\n" +
			"  public void run(Repo r) { r.load(); }\n}\n",
	})
	assertCalls(t, ents, "run", "load")
}

func TestTestSourceRootReachesMainSourceRoot(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"app/src/main/java/a/Repo.java": "package a;\npublic class Repo { public void load() {} }\n",
		"app/src/test/java/a/RepoTest.java": "package a;\nimport a.Repo;\npublic class RepoTest {\n" +
			"  public void check(Repo r) { r.load(); }\n}\n",
	})
	assertCalls(t, ents, "check", "load")
}

func TestSameFQNInTwoModulesIsAmbiguousAndDropped(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"m1/src/main/java/a/Dup.java": "package a;\npublic class Dup { public void run() {} }\n",
		"m2/src/main/java/a/Dup.java": "package a;\npublic class Dup { public void run() {} }\n",
		"m3/src/main/java/x/Svc.java": "package x;\nimport a.Dup;\npublic class Svc {\n" +
			"  public void go(Dup d) { d.run(); }\n}\n",
	})
	assertNoCalls(t, ents, "go")
}

// --- determinism and watch safety -----------------------------------------

func TestCallResolutionIsParseOrderIndependent(t *testing.T) {
	files := map[string]string{
		"a/Repo.java":   "package a;\npublic class Repo { public void load() {} }\n",
		"a/Helper.java": "package a;\npublic class Helper { public void go() {} }\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  private Repo repo;\n" +
			"  public void run(Helper h) { repo.load(); h.go(); }\n}\n",
	}
	root := writeTree(t, files)
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	forward := parseRels(t, root, rels)
	reversed := make([]string, len(rels))
	for i, rel := range rels {
		reversed[len(rels)-1-i] = rel
	}
	backward := parseRels(t, root, reversed)

	collect := func(ents []*ast.CodeEntity) map[string][]string {
		out := map[string][]string{}
		for _, e := range ents {
			if len(e.Calls) > 0 {
				sorted := append([]string(nil), e.Calls...)
				sort.Strings(sorted)
				out[e.ID] = sorted
			}
		}
		return out
	}
	a, b := collect(forward), collect(backward)
	if len(a) == 0 {
		t.Fatal("no call edges produced; the test would pass vacuously")
	}
	if len(a) != len(b) {
		t.Fatalf("edge-bearing entities differ: %d vs %d", len(a), len(b))
	}
	for id, calls := range a {
		other, ok := b[id]
		if !ok {
			t.Errorf("entity %q has calls in one order only", id)
			continue
		}
		if len(calls) != len(other) {
			t.Errorf("entity %q: %v vs %v", id, calls, other)
			continue
		}
		for i := range calls {
			if calls[i] != other[i] {
				t.Errorf("entity %q: %v vs %v", id, calls, other)
				break
			}
		}
	}
}

// TestEditedCalleeIsObservedOnReparse is the guard on the member cache: it is
// keyed by content hash, so adding a method to the callee must be picked up by a
// re-parse with the SAME parser instance.
func TestEditedCalleeIsObservedOnReparse(t *testing.T) {
	root := writeTree(t, map[string]string{
		"a/B.java": "package a;\npublic class B { }\n",
		"a/A.java": "package a;\npublic class A {\n" +
			"  private B b;\n" +
			"  public void go() { b.run(); }\n}\n",
	})
	p := NewParser(testAuthority("acme"), "test", root)

	first, err := p.ParseFile(context.Background(), filepath.Join(root, "a/A.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range first.Entities {
		if e.Name == "go" && len(e.Calls) != 0 {
			t.Fatalf("before the edit, go should have no call edges, got %v", e.Calls)
		}
	}

	// B gains the method A was already calling.
	if err := os.WriteFile(filepath.Join(root, "a/B.java"),
		[]byte("package a;\npublic class B { public void run() {} }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	bRes, err := p.ParseFile(context.Background(), filepath.Join(root, "a/B.java"))
	if err != nil {
		t.Fatal(err)
	}
	var runID string
	for _, e := range bRes.Entities {
		if e.Name == "run" {
			runID = e.ID
		}
	}
	if runID == "" {
		t.Fatal("B.run was not extracted after the edit")
	}

	second, err := p.ParseFile(context.Background(), filepath.Join(root, "a/A.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range second.Entities {
		if e.Name != "go" {
			continue
		}
		if !hasCall(e.Calls, runID) {
			t.Errorf("after the edit, go calls = %v, want %q — the member cache served a stale view", e.Calls, runID)
		}
		return
	}
	t.Fatal("go entity missing on re-parse")
}

// TestAncestorSupersBindByTheAncestorsOwnImports pins that the ancestor walk
// resolves a superclass name using the imports of the file that WROTE it, not
// the file being parsed. Both files use the simple name `Target`, bound to
// different types — only the ancestor's own binding declares the method, so
// resolving with the caller's imports silently loses the edge.
func TestAncestorSupersBindByTheAncestorsOwnImports(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"deep/Target.java":  "package deep;\npublic class Target { public void ping() {} }\n",
		"other/Target.java": "package other;\npublic class Target { }\n",
		"mid/Base.java":     "package mid;\nimport deep.Target;\npublic class Base extends Target {}\n",
		"app/Svc.java": "package app;\nimport mid.Base;\nimport other.Target;\n" +
			"public class Svc {\n  public void run(Base b) { b.ping(); }\n}\n",
	})
	// `ping` is declared only by deep.Target, reachable only through Base's own
	// import binding.
	assertCalls(t, ents, "run", "ping")
}

// Modifier detection must survive real-world formatting: an annotation on its
// own line with tab indentation (the Eclipse default) must not turn a private
// field package-private (review finding: substring matching over raw modifier
// text broke on tab/newline separators).
func TestTabIndentedAnnotatedPrivateFieldStaysInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Perms.java": "package a;\npublic class Perms { public void cloneTemplate() {} }\n",
		"a/BaseSecurity.java": "package a;\npublic class BaseSecurity {\n" +
			"\t@Deprecated\n\tprivate Perms rootPerm = new Perms();\n}\n",
		"a/SamePkg.java": "package a;\npublic class SamePkg extends BaseSecurity {\n" +
			"  public void same() { rootPerm.cloneTemplate(); }\n}\n",
	})
	assertCallsExactly(t, ents, "same")
}

// TestForeignAncestorDoesNotHideOtherModules guards the source-root memo. An
// ancestor walk resolves the supers of a class in ANOTHER package, a referrer
// whose layout sourceRootPrefix cannot recognise; that answer must not stand
// for the parsed file's own lookups for the rest of the parse.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Java calls to overloaded methods resolve to one overload or none
func TestForeignAncestorDoesNotHideOtherModules(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"lib/core/src/main/java/u/Util.java": "package u;\npublic class Util { public static void x() {} }\n",
		"app/src/main/java/b/Base.java":      "package b;\nimport z.Other;\npublic class Base extends Other {}\n",
		"app/src/main/java/a/Svc.java": "package a;\nimport b.Base;\nimport u.Util;\npublic class Svc extends Base {\n" +
			"  public void run() { Util.x(); }\n}\n",
	})
	assertCalls(t, ents, "run", "x")
}

// TestInheritedFieldTypedInAnotherModuleLinks pins the OSH P01 shape: a field
// inherited from an ancestor in another module is typed as written in the
// ancestor's file, so that file's source root must come from ITS package. Using
// the parsed file's package found no root and emitted an `external:` edge.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Java calls to overloaded methods resolve to one overload or none
func TestInheritedFieldTypedInAnotherModuleLinks(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"core/src/main/java/m/Base.java": "package m;\nimport s.Perm;\npublic class Base { public final Perm root = null; }\n",
		"core/src/main/java/s/Perm.java": "package s;\npublic class Perm { public Perm grant(String label) { return this; } }\n",
		"svc/src/main/java/c/Svc.java": "package c;\nimport m.Base;\npublic class Svc extends Base {\n" +
			"  public void run() { root.grant(\"x\"); }\n}\n",
	})
	assertCallsExactly(t, ents, "run", entityNamed(t, ents, "grant").ID)
}

// --- nested class bodies (#339) --------------------------------------------

// An unqualified call inside an anonymous class body binds to the anonymous
// type (and its supertype) first, never to the enclosing class. Resolving it
// against the enclosing class is a wrong edge, so the body stays inert. The
// `new Task(...)` creation itself is still a confirmed constructor call.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Unconfirmed Java calls never produce a wrong edge
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Java constructor calls emit edges to the constructor entity
func TestAnonymousClassBodyCallsAreInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Task.java": "package a;\npublic abstract class Task {\n" +
			"  public Task(int n) {}\n" +
			"  public void cancel() {}\n" +
			"  public abstract void tick();\n}\n",
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void schedule() {\n" +
			"    Task t = new Task(helper()) { public void tick() { cancel(); this.cancel(); } };\n" +
			"  }\n" +
			"  public int helper() { return 1; }\n" +
			"  public void cancel() {}\n}\n",
	})
	var taskCtor string
	for _, e := range ents {
		if e.Name == "Task" && e.Type == ast.TypeMethod {
			taskCtor = e.ID
		}
	}
	if taskCtor == "" {
		t.Fatal("no Task constructor entity was extracted")
	}
	// The argument list is still walked: only the class body is skipped.
	assertCallsExactly(t, ents, "schedule", taskCtor, entityNamed(t, ents, "helper").ID)
}

// A local class declared in a method body rebinds unqualified calls the same
// way an anonymous class does.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Unconfirmed Java calls never produce a wrong edge
func TestLocalClassBodyCallsAreInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void schedule() {\n" +
			"    class Local { void go() { cancel(); } void cancel() {} }\n" +
			"  }\n" +
			"  public void cancel() {}\n}\n",
	})
	assertNoCalls(t, ents, "schedule")
}

// Local interfaces and enums (Java 16+) are implicitly static: a call in their
// bodies can never mean the enclosing instance's method, and it belongs to the
// nested method, not to the enclosing caller.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Unconfirmed Java calls never produce a wrong edge
func TestLocalInterfaceAndEnumBodyCallsAreInert(t *testing.T) {
	for name, decl := range map[string]string{
		"interface": "interface LI { default void d() { cancel(); } }",
		"enum":      "enum LE { A; void y() { cancel(); } }",
	} {
		t.Run(name, func(t *testing.T) {
			ents := parseTree(t, map[string]string{
				"a/Svc.java": "package a;\npublic class Svc {\n" +
					"  public void schedule() {\n    " + decl + "\n  }\n" +
					"  public void cancel() {}\n}\n",
			})
			assertNoCalls(t, ents, "schedule")
		})
	}
}

// A lambda does not rebind `this` or unqualified names, so its calls stay
// edges of the enclosing caller. Guards against widening the stop list to it.
// spec: openspec/specs/code-call-graph/spec.md#Requirement: Java intra-class and static calls resolve to the declaring type
func TestLambdaBodyCallsResolveToEnclosingClass(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Svc.java": "package a;\npublic class Svc {\n" +
			"  public void schedule() { Runnable r = () -> cancel(); }\n" +
			"  public void cancel() {}\n}\n",
	})
	assertCallsExactly(t, ents, "schedule", entityNamed(t, ents, "cancel").ID)
}
