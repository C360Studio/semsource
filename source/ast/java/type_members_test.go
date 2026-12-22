package java

import (
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// Tests for java-type-members (#819): what a record, enum, interface or
// annotation declares is an entity, and calls on records and enums link to what
// the type declares or truly inherits. IDs are literals; a callable's suffix is
// the first 6 hex of SHA-256 over its key, computed by hand:
// method() b33946, method(int) 279702, method(String) c6e67c, method(Object)
// 4593de, method(java.lang.Object) b8f67c, ctor() 035558, ctor(int) 28dd4d, ctor(String) d12b40, ctor(int,int)
// 1fff4c, ctor(String[]) d23837.

const javaID = "acme.test-platform.test.java."

// TestParseFile_TypeMembersAreEntities: each method, constructor, field and
// nested type a record or enum declares, each interface constant and each
// annotation element is an entity its type contains; an enum constant, its body,
// a record accessor and values() are not.
// spec: code-reference-resolution / A Java signature or field type binds to the nearest scope or to nothing
func TestParseFile_TypeMembersAreEntities(t *testing.T) {
	ents := parseTree(t, map[string]string{"a/A.java": `package a;
enum Status {
    NEW { void hidden() {} };
    private int n;
    Status() {}
    boolean open() { return true; }
    static class Map {}
}
record Point(int x) {
    Point {}
    Point(String s) { this(0); }
    static int ZERO = 0;
    int twice() { return 2 * x; }
    record Inner() {}
}
interface Limits { int MAX = 10, MIN = 1; }
@interface Tag { String value(); int LIMIT = 3; }
`})
	byID := map[string]*ast.CodeEntity{}
	for _, e := range ents {
		byID[e.ID] = e
	}
	pub, priv := ast.VisibilityPublic, ast.VisibilityPrivate // package-private reads private
	status, point := javaID+"enum.a-A-java-Status", javaID+"struct.a-A-java-Point"
	limits, tag := javaID+"interface.a-A-java-Limits", javaID+"interface.a-A-java-Tag"
	for _, w := range []struct {
		id, container string
		kind          ast.CodeEntityType
		visibility    ast.Visibility
	}{
		{javaID + "var.a-A-java-Status-n", status, ast.TypeVar, priv},
		{javaID + "method.a-A-java-Status-Status-035558", status, ast.TypeMethod, priv},
		{javaID + "method.a-A-java-Status-open-b33946", status, ast.TypeMethod, priv},
		{javaID + "class.a-A-java-Status-Map", status, ast.TypeClass, priv},
		{javaID + "method.a-A-java-Point-Point-28dd4d", point, ast.TypeMethod, priv}, // compact: ctor(int)
		{javaID + "method.a-A-java-Point-Point-d12b40", point, ast.TypeMethod, priv},
		{javaID + "var.a-A-java-Point-ZERO", point, ast.TypeVar, priv},
		{javaID + "method.a-A-java-Point-twice-b33946", point, ast.TypeMethod, priv},
		{javaID + "struct.a-A-java-Point-Inner", point, ast.TypeStruct, priv},
		{javaID + "var.a-A-java-Limits-MAX", limits, ast.TypeVar, pub},
		{javaID + "var.a-A-java-Limits-MIN", limits, ast.TypeVar, pub},
		{javaID + "method.a-A-java-Tag-value-b33946", tag, ast.TypeMethod, pub},
		{javaID + "var.a-A-java-Tag-LIMIT", tag, ast.TypeVar, pub},
	} {
		e := byID[w.id]
		if e == nil {
			t.Errorf("no entity %s", w.id)
			continue
		}
		if e.Type != w.kind || e.Visibility != w.visibility || e.ContainedBy != w.container {
			t.Errorf("%s = %s, %s, in %s; want %s, %s, in %s",
				w.id, e.Type, e.Visibility, e.ContainedBy, w.kind, w.visibility, w.container)
		}
		if c := byID[w.container]; c == nil || !containsID(c.Contains, w.id) {
			t.Errorf("%s does not list %s", w.container, w.id)
		}
	}
	for _, e := range ents {
		switch e.Name {
		case "NEW", "hidden", "x", "values", "valueOf", "name":
			t.Errorf("unexpected entity %s", e.ID)
		}
	}
	for id, want := range map[string]string{
		javaID + "method.a-A-java-Tag-value-b33946":     "String value()",
		javaID + "method.a-A-java-Point-Point-28dd4d":   "Point(int x)",
		javaID + "method.a-A-java-Point-Point-d12b40":   "Point(String s)",
		javaID + "method.a-A-java-Status-open-b33946":   "boolean open()",
		javaID + "method.a-A-java-Status-Status-035558": "Status()",
	} {
		if e := byID[id]; e == nil || e.Signature != want {
			t.Errorf("%s signature = %q, want %q", id, signatureOf(e), want)
		}
	}
}

func signatureOf(e *ast.CodeEntity) string {
	if e == nil {
		return "<no entity>"
	}
	return e.Signature
}

// TestRecordAndEnumImplicitMembers: what Java supplies with no declaration gives
// no link and hides an interface's method of its signature; a declaration of the
// same signature links; another overload beside an implicit one gives no link.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestRecordAndEnumImplicitMembers(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Shape.java": "package a;\npublic interface Shape { int ordinal(); String toString(); int size(); }",
		"a/Kind.java": "package a;\npublic enum Kind implements Shape { A;\n" +
			"  public int size() { return 1; }\n" +
			"  static Kind parse(String s) { return valueOf(s); }\n}",
		"a/Point.java": "package a;\npublic record Point(int x) {\n" +
			"  public String toString() { return \"p\"; }\n" +
			"  public boolean equals(Object o) { return false; }\n}",
		"a/Odd.java": "package a;\npublic record Odd(int x) {\n" +
			"  public boolean equals(Odd o) { return false; }\n}",
		"a/Full.java": "package a;\npublic record Full(int x) {\n" +
			"  public boolean equals(java.lang.Object o) { return false; }\n}",
		"a/Use.java": `package a;
public class Use {
  void enums(Kind k) { k.ordinal(); k.toString(); k.name(); k.compareTo(k); Kind.values(); Kind.valueOf("A"); k.hashCode(); }
  void own(Kind k) { k.size(); Kind.parse("A"); }
  void records(Point p, Odd o) { p.toString(); p.equals(p); }
  void overload(Odd o) { o.equals(o); o.x(); o.toString(); }
  void qualified(Full f) { f.equals(f); }
}`,
	})
	assertNoCalls(t, ents, "enums")
	assertNoCalls(t, ents, "parse") // valueOf(s) inside the enum
	assertCallsExactly(t, ents, "own",
		javaID+"method.a-Kind-java-Kind-size-b33946",
		javaID+"method.a-Kind-java-Kind-parse-c6e67c")
	// Point's bare Object proves no java.lang identity (#834), so its equals
	// and Record's implicit equals(java.lang.Object) stay two candidates.
	assertCallsExactly(t, ents, "records",
		javaID+"method.a-Point-java-Point-toString-b33946")
	assertNoCalls(t, ents, "overload")
	assertCallsExactly(t, ents, "qualified", javaID+"method.a-Full-java-Full-equals-b8f67c")
}

// TestRecordConstructors: a compact constructor is the canonical one; an
// implicit canonical constructor gives no link, and makes a same-arity
// constructor of other types give none either.
// spec: code-call-graph / Java constructor calls emit edges to the constructor entity
func TestRecordConstructors(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Point.java": "package a;\npublic record Point(int x, int y) {\n" +
			"  public Point { check(x); }\n  public Point(int x) { this(x, 0); }\n" +
			"  static void check(int v) {}\n}",
		"a/Size.java": "package a;\npublic record Size(int w) { public Size(String s) { this(1); } }",
		"a/Pair.java": "package a;\npublic record Pair(int a) { public Pair(int a) { this.a = a; } }",
		"a/Tags.java": "package a;\npublic record Tags(String... xs) { public Tags {} }",
		"a/Bare.java": "package a;\npublic record Bare(String... xs) {}",
		"a/Make.java": `package a;
public class Make {
  void two() { new Point(1, 2); }
  void one() { new Point(1); }
  void size() { new Size(1); }
  void pair() { new Pair(1); }
  void tags() { new Tags("a", "b"); }
  void bare() { new Bare("a", "b"); }
}`,
	})
	compact := javaID + "method.a-Point-java-Point-Point-1fff4c"
	assertCallsExactly(t, ents, "two", compact)
	assertCallsExactly(t, ents, "one", javaID+"method.a-Point-java-Point-Point-28dd4d")
	var compactCalls []string
	for _, e := range ents {
		if e.ID == compact {
			compactCalls = e.Calls
		}
	}
	if len(compactCalls) != 1 || compactCalls[0] != javaID+"method.a-Point-java-Point-check-279702" {
		t.Errorf("compact constructor calls %v, want only check", compactCalls)
	}
	assertNoCalls(t, ents, "size")
	assertCallsExactly(t, ents, "pair", javaID+"method.a-Pair-java-Pair-Pair-28dd4d")
	assertCallsExactly(t, ents, "tags", javaID+"method.a-Tags-java-Tags-Tags-d23837")
	assertNoCalls(t, ents, "bare")
}

// TestReceiversThroughConstantsAndComponents: an interface constant, own or
// inherited, and a record component type a receiver like a field, and win over
// a type import of the same name; an own field still wins over an inherited
// constant. An array or varargs one, and an enum constant, keep the name with no
// target: no edge, never the element type or the import.
// spec: code-call-graph / Java instance calls resolve through declared receiver types
func TestReceiversThroughConstantsAndComponents(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Helper.java": "package a;\npublic class Helper { public void help() {} public String name() { return \"\"; } }",
		"a/Other.java":  "package a;\npublic class Other { public void help() {} }",
		"a/Item.java":   "package a;\npublic class Item { public Item clone() { return this; } }",
		"a/Codes.java": "package a;\npublic interface Codes {\n  Helper JSON = new Helper();\n  Item[] ALL = {};\n  Item ONE = new Item();\n" +
			"  default void own() { JSON.help(); }\n}",
		"a/Sub.java": "package a;\npublic interface Sub extends Codes { default void sub() { JSON.help(); } }",
		"a/Use.java": "package a;\nimport com.alibaba.fastjson.JSON;\n" +
			"public class Use implements Codes {\n  void imported() { JSON.help(); }\n  void array() { ALL.clone(); }\n}",
		"a/Mine.java": "package a;\npublic class Mine implements Codes {\n  Other JSON;\n  void shadow() { JSON.help(); }\n}",
		"a/Holder.java": "package a;\npublic record Holder(Helper h, Item[] items, Item... ONE) implements Codes {\n" +
			"  void component() { h.help(); }\n  void items() { items.clone(); ONE.clone(); }\n}",
		"a/Batch.java": "package a;\nimport java.util.UUID;\n" +
			"public record Batch(UUID[] ids) {\n  public UUID[] ids() { return ids.clone(); }\n}",
		"a/Format.java": "package a;\nimport com.alibaba.fastjson.JSON;\n" +
			"public enum Format implements Codes { JSON, XML;\n  String key() { return JSON.name(); }\n}",
	})
	help := javaID + "method.a-Helper-java-Helper-help-b33946"
	assertCallsExactly(t, ents, "own", help)
	assertCallsExactly(t, ents, "sub", help)
	assertCallsExactly(t, ents, "imported", help)
	assertCallsExactly(t, ents, "shadow", javaID+"method.a-Other-java-Other-help-b33946")
	assertCallsExactly(t, ents, "component", help)
	assertNoCalls(t, ents, "array")
	assertNoCalls(t, ents, "items")
	assertNoCalls(t, ents, "ids")
	assertNoCalls(t, ents, "key")
}

// TestTypeNestedInRecordOrEnumBinds: a type declared in a record or enum body
// binds as a field, parameter or return type inside it (memberTypes reads the
// same bodies the entities come from).
// spec: code-reference-resolution / A Java signature or field type binds to the nearest scope or to nothing
func TestTypeNestedInRecordOrEnumBinds(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Ctx.java": "package a;\npublic class Ctx {}",
		"a/Op.java":  "package a;\npublic enum Op { A; static class Ctx {} Ctx ctx; }",
		"a/R.java":   "package a;\npublic record R(int n) { record Ctx() {} Ctx make(Ctx c) { return c; } }",
	})
	if got := entityNamedIn(t, ents, "ctx", "Op").References; len(got) != 1 || got[0] != javaID+"class.a-Op-java-Op-Ctx" {
		t.Errorf("Op.ctx references %v, want Op.Ctx", got)
	}
	mk := entityNamedIn(t, ents, "make", "R")
	want := javaID + "struct.a-R-java-R-Ctx"
	if len(mk.Returns) != 1 || mk.Returns[0] != want || len(mk.Parameters) != 1 || mk.Parameters[0] != want {
		t.Errorf("R.make returns %v, parameters %v; want %s", mk.Returns, mk.Parameters, want)
	}
}

// entityNamedIn returns the one entity named name whose container is named in.
func entityNamedIn(t *testing.T, ents []*ast.CodeEntity, name, in string) *ast.CodeEntity {
	t.Helper()
	names := map[string]string{}
	for _, e := range ents {
		names[e.ID] = e.Name
	}
	var found []*ast.CodeEntity
	for _, e := range ents {
		if e.Name == name && names[e.ContainedBy] == in {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one %s in %s, got %d", name, in, len(found))
	}
	return found[0]
}

// TestArrayReceiversGiveNoEdge: a call on an array runs the array's method, never
// its element type's: a field, constant, component, parameter (C-style and
// varargs) or local that is an array keeps its name with no target, so neither
// the element type nor a type import answers. A scalar of the same type links.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestArrayReceiversGiveNoEdge(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Item.java": "package a;\npublic class Item { public Item clone() { return this; } }",
		"a/Snapshot.java": `package a;
import java.util.UUID;
public record Snapshot(int n) {
  static final UUID[] EMPTY = {};
  UUID[] ids() { return EMPTY.clone(); }
  UUID[] safe(UUID[] input) { return input.clone(); }
  static Item shadow = null;
  void cstyle(Item shadow[]) { shadow.clone(); }
  void spread(Item... shadow) { shadow.clone(); }
  void local() { Item[] shadow = null; shadow.clone(); }
  void localC() { Item shadow[] = null; shadow.clone(); }
  void inTree(Item[] items) { items.clone(); }
  void scalar(UUID u, Item i) { u.toString(); i.clone(); }
  void loop(UUID[] all) { for (UUID u : all) { u.toString(); } }
  void caught() { try { Item e = null; e.clone(); } catch (Error e) { throw e; } }
  record Nested(Item[] parts) { void copy() { parts.clone(); } }
}`,
		"a/Kinds.java": "package a;\nimport java.util.UUID;\npublic enum Kinds { A;\n" +
			"  static UUID[] ALL = {};\n  void all() { ALL.clone(); }\n}",
		"a/Wild.java": "package a;\nimport java.util.*;\npublic class Wild { void wild(UUID[] xs) { xs.clone(); } }",
		"a/Old.java": "package a;\nimport java.util.UUID;\npublic class Old {\n" +
			"  UUID[] keys;\n  void old() { keys.clone(); }\n}",
	})
	for _, caller := range []string{"ids", "safe", "cstyle", "spread", "local", "localC", "inTree", "copy", "all", "old", "wild"} {
		assertNoCalls(t, ents, caller)
	}
	assertCallsExactly(t, ents, "scalar", "external:java.util.UUID.toString", javaID+"method.a-Item-java-Item-clone-b33946")
	assertCallsExactly(t, ents, "loop", "external:java.util.UUID.toString")
	// osh-core's SubmissionPublisherRetroflow.tryStart shape: a catch parameter
	// beside a local of the same name is two declarations, so neither links.
	assertNoCalls(t, ents, "caught")
}

// TestScopedBindingsShadowComponents: a lambda parameter, typed or not, and a
// pattern variable in an instanceof or a switch, of a record pattern too, shadow
// a component of the same name in their scope, so a call on the name gives no
// edge; a lambda that captures the component, and a plain use, still link.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestScopedBindingsShadowComponents(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/User.java":  "package a;\npublic class User { public String name() { return \"\"; } }",
		"a/Group.java": "package a;\npublic class Group { public String name() { return \"\"; } }",
		"a/Pair.java":  "package a;\npublic record Pair(Group a, Group b) {}",
		"a/Team.java": `package a;
import java.util.List;
public record Team(User owner) {
  void inferred(List<Group> groups) { groups.forEach(owner -> owner.name()); }
  void inferredTwo(java.util.Map<Group, Integer> groups) { groups.forEach((owner, n) -> owner.name()); }
  void typed(List<Group> groups) { groups.forEach((Group owner) -> owner.name()); }
  String pattern(Object value) { if (value instanceof Group owner) { return owner.name(); } return ""; }
  String record(Object value) { if (value instanceof Pair(Group owner, Group b)) { return owner.name(); } return ""; }
  String arrow(Object value) { return switch (value) { case Group owner -> owner.name(); default -> ""; }; }
  String colon(Object value) { switch (value) { case Group owner: return owner.name(); default: return ""; } }
  void captures(List<Group> groups) { groups.forEach(g -> owner.name()); }
  String plain() { return owner.name(); }
}`,
		"a/Holder.java": `package a;
import java.util.List;
public class Holder {
  User owner;
  void inferred(List<Group> groups) { groups.forEach(owner -> owner.name()); }
}`,
	})
	userName, forEach := javaID+"method.a-User-java-User-name-b33946", "external:java.util.List.forEach"
	assertCallsExactly(t, ents, "inferredTwo", "external:java.util.Map.forEach")
	for _, caller := range []string{"typed", "captures"} {
		want := []string{forEach}
		if caller == "captures" {
			want = append(want, userName)
		}
		assertCallsExactly(t, ents, caller, want...)
	}
	for _, e := range ents {
		if e.Name == "inferred" {
			if len(e.Calls) != 1 || e.Calls[0] != forEach {
				t.Errorf("%s calls = %v, want only %s", e.ID, e.Calls, forEach)
			}
		}
	}
	for _, caller := range []string{"pattern", "record", "arrow", "colon"} {
		assertNoCalls(t, ents, caller)
	}
	assertCallsExactly(t, ents, "plain", userName)
}

// TestNestedTypeKeepsEnclosingNames: a bare name a nested type does not declare
// binds to the enclosing type's variable, an enum constant or an interface
// constant, never to a type imported under that name; with no target there, the
// call gives no edge. A nearer field or parameter of the nested type wins.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestNestedTypeKeepsEnclosingNames(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Group.java": "package a;\npublic class Group { public String name() { return \"\"; } }",
		"a/Format.java": `package a;
import java.util.UUID;
public enum Format { UUID, XML;
  static class Writer { String key() { return UUID.name(); } }
  static class Shadow { Group UUID; String nearField() { return UUID.name(); } }
  static class Param { String nearParam(Group UUID) { return UUID.name(); } }
  interface Named { default String named() { return UUID.name(); } }
}`,
		"a/Identifiers.java": `package a;
import java.util.UUID;
public interface Identifiers {
  Group UUID = new Group();
  class Builder { String label() { return UUID.name(); } }
  enum Kind { JSON; String kind() { return UUID.name(); } }
}`,
		"a/Codec.java": `package a;
import com.alibaba.fastjson.JSON;
public interface Codec {
  enum Kind { JSON; String k() { return JSON.name(); } }
}`,
	})
	groupName := javaID + "method.a-Group-java-Group-name-b33946"
	for _, caller := range []string{"key", "label", "kind", "k", "named"} {
		assertNoCalls(t, ents, caller)
	}
	assertCallsExactly(t, ents, "nearField", groupName)
	assertCallsExactly(t, ents, "nearParam", groupName)
}

// TestBlockBindingsMakeAShadowedNameInert: any name a method body declares (a
// for-each variable, a catch parameter, single or multi-catch, a local, a
// pattern variable) that a component, field or enclosing name also has makes
// the name inert for the whole method, before and after the block too; a
// local of the field's own type follows sameTypeCollisionsLink. A local
// declared in an anonymous class body does not touch the enclosing method.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestBlockBindingsMakeAShadowedNameInert(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/Failure.java": `package a;
import java.io.IOException;
public record Failure(IOException error) {
  String single(Runnable action) {
    try { action.run(); } catch (RuntimeException error) { return error.getMessage(); }
    return "";
  }
  String multi(Runnable action) {
    try { action.run(); } catch (IllegalArgumentException | IllegalStateException error) { return error.getMessage(); }
    return "";
  }
  String plainError() { return error.getMessage(); }
}`,
		"a/Directory.java": `package a;
import java.util.List;
public record Directory(User owner) {
  static class User { String name() { return ""; } }
  static class Group { String name() { return ""; } boolean active() { return true; } }
  class View {
    String title(List<Group> owners) {
      owner.name();
      for (Group owner : owners) {
        if (owner.active()) return "managed";
      }
      return owner.name();
    }
    String outer() { return owner.name(); }
  }
  String direct() { return owner.name(); }
  String loop(List<Group> owners) { for (Group owner : owners) { owner.name(); } return ""; }
}`,
		"a/Batch.java": `package a;
import java.util.List;
import java.util.UUID;
public record Batch(UUID[] ids) {
  class Reader {
    UUID[] read(List<UUID> all) {
      for (UUID ids : all) { ids.toString(); }
      return ids.clone();
    }
  }
}`,
		"a/Info.java": "package a;\npublic class Info { public void get() {} }",
		"a/Pattern.java": "package a;\nimport com.alibaba.fastjson.JSON;\n" +
			"public class Pattern { String named(Object v) { if (v instanceof Info JSON) { JSON.get(); } return \"\"; } }",
		"a/Base.java": "package a;\nimport java.util.concurrent.locks.ReentrantLock;\n" +
			"public class Base { protected final ReentrantLock shared = new ReentrantLock(); }",
		"a/Locks.java": `package a;
import java.util.concurrent.locks.ReentrantLock;
public class Locks extends Base {
  final ReentrantLock lock = new ReentrantLock();
  Info info;
  void own() { final ReentrantLock lock = this.lock; lock.lock(); }
  void inherited() { ReentrantLock shared = this.shared; shared.unlock(); }
  void other() { if (info != null) { Info lock = info; lock.get(); } lock.lock(); }
  void anonymous() { info.get(); new Runnable() { public void run() { var info = 1; } }; }
  void anonLocal(Info x) { x.get(); new Runnable() { public void run() { String x = ""; } }; }
}`,
	})
	for _, caller := range []string{"single", "multi", "title", "read", "other", "loop"} {
		assertNoCalls(t, ents, caller)
	}
	assertCallsExactly(t, ents, "plainError", "external:java.io.IOException.getMessage")
	assertNoCalls(t, ents, "outer") // an enclosing name has no target
	assertCallsExactly(t, ents, "direct", javaID+"method.a-Directory-java-Directory-User-name-b33946")
	// A sole pattern variable supplies its own declared type, never the import.
	assertCallsExactly(t, ents, "named", javaID+"method.a-Info-java-Info-get-b33946")
	// The lock idiom: a local of the field's own type, own or inherited, links
	// through that type (sameTypeCollisionsLink); otherwise it is inert.
	lock, unlock := []string{}, []string{}
	if sameTypeCollisionsLink {
		lock = []string{"external:java.util.concurrent.locks.ReentrantLock.lock"}
		unlock = []string{"external:java.util.concurrent.locks.ReentrantLock.unlock"}
	}
	assertCallsExactly(t, ents, "own", lock...)
	assertCallsExactly(t, ents, "inherited", unlock...)
	assertCallsExactly(t, ents, "anonymous", javaID+"method.a-Info-java-Info-get-b33946")
	assertCallsExactly(t, ents, "anonLocal", javaID+"method.a-Info-java-Info-get-b33946")
}

// TestDisjointDeclarationsCollide: two declarations of one name in a method body,
// typed or not, make the name inert, so a pattern, lambda or catch variable
// never borrows a disjoint local's type; one typed declaration links, and a
// parameter takes precedence over a field throughout the method.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestDisjointDeclarationsCollide(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/User.java":  "package a;\npublic class User { public String name() { return \"\"; } public String displayName() { return \"\"; } }",
		"a/Group.java": "package a;\npublic class Group { public String name() { return \"\"; } }",
		"a/Pair.java":  "package a;\npublic record Pair(Group a, Group b) {}",
		"a/Report.java": `package a;
import java.io.IOException;
import java.util.List;
public record Report(User current, IOException failure) {
  String inspect(Object obj) {
    if (obj instanceof Group item) return item.name();
    User item = current;
    return item.displayName();
  }
  String lambda(List<Group> groups) {
    groups.forEach(item -> item.name());
    User item = current;
    return item.displayName();
  }
  String typedLambda(List<Group> groups) {
    groups.forEach((Group item) -> item.name());
    User item = current;
    return item.displayName();
  }
  String arrow(Object obj) {
    String s = switch (obj) { case Group item -> item.name(); default -> ""; };
    User item = current;
    return item.displayName();
  }
  String recordPattern(Object obj) {
    if (obj instanceof Pair(Group item, Group b)) return item.name();
    User item = current;
    return item.displayName();
  }
  String caught(Runnable action) {
    try { IOException error = failure; action.run(); return error.toString(); }
    catch (RuntimeException error) { return error.getMessage(); }
  }
  String multiCaught(Runnable action) {
    try { IOException error = failure; action.run(); return error.toString(); }
    catch (IllegalArgumentException | IllegalStateException error) { return error.getMessage(); }
  }
  String unique() { User only = current; return only.displayName(); }
  String soleCatch(java.io.Reader r) { try { r.read(); } catch (IOException ex) { return ex.getMessage(); } return ""; }
  String soleSwitch(Object o) { return switch (o) { case Group g -> g.name(); default -> ""; }; }
  String soleRecord(Object o) { if (o instanceof Pair(Group a1, Group b1)) { return a1.name(); } return ""; }
  void samePair(boolean b) { if (b) { User u = current; u.name(); } else { User u = current; u.displayName(); } }
  void samePairLambda(boolean b, List<User> us) {
    if (b) { User u = current; u.name(); } else { User u = current; u.displayName(); }
    us.forEach(u -> u.name());
  }
  void differingPair(boolean b) { if (b) { User u = current; u.name(); } else { Group u = null; u.name(); } }
}`,
		"a/Param.java": "package a;\npublic class Param { Group owner; String p(User owner) { owner.displayName(); return owner.name(); } }",
	})
	for _, caller := range []string{"inspect", "recordPattern", "caught", "multiCaught", "arrow"} {
		assertNoCalls(t, ents, caller)
	}
	for _, caller := range []string{"lambda", "typedLambda"} {
		assertCallsExactly(t, ents, caller, "external:java.util.List.forEach")
	}
	user := javaID + "method.a-User-java-User-"
	assertCallsExactly(t, ents, "unique", user+"displayName-b33946")
	// A sole catch, switch-pattern or record-pattern variable supplies its type.
	assertCallsExactly(t, ents, "soleCatch", "external:java.io.Reader.read", "external:java.io.IOException.getMessage")
	assertCallsExactly(t, ents, "soleSwitch", javaID+"method.a-Group-java-Group-name-b33946")
	assertCallsExactly(t, ents, "soleRecord", javaID+"method.a-Group-java-Group-name-b33946")
	// Two declarations of one known type link through it (sameTypeCollisionsLink);
	// an untyped lambda binding of the name, or a differing type, suppresses.
	if sameTypeCollisionsLink {
		assertCallsExactly(t, ents, "samePair", user+"name-b33946", user+"displayName-b33946")
	} else {
		assertNoCalls(t, ents, "samePair")
	}
	assertCallsExactly(t, ents, "samePairLambda", "external:java.util.List.forEach")
	assertNoCalls(t, ents, "differingPair")
	assertCallsExactly(t, ents, "p", user+"displayName-b33946", user+"name-b33946")
}

// TestLocalTypeDeclarationsAreTheirOwnScope: a local record's, enum's or
// interface's header and body bind nothing in the enclosing method, so a call
// there through a field of the same name still links, constructor arguments
// included.
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestLocalTypeDeclarationsAreTheirOwnScope(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"a/User.java": "package a;\npublic class User { public String name() { return \"\"; } }",
		"a/Service.java": `package a;
public class Service {
  User owner;
  String summary() {
    record Row(String owner) {}
    return new Row(owner.name()).owner();
  }
  String enumerated() {
    enum Kind { A; String f(User owner) { User local = owner; return ""; } String g() { String owner = ""; return owner; } }
    return owner.name();
  }
  String iface() {
    interface Fmt { String f(User owner); default String g() { String owner = ""; return owner; } }
    return owner.name();
  }
}`,
	})
	name := javaID + "method.a-User-java-User-name-b33946"
	assertCallsExactly(t, ents, "enumerated", name)
	assertCallsExactly(t, ents, "iface", name)
	for _, e := range ents {
		if e.Name == "summary" && !hasCall(e.Calls, name) {
			t.Errorf("summary calls = %v, want %s among them", e.Calls, name)
		}
	}
}
