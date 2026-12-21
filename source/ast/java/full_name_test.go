package java

import (
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// fullNameFixture compiles with javac 21 as written (#828), with ext.Framework
// (public class Framework { public static class Model {} }) on the class path
// and outside the tree; javap confirms each expected target. Map.java is in the
// default package, beside app.W's java.util.Map.Entry.
var fullNameFixture = map[string]string{
	"Map.java": `public class Map { public static class Entry { public Object getKey() { return null; } } }
`,
	"app/C3.java": `package app;
public class C3 implements lib.P3 {
    public void take(lib.Derived2.In i) {}
    void go(lib.Base2.In i) { take(i); i.hi(); }
}
`,
	"app/C6.java": `package app;
import lib.Events;
public class C6 implements lib.PE {
    public void take(lib.Events.Ev e) {}
    void go(Events.Ev e) { take(e); }
}
`,
	"app/C7.java": `package app;
import lib.Events.Ev;
public class C7 implements lib.PE {
    public void take(Ev e) {}
    void go(lib.Events.Ev e) { take(e); }
}
`,
	"app/C7F.java": `package app;
import lib.Events.Ev;
public interface C7F { void take(lib.Events.Ev e); }
`,
	"app/C7G.java": `package app;
import lib.Events.Ev;
public class C7G implements C7F {
    public void take(Ev e) {}
    void go(Ev e) { take(e); }
}
`,
	"app/CAB.java": `package app;
public class CAB extends lib.PAB {
    public void put(lib.B.Event e) {}
    void go(lib.A.Event e) { put(e); }
}
`,
	"app/CAB2.java": `package app;
import lib.B;
public class CAB2 extends lib.PAB {
    public void put(B.Event e) {}
    void go(lib.A.Event e) { put(e); }
}
`,
	"app/CB.java": `package app;
import lib.Box;
public class CB implements lib.PB {
    public void take(lib.Box<String>.In i) {}
    void go(Box<String>.In i) { take(i); }
}
`,
	"app/CJ.java": `package app;
public class CJ {
    void go(lib.JdkEvents.SimpleEntry<String, String> e) { e.getKey(); }
}
`,
	"app/CJP.java": `package app;
public class CJP extends lib.JdkEvents.SimpleEntry<String, String> {
    CJP() { super("k", "v"); }
}
`,
	"app/CU.java": `package app;
public abstract class CU extends ext.Framework implements lib.Bus {
    public void put(lib.Bus.Event e) {}
    void go(lib.Bus.Event e) { put(e); e.hello(); }
}
`,
	"app/CX.java": `package app;
public class CX extends ext.Framework.Model {}
`,
	"app/Sub.java": `package app;
public class Sub extends lib.Bus.Event {
    Object lib;
    void recv(lib.Events.Ev e) { e.hello(); }
    void make() { new lib.Events.Ev().hello(); }
    <Bus> void shadow(Bus b, lib.Bus.Event e) { e.hello(); }
}
`,
	"app/W.java": `package app;
import java.util.*;
public class W { void go(Map.Entry<String, String> e) { e.getKey(); } }
`,
	"lib/A.java": `package lib;
public class A { public static class Event {} }
`,
	"lib/B.java": `package lib;
public class B { public static class Event {} }
`,
	"lib/Base2.java": `package lib;
public class Base2 { public static class In { public void hi() {} } }
`,
	"lib/Box.java": `package lib;
public class Box<T> { public class In {} }
`,
	"lib/Bus.java": `package lib;
public interface Bus { class Event { public void hello() {} } void put(Event event); }
`,
	"lib/Derived2.java": `package lib;
public class Derived2 extends Base2 {}
`,
	"lib/Events.java": `package lib;
public class Events { public static class Ev { public Ev() {} public void hello() {} } }
`,
	"lib/FBus.java": `package lib;
public interface FBus { class Ev {} void put(lib.FBus.Ev e); }
`,
	"lib/FSink.java": `package lib;
public class FSink implements FBus {
    public void put(Ev e) {}
    void go(lib.FBus.Ev e) { put(e); }
}
`,
	"lib/JdkEvents.java": `package lib;
public abstract class JdkEvents extends java.util.AbstractMap<String, String> {}
`,
	"lib/P3.java": `package lib;
public interface P3 { void take(Base2.In i); }
`,
	"lib/PAB.java": `package lib;
public class PAB { public void put(lib.A.Event e) {} }
`,
	"lib/PB.java": `package lib;
public interface PB { void take(Box<String>.In i); }
`,
	"lib/PE.java": `package lib;
public interface PE { void take(Events.Ev e); }
`,
	"lib/Sink.java": `package lib;
public class Sink implements Bus {
    public void put(lib.Bus.Event e) {}
    void forward(Event e) { put(e); }
}
`,
	"lib/Stream.java": `package lib;
public interface Stream extends Bus {
    @Override void put(lib.Bus.Event event);
    default void forward(lib.Bus.Event e) { put(e); }
}
`,
}

// TestFullNestedNameLinks: a nested type written by its full name (lib.Bus.Event)
// binds to the in-tree type its package's outer declares, so it proves the same
// type as the short spelling (#828). javap: each override call takes the
// parent's descriptor (put:(Llib/Bus$Event;)V and so on), and Sub's parent,
// construction and receiver calls are lib/Bus$Event and lib/Events$Ev. Every
// listed link is missing at 6f04c0b.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestFullNestedNameLinks(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, fullNameFixture), map[string][]string{
		// The issue: full name in the child, short in the parent.
		"lib/Stream.java:Stream:forward": {"call lib/Stream.java:Stream:put"},
		"lib/Sink.java:Sink:forward":     {"call lib/Sink.java:Sink:put"},
		// Full name in the parent, short in the child.
		"lib/FSink.java:FSink:go": {"call lib/FSink.java:FSink:put"},
		// Through a member type inherited by the outer (Derived2.In is Base2.In).
		"app/C3.java:C3:go": {"call app/C3.java:C3:take", "call lib/Base2.java:Base2:In:hi"},
		// A generic outer, against an imported outer's spelling.
		"app/CB.java:CB:go": {"call app/CB.java:CB:take"},
		// An imported outer (Events.Ev) against the full name.
		"app/C6.java:C6:go": {"call app/C6.java:C6:take"},
		// A member import (Ev) against the full name.
		"app/C7G.java:C7G:go": {"call app/C7G.java:C7G:take"},
		// A parent, a construction and a receiver; a field named lib and a
		// method type variable named Bus do not shadow a package in a type name.
		"app/Sub.java:Sub":        {"extends lib/Bus.java:Bus:Event"},
		"app/Sub.java:Sub:make":   {"call lib/Events.java:Events:Ev:Ev"},
		"app/Sub.java:Sub:recv":   {"call lib/Events.java:Events:Ev:hello"},
		"app/Sub.java:Sub:shadow": {"call lib/Bus.java:Bus:Event:hello"},
	})
}

// TestFullNestedNameGuards: no wrong edge. Same-named nested types of two
// outers stay distinct, so CAB's put(lib.B.Event) or put(B.Event) is an
// overload of PAB.put(lib.A.Event) (javap: put:(Llib/A$Event;)V) and the
// same-arity call gets no link. Beside an unread ancestor (ext.Framework) the
// first segment could be its member type, so the name is withheld: no link
// (javap would give CU.put; missed, not wrong). A member the in-tree outer only
// inherits from the JDK (JdkEvents.SimpleEntry) gives no edge, and as a parent
// (CJP) no marker. A
// capitalized first segment is never read as a package, so java.util's
// Map.Entry (javap: java/util/Map$Entry) never reaches the default package's
// Map.Entry. A full name leaving the tree keeps its marker.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestFullNestedNameGuards(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, fullNameFixture), map[string][]string{
		"app/CAB.java:CAB:go":   nil,
		"app/CAB2.java:CAB2:go": nil,
		"app/CU.java:CU:go":     nil,
		"app/CJ.java:CJ:go":     nil,
		"app/W.java:W:go":       nil,
	})
	ents := parseTree(t, fullNameFixture)
	// javap: CJP extends java.util.AbstractMap$SimpleEntry, which the in-tree
	// outer only inherits: no edge, and no marker naming lib.JdkEvents.
	for _, e := range ents {
		if e.Name == "CJP" && e.Type == ast.TypeClass && len(e.Extends) != 0 {
			t.Errorf("CJP extends %v, want nothing (an unproved in-tree member gives no marker)", e.Extends)
		}
	}
	if got := entityNamed(t, ents, "CX").Extends; !slices.Equal(got, []string{"external:ext.Framework.Model"}) {
		t.Errorf("CX extends %v, want the external marker", got)
	}
}
