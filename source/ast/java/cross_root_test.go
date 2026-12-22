package java

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// crossRootFixture compiles with javac 21 as each build compiles it (#808):
// svc is a Gradle module whose testFixtures compile against main, whose test
// compiles against main and testFixtures (main first), and whose
// integrationTest compiles against main; Gen_ is a generated source compiled
// with main. mvn/core and mvn/app are Maven modules declaring the same a.Repo,
// lib/ogc and lib/ogc/swe nested modules declaring the same n.Codec, each test
// compiled against its own module's main. javap confirms each target below.
var crossRootFixture = map[string]string{
	"lib/ogc/src/main/java/n/Codec.java": `package n;
public class Codec { public void encode() {} }
`,
	"lib/ogc/swe/src/main/java/n/Codec.java": `package n;
public class Codec { public void encode() {} }
`,
	"lib/ogc/swe/src/test/java/n/CodecTest.java": `package n;
class CodecTest { void encodes(Codec c) { c.encode(); } }
`,
	"mvn/app/src/main/java/a/Repo.java": `package a;
public class Repo { public void save() {} }
`,
	"mvn/app/src/test/java/a/AppRepoTest.java": `package a;
class AppRepoTest extends Repo { void saves() { save(); } }
`,
	"mvn/core/src/main/java/a/Repo.java": `package a;
public class Repo { public void save() {} }
`,
	"mvn/core/src/test/java/a/RepoTest.java": `package a;
class RepoTest { void saves(Repo r) { r.save(); } }
`,
	"svc/build/generated/sources/annotationProcessor/java/main/org/u/Gen_.java": `package org.u;
public class Gen_ { public static void g() {} static void use() { ModuleUtils.expand("z"); } }
`,
	"svc/src/integrationTest/java/org/u/ITest.java": `package org.u;
class ITest { void integrates() { ModuleUtils.expand("y"); } }
`,
	"svc/src/main/java/org/other/Stub.java": `package org.other;
public class Stub { public void ping() {} }
`,
	"svc/src/main/java/org/u/AbstractSensorModule.java": `package org.u;
public abstract class AbstractSensorModule { public void start() {} void tick(Object o) {} }
`,
	"svc/src/main/java/org/u/ConfigValidator.java": `package org.u;
public class ConfigValidator { public void validate() {} }
`,
	"svc/src/main/java/org/u/Helper.java": `package org.u;
public class Helper { public void run() {} }
`,
	"svc/src/main/java/org/u/ModuleUtils.java": `package org.u;
public class ModuleUtils { public static String expand(String s) { return s; } }
`,
	"svc/src/main/java/org/u/Prod.java": `package org.u;
import org.other.*;
public class Prod { void go(Helper h, Stub s) { h.run(); s.ping(); ModuleUtils.expand("p"); } }
`,
	"svc/src/main/java/org/u/Shared.java": `package org.u;
public class Shared { public void share() {} }
`,
	"svc/src/test/java/org/u/GenTest.java": `package org.u;
class GenTest { void gens() { Gen_.g(); } }
`,
	"svc/src/test/java/org/u/Helper.java": `package org.u;
class Helper { void run() {} }
`,
	"svc/src/test/java/org/u/HelperTest.java": `package org.u;
class HelperTest { void runs(Helper h) { h.run(); } }
`,
	"svc/src/test/java/org/u/SensorTest.java": `package org.u;
class SensorTest { void senses(FakeSensor f, Shared s, Stub t) { f.start(); s.share(); t.ping(); } }
`,
	"svc/src/test/java/org/u/Stub.java": `package org.u;
class Stub { void ping() {} }
`,
	"svc/src/test/java/org/u/SubTest.java": `package org.u;
class SubTest extends AbstractSensorModule { void tick(String s) {} void go(Object o) { tick(o); start(); } }
`,
	"svc/src/test/java/org/u/TestConfigValidator.java": `package org.u;
class TestConfigValidator { void validates(ConfigValidator v) { v.validate(); } }
`,
	"svc/src/test/java/org/u/TestVariableExpansion.java": `package org.u;
class TestVariableExpansion { void expands() { ModuleUtils.expand("x"); } }
`,
	"svc/src/testFixtures/java/org/u/FakeSensor.java": `package org.u;
public class FakeSensor extends AbstractSensorModule { void go() { start(); ConfigValidator v = new ConfigValidator(); v.validate(); } }
`,
	"svc/src/testFixtures/java/org/u/Shared.java": `package org.u;
public class Shared { public void share() {} }
`,
}

// TestParseFile_SamePackageAcrossSourceRoots: a same-package name written in a
// test or testFixtures source set binds to its module's main (and, for a test,
// testFixtures) source root as javac compiles it; the referrer's own directory
// wins, other modules never answer, and a root it cannot prove gives no edge.
// spec: code-reference-resolution / Java type resolution spans a repo's module source roots
func TestParseFile_SamePackageAcrossSourceRoots(t *testing.T) {
	const (
		svcMain = "svc/src/main/java/org/u/"
		svcFx   = "svc/src/testFixtures/java/org/u/"
		svcTest = "svc/src/test/java/org/u/"
	)
	got := parentAndCallEdges(t, crossRootFixture)
	wantEdges(t, got, map[string][]string{
		// The issue's three answers.
		svcTest + "TestVariableExpansion.java:TestVariableExpansion:expands": {"call " + svcMain + "ModuleUtils.java:ModuleUtils:expand"},
		svcTest + "TestConfigValidator.java:TestConfigValidator:validates":   {"call " + svcMain + "ConfigValidator.java:ConfigValidator:validate"},
		svcFx + "FakeSensor.java:FakeSensor":                                 {"extends " + svcMain + "AbstractSensorModule.java:AbstractSensorModule"},
		svcFx + "FakeSensor.java:FakeSensor:go": {"call " + svcMain + "AbstractSensorModule.java:AbstractSensorModule:start",
			"call " + svcMain + "ConfigValidator.java:ConfigValidator:validate"},
		// A test class shadowing a main class: the test's own Helper.
		svcTest + "HelperTest.java:HelperTest:runs": {"call " + svcTest + "Helper.java:Helper:run"},
		// main sees no test class: its Stub is org.other's, never the test-only one.
		svcMain + "Prod.java:Prod:go": {"call " + svcMain + "Helper.java:Helper:run",
			"call " + svcMain + "ModuleUtils.java:ModuleUtils:expand"},
		// FakeSensor from testFixtures; Shared in both main and testFixtures is
		// not proved; the test-only Stub is the test's own.
		svcTest + "SensorTest.java:SensorTest:senses": {"call " + svcMain + "AbstractSensorModule.java:AbstractSensorModule:start",
			"call " + svcTest + "Stub.java:Stub:ping"},
		// A test subclass of a main class: tick(Object) and tick(String) stay
		// unresolved (javac calls the inherited tick(Object)); start links.
		svcTest + "SubTest.java:SubTest":    {"extends " + svcMain + "AbstractSensorModule.java:AbstractSensorModule"},
		svcTest + "SubTest.java:SubTest:go": {"call " + svcMain + "AbstractSensorModule.java:AbstractSensorModule:start"},
		// A source set whose classpath is not known, and a generated source
		// outside the layout, give no edge.
		"svc/src/integrationTest/java/org/u/ITest.java:ITest:integrates":                     {},
		"svc/build/generated/sources/annotationProcessor/java/main/org/u/Gen_.java:Gen_:use": {},
		svcTest + "GenTest.java:GenTest:gens":                                                {},
		// Each module's test binds its own module's main, never another's.
		"mvn/core/src/test/java/a/RepoTest.java:RepoTest:saves":        {"call mvn/core/src/main/java/a/Repo.java:Repo:save"},
		"mvn/app/src/test/java/a/AppRepoTest.java:AppRepoTest":         {"extends mvn/app/src/main/java/a/Repo.java:Repo"},
		"mvn/app/src/test/java/a/AppRepoTest.java:AppRepoTest:saves":   {"call mvn/app/src/main/java/a/Repo.java:Repo:save"},
		"lib/ogc/swe/src/test/java/n/CodecTest.java:CodecTest:encodes": {"call lib/ogc/swe/src/main/java/n/Codec.java:Codec:encode"},
	})
}

// crossRootShadowFixture compiles with javac 21: main first, then the test
// root against main and a dependency jar holding ext.Framework (public class
// Framework { public interface Listener { void changed(); default void run()
// {} } }), which is outside the tree. javap: Screen.K implements
// ext.Framework$Listener and Screen.go calls its changed(); Plain binds
// app.Listener; the type variables bind Runnable (the judge's ruling on #835).
var crossRootShadowFixture = map[string]string{
	"app/src/main/java/app/Listener.java": `package app;
public interface Listener { void changed(); default void run() {} }
`,
	"app/src/test/java/app/Gen.java": `package app;
class Gen<Listener extends Runnable> {
    void go(Listener l) { l.run(); }
}
`,
	"app/src/test/java/app/Plain.java": `package app;
class Plain {
    static class K implements Listener { public void changed() {} }
    void go(Listener l) { l.changed(); }
    <Listener extends Runnable> void gen(Listener l) { l.run(); }
}
`,
	"app/src/test/java/app/Screen.java": `package app;
class Screen extends ext.Framework {
    static class K implements Listener { public void changed() {} }
    void go(Listener l) { l.changed(); }
    void again() { go(null); }
}
`,
}

// TestParseFile_CrossRootNearerBinding: a match in another source root binds
// only when the occurrence excludes a nearer binding. An unread ancestor that
// could declare the name, or a type variable of it, gives no edge and no
// marker; the proved same-type call stays; without the ancestor it links.
// spec: code-reference-resolution / Java type resolution spans a repo's module source roots
func TestParseFile_CrossRootNearerBinding(t *testing.T) {
	const (
		test     = "app/src/test/java/app/"
		listener = "app/src/main/java/app/Listener.java:Listener"
	)
	wantEdges(t, parentAndCallEdges(t, crossRootShadowFixture), map[string][]string{
		test + "Screen.java:Screen:K":     {},
		test + "Screen.java:Screen:go":    {},
		test + "Screen.java:Screen:again": {"call " + test + "Screen.java:Screen:go"},
		test + "Plain.java:Plain:K":       {"implements " + listener},
		test + "Plain.java:Plain:go":      {"call " + listener + ":changed"},
		test + "Plain.java:Plain:gen":     {},
		test + "Gen.java:Gen:go":          {},
	})
	for _, e := range parseTree(t, crossRootShadowFixture) {
		if e.Name != "K" {
			continue
		}
		for _, id := range append(slices.Clone(e.Extends), e.Implements...) {
			if strings.Contains(id, "Listener") && !strings.Contains(id, "src-main") {
				t.Errorf("%s keeps a marker or edge %s", e.ID, id)
			}
		}
	}
}

// crossRootDoubtFixture compiles with javac 21: main, then testFixtures and
// integrationTest against main, then test against main and testFixtures (main
// first). javap shows every go calling the child's own override. Odd is also
// declared under integrationTest, a set the test does not compile against, and
// Two (with Two.In) under both main and testFixtures, so neither is proved.
var crossRootDoubtFixture = map[string]string{
	"sig/src/integrationTest/java/s/Odd.java": `package s;
public class Odd {}
`,
	"sig/src/main/java/s/BaseOdd.java": `package s;
public class BaseOdd { public void put(Odd o) {} }
`,
	"sig/src/main/java/s/Odd.java": `package s;
public class Odd {}
`,
	"sig/src/main/java/s/Two.java": `package s;
public class Two { public static class In {} }
`,
	"sig/src/test/java/s/CG.java": `package s;
class CG extends PG<Two> { public void put(Two t) {} void go(Two t) { put(t); } }
`,
	"sig/src/test/java/s/CTwo.java": `package s;
class CTwo extends PTwo { public void put(Two t) {} public void in(Two.In i) {} void go(Two t, Two.In i) { put(t); in(i); } }
`,
	"sig/src/test/java/s/ChildOdd.java": `package s;
class ChildOdd extends BaseOdd { public void put(Odd o) {} void go(Odd o) { put(o); } }
`,
	"sig/src/test/java/s/PG.java": `package s;
class PG<T> { public void put(T t) {} }
`,
	"sig/src/test/java/s/PTwo.java": `package s;
class PTwo { public void put(Two t) {} public void in(Two.In i) {} }
`,
	"sig/src/testFixtures/java/s/Two.java": `package s;
public class Two { public static class In {} }
`,
}

// TestParseFile_CrossRootDoubtProvesNoSignature: a same-package type the
// module cannot prove carries its doubt into override comparison as a bare
// name, as the first segment of a dotted name and through a substituted type
// argument, so a same-arity call gives no link rather than a proof by
// spelling (the delta: doubt gives no edge, marker or signature proof).
// spec: code-reference-resolution / Java type resolution spans a repo's module source roots
func TestParseFile_CrossRootDoubtProvesNoSignature(t *testing.T) {
	const test = "sig/src/test/java/s/"
	wantEdges(t, parentAndCallEdges(t, crossRootDoubtFixture), map[string][]string{
		test + "ChildOdd.java:ChildOdd":    {"extends sig/src/main/java/s/BaseOdd.java:BaseOdd"},
		test + "ChildOdd.java:ChildOdd:go": {},
		test + "CTwo.java:CTwo":            {"extends " + test + "PTwo.java:PTwo"},
		test + "CTwo.java:CTwo:go":         {},
		test + "CG.java:CG":                {"extends " + test + "PG.java:PG"},
		test + "CG.java:CG:go":             {},
	})
}

// crossRootReviewFixture is review round 1's two cases on #835, compiled with
// javac 21 per source set (test against main, and testFixtures after main;
// integrationTest against main). javap: in rv1, Screen's Listener, Listener.Ev
// and SChild's take bind p.Base$Listener (package-private, inherited within
// package p across roots); Screen2 (no nested declaration) and Far (its path to
// Base leaves p at q.Mid, which does not inherit Base.Listener) bind p.Listener. In rv2 Options is in main and
// testFixtures; in rv3 the referrer is in integrationTest; rv4 is the control.
var crossRootReviewFixture = map[string]string{
	"rv1/src/main/java/p/Base.java": `package p;
public class Base { static class Listener { void changed() {} static class Ev {} } }
`,
	"rv1/src/main/java/p/Base2.java": `package p;
public class Base2 {}
`,
	"rv1/src/main/java/p/Listener.java": `package p;
public class Listener { public void changed() {} public static class Ev {} }
`,
	"rv1/src/main/java/p/SBase.java": `package p;
public class SBase extends Base { void take(Listener l) {} }
`,
	"rv1/src/main/java/q/Mid.java": `package q;
public class Mid extends p.Base {}
`,
	"rv1/src/test/java/p/Far.java": `package p;
class Far extends q.Mid {
    static class KF extends Listener {}
    void goFar(Listener l) { l.changed(); }
}
`,
	"rv1/src/test/java/p/SChild.java": `package p;
class SChild extends SBase { void take(Listener l) {} void call(Listener l) { take(l); } }
`,
	"rv1/src/test/java/p/Screen.java": `package p;
class Screen extends Base {
    static class KS extends Listener {}
    static class KE extends Listener.Ev {}
    void go(Listener l) { l.changed(); }
    void again() { go(null); }
}
`,
	"rv1/src/test/java/p/Screen2.java": `package p;
class Screen2 extends Base2 {
    static class K2 extends Listener {}
    static class KE2 extends Listener.Ev {}
    void go2(Listener l) { l.changed(); }
}
`,
	"rv2/src/main/java/p/Options.java": `package p;
public class Options { public static class Builder { public void run() {} } }
`,
	"rv2/src/test/java/p/Custom.java": `package p;
class Custom extends Options.Builder { void check(Options.Builder b) { b.run(); } }
`,
	"rv2/src/testFixtures/java/p/Options.java": `package p;
public class Options { public static class Builder { public void run() {} } }
`,
	"rv3/src/integrationTest/java/p/ICustom.java": `package p;
class ICustom extends Options.Builder { void icheck(Options.Builder b) { b.run(); } }
`,
	"rv3/src/main/java/p/Options.java": `package p;
public class Options { public static class Builder { public void run() {} } }
`,
	"rv4/src/main/java/p/Options.java": `package p;
public class Options { public static class Builder { public void run() {} } }
`,
	"rv4/src/test/java/p/TCustom.java": `package p;
class TCustom extends Options.Builder { void tcheck(Options.Builder b) { b.run(); } }
`,
}

// rawEdges is labeledEdges keeping every unlabeled ID verbatim, so an
// external: or builtin: marker shows (review round 1 on #835).
func rawEdges(t *testing.T, files map[string]string) map[string][]string {
	t.Helper()
	root := writeTree(t, files)
	p := NewParser(testAuthority("acme"), "proj", root)
	labels := map[string]string{}
	var all []*ast.CodeEntity
	rels := slices.Sorted(maps.Keys(files))
	for _, rel := range rels {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entities {
			if e.Type == ast.TypeFile {
				labels[e.ID] = rel
				continue
			}
			labels[e.ID] = labels[e.ContainedBy] + ":" + e.Name
			all = append(all, e)
		}
	}
	out := map[string][]string{}
	for _, e := range all {
		edges := []string{}
		for role, ids := range map[string][]string{"extends": e.Extends, "implements": e.Implements, "call": e.Calls} {
			for _, id := range ids {
				if l := labels[id]; l != "" {
					id = l
				}
				edges = append(edges, role+" "+id)
			}
		}
		sort.Strings(edges)
		out[labels[e.ID]] = edges
	}
	return out
}

// TestParseFile_CrossRootReviewRound1: a package-private member type an
// ancestor in the same declared package supplies wins over the cross-root
// fallback for a parent, a receiver, a dotted name and a signature, and a path
// through another package does not inherit it; a dotted outer the module cannot prove
// (two visible roots, or a referrer in another source set) gives no edge and
// no external: marker, while a proved one links.
// spec: code-reference-resolution / Java type resolution spans a repo's module source roots
func TestParseFile_CrossRootReviewRound1(t *testing.T) {
	const (
		m1 = "rv1/src/main/java/p/"
		t1 = "rv1/src/test/java/p/"
	)
	got := rawEdges(t, crossRootReviewFixture)
	want := map[string][]string{
		t1 + "Screen.java:Screen:KS":                                 {"extends " + m1 + "Base.java:Base:Listener"},
		t1 + "Screen.java:Screen:KE":                                 {"extends " + m1 + "Base.java:Base:Listener:Ev"},
		t1 + "Screen.java:Screen:go":                                 {"call " + m1 + "Base.java:Base:Listener:changed"},
		t1 + "Screen.java:Screen:again":                              {"call " + t1 + "Screen.java:Screen:go"},
		t1 + "SChild.java:SChild:call":                               {"call " + t1 + "SChild.java:SChild:take"},
		t1 + "Screen2.java:Screen2:K2":                               {"extends " + m1 + "Listener.java:Listener"},
		t1 + "Screen2.java:Screen2:KE2":                              {"extends " + m1 + "Listener.java:Listener:Ev"},
		t1 + "Screen2.java:Screen2:go2":                              {"call " + m1 + "Listener.java:Listener:changed"},
		t1 + "Far.java:Far:KF":                                       {"extends " + m1 + "Listener.java:Listener"},
		t1 + "Far.java:Far:goFar":                                    {"call " + m1 + "Listener.java:Listener:changed"},
		"rv2/src/test/java/p/Custom.java:Custom":                     {},
		"rv2/src/test/java/p/Custom.java:Custom:check":               {},
		"rv3/src/integrationTest/java/p/ICustom.java:ICustom":        {},
		"rv3/src/integrationTest/java/p/ICustom.java:ICustom:icheck": {},
		"rv4/src/test/java/p/TCustom.java:TCustom":                   {"extends rv4/src/main/java/p/Options.java:Options:Builder"},
		"rv4/src/test/java/p/TCustom.java:TCustom:tcheck":            {"call rv4/src/main/java/p/Options.java:Options:Builder:run"},
	}
	for member, edges := range want {
		have, ok := got[member]
		if !ok {
			t.Errorf("no member %s", member)
			continue
		}
		if !slices.Equal(have, slices.Sorted(slices.Values(edges))) {
			t.Errorf("%s = %v\n  want %v", member, have, edges)
		}
	}
}

// crossRootPermutationFixture is review round 2 on #835 with its permutations,
// compiled with javac 21 per source set; javap is the oracle. rv5: S1-S6 (main)
// and T1, T6 (test) bind p.Base$Listener through Mid, whatever interfaces
// stand beside the superclass chain, in either order, at depth 2 (Mid2) or on
// an intermediate class (MidT); S7 and T7 leave package p at q.QMid, which does
// not inherit it, and bind p.Listener. rv6: Options (with Hook and Builder) is
// in main and testFixtures, and every call invokes p/Options$Builder.run; rv7
// declares it once, the control for #831's marker (beside java.util.RandomAccess,
// which jdkMemberTypes does not list). rv8: Options is proved, but
// beside java.io.Serializable stands Amb, in main and testFixtures, in either
// order: the in-tree doubt wins over the marker.
var crossRootPermutationFixture = map[string]string{
	"rv5/src/main/java/p/Base.java": `package p;
public class Base { static class Listener { void changed() {} } }
`,
	"rv5/src/main/java/p/Listener.java": `package p;
public class Listener { public void changed() {} }
`,
	"rv5/src/main/java/p/Local.java": `package p;
public interface Local {}
`,
	"rv5/src/main/java/p/Mid.java": `package p;
public class Mid extends Base {}
`,
	"rv5/src/main/java/p/Mid2.java": `package p;
public class Mid2 extends Mid {}
`,
	"rv5/src/main/java/p/MidT.java": `package p;
public class MidT extends Base implements q.Tagged {}
`,
	"rv5/src/main/java/p/S1.java": `package p;
public class S1 extends Mid implements q.Tagged {
    static class K1 extends Listener {}
    void go1(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/p/S2.java": `package p;
public class S2 extends Mid {
    static class K2 extends Listener {}
    void go2(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/p/S3.java": `package p;
public class S3 extends Mid implements Local, q.Tagged {
    static class K3 extends Listener {}
    void go3(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/p/S4.java": `package p;
public class S4 extends Mid implements q.Tagged, Local {
    static class K4 extends Listener {}
    void go4(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/p/S5.java": `package p;
public class S5 extends Mid2 implements q.Tagged {
    static class K5 extends Listener {}
    void go5(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/p/S6.java": `package p;
public class S6 extends MidT {
    static class K6 extends Listener {}
    void go6(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/p/S7.java": `package p;
public class S7 extends q.QMid implements q.Tagged {
    static class K7 extends Listener {}
    void go7(Listener l) { l.changed(); }
}
`,
	"rv5/src/main/java/q/QMid.java": `package q;
public class QMid extends p.Base implements p.Local {}
`,
	"rv5/src/main/java/q/Tagged.java": `package q;
public interface Tagged {}
`,
	"rv5/src/test/java/p/T1.java": `package p;
class T1 extends Mid implements q.Tagged {
    static class KT1 extends Listener {}
    void goT1(Listener l) { l.changed(); }
}
`,
	"rv5/src/test/java/p/T6.java": `package p;
class T6 extends MidT {
    static class KT6 extends Listener {}
    void goT6(Listener l) { l.changed(); }
}
`,
	"rv5/src/test/java/p/T7.java": `package p;
class T7 extends q.QMid {
    static class KT7 extends Listener {}
    void goT7(Listener l) { l.changed(); }
}
`,
	"rv6/src/main/java/p/Options.java": `package p;
public class Options { public interface Hook {} public static class Builder { public void run() {} } }
`,
	"rv6/src/test/java/p/Deep.java": `package p;
class Deep extends HookMid implements java.io.Serializable { void checkDeep(Options.Builder b) { b.run(); } }
`,
	"rv6/src/test/java/p/First.java": `package p;
class First implements java.io.Serializable, Options.Hook { void checkFirst(Options.Builder b) { b.run(); } }
`,
	"rv6/src/test/java/p/HookMid.java": `package p;
class HookMid implements Options.Hook {}
`,
	"rv6/src/test/java/p/Last.java": `package p;
class Last implements Options.Hook, java.io.Serializable { void checkLast(Options.Builder b) { b.run(); } }
`,
	"rv6/src/test/java/p/NestedP.java": `package p;
class NestedP implements java.io.Serializable { static class NB extends Options.Builder {} }
`,
	"rv6/src/test/java/p/Plain2.java": `package p;
class Plain2 implements java.io.Serializable { void checkPlain(Options.Builder b) { b.run(); } }
`,
	"rv6/src/testFixtures/java/p/Options.java": `package p;
public class Options { public interface Hook {} public static class Builder { public void run() {} } }
`,
	"rv7/src/main/java/p/Options.java": `package p;
public class Options { public interface Hook {} public static class Builder { public void run() {} } }
`,
	"rv7/src/test/java/p/ExtOnly.java": `package p;
class ExtOnly implements java.util.RandomAccess { static class EB extends Options.Builder {} void checkExt(Options.Builder b) { b.run(); } }
`,
	"rv8/src/main/java/p/Amb.java": `package p;
public interface Amb {}
`,
	"rv8/src/main/java/p/Options.java": `package p;
public class Options { public static class Builder { public void run() {} } }
`,
	"rv8/src/test/java/p/F8.java": `package p;
class F8 implements java.io.Serializable, Amb { void checkF8(Options.Builder b) { b.run(); } }
`,
	"rv8/src/test/java/p/L8.java": `package p;
class L8 implements Amb, java.io.Serializable { void checkL8(Options.Builder b) { b.run(); } }
`,
	"rv8/src/testFixtures/java/p/Amb.java": `package p;
public interface Amb {}
`,
}

// TestParseFile_CrossRootReviewRound2: only the superclass chain carries a
// package-private member type, so interfaces beside it, in any order or depth,
// change nothing; and an in-tree withheld ancestor or file-level binding
// suppresses a dotted marker wherever it stands, while a doubt from outside
// the index alone keeps #831's marker. Raw Implements, Extends and Calls.
// spec: code-reference-resolution / Java type resolution spans a repo's module source roots
func TestParseFile_CrossRootReviewRound2(t *testing.T) {
	const (
		m5     = "rv5/src/main/java/p/"
		t5     = "rv5/src/test/java/p/"
		t6     = "rv6/src/test/java/p/"
		ser    = "implements external:java.io.Serializable"
		nested = m5 + "Base.java:Base:Listener"
		top    = m5 + "Listener.java:Listener"
	)
	want := map[string][]string{}
	for i := 1; i <= 7; i++ {
		target := nested
		if i == 7 {
			target = top
		}
		s := fmt.Sprintf("%sS%d.java:S%d", m5, i, i)
		want[fmt.Sprintf("%s:K%d", s, i)] = []string{"extends " + target}
		want[fmt.Sprintf("%s:go%d", s, i)] = []string{"call " + target + ":changed"}
	}
	for _, n := range []int{1, 6, 7} {
		target := nested
		if n == 7 {
			target = top
		}
		s := fmt.Sprintf("%sT%d.java:T%d", t5, n, n)
		want[fmt.Sprintf("%s:KT%d", s, n)] = []string{"extends " + target}
		want[fmt.Sprintf("%s:goT%d", s, n)] = []string{"call " + target + ":changed"}
	}
	for member, edges := range map[string][]string{
		t6 + "First.java:First":                  {ser},
		t6 + "First.java:First:checkFirst":       {},
		t6 + "Last.java:Last":                    {ser},
		t6 + "Last.java:Last:checkLast":          {},
		t6 + "Deep.java:Deep":                    {"extends " + t6 + "HookMid.java:HookMid", ser},
		t6 + "Deep.java:Deep:checkDeep":          {},
		t6 + "Plain2.java:Plain2":                {ser},
		t6 + "Plain2.java:Plain2:checkPlain":     {},
		t6 + "NestedP.java:NestedP:NB":           {},
		"rv8/src/test/java/p/F8.java:F8":         {ser},
		"rv8/src/test/java/p/F8.java:F8:checkF8": {},
		"rv8/src/test/java/p/L8.java:L8":         {ser},
		"rv8/src/test/java/p/L8.java:L8:checkL8": {},
		// #831: a doubt from outside the index alone keeps the marker.
		"rv7/src/test/java/p/ExtOnly.java:ExtOnly":          {"implements external:java.util.RandomAccess"},
		"rv7/src/test/java/p/ExtOnly.java:ExtOnly:EB":       {"extends external:Options.Builder"},
		"rv7/src/test/java/p/ExtOnly.java:ExtOnly:checkExt": {"call external:Options.Builder.run"},
	} {
		want[member] = edges
	}
	got := rawEdges(t, crossRootPermutationFixture)
	for member, edges := range want {
		have, ok := got[member]
		if !ok {
			t.Errorf("no member %s", member)
			continue
		}
		if !slices.Equal(have, slices.Sorted(slices.Values(edges))) {
			t.Errorf("%s = %v\n  want %v", member, have, edges)
		}
	}
}
