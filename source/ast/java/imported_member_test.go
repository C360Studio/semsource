package java

import (
	"slices"
	"testing"
)

// importedMemberFixture compiles with javac 21 as written (#826), with
// ext.Framework (public class Framework { public interface Listener { void
// changed(); } public static class Model { public static class Result {} } })
// on the class path and outside the tree; javap confirms each
// expected target. app/Listener.java is the namesake the import must beat.
var importedMemberFixture = map[string]string{
	"lib/Events.java": `package lib;
public class Events {
    public interface Listener { void changed(); interface Sub { void sub(); } }
    public static class Base { public Base() {} public void hello() {} }
    public static class Gen<T> { public void g(T t) {} }
    public static class A { public static class B { public static class C { public void c() {} } } }
    public static class Event {}
    public static Object FIELD = new Object();
}
`,
	"lib/Shared.java": `package lib;
public class Shared extends Events {}
`,
	"lib/Response.java": `package lib;
public class Response { public static class Error { public void report() {} } }
`,
	"lib/Box.java": `package lib;
public class Box<T> { public class In { public void in() {} } }
`,
	"lib/JdkEvents.java": `package lib;
public abstract class JdkEvents extends java.util.AbstractMap<String, String> {}
`,
	"lib/Bus.java": `package lib;
public interface Bus { class Event {} void put(Event e); }
`,
	"app/Listener.java": `package app;
public interface Listener { void changed(); }
`,
	"app/Other.java": `package app;
public class Other { public void hello() {} }
`,
	"app/HasListener.java": `package app;
public class HasListener { public interface Listener { void changed(); } }
`,
	"app/Subscriber.java": `package app;
import lib.Events.Listener;
public interface Subscriber extends Listener { default void notifyChange() { changed(); } }
`,
	"app/Impl.java": `package app;
import lib.Events.Base;
import lib.Events.Listener;
class Impl extends Base implements Listener { public void changed() {} void run() { hello(); } }
`,
	"app/Stat.java": `package app;
import static lib.Events.Base;
class Stat extends Base { void run() { hello(); } }
`,
	"app/StatInh.java": `package app;
import static lib.Shared.Base;
class StatInh extends Base { void run() { hello(); } }
`,
	"app/Deep.java": `package app;
import lib.Events.A.B.C;
class Deep extends C { void run() { c(); } }
`,
	"app/GenUse.java": `package app;
import lib.Events.Gen;
class GenUse extends Gen<String> { void run() { g("x"); } }
`,
	"app/Uses.java": `package app;
import lib.Box.In;
import lib.Events.Base;
import lib.Events.Listener;
class Uses {
    Base field;
    In inner;
    void viaField() { field.hello(); }
    void viaLocal() { Base b = new Base(); b.hello(); }
    void viaParam(Listener x) { x.changed(); }
    void viaSub(Listener.Sub s) { s.sub(); }
    void viaGeneric() { inner.in(); }
}
`,
	"app/Failure.java": `package app;
import lib.Response.Error;
class Failure extends Error { void log() { report(); } }
`,
	"app/Plain.java": `package app;
class Plain extends Error { void log() { getMessage(); } }
`,
	"app/OwnMember.java": `package app;
import lib.Events.Listener;
class OwnMember {
    interface Listener { void changed(); }
    static class K implements Listener { public void changed() {} }
}
`,
	"app/InhMember.java": `package app;
import lib.Events.Listener;
class InhMember extends HasListener {
    static class K implements Listener { public void changed() {} }
    void go(Listener l) { l.changed(); }
}
`,
	"app/Screen.java": `package app;
import lib.Events.Listener;
class Screen extends ext.Framework {
    static class K implements Listener { public void changed() {} }
    void go(Listener l) { l.changed(); }
}
`,
	"app/Shadow.java": `package app;
import lib.Events.Base;
class Shadow {
    <Base extends Other> void tv(Base b) { b.hello(); }
    void local() {
        class Base { void hello() {} }
        Base b = new Base();
        b.hello();
    }
    void plain(Base b) { b.hello(); }
}
`,
	"app/OnDemand.java": `package app;
import lib.Events.*;
abstract class OnDemand implements Listener {}
`,
	"app/OnDemandOnly.java": `package app;
import lib.Events.*;
class OnDemandOnly extends Base {}
`,
	"app/SamePkg.java": `package app;
abstract class SamePkg implements Listener {}
`,
	"app/FieldImport.java": `package app;
import static lib.Events.FIELD;
class FieldImport { void x() { FIELD.hashCode(); } }
`,
	"app/UsesEntry.java": `package app;
import static lib.JdkEvents.Entry;
abstract class UsesEntry implements Entry<String, String> {}
`,
	"app/ExtEntry.java": `package app;
import java.util.Map.Entry;
abstract class ExtEntry implements Entry<String, String> {}
`,
	"app/Port.java": `package app;
import lib.Events;
public interface Port { void put(Events.Event e); }
`,
	"app/Port2.java": `package app;
import lib.Events.Event;
public interface Port2 extends Port { @Override void put(Event e); default void fwd(Event e) { put(e); } }
`,
	"app/Stream.java": `package app;
public interface Stream extends lib.Bus { @Override void put(lib.Bus.Event e); default void fw(lib.Bus.Event e) { put(e); } }
`,
	"mod-a/src/main/java/lib2/Outer.java": `package lib2;
public class Outer { public static class In { public void in() {} } }
`,
	"lib/Factory.java": `package lib;
public class Factory { public static class Builder { public static void create() {} } }
`,
	"app/Use.java": `package app;
import lib.Factory.Builder;
class Use {
    void normal() { Builder.create(); }
    void local() { class Builder { static void create() {} } Builder.create(); }
    <Builder extends Maker> void generic() { Builder.create(); }
}
class Maker { static void create() {} }
`,
	"lib/Input.java": `package lib;
public class Input {
    public static class Event {}
    public static class Base { public static class Result {} public static class Mid extends Base {} }
    public static class Model extends Base {}
    public static class GModel<T> extends Base {}
    public static class XModel extends Base.Mid implements java.io.Serializable {}
}
`,
	"lib/Output.java": `package lib;
public class Output {
    public static class Event {}
    public static class Base { public static class Result {} public static class Mid extends Base {} }
    public static class Model extends Base {}
    public static class GModel<T> extends Base {}
}
`,
	"app/RParent.java": `package app;
import lib.Input.GModel;
import lib.Input.Model;
import lib.Input.XModel;
public class RParent {
    public void send(Model.Result e) {}
    public void deep(Model.Mid.Result e) {}
    public void gen(GModel.Result e) {}
    public void ser(XModel.Result e) {}
}
`,
	"app/RChild.java": `package app;
import lib.Input.Base.Result;
import lib.Output.GModel;
import lib.Output.Model;
public class RChild extends RParent {
    public void send(Model.Result e) {}
    public void deep(Model.Mid.Result e) {}
    public void gen(GModel.Result e) {}
    void fwd(Result e) { send(e); }
    void fwdDeep(Result e) { deep(e); }
    void fwdGen(Result e) { gen(e); }
}
`,
	"app/RSame.java": `package app;
import lib.Input.Base.Result;
import lib.Input.GModel;
import lib.Input.Model;
import lib.Input.XModel;
public class RSame extends RParent {
    @Override public void send(Model.Result e) {}
    @Override public void deep(Model.Mid.Result e) {}
    @Override public void gen(GModel.Result e) {}
    @Override public void ser(XModel.Result e) {}
    void fwd(Result e) { send(e); }
    void fwdDeep(Result e) { deep(e); }
    void fwdGen(Result e) { gen(e); }
    void fwdSer(Result e) { ser(e); }
}
`,
	"app/Parent.java": `package app;
import lib.Input.Event;
public class Parent implements java.io.Serializable { public void send(Event e) {} }
`,
	"app/Child.java": `package app;
import lib.Output.Event;
public class Child extends Parent {
    public void send(Event e) {}
    void forward(lib.Input.Event e) { send(e); }
}
`,
	"app/Solo.java": `package app;
import lib.Input.Event;
class Solo implements java.io.Serializable { void send(Event e) {} void go(Event e) { send(e); } }
`,
	"lib/MA.java": `package lib;
public class MA { public static class Model { public static class Result {} } }
`,
	"lib/MB.java": `package lib;
public class MB { public static class Model { public static class Result {} } }
`,
	"app/PM.java": `package app;
import lib.MA.Model;
public class PM implements java.io.Serializable { public void take(Model.Result r) {} }
`,
	"app/CM.java": `package app;
import lib.MB.Model;
public class CM extends PM {
    public void take(Model.Result r) {}
    void fwd(lib.MA.Model.Result r) { take(r); }
}
`,
	"app/PE.java": `package app;
import lib.Response.Error;
public class PE implements java.io.Serializable { public void fail(Error e) {} }
`,
	"app/CE.java": `package app;
public class CE extends PE {
    public void fail(Error e) {}
    void fwd(lib.Response.Error e) { fail(e); }
}
`,
	"ta/Base.java": `package ta;
public class Base { public static class Result {} }
`,
	"ta/Model.java": `package ta;
public class Model extends Base {}
`,
	"tb/Base.java": `package tb;
public class Base { public static class Result {} }
`,
	"tb/Model.java": `package tb;
public class Model extends Base {}
`,
	"app/TParent.java": `package app;
import ta.Model;
public class TParent { public void send(Model.Result e) {} }
`,
	"app/TChild.java": `package app;
import tb.Model;
public class TChild extends TParent {
    public void send(Model.Result e) {}
    void fwd(ta.Base.Result e) { send(e); }
}
`,
	"app/TSame.java": `package app;
import ta.Model;
public class TSame extends TParent {
    @Override public void send(Model.Result e) {}
    void fwd(ta.Base.Result e) { send(e); }
}
`,
	"lib/Base.java": `package lib;
public class Base { public static class Result {} }
`,
	"lib/Model.java": `package lib;
public class Model extends Base {}
`,
	"sc/Port.java": `package sc;
import lib.Base;
public interface Port { default void send(Base.Result r) {} }
`,
	"sc/Shell.java": `package sc;
import lib.Base;
import lib.Model;
public class Shell extends ext.Framework implements Port {
    public void send(Model.Result r) {}
    void forward(Base.Result r) { send(r); }
}
`,
	"sc/Direct.java": `package sc;
import lib.Base;
import lib.Model;
public class Direct implements Port {
    @Override public void send(Model.Result r) {}
    void forward(Base.Result r) { send(r); }
}
`,
	"sc2/Model.java": `package sc2;
public class Model extends lib.Base {}
`,
	"sc2/Port.java": `package sc2;
import lib.Base;
public interface Port { default void send(Base.Result r) {} }
`,
	"sc2/Shell.java": `package sc2;
import lib.Base;
public class Shell extends ext.Framework implements Port {
    public void send(Model.Result r) {}
    void forward(Base.Result r) { send(r); }
}
`,
	"sc2/Direct.java": `package sc2;
import lib.Base;
public class Direct implements Port {
    @Override public void send(Model.Result r) {}
    void forward(Base.Result r) { send(r); }
}
`,
	"lib/Other.java": `package lib;
public class Other { public static class Result {} }
`,
	"tv/P.java": `package tv;
public class P<M extends lib.Base> { public void send(M.Result r) {} }
`,
	"tv/C.java": `package tv;
public class C<M extends lib.Other> extends P<lib.Base> {
    public void send(M.Result r) {}
    void fwd(lib.Base.Result r) { send(r); }
}
`,
	"em/EP.java": `package em;
import java.util.Map;
public class EP { public void put(Map.Entry<String, String> e) {} }
`,
	"em/EC.java": `package em;
public class EC extends EP {
    @Override public void put(java.util.Map.Entry<String, String> e) {}
    void fwd(java.util.Map.Entry<String, String> e) { put(e); }
}
`,
	"app/GParent.java": `package app;
import lib.Input.Event;
public class GParent<T> implements java.io.Serializable { public void send(T t, Event e) {} }
`,
	"app/GChild.java": `package app;
import lib.Output.Event;
public class GChild extends GParent<String> {
    public void send(String t, Event e) {}
    void forward(lib.Input.Event e) { send("x", e); }
}
`,
	"mod-a/src/main/java/lib3/Dup.java": `package lib3;
public class Dup { public static class In {} }
`,
	"mod-c/src/main/java/lib3/Dup.java": `package lib3;
public class Dup { public static class In {} }
`,
	"mod-b/src/main/java/app2/UseDup.java": `package app2;
import lib3.Dup.In;
class UseDup extends In {}
`,
	"mod-b/src/main/java/app2/UseRoot.java": `package app2;
import lib2.Outer.In;
class UseRoot extends In { void run() { in(); } }
`,
}

// TestImportedMemberTypeLinks: a bare name a single-type or static import binds
// to a nested type of an in-tree file links to that member, through the
// occurrence binding dotted names use (#826): parents, inherited calls,
// receivers, constructions, a deeper member, a generic outer, a name written
// through it, an inherited static import, a sibling source root, and an
// import named like a java.lang type.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestImportedMemberTypeLinks(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, importedMemberFixture), map[string][]string{
		"app/Subscriber.java:Subscriber":                    {"extends lib/Events.java:Events:Listener"},
		"app/Subscriber.java:Subscriber:notifyChange":       {"call lib/Events.java:Events:Listener:changed"},
		"app/Impl.java:Impl":                                {"extends lib/Events.java:Events:Base", "implements lib/Events.java:Events:Listener"},
		"app/Impl.java:Impl:run":                            {"call lib/Events.java:Events:Base:hello"},
		"app/Stat.java:Stat":                                {"extends lib/Events.java:Events:Base"},
		"app/Stat.java:Stat:run":                            {"call lib/Events.java:Events:Base:hello"},
		"app/StatInh.java:StatInh":                          {"extends lib/Events.java:Events:Base"},
		"app/Deep.java:Deep":                                {"extends lib/Events.java:Events:A:B:C"},
		"app/Deep.java:Deep:run":                            {"call lib/Events.java:Events:A:B:C:c"},
		"app/GenUse.java:GenUse":                            {"extends lib/Events.java:Events:Gen"},
		"app/GenUse.java:GenUse:run":                        {"call lib/Events.java:Events:Gen:g"},
		"app/Uses.java:Uses:viaField":                       {"call lib/Events.java:Events:Base:hello"},
		"app/Uses.java:Uses:viaLocal":                       {"call lib/Events.java:Events:Base:Base", "call lib/Events.java:Events:Base:hello"},
		"app/Uses.java:Uses:viaParam":                       {"call lib/Events.java:Events:Listener:changed"},
		"app/Uses.java:Uses:viaSub":                         {"call lib/Events.java:Events:Listener:Sub:sub"},
		"app/Uses.java:Uses:viaGeneric":                     {"call lib/Box.java:Box:In:in"},
		"app/Failure.java:Failure":                          {"extends lib/Response.java:Response:Error"},
		"app/Failure.java:Failure:log":                      {"call lib/Response.java:Response:Error:report"},
		"mod-b/src/main/java/app2/UseRoot.java:UseRoot":     {"extends mod-a/src/main/java/lib2/Outer.java:Outer:In"},
		"mod-b/src/main/java/app2/UseRoot.java:UseRoot:run": {"call mod-a/src/main/java/lib2/Outer.java:Outer:In:in"},
	})
}

// TestImportedMemberTypeNeedsProof: the import binds only where no nearer
// binding is possible. An enclosing type's own member type, or one it inherits
// (javap: app/OwnMember$Listener, app/HasListener$Listener), a member an
// unread ancestor supplies (javap: ext/Framework$Listener), a method's type
// variable and a local type all hide it; an on-demand import loses to the
// package's own type; a static import of a field names no type.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestImportedMemberTypeNeedsProof(t *testing.T) {
	got := parentAndCallEdges(t, importedMemberFixture)
	wantEdges(t, got, map[string][]string{
		"app/OwnMember.java:OwnMember:K":     {"implements app/OwnMember.java:OwnMember:Listener"},
		"app/InhMember.java:InhMember:K":     {"implements app/HasListener.java:HasListener:Listener"},
		"app/InhMember.java:InhMember:go":    {"call app/HasListener.java:HasListener:Listener:changed"},
		"app/Screen.java:Screen:K":           nil,
		"app/Screen.java:Screen:go":          nil,
		"app/Shadow.java:Shadow:tv":          nil,
		"app/Shadow.java:Shadow:local":       nil,
		"app/Shadow.java:Shadow:plain":       {"call lib/Events.java:Events:Base:hello"},
		"app/OnDemand.java:OnDemand":         {"implements app/Listener.java:Listener"},
		"app/OnDemandOnly.java:OnDemandOnly": nil,
		"app/SamePkg.java:SamePkg":           {"implements app/Listener.java:Listener"},
		"app/FieldImport.java:FieldImport:x": nil,
		"app/UsesEntry.java:UsesEntry":       nil,
		"app/Plain.java:Plain:log":           nil,
	})
}

// TestImportedMemberTypeMarkers: an in-tree outer whose member is inherited,
// unproved, from outside gives no edge and no marker; an import leaving the
// tree keeps its marker; an outer found under two source roots is ambiguous,
// so neither an edge nor a marker; plain java.lang.Error stays a builtin while an
// imported lib.Response.Error does not.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestImportedMemberTypeMarkers(t *testing.T) {
	ents := parseTree(t, importedMemberFixture)
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"UsesEntry", nil},
		{"ExtEntry", []string{"external:java.util.Map.Entry"}},
		{"UseDup", nil},
		{"Plain", []string{"builtin:Error"}},
		{"Screen", []string{"external:ext.Framework"}},
	} {
		e := entityNamed(t, ents, tc.name)
		if got := append(slices.Clone(e.Extends), e.Implements...); !slices.Equal(got, tc.want) {
			t.Errorf("%s parents = %v, want %v", tc.name, got, tc.want)
		}
	}
	failure := entityNamed(t, ents, "Failure")
	if slices.Contains(failure.Extends, "builtin:Error") {
		t.Errorf("Failure extends java.lang.Error, want lib.Response.Error: %v", failure.Extends)
	}
}

// TestImportedMemberParameterMatchesOverride: a bare parameter type imported as
// a nested type compares by its declaration, so it overrides the outer's own
// spelling (#828's member-import case), and so does a full name through a
// nested type (#828).
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestImportedMemberParameterMatchesOverride(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, importedMemberFixture), map[string][]string{
		"app/Port2.java:Port2:fwd":  {"call app/Port2.java:Port2:put"},
		"app/Stream.java:Stream:fw": {"call app/Stream.java:Stream:put"},
	})
}

// TestWithheldImportStaysUnknown: review round 1 on #832. A static call's
// receiver binds as any type written in the body, so a local class or a
// method's type variable named like the import hides it (javap:
// app/Use$1Builder, app/Maker). In override comparison, a parameter typed by
// an imported nested type, alone or as the first segment, whose binding the
// occurrence rule withheld (an unread java.io.Serializable above it) proves
// nothing, whatever its spelling, package or java.lang namesake, also beside
// a substituted type variable (GChild, compared by provenName). A later
// segment binds only by the strict member walk, inherited (Model.Result),
// deeper (Model.Mid.Result) or under a generic outer (GModel.Result), so the
// Input and Output overloads stay apart (RChild) and RSame's overrides link
// (review round 2); a segment found only past an unread ancestor proves
// nothing (RSame.fwdSer). The outer itself binds by the occurrence rule, so an
// unread superclass that could supply Model withholds Model.Result whether
// Model is imported or in the package (Shell, the judge's ruling on the third
// review); with no such superclass the override links (Direct). javap shows
// each forward calls the parent's overload, so neither gets the link. A
// proved override (Port2) and a same-type call (Solo) still link.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestWithheldImportStaysUnknown(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, importedMemberFixture), map[string][]string{
		"app/Use.java:Use:normal":        {"call lib/Factory.java:Factory:Builder:create"},
		"app/Use.java:Use:local":         nil,
		"app/Use.java:Use:generic":       nil,
		"app/Child.java:Child:forward":   nil,
		"app/CM.java:CM:fwd":             nil,
		"app/CE.java:CE:fwd":             nil,
		"app/GChild.java:GChild:forward": nil,
		"app/RChild.java:RChild:fwd":     nil,
		"app/RChild.java:RChild:fwdDeep": nil,
		"app/RChild.java:RChild:fwdGen":  nil,
		"app/RSame.java:RSame:fwd":       {"call app/RSame.java:RSame:send"},
		"app/RSame.java:RSame:fwdDeep":   {"call app/RSame.java:RSame:deep"},
		"app/RSame.java:RSame:fwdGen":    {"call app/RSame.java:RSame:gen"},
		// XModel's Result is inherited only past java.io.Serializable, which
		// the index cannot read: the strict walk proves nothing, so even this
		// real override gets no link (missing, never wrong).
		"app/RSame.java:RSame:fwdSer": nil,
		"app/TChild.java:TChild:fwd":  nil,
		"app/TSame.java:TSame:fwd":    {"call app/TSame.java:TSame:send"},
		// ext.Framework, outside the tree, supplies the Model javac binds
		// (javap: Shell.send takes ext/Framework$Model$Result; forward
		// calls Port.send), whether Model is imported or in the package.
		"sc/Shell.java:Shell:forward":    nil,
		"sc2/Shell.java:Shell:forward":   nil,
		"sc/Direct.java:Direct:forward":  {"call sc/Direct.java:Direct:send"},
		"sc2/Direct.java:Direct:forward": {"call sc2/Direct.java:Direct:send"},
		// M.Result through each class's own type variable proves nothing, so
		// equal spelling cannot match them (javap: fwd calls P.send).
		"tv/C.java:C:fwd": nil,
		// An outer imported from outside the tree proves its full name.
		"em/EC.java:EC:fwd":        {"call em/EC.java:EC:put"},
		"app/Solo.java:Solo:go":    {"call app/Solo.java:Solo:send"},
		"app/Port2.java:Port2:fwd": {"call app/Port2.java:Port2:put"},
	})
}
