package java

import (
	"slices"
	"strings"
	"testing"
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
