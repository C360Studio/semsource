package java

import (
	"reflect"
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// parentAndCallEdges labels each entity's extends, implements and call edges by
// the definition whose own ID each one equals (labeledEdges).
func parentAndCallEdges(t *testing.T, files map[string]string) map[string][]string {
	t.Helper()
	return labeledEdges(t, files, func(e *ast.CodeEntity) map[string][]string {
		return map[string][]string{"extends": e.Extends, "implements": e.Implements, "call": e.Calls}
	})
}

// wantEdges compares the listed members' edge sets exactly; an absent or empty
// want means no edge to an entity.
func wantEdges(t *testing.T, got, want map[string][]string) {
	t.Helper()
	for member, edges := range want {
		have, ok := got[member]
		if !ok {
			t.Errorf("no member %s", member)
			continue
		}
		if len(edges) == 0 && len(have) == 0 {
			continue
		}
		sorted := slices.Sorted(slices.Values(edges))
		if !reflect.DeepEqual(have, sorted) {
			t.Errorf("%s = %v\n  want %v", member, have, sorted)
		}
	}
}

// TestParseFile_InterfaceParentsLink: an interface extends each interface it
// names, generic or plain, in its file, its package or through an import. The
// grammar gives the clause no field name, so a field lookup reads nothing.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestParseFile_InterfaceParentsLink(t *testing.T) {
	files := map[string]string{
		"a/A.java":     "package a;\nimport b.C;\npublic interface A extends B, Repo<String>, C, java.io.Serializable {}\n",
		"a/B.java":     "package a;\npublic interface B {}\n",
		"a/Repo.java":  "package a;\npublic interface Repo<T> {}\n",
		"a/Local.java": "package a;\ninterface Local extends Base {}\ninterface Base {}\n",
		"b/C.java":     "package b;\npublic interface C {}\n",
	}
	wantEdges(t, parentAndCallEdges(t, files), map[string][]string{
		"a/A.java:A":         {"extends a/B.java:B", "extends a/Repo.java:Repo", "extends b/C.java:C"},
		"a/Local.java:Local": {"extends a/Local.java:Base"},
	})
	a := entityNamed(t, parseTree(t, files), "A")
	if !slices.Contains(a.Extends, "external:java.io.Serializable") {
		t.Errorf("A extends %v, want it to keep external:java.io.Serializable", a.Extends)
	}
}

// TestParseFile_ParentNamesBindInScope: a parent named by its bare name is the
// member type an enclosing type declares or inherits, innermost first, else the
// file's, imported or same-package type (JLS 6.4.1, 8.5); a full name finds its
// file. Each layout has a same-package namesake the name must not reach.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestParseFile_ParentNamesBindInScope(t *testing.T) {
	files := map[string]string{
		"a/Node.java":  "package a;\npublic class Node {}\n",
		"a/Shape.java": "package a;\npublic interface Shape {}\n",
		"a/Kind.java":  "package a;\npublic class Kind {}\n",
		"a/Tree.java": `package a;
public class Tree {
    static class Node {}
    interface Shape {}
    static class Leaf extends Node implements Shape {}
    interface Sub extends Shape {}
}`,
		"a/Base.java": "package a;\npublic class Base { public static class Node {} public interface Shape {} }\n",
		"a/Kid.java":  "package a;\npublic class Kid extends Base { static class Leaf extends Node implements Shape {} }\n",
		"a/Other.java": `package a;
public class Other {
    static class Box { static class Node {} }
    static class Leaf extends Node {}
}`,
		"a/Self.java": "package a;\npublic class Self extends Node { static class Node {} }\n",
		"a/Both.java": `package a;
class P { static class Kind {} }
interface Q { class Kind {} }
class Both extends P implements Q { static class K extends Kind {} }`,
		"a/Dotted.java": "package a;\npublic class Dotted extends Base.Node {}\n",
		"a/Full.java":   "package a;\npublic class Full extends b.Far implements b.Api {}\n",
		"b/Far.java":    "package b;\npublic class Far {}\n",
		"b/Api.java":    "package b;\npublic interface Api {}\n",
	}
	wantEdges(t, parentAndCallEdges(t, files), map[string][]string{
		"a/Tree.java:Tree:Leaf":   {"extends a/Tree.java:Tree:Node", "implements a/Tree.java:Tree:Shape"},
		"a/Tree.java:Tree:Sub":    {"extends a/Tree.java:Tree:Shape"},
		"a/Kid.java:Kid":          {"extends a/Base.java:Base"},
		"a/Kid.java:Kid:Leaf":     {"extends a/Base.java:Base:Node", "implements a/Base.java:Base:Shape"},
		"a/Other.java:Other:Leaf": {"extends a/Node.java:Node"},
		// A type's own member type is not in scope in its own header.
		"a/Self.java:Self": {"extends a/Node.java:Node"},
		// Kind is inherited from P and from Q at one distance.
		"a/Both.java:Both:K": nil,
		// shortcut: Outer.Inner gives no edge, until #825.
		"a/Dotted.java:Dotted": nil,
		"a/Full.java:Full":     {"extends b/Far.java:Far", "implements b/Api.java:Api"},
	})
}

// TestCallsReachParentInterfaceMethods: a call finds a method declared by a
// parent of an interface, one and two levels up, through a parameter, a bare call
// in a class, and a bare call in a default method.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestCallsReachParentInterfaceMethods(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, map[string]string{"X.java": `
interface B { void m(); }
interface A extends B {}
interface Top { void up(); }
interface Mid extends Top {}
interface Low extends Mid {}
interface D extends A { default void dflt() { m(); } }
abstract class Impl implements A { void bare() { m(); } }
class C {
    void viaParam(A a) { a.m(); }
    void twoUp(Low l) { l.up(); }
}`}), map[string][]string{
		"X.java:C:viaParam": {"call X.java:B:m"},
		"X.java:C:twoUp":    {"call X.java:Top:up"},
		"X.java:Impl:bare":  {"call X.java:B:m"},
		"X.java:D:dflt":     {"call X.java:B:m"},
	})
}

// TestInheritedMethodOrderFollowsJava: a call links to the method its receiver
// has as a member (JLS 8.4.8): its nearest inherited superclass method, else the
// most specific interface declaration; unrelated declarations give no link.
// spec: code-call-graph / The nearest Java ancestor follows Java's inheritance rules
func TestInheritedMethodOrderFollowsJava(t *testing.T) {
	got := parentAndCallEdges(t, map[string]string{
		"X.java": `
class Base { public int id() { return 1; } }
class Mid extends Base {}
interface HasId { int id(); }
class Item extends Mid implements HasId {}
class Near extends Base implements HasId {}
interface D { Object m(); }
interface Y extends D { String m(); }
interface Xi extends Y {}
interface A2 extends Xi, D {}
interface Root { Object w(); }
interface Step extends Root {}
interface Over extends Step { String w(); }
interface A3 extends Over, Root {}
class PB { private void p() {} }
interface HasP { void p(); }
class PC extends PB implements HasP {}
interface SB { static void of(int i) {} private void hid() {} default void call() { hid(); } }
interface SA extends SB {}
class SC implements SA { void run() { of(1); hid(); } void own() { SB.of(1); } }
interface U1 { void u(); }
interface U2 { void u(); }
class UC implements U1, U2 {}
interface Identified { Object id(); }
interface StringKeyed { String id(); }
interface User extends StringKeyed {}
interface Account extends User, Identified {}
class Use {
    void far(Item i) { i.id(); }
    void near(Near n) { n.id(); }
    void specific(A2 a) { a.m(); }
    void specificFar(A3 a) { a.w(); }
    void privateSuper(PC c) { c.p(); }
    void unrelated(UC c) { c.u(); }
    String key(Account a) { return a.id(); }
}`,
		"lib/Base.java":       "package lib;\npublic class Base { void reset() {} }\n",
		"lib/Kid.java":        "package lib;\npublic class Kid extends Base {}\n",
		"lib/UseKid.java":     "package lib;\nclass UseKid { void go(Kid k) { k.reset(); } }\n",
		"app/Mid.java":        "package app;\nclass Mid extends lib.Base {}\n",
		"app/Resettable.java": "package app;\ninterface Resettable { default void reset() {} }\n",
		"app/Item.java":       "package app;\nclass Item extends Mid implements Resettable {}\n",
		"app/Use.java":        "package app;\nclass Use { void clear(Item x) { x.reset(); } }\n",
	})
	wantEdges(t, got, map[string][]string{
		"X.java:Use:far":          {"call X.java:Base:id"},
		"X.java:Use:near":         {"call X.java:Base:id"},
		"X.java:Use:specific":     {"call X.java:Y:m"},
		"X.java:Use:specificFar":  {"call X.java:Over:w"},
		"X.java:Use:privateSuper": {"call X.java:HasP:p"},
		"X.java:SB:call":          {"call X.java:SB:hid"},
		"X.java:SC:run":           nil,
		"X.java:SC:own":           {"call X.java:SB:of"},
		"X.java:Use:unrelated":    nil,
		// StringKeyed.id is two steps away and Identified.id one; neither
		// overrides the other.
		"X.java:Use:key": nil,
		// lib.Base.reset is package-private, so app.Mid does not inherit it.
		"app/Use.java:Use:clear":    {"call app/Resettable.java:Resettable:reset"},
		"lib/UseKid.java:UseKid:go": {"call lib/Base.java:Base:reset"},
	})
}

// TestGenericOverrideGivesNoCall: an override of a generic parent's method is
// written with other parameter types, so a call through it sees two methods of
// one arity and links neither, until #824; so does a true overload beside it.
// spec: code-call-graph / The nearest Java ancestor follows Java's inheritance rules
func TestGenericOverrideGivesNoCall(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, map[string]string{"X.java": `
class User {}
class Batch {}
interface Repo<T> { void save(T t); }
interface Users extends Repo<User> { void save(User u); }
interface Batches extends Repo<User> { void save(Batch b); }
class G {
    void override(Users r, User u) { r.save(u); }
    void overload(Batches r, User u) { r.save(u); }
}`}), map[string][]string{
		"X.java:G:override": nil,
		"X.java:G:overload": nil,
	})
}

// TestInheritanceComparesParameterTypes: an override is matched on the types its
// parameter names denote, each resolved in its own file. One simple name over two
// types is an overload, so the call links neither; an imported name beside its
// full name is one override, so the call links the nearest.
// spec: code-call-graph / The nearest Java ancestor follows Java's inheritance rules
func TestInheritanceComparesParameterTypes(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, map[string]string{
		"legacy/Event.java":     "package legacy;\npublic class Event {}\n",
		"current/Event.java":    "package current;\npublic class Event {}\n",
		"legacy/Base.java":      "package legacy;\npublic class Base { public void accept(Event e) {} }\n",
		"legacy/Sink.java":      "package legacy;\npublic interface Sink { void take(Event e); }\n",
		"current/Consumer.java": "package current;\npublic interface Consumer { default void accept(Event e) {} }\n",
		"current/Adapter.java": "package current;\npublic class Adapter extends legacy.Base implements Consumer {\n" +
			"    public void consume(Event e) { accept(e); }\n}\n",
		"current/Taker.java":    "package current;\npublic interface Taker extends legacy.Sink { default void take(Event e) {} }\n",
		"current/UseTaker.java": "package current;\nclass UseTaker { void go(Taker t, Event e) { t.take(e); } }\n",
		"api/Parent.java":       "package api;\nimport java.time.Instant;\npublic class Parent { void send(Instant when) {} void log(String s) {} }\n",
		"api/Child.java":        "package api;\npublic class Child extends Parent {\n    @Override void send(java.time.Instant when) {}\n    @Override void log(java.lang.String s) {}\n}\n",
		"api/Via.java":          "package api;\nclass Via {\n    void via(Child c, java.time.Instant time) { c.send(time); }\n    void note(Child c) { c.log(\"x\"); }\n}\n",
		"api/Notice.java":       "package api;\nimport java.time.Instant;\npublic interface Notice { void at(Instant when); }\n",
		"api/Alarm.java":        "package api;\npublic interface Alarm extends Notice { void at(java.time.Instant when); }\n",
		"api/Ring.java":         "package api;\nclass Ring { void ring(Alarm a, java.time.Instant t) { a.at(t); } }\n",
	}), map[string][]string{
		"current/Adapter.java:Adapter:consume": nil,
		"current/UseTaker.java:UseTaker:go":    nil,
		"api/Via.java:Via:via":                 {"call api/Child.java:Child:send"},
		"api/Via.java:Via:note":                {"call api/Child.java:Child:log"},
		"api/Ring.java:Ring:ring":              {"call api/Alarm.java:Alarm:at"},
	})
}

// TestCyclicInterfacesGiveNoCall: a cycle the compiler rejects, as a half-edited
// file under watch can hold, gives no call edge and no panic, and does not
// hand a call to another overload of the same arity.
// spec: code-call-graph / The nearest Java ancestor follows Java's inheritance rules
func TestCyclicInterfacesGiveNoCall(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, map[string]string{"X.java": `
interface A extends B { void m(); void n(int i); }
interface C { void n(long x); }
interface B extends A, C {}
class U { void go(B b) { b.m(); } void one(B b) { b.n(1); } }`}), map[string][]string{
		"X.java:U:go": nil,
		// The cycle hides A.n, but it still takes its arity from C.n.
		"X.java:U:one": nil,
	})
}

// TestAnnotatedParentsLink: a type-use annotation on a parent hides nothing, in
// an interface's extends clause, an implements clause or a superclass, and a
// call reaches the method the annotated parent declares.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestAnnotatedParentsLink(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, map[string]string{
		"model/Tag.java": "package model;\n" +
			"@java.lang.annotation.Target(java.lang.annotation.ElementType.TYPE_USE) public @interface Tag {}\n",
		"model/Readable.java": "package model;\npublic interface Readable { void read(); }\n",
		"model/Repo.java":     "package model;\npublic interface Repo<T> { void load(); }\n",
		"model/Base.java":     "package model;\npublic class Base { public void reset() {} }\n",
		"model/Source.java": "package model;\n" +
			"public interface Source extends @Tag Readable, @Tag Repo<String> { default void run() { read(); load(); } }\n",
		"model/Impl.java": "package model;\n" +
			"public class Impl extends @Tag Base implements @Tag Readable { public void read() {} void go() { reset(); } }\n",
	}), map[string][]string{
		"model/Source.java:Source":     {"extends model/Readable.java:Readable", "extends model/Repo.java:Repo"},
		"model/Source.java:Source:run": {"call model/Readable.java:Readable:read", "call model/Repo.java:Repo:load"},
		"model/Impl.java:Impl":         {"extends model/Base.java:Base", "implements model/Readable.java:Readable"},
		"model/Impl.java:Impl:go":      {"call model/Base.java:Base:reset"},
	})
}

// TestOverrideMatchingNeedsCertainBindings: the receiver's own declaration, and a
// nearer superclass's, hides an inherited one of its arity unless their
// parameter types certainly differ;
// two inherited declarations are one override only when their spellings bind to
// one type with certainty. Each layout compiles with javac (review round 2).
// spec: code-call-graph / The nearest Java ancestor follows Java's inheritance rules
func TestOverrideMatchingNeedsCertainBindings(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, map[string]string{
		"db/Base.java": "package db;\nimport java.sql.*;\npublic class Base { public void accept(Date d) {} }\n",
		"client/Consumer.java": "package client;\nimport java.util.*;\n" +
			"public interface Consumer { default void accept(Date d) {} }\n",
		"client/Adapter.java": "package client;\npublic class Adapter extends db.Base implements Consumer {\n" +
			"    public void consume(java.util.Date d) { accept(d); }\n}\n",
		"api/Notice.java": "package api;\nimport java.time.*;\npublic interface Notice { void at(Instant time); }\n",
		"api/Alarm.java": "package api;\nimport java.time.Instant;\n" +
			"public interface Alarm extends Notice { @Override void at(Instant time); }\n",
		"api/Ring.java":   "package api;\nclass Ring { void ring(Alarm a, java.time.Instant t) { a.at(t); } }\n",
		"api/Task.java":   "package api;\npublic interface Task { void submit(Runnable r); }\n",
		"api/Jobs.java":   "package api;\npublic interface Jobs extends Task { @Override void submit(java.lang.Runnable r); }\n",
		"api/Queue.java":  "package api;\nclass Queue { void put(Jobs j, Runnable r) { j.submit(r); } }\n",
		"api/Events.java": "package api;\npublic interface Events { class Event {} void send(Event e); }\n",
		"api/Events2.java": "package api;\n" +
			"public interface Events2 extends Events { @Override void send(Events.Event e); }\n",
		"api/Bus.java": "package api;\nclass Bus { void post(Events2 b, Events.Event e) { b.send(e); } }\n",
		"w/Abs.java":   "package w;\nimport org.w3c.dom.*;\npublic abstract class Abs { protected void add(Element e) {} }\n",
		"w/Swe.java": "package w;\nimport org.w3c.dom.*;\n" +
			"public abstract class Swe extends Abs { protected void add(Element e) {} }\n",
		"w/Leaf.java": "package w;\nclass Leaf extends Swe { void go(org.w3c.dom.Element e) { add(e); } }\n",
	}), map[string][]string{
		// The nearer superclass's declaration of the arity wins, as on main.
		"w/Leaf.java:Leaf:go":                 {"call w/Swe.java:Swe:add"},
		"client/Adapter.java:Adapter:consume": nil,
		"api/Ring.java:Ring:ring":             {"call api/Alarm.java:Alarm:at"},
		"api/Queue.java:Queue:put":            {"call api/Jobs.java:Jobs:submit"},
		"api/Bus.java:Bus:post":               {"call api/Events2.java:Events2:send"},
	})
}

// TestAnnotatedQualifiedParentsLink: a type-use annotation inside a qualified
// parent, `model.@Tag Readable`, gives the same IDs as the plain qualified name,
// in an interface's extends clause, a superclass and an implements clause.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestAnnotatedQualifiedParentsLink(t *testing.T) {
	files := map[string]string{
		"model/Tag.java": "package model;\n" +
			"@java.lang.annotation.Target(java.lang.annotation.ElementType.TYPE_USE) public @interface Tag {}\n",
		"model/Readable.java": "package model;\npublic interface Readable { void read(); }\n",
		"model/Base.java":     "package model;\npublic class Base { public void reset() {} }\n",
	}
	for _, tag := range []string{"@Tag ", ""} {
		files["service/Feed.java"] = "package service;\nimport model.Tag;\n" +
			"public interface Feed extends model." + tag + "Readable { default void run() { read(); } }\n"
		files["service/Impl.java"] = "package service;\nimport model.Tag;\n" +
			"public abstract class Impl extends model." + tag + "Base implements model." + tag + "Readable {\n" +
			"    public void run() { read(); reset(); }\n}\n"
		t.Run("tag="+tag, func(t *testing.T) {
			wantEdges(t, parentAndCallEdges(t, files), map[string][]string{
				"service/Feed.java:Feed":     {"extends model/Readable.java:Readable"},
				"service/Feed.java:Feed:run": {"call model/Readable.java:Readable:read"},
				"service/Impl.java:Impl":     {"extends model/Base.java:Base", "implements model/Readable.java:Readable"},
				"service/Impl.java:Impl:run": {"call model/Base.java:Base:reset", "call model/Readable.java:Readable:read"},
			})
		})
	}
}
