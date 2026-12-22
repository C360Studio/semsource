package java

import (
	"slices"
	"strings"
	"testing"
)

// builtinShadowFixture compiles with javac 21 (#834): ext.Framework, with its
// public nested Error declaring report(), q.Error, lib.Error and w.Error are a
// jar outside the tree; core main
// first, then core test against main, then other (a second module) against
// core main; ex/other against ex/core; api against lg and
// services/billing/core (a module three levels down); tri/b against tri/a and
// tri/c, each compiled alone. javap is the oracle for every call below.
var builtinShadowFixture = map[string]string{
	"api/src/main/java/bm/Hub3.java": `package bm;
class Hub3 extends app3.Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
`,
	"core/src/main/java/app/Box.java": `package app;
class Box<Error> extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
`,
	"core/src/main/java/app/Child.java": `package app;
public class Child extends model.Sink {
    public void put(Boolean value) {}
    public void go(model.Boolean value) { put(value); }
}
`,
	"core/src/main/java/app/Counter.java": `package app;
public class Counter { public void add(Integer i) {} }
`,
	"core/src/main/java/app/Failure2.java": `package app;
class Failure2 extends Error {}
`,
	"core/src/main/java/app/Keeper.java": `package app;
class Keeper extends obj.Holder { public void hold(Object o) {} void go(obj.Object o) { hold(o); } }
`,
	"core/src/main/java/app/Logger.java": `package app;
public class Logger extends model.Base {
    public void log(Error e) {} public void name(String s) {} public void keep(Record r) {}
    void go(model.Error e, model.String s, model.Record r) { log(e); name(s); keep(r); }
}
`,
	"core/src/main/java/app/Nest.java": `package app;
class Nest extends model.Base { static class Error {} public void log(Error e) {} void go(model.Error e) { log(e); } }
`,
	"core/src/main/java/app/QToggle.java": `package app;
public class QToggle { public void put(java.lang.Boolean value) {} }
`,
	"core/src/main/java/app/Screen.java": `package app;
class Screen extends ext.Framework {
    static class Kid extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
}
`,
	"core/src/main/java/app/SubCounter.java": `package app;
class SubCounter extends Counter { public void add(Integer i) {} void go(Integer i) { add(i); } }
`,
	"core/src/main/java/app/Toggle.java": `package app;
public class Toggle { public void put(Boolean value) {} }
`,
	"core/src/main/java/kid/Gen.java": `package kid;
class Gen<Error> {
    class In extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
}
`,
	"core/src/main/java/kid/Job.java": `package kid;
class Job {
    static class Error { void report() {} }
    void go(Error e) { e.report(); }
}
`,
	"core/src/main/java/kid/Logger.java": `package kid;
public class Logger { public void log(Error e) {} }
`,
	"core/src/main/java/kid/Plain.java": `package kid;
class Plain extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
`,
	"core/src/main/java/kid/Screen.java": `package kid;
class Screen extends ext.Framework {
    static class Kid extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
    static class Sub extends Error {}
}
`,
	"core/src/main/java/mb/Base.java": `package mb;
public class Base<T extends Error> { public static class Error {} public void log(T x) {} }
`,
	"core/src/main/java/mb/Child.java": `package mb;
public class Child extends Base { public void log(Base.Error x) {} void go(mb.Error x) { log(x); } }
`,
	"core/src/main/java/mb/Child2.java": `package mb;
public class Child2 extends Base { public void log(mb.Error x) {} void go(mb.Error x) { log(x); } }
`,
	"core/src/main/java/mb/EB.java": `package mb;
public class EB<U extends Error, T extends U> { public static class Error {} public void log(T x) {} }
`,
	"core/src/main/java/mb/EBChild.java": `package mb;
public class EBChild extends EB { public void log(EB.Error x) {} void go(mb.Error x) { log(x); } }
`,
	"core/src/main/java/mb/Error.java": `package mb;
public class Error {}
`,
	"core/src/main/java/mb/FB.java": `package mb;
public class FB<U extends Error> { public static class Error {} public <T extends U> void log(T x) {} }
`,
	"core/src/main/java/mb/FBChild.java": `package mb;
public class FBChild extends FB { public void log(FB.Error x) {} void go(mb.Error x) { log(x); } }
`,
	"core/src/main/java/mb/Fwd.java": `package mb;
public class Fwd { public <U, T extends U> void log(T x) {} }
`,
	"core/src/main/java/mb/FwdChild.java": `package mb;
public class FwdChild extends Fwd { public void log(java.lang.Object x) {} void go(java.lang.Object x) { log(x); } }
`,
	"core/src/main/java/mb/HChild.java": `package mb;
public class HChild extends Holder { public void log(Holder.Error x) {} void go(Holder.Error x) { log(x); } }
`,
	"core/src/main/java/mb/HChild2.java": `package mb;
public class HChild2 extends Holder { public void log(mb.Error x) {} void go(Holder.Error x) { log(x); } }
`,
	"core/src/main/java/mb/Holder.java": `package mb;
public class Holder { public static class Error {} public <T extends Error> void log(T x) {} }
`,
	"core/src/main/java/mo/Base.java": `package mo;
public class Base { public <T> void put(T x) {} }
`,
	"core/src/main/java/mo/Child.java": `package mo;
public class Child extends Base { public void put(mo.Object x) {} void go(java.lang.Object x) { put(x); } }
`,
	"core/src/main/java/mo/Child2.java": `package mo;
public class Child2 extends Base { public void put(java.lang.Object x) {} void go(java.lang.Object x) { put(x); } }
`,
	"core/src/main/java/mo/Forward.java": `package mo;
public class Forward<T> extends GBase<T> { public void put(mo.Object x) {} void go(T x) { put(x); } }
`,
	"core/src/main/java/mo/Forward2.java": `package mo;
public class Forward2<T> extends GBase<T> { public void put(T x) {} void go(T x) { put(x); } }
`,
	"core/src/main/java/mo/GBase.java": `package mo;
public class GBase<T> { public void put(T x) {} }
`,
	"core/src/main/java/mo/Object.java": `package mo;
public class Object {}
`,
	"core/src/main/java/mo/RawChild.java": `package mo;
public class RawChild extends GBase { public void put(mo.Object x) {} void go(java.lang.Object x) { put(x); } }
`,
	"core/src/main/java/mo/RawChild2.java": `package mo;
public class RawChild2 extends GBase { public void put(java.lang.Object x) {} void go(java.lang.Object x) { put(x); } }
`,
	"core/src/main/java/model/Base.java": `package model;
public class Base { public void log(Error e) {} public void name(String s) {} public void keep(Record r) {} }
`,
	"core/src/main/java/model/Boolean.java": `package model;
public interface Boolean { void flag(); }
`,
	"core/src/main/java/model/Error.java": `package model;
public class Error { public Error() {} public void report() {} }
`,
	"core/src/main/java/model/Failure.java": `package model;
class Failure extends Error {}
`,
	"core/src/main/java/model/Flags.java": `package model;
import java.lang.Boolean;
class Flags extends Sink { public void put(Boolean value) {} void go(model.Boolean v) { put(v); } }
`,
	"core/src/main/java/model/Flags2.java": `package model;
import java.lang.Boolean;
class Flags2 extends app.Toggle { public void put(Boolean value) {} void go(Boolean v) { put(v); } }
`,
	"core/src/main/java/model/Flags3.java": `package model;
import java.lang.Boolean;
class Flags3 extends app.QToggle { public void put(Boolean value) {} void go(Boolean v) { put(v); } }
`,
	"core/src/main/java/model/Record.java": `package model;
public class Record {}
`,
	"core/src/main/java/model/Sink.java": `package model;
public class Sink { public void put(Boolean value) {} }
`,
	"core/src/main/java/model/String.java": `package model;
public class String {}
`,
	"core/src/main/java/model/SubBase.java": `package model;
public class SubBase extends Base {
    public void log(Error e) {} public void name(String s) {} public void keep(Record r) {}
    void go(Error e, String s, Record r) { log(e); name(s); keep(r); }
}
`,
	"core/src/main/java/model/Use.java": `package model;
class Use { void go(Boolean b, Error e) { b.flag(); e.report(); new Error(); } }
`,
	"core/src/main/java/obj/Holder.java": `package obj;
public class Holder { public void hold(Object o) {} }
`,
	"core/src/main/java/obj/Object.java": `package obj;
public class Object {}
`,
	"core/src/main/java/p/Repo.java": `package p;
public class Repo<T> { public void save(T t) {} }
`,
	"core/src/main/java/p/Sender.java": `package p;
public class Sender { public void log(java.lang.Error e) {} }
`,
	"core/src/main/java/q/QChild.java": `package q;
public class QChild extends p.Sender { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
`,
	"core/src/main/java/q/Store.java": `package q;
class Store extends p.Repo<java.lang.Error> { public void save(Error e) {} void go(java.lang.Error e) { save(e); } }
`,
	"core/src/main/java/scr/Error.java": `package scr;
public class Error { public void report() {} }
`,
	"core/src/main/java/scr/Local.java": `package scr;
class Local {
    void go() {
        class Error { void report() {} }
        Error e = new Error();
        e.report();
    }
}
`,
	"core/src/main/java/scr/Plain.java": `package scr;
class Plain {
    void go(Error e) { e.report(); }
    void ping() {}
    void self() { ping(); }
}
`,
	"core/src/main/java/scr/Screen.java": `package scr;
class Screen extends ext.Framework {
    void go(Error e) { e.report(); }
    void ping() {}
    void self() { ping(); }
}
`,
	"core/src/main/java/w/Kid.java": `package w;
import lib.*;
public class Kid extends Logger { public void log(Error e) {} void go(lib.Error e) { log(e); } }
`,
	"core/src/main/java/w/Kid2.java": `package w;
import lib.*;
public class Kid2 extends Logger2 { public void log(Error e) {} void go(Error e) { log(e); } }
`,
	"core/src/main/java/w/Logger.java": `package w;
public class Logger { public void log(lib.Error e) {} }
`,
	"core/src/main/java/w/Logger2.java": `package w;
import lib.*;
public class Logger2 { public void log(Error e) {} }
`,
	"core/src/test/java/app/Integer.java": `package app;
class Integer {}
`,
	"core/src/test/java/model/BaseTest.java": `package model;
class BaseTest extends Base { public void log(Error e) {} void go(Error e) { log(e); } }
`,
	"ex/core/src/main/java/m/Exception.java": `package m;
public class Exception extends java.lang.Exception {
    public static class Error { public void report() {} }
}
`,
	"ex/other/src/main/java/m/Error.java": `package m;
public class Error { public void report() {} }
`,
	"ex/other/src/main/java/m/PlainException.java": `package m;
public class PlainException extends java.lang.Exception {
    void go(Error e) { e.report(); }
    void ping() {}
    void self() { ping(); }
}
`,
	"ex/other/src/main/java/m/ServiceException.java": `package m;
public class ServiceException extends Exception {
    void go(Error e) { e.report(); }
    void ping() {}
    void self() { ping(); }
}
`,
	"lg/src/main/java/app3/Logger.java": `package app3;
public class Logger { public void log(Error e) {} }
`,
	"other/src/main/java/model/Hub.java": `package model;
class Hub extends Base { public void log(Error e) {} void go(Error e) { log(e); } }
`,
	"other/src/main/java/model/Hub2.java": `package model;
class Hub2 extends app.Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }
`,
	"services/billing/core/src/main/java/bm/Error.java": `package bm;
public class Error { public void report() {} }
`,
	"tri/a/src/main/java/p/Base.java": `package p;
public class Base { public void log(Error x) {} }
`,
	"tri/b/src/main/java/p/Child.java": `package p;
public class Child extends p.Base { public void log(Error x) {} void go(java.lang.Error x) { log(x); } }
`,
	"tri/c/src/main/java/p/Error.java": `package p;
public class Error {}
`,
}

// TestParseFile_BuiltinNameBindsLikeAnyName: a simple name spelled like a
// java.lang type, written with no import, binds as any simple name does, so
// its package's type (in its own source root or one the set compiles against)
// wins over java.lang in parameters, receivers, constructions and parents. It
// is java.lang only where nothing nearer can bind it; a nested type, a type
// variable, an unread ancestor or another module's same package leaves it
// unproved, which gives no link. An explicit java.lang import still wins.
// spec: code-reference-resolution / A Java signature or field type binds to the nearest scope or to nothing
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestParseFile_BuiltinNameBindsLikeAnyName(t *testing.T) {
	const (
		model = "core/src/main/java/model/"
		app   = "core/src/main/java/app/"
	)
	got := parentAndCallEdges(t, builtinShadowFixture)
	wantEdges(t, got, map[string][]string{
		// The issue: put(model.Boolean) reaches the inherited Sink.put.
		app + "Child.java:Child:go": {},
		// Error, String, Record in model and Object in obj, each against its
		// java.lang namesake in a subclass from another package.
		app + "Logger.java:Logger:go": {},
		app + "Keeper.java:Keeper:go": {},
		// An explicit java.lang import over a qualified java.lang parameter
		// overrides it (Flags3); over a bare Boolean the parent's type is
		// unproved, so the two stay candidates (Flags2).
		model + "Flags3.java:Flags3:go": {"call " + model + "Flags3.java:Flags3:put"},
		model + "Flags2.java:Flags2:go": {},
		// Same-package overrides of a package type keep their link.
		model + "SubBase.java:SubBase:go": {"call " + model + "SubBase.java:SubBase:keep",
			"call " + model + "SubBase.java:SubBase:log", "call " + model + "SubBase.java:SubBase:name"},
		// Receivers and constructions of the package's type.
		model + "Use.java:Use:go": {"call " + model + "Boolean.java:Boolean:flag",
			"call " + model + "Error.java:Error:Error", "call " + model + "Error.java:Error:report"},
		// Parents: the package's Error, else java.lang's (a marker, no entity).
		model + "Failure.java:Failure": {"extends " + model + "Error.java:Error"},
		app + "Failure2.java:Failure2": {},
		// An explicit java.lang import wins over the package's type.
		model + "Flags.java:Flags:go": {},
		// A nested type, an unread ancestor that may supply the name, and a
		// type variable each leave the name unproved: no link.
		app + "Nest.java:Nest:go":         {},
		app + "Screen.java:Screen:Kid:go": {},
		app + "Box.java:Box:go":           {},
		// The judge's receiver: an unread ancestor that may supply Error hides
		// the same-directory scr.Error (javac: Framework$Error.report); without
		// it the call links; a same-type call survives both.
		"core/src/main/java/scr/Screen.java:Screen:go":   {},
		"core/src/main/java/scr/Screen.java:Screen:self": {"call core/src/main/java/scr/Screen.java:Screen:ping"},
		"core/src/main/java/scr/Plain.java:Plain:go":     {"call core/src/main/java/scr/Error.java:Error:report"},
		"core/src/main/java/scr/Plain.java:Plain:self":   {"call core/src/main/java/scr/Plain.java:Plain:ping"},
		// The judge's split package: a bare Exception ancestor that does not
		// resolve stays unread for a builtin spelling, so m.Error is not proved
		// (javac: m/Exception$Error.report); the java.lang.Exception control
		// links; a same-type call survives both.
		"ex/other/src/main/java/m/ServiceException.java:ServiceException:go":   {},
		"ex/other/src/main/java/m/ServiceException.java:ServiceException:self": {"call ex/other/src/main/java/m/ServiceException.java:ServiceException:ping"},
		"ex/other/src/main/java/m/PlainException.java:PlainException:go":       {"call ex/other/src/main/java/m/Error.java:Error:report"},
		"ex/other/src/main/java/m/PlainException.java:PlainException:self":     {"call ex/other/src/main/java/m/PlainException.java:PlainException:ping"},
		// A bare Error in q is the class path's q.Error: against a qualified
		// java.lang.Error, ordinary (QChild) or adapted from Repo<T> (Store),
		// it proves nothing, so neither child method is linked (javac calls
		// Sender.log and Repo.save).
		"core/src/main/java/q/QChild.java:QChild:go": {},
		"core/src/main/java/q/Store.java:Store:go":   {},
		// kid: Logger's lone log(Error) against a Kid under an unread ancestor
		// and an inner class of Gen<Error> (javac: Logger.log both times), and
		// the Plain control that overrides it; a local class Error in a method
		// shadows scr.Error (javac: Local$1Error).
		"core/src/main/java/kid/Screen.java:Screen:Kid:go": {},
		"core/src/main/java/kid/Gen.java:Gen:In:go":        {},
		"core/src/main/java/kid/Plain.java:Plain:go":       {"call core/src/main/java/kid/Plain.java:Plain:log"},
		// A nested Error binds as the receiver's type (javac: Job$Error.report).
		"core/src/main/java/kid/Job.java:Job:go":        {"call core/src/main/java/kid/Job.java:Job:Error:report"},
		"core/src/main/java/kid/Screen.java:Screen:Sub": {},
		"core/src/main/java/scr/Local.java:Local:go":    {},
		// Review round 1, family 1: two misses bind alike only in one source
		// root. Kid's bare Error is w.Error (it shadows lib.*), so neither the
		// wildcard nor the package proves lib.Error; Kid2 and Logger2 both
		// import lib.* in one root and override. tri: Base (a) and Child (b)
		// miss Error in different modules; only b sees c's p.Error.
		"core/src/main/java/w/Kid.java:Kid:go":      {},
		"core/src/main/java/w/Kid2.java:Kid2:go":    {"call core/src/main/java/w/Kid2.java:Kid2:log"},
		"tri/b/src/main/java/p/Child.java:Child:go": {},
		// Family 2: a type variable's bound compares where it was written. An
		// implicit bound is java.lang.Object, never the package's mo.Object
		// (generic method, raw generic class, Forward<T>), each beside an
		// override that links. Base<T extends Error>'s bound is mb.Error, read
		// in its header, not the nested Base.Error; a method's bound is read in
		// its class, so Holder's <T extends Error> is Holder.Error. A bound
		// that is a variable proves nothing (FwdChild: javac overrides, no
		// link here).
		"core/src/main/java/mo/Child.java:Child:go":         {},
		"core/src/main/java/mo/Child2.java:Child2:go":       {"call core/src/main/java/mo/Child2.java:Child2:put"},
		"core/src/main/java/mo/RawChild.java:RawChild:go":   {},
		"core/src/main/java/mo/RawChild2.java:RawChild2:go": {"call core/src/main/java/mo/RawChild2.java:RawChild2:put"},
		"core/src/main/java/mo/Forward.java:Forward:go":     {},
		"core/src/main/java/mo/Forward2.java:Forward2:go":   {"call core/src/main/java/mo/Forward2.java:Forward2:put"},
		"core/src/main/java/mb/Child.java:Child:go":         {},
		"core/src/main/java/mb/Child2.java:Child2:go":       {"call core/src/main/java/mb/Child2.java:Child2:log"},
		"core/src/main/java/mb/HChild.java:HChild:go":       {"call core/src/main/java/mb/HChild.java:HChild:log"},
		"core/src/main/java/mb/HChild2.java:HChild2:go":     {},
		"core/src/main/java/mb/FwdChild.java:FwdChild:go":   {},
		// A bound forwarded through another variable, in a method (FB) or a
		// class header (EB), is not re-read in the class body, where the nested
		// Error would bind (javac: the inherited log(mb.Error) both times).
		"core/src/main/java/mb/FBChild.java:FBChild:go": {},
		"core/src/main/java/mb/EBChild.java:EBChild:go": {},
		// Hub2 with bm.Error in a module three levels down: no wrong link.
		"api/src/main/java/bm/Hub3.java:Hub3:go": {},
		// main sees no test class: Counter and SubCounter spell Integer alike in
		// one package, an equivalent lookup, so the override links.
		app + "SubCounter.java:SubCounter:go": {"call " + app + "SubCounter.java:SubCounter:add"},
		// test sees main's model.Error.
		"core/src/test/java/model/BaseTest.java:BaseTest:go": {"call core/src/test/java/model/BaseTest.java:BaseTest:log"},
		// Another module's same package may be on the class path: its Error is
		// unproved, so no wrong link (Hub2: javac calls Logger.log). Hub's
		// Base is not visible from other, so Hub.log is its only candidate.
		"other/src/main/java/model/Hub.java:Hub:go":   {"call other/src/main/java/model/Hub.java:Hub:log"},
		"other/src/main/java/model/Hub2.java:Hub2:go": {},
	})
	ents := parseTree(t, builtinShadowFixture)
	for name, want := range map[string][]string{"Failure2": {"builtin:Error"}, "Failure": nil, "Sub": nil} {
		e := entityNamed(t, ents, name)
		var markers []string
		for _, id := range e.Extends {
			if strings.HasPrefix(id, "builtin:") || strings.HasPrefix(id, "external:") {
				markers = append(markers, id)
			}
		}
		if !slices.Equal(markers, want) {
			t.Errorf("%s parent markers = %v, want %v", name, markers, want)
		}
	}
}
