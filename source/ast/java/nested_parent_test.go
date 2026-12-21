package java

import (
	"slices"
	"strings"
	"testing"
)

// nestedParentFixture compiles with javac 21 as written (#825), with lib.Framework
// (public static class Options { public static class Builder { public void
// run() {} } }) on the class path and outside the tree; javap confirms each
// expected target. q/Outer.java, p/Inner.java and t/T.java are namesakes a
// dotted name must not reach.
var nestedParentFixture = map[string]string{
	"p/Base.java": `package p;
public class Base { public static class Shared { public void s() {} } }
`,
	"p/Deeper.java": `package p;
class Deeper extends Outer.Mid.Deep {}
`,
	"p/Derived.java": `package p;
public class Derived extends Base {}
`,
	"p/Far2.java": `package p;
public abstract class Far2 extends Derived implements java.util.RandomAccess {}
`,
	"p/G.java": `package p;
public class G<T> { public class In {} }
`,
	"p/GSub.java": `package p;
class GSub extends G<String>.In { GSub(G<String> g) { g.super(); } }
`,
	"p/GenSub.java": `package p;
class GenSub extends Outer.Gen<String> { void call() { g("x"); } }
`,
	"p/IfaceSub.java": `package p;
interface IfaceSub extends Outer.Api {}
`,
	"p/Inh.java": `package p;
class Inh extends Outer { static class K extends Mid.Deep {} }
`,
	"p/Inner.java": `package p;
public class Inner { public void m() {} }
`,
	"p/JdkMap.java": `package p;
public abstract class JdkMap extends java.util.AbstractMap<String, String> {}
`,
	"p/Outer.java": `package p;
public class Outer {
    public static class Inner { public Inner() {} public void m() {} }
    public interface Api { void run(); }
    public static class Gen<T> { public void g(T t) {} }
    public static class Mid { public static class Deep { public void d() {} } }
}
`,
	"p/Pair.java": `package p;
class Holder { static class N { void n() {} } }
class Pair extends Holder.N { void call() { n(); } }
`,
	"p/SameFile.java": `package p;
public class SameFile {
    static class Box { static class In {} }
    static class Kid extends Box.In {}
}
`,
	"p/Sub.java": `package p;
public class Sub extends Outer.Inner implements Outer.Api {
    public void run() {}
    void bare() { m(); }
}
`,
	"p/Top.java": `package p;
public class Top { public static class Entry {} }
`,
	"p/TopPlus.java": `package p;
public abstract class TopPlus extends Top implements java.util.RandomAccess {}
`,
	"p/Uses.java": `package p;
public class Uses {
    Outer.Inner field;
    void viaField() { field.m(); }
    void viaLocal() { Outer.Inner x = new Outer.Inner(); x.m(); }
    void viaDeep(Outer.Mid.Deep d) { d.d(); }
}
`,
	"p/UsesJdk.java": `package p;
abstract class UsesJdk implements JdkMap.Entry<String, String> {}
`,
	"p/UsesMap.java": `package p;
import java.util.Map;
abstract class UsesMap implements Map.Entry<String, String> {}
`,
	"p/UsesTop.java": `package p;
class UsesTop extends TopPlus.Entry {}
class UsesFar extends Far2.Shared {}
`,
	"p/ViaInherit.java": `package p;
class ViaInherit extends Derived.Shared { void call() { s(); } }
`,
	"q/Far.java": `package q;
import p.Outer;
public class Far extends Outer.Inner implements Outer.Api { public void run() {} }
`,
	"q/Full.java": `package q;
public class Full extends p.Outer.Inner {}
`,
	"q/Inner.java": `package q;
public class Inner {}
`,
	"q/Local.java": `package q;
class Local extends Outer.Inner {}
`,
	"q/Outer.java": `package q;
public class Outer { public static class Inner {} }
`,
	"r/Direct.java": `package r;
public class Direct {
    static class Custom extends Options.Builder {}
    void go(Options.Builder b) { b.run(); }
}
`,
	"r/FullInLib.java": `package r;
public class FullInLib extends lib.Framework {
    static class K extends q.Far {}
    static class Ser implements java.io.Serializable {}
    void use(q.Far f) { f.run(); }
}
`,
	"r/Options.java": `package r;
public class Options { public static class Builder { public void run() {} } }
`,
	"r/Screen.java": `package r;
public class Screen extends lib.Framework {
    static class Custom extends Options.Builder {}
    void go(Options.Builder b) { b.run(); }
}
`,
	"t/Base.java": `package t;
public class Base { public static class Inner { public void m() {} } }
`,
	"t/Gm.java": `package t;
public class Gm {
    <T extends Base> void go(T.Inner x) { x.m(); }
    void plain(T.Inner x) { x.m(); }
    <T extends Base> void local() { class L { void h(T.Inner x) { x.m(); } } }
}
`,
	"t/T.java": `package t;
public class T { public static class Inner { public void m() {} } }
`,
	"t/Use.java": `package t;
public class Use<T extends Base> {
    void go(T.Inner x) { x.m(); }
    void loc() { T.Inner y = null; y.m(); }
    class X extends T.Inner {}
}
`,
	"v/Options.java": `package v;
class Options { static class Builder { Builder() {} void run() {} } }
`,
	"v/Use.java": `package v;
class Base { static class Builder { Builder() {} void run() {} } }
class Use {
    Options.Builder f;
    <Options extends Base> void make() { new Options.Builder(); }
    void local() {
        class Options extends Base {}
        Options.Builder b = new Options.Builder();
        b.run();
    }
    void lambda() {
        class Options extends Base {}
        Runnable r = () -> { Options.Builder x = new Options.Builder(); x.run(); };
    }
    void plain() { Options.Builder b = new Options.Builder(); b.run(); }
    void param(Options.Builder b) { class Options extends Base {} b.run(); }
    void viaField() { class Options extends Base {} f.run(); }
    void anon() {
        Object o = new Object() { class Options {} };
        Options.Builder b = new Options.Builder();
        b.run();
    }
}
`,
	"v/View.java": `package v;
class View extends javax.swing.JPanel {
    static class Options {
        static class Builder { Builder() {} void run() {} }
        interface Hook {}
        interface Ext {}
    }
    static class Child extends Options.Builder {}
    static class Impl implements Options.Hook {}
    interface Sub extends Options.Ext {}
    Options.Builder field;
    void go(Options.Builder b) { b.run(); new Options.Builder(); }
    void viaField() { field.run(); }
}
`,
}

// TestParseFile_DottedParentBindsAsJava: a parent written Outer.Inner binds its
// first segment as a type, as a bare name would, then each later segment as a
// member type the one before declares or inherits (JLS 6.5.2); a full name with
// no type segment first is a file probe as before.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestParseFile_DottedParentBindsAsJava(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, nestedParentFixture), map[string][]string{
		"p/Sub.java:Sub":               {"extends p/Outer.java:Outer:Inner", "implements p/Outer.java:Outer:Api"},
		"p/Sub.java:Sub:bare":          {"call p/Outer.java:Outer:Inner:m"},
		"p/SameFile.java:SameFile:Kid": {"extends p/SameFile.java:SameFile:Box:In"},
		"p/Pair.java:Pair":             {"extends p/Pair.java:Holder:N"},
		"p/Pair.java:Pair:call":        {"call p/Pair.java:Holder:N:n"},
		// Mid is inherited from Outer by the enclosing type.
		"p/Inh.java:Inh:K":                  {"extends p/Outer.java:Outer:Mid:Deep"},
		"p/Deeper.java:Deeper":              {"extends p/Outer.java:Outer:Mid:Deep"},
		"p/GenSub.java:GenSub":              {"extends p/Outer.java:Outer:Gen"},
		"p/GenSub.java:GenSub:call":         {"call p/Outer.java:Outer:Gen:g"},
		"p/GSub.java:GSub":                  {"extends p/G.java:G:In"},
		"p/IfaceSub.java:IfaceSub":          {"extends p/Outer.java:Outer:Api"},
		"p/ViaInherit.java:ViaInherit":      {"extends p/Base.java:Base:Shared"},
		"p/ViaInherit.java:ViaInherit:call": {"call p/Base.java:Base:Shared:s"},
		// Entry is inherited from java.util.Map, which the index cannot read.
		"p/UsesJdk.java:UsesJdk": nil,
		// Top's Entry is the one match at its distance: had RandomAccess, which
		// the index cannot read, declared an Entry too, javac would reject the
		// name as ambiguous.
		"p/UsesTop.java:UsesTop": {"extends p/Top.java:Top:Entry"},
		// Shared is found only past RandomAccess, at a greater distance: the
		// strict lookup stops at the unread level, so no link when uncertain.
		"p/UsesTop.java:UsesFar": nil,
		// The single-type import beats q's own Outer; without it, q's binds.
		"q/Far.java:Far":     {"extends p/Outer.java:Outer:Inner", "implements p/Outer.java:Outer:Api"},
		"q/Local.java:Local": {"extends q/Outer.java:Outer:Inner"},
		// shortcut: a full name through a nested type (p.Outer.Inner) keeps an
		// external marker, as before #825; probe package prefixes when a corpus has one.
		"q/Full.java:Full": nil,
	})
}

// TestCallsThroughDottedTypes: a variable, field or new written Outer.Inner
// types a call like any other declared type.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestCallsThroughDottedTypes(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, nestedParentFixture), map[string][]string{
		"p/Uses.java:Uses:viaField": {"call p/Outer.java:Outer:Inner:m"},
		"p/Uses.java:Uses:viaLocal": {"call p/Outer.java:Outer:Inner:Inner", "call p/Outer.java:Outer:Inner:m"},
		"p/Uses.java:Uses:viaDeep":  {"call p/Outer.java:Outer:Mid:Deep:d"},
	})
}

// TestDottedFirstSegmentNeedsProof: the first segment binds only where no
// nearer binding is possible (the judge's ruling on #831). Screen inherits
// lib.Framework, which the index cannot read and which supplies the
// Options.Builder javac binds; a type variable T shadows the class t.T in its
// class, its method and a local class of its method. Direct, with no such
// ancestor, and Gm.plain, outside the variable's scope, still link.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestDottedFirstSegmentNeedsProof(t *testing.T) {
	got := parentAndCallEdges(t, nestedParentFixture)
	wantEdges(t, got, map[string][]string{
		"r/Screen.java:Screen:Custom": nil,
		"r/Screen.java:Screen:go":     nil,
		"r/Direct.java:Direct:Custom": {"extends r/Options.java:Options:Builder"},
		"r/Direct.java:Direct:go":     {"call r/Options.java:Options:Builder:run"},
		"t/Use.java:Use:go":           nil,
		"t/Use.java:Use:loc":          nil,
		"t/Use.java:Use:X":            nil,
		"t/Gm.java:Gm:go":             nil,
		"t/Gm.java:Gm:plain":          {"call t/T.java:T:Inner:m"},
		// A full name keeps its exact lookup beside an unread ancestor.
		"r/FullInLib.java:FullInLib:K":   {"extends q/Far.java:Far"},
		"r/FullInLib.java:FullInLib:use": {"call q/Far.java:Far:run"},
	})
	for member, edges := range got {
		for _, e := range edges {
			if strings.Contains(e, "t/T.java") && member != "t/Gm.java:Gm:plain" {
				t.Errorf("%s reaches the shadowed class: %s", member, e)
			}
		}
	}
}

// TestDottedParentMarkers: an outer outside the tree keeps today's marker; an
// in-tree outer whose member is inherited, unproved, from outside gives
// neither an edge nor a marker; a full name through a nested type, or one
// written beside an unread ancestor, keeps its marker.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestDottedParentMarkers(t *testing.T) {
	ents := parseTree(t, nestedParentFixture)
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"UsesMap", []string{"external:Map.Entry"}},
		{"UsesJdk", nil},
		{"Full", []string{"external:p.Outer.Inner"}},
		{"Ser", []string{"external:java.io.Serializable"}},
	} {
		e := entityNamed(t, ents, tc.name)
		if got := append(slices.Clone(e.Extends), e.Implements...); !slices.Equal(got, tc.want) {
			t.Errorf("%s parents = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestDottedShadowsAndDirectMembers: review round 1 on #831. A method's type
// variable or a local type its body declares shadows the first segment of a
// dotted type in that body, for a local, a lambda's local and a construction
// alike (javap: v/Base$Builder); a parameter or field typed outside that scope
// still binds. A member type the enclosing type declares itself binds before
// any unread ancestor (javax.swing.JPanel) is consulted (javap:
// v/View$Options$Builder), for extends, implements, interface extends, a
// field, a parameter and a construction.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestDottedShadowsAndDirectMembers(t *testing.T) {
	got := parentAndCallEdges(t, nestedParentFixture)
	wantEdges(t, got, map[string][]string{
		"v/Use.java:Use:make":     nil,
		"v/Use.java:Use:local":    nil,
		"v/Use.java:Use:lambda":   nil,
		"v/Use.java:Use:plain":    {"call v/Options.java:Options:Builder:Builder", "call v/Options.java:Options:Builder:run"},
		"v/Use.java:Use:param":    {"call v/Options.java:Options:Builder:run"},
		"v/Use.java:Use:viaField": {"call v/Options.java:Options:Builder:run"},
		// A type an anonymous class declares is visible only in its body.
		"v/Use.java:Use:anon":    {"call v/Options.java:Options:Builder:Builder", "call v/Options.java:Options:Builder:run"},
		"v/View.java:View:Child": {"extends v/View.java:View:Options:Builder"},
		"v/View.java:View:Impl":  {"implements v/View.java:View:Options:Hook"},
		"v/View.java:View:Sub":   {"extends v/View.java:View:Options:Ext"},
		"v/View.java:View:go": {
			"call v/View.java:View:Options:Builder:Builder", "call v/View.java:View:Options:Builder:run",
		},
		"v/View.java:View:viaField": {"call v/View.java:View:Options:Builder:run"},
	})
}
