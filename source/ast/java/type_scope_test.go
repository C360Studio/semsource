package java

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// typeEdges parses files and returns each member's field, parameter, return and
// call edges as "role target", a target being the dotted path of the entity
// whose own emitted ID it equals, prefixed by its file. A builtin: or external:
// marker is left out, and any other ID no entity owns reads "dangling". Members
// are keyed the same way.
func typeEdges(t *testing.T, files map[string]string) map[string][]string {
	t.Helper()
	return labeledEdges(t, files, func(e *ast.CodeEntity) map[string][]string {
		return map[string][]string{"field": e.References, "param": e.Parameters, "returns": e.Returns, "call": e.Calls}
	})
}

// labeledEdges is typeEdges for the edge roles that roles reads from an entity.
func labeledEdges(t *testing.T, files map[string]string, roles func(*ast.CodeEntity) map[string][]string) map[string][]string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	labels := map[string]string{}
	var all []*ast.CodeEntity
	p := NewParser(testAuthority("acme"), "proj", root)
	for rel := range files {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entities {
			if e.Type == ast.TypeFile {
				labels[e.ID] = rel
				continue
			}
			if labels[e.ContainedBy] == "" {
				t.Fatalf("%s is listed before its container", e.Name)
			}
			labels[e.ID] = labels[e.ContainedBy] + ":" + e.Name
			all = append(all, e)
		}
	}
	out := map[string][]string{}
	for _, e := range all {
		edges := []string{}
		for role, ids := range roles(e) {
			for _, id := range ids {
				if id == "" {
					t.Errorf("%s has an empty %s ID", labels[e.ID], role)
				}
				switch l := labels[id]; {
				case l != "":
					edges = append(edges, role+" "+l)
				case !strings.HasPrefix(id, "builtin:") && !strings.HasPrefix(id, "external:"):
					edges = append(edges, role+" dangling")
				}
			}
		}
		sort.Strings(edges)
		out[labels[e.ID]] = edges
	}
	return out
}

// TestParseFile_TypesBindToNearestScope: a bare field, parameter or return type
// binds to the nearest member type, own or inherited, else to the file's
// top-level type, and gives no edge when the nearest match is uncertain. Expected targets follow Java's scoping rules (JLS 6.4.1, 8.5).
// spec: code-reference-resolution / A Java signature or field type binds to the nearest scope or to nothing
func TestParseFile_TypesBindToNearestScope(t *testing.T) {
	const both = "a/A.java:"
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  map[string][]string
	}{
		{"nested enum in an ordinary file", map[string]string{"a/A.java": `package a;
class Job {
    enum Status { NEW }
    Status status;
    Status[] past;
    Job(Status s) {}
    Status next(Status s) { return s; }
}`}, map[string][]string{
			both + "Job:status": {"field a/A.java:Job:Status"},
			both + "Job:past":   {"field a/A.java:Job:Status"},
			both + "Job:Job":    {"param a/A.java:Job:Status"},
			both + "Job:next":   {"param a/A.java:Job:Status", "returns a/A.java:Job:Status"},
		}},
		{"varargs bind like any parameter", map[string]string{"a/A.java": `package a;
class T {}
class Job {
    enum Status { NEW }
    Job(Status... initial) {}
    void update(final Status... states) {}
    void single(Status state) {}
    void array(Status[] states) {}
    <T> void add(T... xs) {}
}`}, map[string][]string{
			both + "Job:Job":    {"param a/A.java:Job:Status"},
			both + "Job:update": {"param a/A.java:Job:Status"},
			both + "Job:single": {"param a/A.java:Job:Status"},
			both + "Job:array":  {"param a/A.java:Job:Status"},
			both + "Job:add":    {},
		}},
		{"case 2: nested class over a top-level namesake", map[string]string{"a/A.java": `package a;
class Config {}
class Server {
    static class Config {}
    Config cfg;
    Config copy(Config c) { return c; }
    class Inner { Config deep(Config c) { return c; } }
}
class Other { Config top; }`}, map[string][]string{
			both + "Server:cfg":        {"field a/A.java:Server:Config"},
			both + "Server:copy":       {"param a/A.java:Server:Config", "returns a/A.java:Server:Config"},
			both + "Server:Inner:deep": {"param a/A.java:Server:Config", "returns a/A.java:Server:Config"},
			both + "Other:top":         {"field a/A.java:Config"},
		}},
		{"case 3: inherited in the same file, two levels up", map[string]string{"a/A.java": `package a;
class Root { static class Node {} }
class Base extends Root {}
class Node {}
class Sub extends Base { Node get() { return null; } }`}, map[string][]string{
			both + "Sub:get": {"returns a/A.java:Root:Node"},
		}},
		{"case 4: inherited across files", map[string]string{
			"a/A.java":    "package a;\nimport b.Base;\nclass Node {}\npublic class Sub extends Base { Node get() { return null; } }",
			"b/Base.java": "package b;\npublic class Base { protected static class Node {} }",
		}, map[string][]string{
			both + "Sub:get": {"returns b/Base.java:Base:Node"},
		}},
		{"a private member type is not inherited", map[string]string{
			"a/A.java":    "package a;\nclass Node {}\npublic class Sub extends Base { Node get() { return null; } }",
			"a/Base.java": "package a;\npublic class Base { private static class Node {} Node own; }",
		}, map[string][]string{
			both + "Sub:get":       {"returns a/A.java:Node"},
			"a/Base.java:Base:own": {"field a/Base.java:Base:Node"},
		}},
		{"a package-private member type is inherited in its package only", map[string]string{
			"a/A.java":    "package a;\nimport b.Far;\nclass Node {}\nclass Sub extends Near { Node n; }\nclass Out extends Far { Node n; }",
			"a/Near.java": "package a;\npublic class Near { static class Node {} }",
			"b/Far.java":  "package b;\npublic class Far { static class Node {} }",
		}, map[string][]string{
			both + "Sub:n": {"field a/Near.java:Near:Node"},
			both + "Out:n": {"field a/A.java:Node"},
		}},
		{"a nested record or annotation binds over a top-level namesake", map[string]string{"a/A.java": `package a;
class Line {}
class Mark {}
class Order {
    record Line(int n) {}
    @interface Mark {}
    Line first;
    Line swap(Line l) { return l; }
    Mark mark;
    Mark keep(Mark m) { return m; }
}`}, map[string][]string{
			both + "Order:first": {"field a/A.java:Order:Line"},
			both + "Order:swap":  {"param a/A.java:Order:Line", "returns a/A.java:Order:Line"},
			both + "Order:mark":  {"field a/A.java:Order:Mark"},
			both + "Order:keep":  {"param a/A.java:Order:Mark", "returns a/A.java:Order:Mark"},
		}},
		{"a top-level annotation binds in its file", map[string]string{"a/A.java": `package a;
@interface Tag {}
class Use { Tag tag; }`}, map[string][]string{
			both + "Use:tag": {"field a/A.java:Tag"},
		}},
		{"a type nested in an interface binds from it and its subtypes", map[string]string{"a/A.java": `package a;
class Line {}
interface Codec { enum Line { A } Line kind(); }
class Json implements Codec { Line last; public Line kind() { return null; } void set(Line l) {} }
interface Sub extends Codec { Line sub(); }`}, map[string][]string{
			both + "Codec:kind": {"returns a/A.java:Codec:Line"},
			both + "Json:last":  {"field a/A.java:Codec:Line"},
			both + "Json:kind":  {"returns a/A.java:Codec:Line"},
			both + "Json:set":   {"param a/A.java:Codec:Line"},
			both + "Sub:sub":    {"returns a/A.java:Codec:Line"},
		}},
		{"an unreadable ancestor gives no edge past it", map[string]string{"a/A.java": `package a;
import com.vendor.Base;
class Node {}
class Sub extends Base { enum Kind { A } Node node; Kind kind; String s; Node get(Node n) { return n; } }
class Via extends Sub { Node node; Kind kind; }
class Outer { enum Mode { X } Node node; class Task extends Base { Mode mode; Node node; } }`}, map[string][]string{
			both + "Sub:node": {}, both + "Sub:get": {}, both + "Via:node": {},
			both + "Sub:kind":        {"field a/A.java:Sub:Kind"},
			both + "Via:kind":        {"field a/A.java:Sub:Kind"},
			both + "Outer:node":      {"field a/A.java:Node"},
			both + "Outer:Task:mode": {}, both + "Outer:Task:node": {},
		}},
		{"an ancestor no import names is unreadable", map[string]string{"a/A.java": `package a;
import com.vendor.*;
class Node {}
class Sub extends Widget { Node n; }`}, map[string][]string{
			both + "Sub:n": {},
		}},
		{"an interface's member type is public", map[string]string{
			"a/A.java":     "package a;\nimport b.Codec;\nclass Line {}\nclass Json implements Codec { Line line; }",
			"b/Codec.java": "package b;\npublic interface Codec { enum Line { A } }",
		}, map[string][]string{
			both + "Json:line": {"field b/Codec.java:Codec:Line"},
		}},
		{"a basic Java ancestor keeps edges", map[string]string{"a/A.java": `package a;
class Version implements Comparable<Version> { Version parent; }
class Failure extends Exception { Version at; }`}, map[string][]string{
			both + "Version:parent": {"field a/A.java:Version"},
			both + "Failure:at":     {"field a/A.java:Version"},
		}},
		{"a basic Java ancestor inside a type with an unreadable one", map[string]string{"a/A.java": `package a;
import com.vendor.Base;
class Merge extends Base { class Source implements Comparable<Source> { int compareTo(Source other) { return 0; } } }`}, map[string][]string{
			both + "Merge:Source:compareTo": {"param a/A.java:Merge:Source"},
		}},
		// The package's own Error is read (#834); an imported out-of-tree
		// Number is not.
		{"an in-tree type named like a basic one is read", map[string]string{
			"a/A.java":     "package a;\nclass Node {}\nclass Mine extends Error { Node n; }",
			"a/Error.java": "package a;\npublic class Error {}",
			"b/B.java":     "package b;\nimport c.Number;\nclass Node {}\nclass Mine extends Number { Node n; }",
			"d/D.java":     "package d;\nclass Node {}\nclass Error {}\nclass Mine extends Error { Node n; }",
		}, map[string][]string{
			both + "Mine:n": {"field a/A.java:Node"}, "b/B.java:Mine:n": {}, "d/D.java:Mine:n": {"field d/D.java:Node"},
		}},
		{"two ancestors at one depth are ambiguous", map[string]string{"a/A.java": `package a;
class Kind {}
class P { static class Kind {} }
interface Q { class Kind {} }
class Both extends P implements Q { Kind k; }`}, map[string][]string{
			both + "Both:k": {},
		}},
		{"a nested type named like a built-in binds", map[string]string{"a/A.java": `package a;
class Job { enum Error { A } Error last; String name; }`}, map[string][]string{
			both + "Job:last": {"field a/A.java:Job:Error"}, both + "Job:name": {},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := typeEdges(t, tc.files)
			for member, want := range tc.want {
				edges, ok := got[member]
				if !ok {
					t.Errorf("no entity %s", member)
				}
				if !reflect.DeepEqual(edges, want) {
					t.Errorf("%s edges = %v, want %v", member, edges, want)
				}
			}
		})
	}
}

// TestParseFile_MemberTypeNamesStayInScope: in a call, a receiver, a constructor
// and an extends clause, a bare name means the member type of the nearest
// enclosing type that declares or inherits it, else a top-level, imported or
// same-package type. A member type never answers for its name elsewhere in its
// file (JLS 6.3, 6.4.1).
// spec: code-call-graph / Unconfirmed Java calls never produce a wrong edge
func TestParseFile_MemberTypeNamesStayInScope(t *testing.T) {
	const (
		svc  = "a/Service.java:Service"
		json = `public class Json {
    public Json(int n) {}
    public static void load() {}
    public void read() {}
}`
		codec = `interface Codec {
        class Json { Json(int n) {} static void load() {} void read() {} }
        Json held();
        default void inside(Json j) { Json.load(); j.read(); new Json(1); }
        class Impl extends Json { Json kept; void deep() { read(); kept.read(); } }
    }`
		uses = `Json kept;
    void run(Json j) { Json.load(); j.read(); new Json(1); kept.read(); }
    static class Sub extends Json { void up() { read(); } }`
	)
	outside := func(target string) map[string][]string {
		run := []string{"call " + target + ":Json", "call " + target + ":load", "call " + target + ":read"}
		if strings.HasPrefix(target, "a/Service.java") {
			run = append(run, "param "+target)
		} else {
			run = append(run, "param dangling") // a cross-file parameter type keeps its inert ID
		}
		return map[string][]string{
			svc + ":run":    run,
			svc + ":Sub:up": {"call " + target + ":read"},
			svc + ":Codec:inside": {"call " + svc + ":Codec:Json:Json", "call " + svc + ":Codec:Json:load",
				"call " + svc + ":Codec:Json:read", "param " + svc + ":Codec:Json"},
			svc + ":Codec:Impl:deep": {"call " + svc + ":Codec:Json:read"},
			svc + ":Codec:held":      {"returns " + svc + ":Codec:Json"},
		}
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  map[string][]string
	}{
		{"sibling, used outside first", map[string]string{"a/Json.java": "package a;\n" + json,
			"a/Service.java": "package a;\nclass Service {\n" + uses + codec + "}"}, outside("a/Json.java:Json")},
		{"sibling, used inside first", map[string]string{"a/Json.java": "package a;\n" + json,
			"a/Service.java": "package a;\nclass Service {\n" + codec + uses + "}"}, outside("a/Json.java:Json")},
		{"import, used outside first", map[string]string{"b/Json.java": "package b;\n" + json,
			"a/Service.java": "package a;\nimport b.Json;\nclass Service {\n" + uses + codec + "}"}, outside("b/Json.java:Json")},
		{"import, used inside first", map[string]string{"b/Json.java": "package b;\n" + json,
			"a/Service.java": "package a;\nimport b.Json;\nclass Service {\n" + codec + uses + "}"}, outside("b/Json.java:Json")},
		{"top-level type of the same file", map[string]string{
			"a/Service.java": "package a;\nclass Service {\n" + codec + uses + "}\n" + json}, outside("a/Service.java:Json")},
		{"no other type of the name", map[string]string{
			"a/Service.java": "package a;\nclass Service {\n" + codec + uses + "}"}, map[string][]string{
			svc + ":run": {"param dangling"}, svc + ":Sub:up": {}}},
		{"a namesake nested in the file a sibling name leads to", map[string]string{
			"a/Json.java":    "package a;\n" + json + "\ninterface Other { class Json { static void load() {} } }",
			"a/Service.java": "package a;\nclass Service { void run() { Json.load(); } }"}, map[string][]string{
			svc + ":run": {"call a/Json.java:Json:load"}}},
		{"an inherited member type, over a sibling", map[string]string{
			"a/Json.java":    "package a;\n" + json,
			"b/Codec.java":   "package b;\npublic interface Codec { class Json { public static void load() {} } }",
			"a/Service.java": "package a;\nimport b.Codec;\nclass Service implements Codec { void run() { Json.load(); } }"},
			map[string][]string{svc + ":run": {"call b/Codec.java:Codec:Json:load"}}},
		{"an inherited field binds in its declarer's scope", map[string]string{
			"a/Json.java":    "package a;\n" + json,
			"b/Base.java":    "package b;\npublic class Base { public static class Json { public void read() {} } protected Json held; }",
			"a/Service.java": "package a;\nimport b.Base;\nclass Service { static class Json { void read() {} } static class Sub extends Base { void run() { held.read(); } } }"},
			map[string][]string{svc + ":Sub:run": {"call b/Base.java:Base:Json:read"}}},
		{"inherited twice at one depth", map[string]string{
			"a/Json.java": "package a;\n" + json,
			"a/Service.java": `package a;
class P { static class Json { static void load() {} } }
interface Q { class Json { static void load() {} } }
class Service extends P implements Q { void run() { Json.load(); } }`}, map[string][]string{svc + ":run": {}}},
		{"the file's own member type, imported", map[string]string{"a/Service.java": `package a;
import a.Service.Codec.Json;
class Service { interface Codec { class Json { static void load() {} } } void run() { Json.load(); } }`},
			map[string][]string{svc + ":run": {"call " + svc + ":Codec:Json:load"}}},
		{"an unread ancestor does not stop a call", map[string]string{"a/Json.java": "package a;\n" + json,
			"a/Service.java": "package a;\nimport com.vendor.Base;\nclass Service extends Base { void run() { Json.load(); } }"},
			map[string][]string{svc + ":run": {"call a/Json.java:Json:load"}}},
		{"a type's own member type is not in scope in its header", map[string]string{"a/Json.java": "package a;\n" + json,
			"a/Service.java": "package a;\nclass Service extends Json { static class Json { void read() {} } void run() { read(); } }"},
			map[string][]string{svc + ":run": {"call a/Json.java:Json:read"}}},
		{"a field inherited from a nested type", map[string]string{
			"a/Base.java":    "package a;\nclass Base {}",
			"a/Service.java": "package a;\nclass Service { static class Repo { void go() {} } static class Base { Repo repo; } static class Sub extends Base { void run() { repo.go(); } } }"},
			map[string][]string{svc + ":Sub:run": {"call " + svc + ":Repo:go"}}},
		{"an enclosing type's member named like a java.lang ancestor is read", map[string]string{"a/Service.java": `package a;
class Node {}
class Service { static class Exception {} static class In extends Exception { Node n; } }`}, map[string][]string{svc + ":In:n": {"field a/Service.java:Node"}}},
		{"a member type named like a java.lang ancestor", map[string]string{"a/Service.java": `package a;
interface Codec { class Exception {} }
class Service extends Exception { Service at; }`}, map[string][]string{svc + ":at": {"field " + svc}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := typeEdges(t, tc.files)
			for member, want := range tc.want {
				if edges, ok := got[member]; !ok || !reflect.DeepEqual(edges, want) {
					t.Errorf("%s edges = %v, want %v", member, edges, want)
				}
			}
		})
	}
}

// TestParseFile_CallsOnRecordsAndEnums: a call on a record or enum links to the
// method it declares or truly inherits (#819), in every layout a type can be
// declared in. A record accessor and Enum.name(), which Java supplies with no
// declaration, give no link and hide the interface's method of that name. An
// annotation's element links.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestParseFile_CallsOnRecordsAndEnums(t *testing.T) {
	const svc = "a/Service.java:Service"
	const named = `package a;
public interface Named { default String title() { return "default"; } default String name() { return ""; } }`
	const types = `
    record Line(int n) implements Named { @Override public String title() { return "line"; } }
    record Label(String title) implements Named {}
    record Other(int n) implements Named {}
    enum State implements Named { ON, OFF; public String title() { return "state"; } }
    enum Plain implements Named { ON }
    class Kept implements Named {}
`
	const uses = `
    String run(Line l) { return l.title(); }
    String label(Label l) { return l.title(); }
    String other(Other o) { return o.title(); }
    String state(State s) { return s.title(); }
    String plainName(Plain s) { return s.name(); }
    String plainTitle(Plain s) { return s.title(); }
    String kept(Kept k) { return k.title(); }
`
	calls := func(edges []string) []string {
		out := []string{}
		for _, e := range edges {
			if strings.HasPrefix(e, "call ") {
				out = append(out, e)
			}
		}
		return out
	}
	// receivers gives the expected calls with Line and State declared at
	// line and state, the labels their declaring layout gives them.
	receivers := func(line, state string) map[string][]string {
		return map[string][]string{
			svc + ":run": {"call " + line + ":title"}, svc + ":label": {},
			svc + ":other": {"call a/Named.java:Named:title"}, svc + ":state": {"call " + state + ":title"},
			svc + ":plainName": {}, svc + ":plainTitle": {"call a/Named.java:Named:title"},
			svc + ":kept": {"call a/Named.java:Named:title"},
		}
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  map[string][]string
	}{
		{"types inherited from another file", map[string]string{"a/Named.java": named,
			"a/Codec.java":   "package a;\npublic interface Codec {" + types + "}",
			"a/Service.java": "package a;\npublic class Service implements Codec {" + uses + "}"},
			receivers("a/Codec.java:Codec:Line", "a/Codec.java:Codec:State")},
		{"types nested in the caller", map[string]string{"a/Named.java": named,
			"a/Service.java": "package a;\npublic class Service {" + types + uses + "}"},
			receivers("a/Service.java:Service:Line", "a/Service.java:Service:State")},
		{"top-level types of the caller's file", map[string]string{"a/Named.java": named,
			"a/Service.java": "package a;\npublic class Service {" + uses + "}" + types},
			receivers("a/Service.java:Line", "a/Service.java:State")},
		{"top-level types, each in its own file", map[string]string{"a/Named.java": named,
			"a/Line.java":    "package a;\npublic record Line(int n) implements Named { @Override public String title() { return \"line\"; } }",
			"a/Label.java":   "package a;\npublic record Label(String title) implements Named {}",
			"a/Other.java":   "package a;\npublic record Other(int n) implements Named {}",
			"a/State.java":   "package a;\npublic enum State implements Named { ON, OFF; public String title() { return \"state\"; } }",
			"a/Plain.java":   "package a;\npublic enum Plain implements Named { ON }",
			"a/Kept.java":    "package a;\npublic class Kept implements Named {}",
			"a/Service.java": "package a;\npublic class Service {" + uses + "}"},
			receivers("a/Line.java:Line", "a/State.java:State")},
		{"an annotation's element", map[string]string{
			"a/Service.java": "package a;\n@interface Tag { String value(); }\nclass Service { String run(Tag t) { return t.value(); } }"},
			map[string][]string{svc + ":run": {"call a/Service.java:Tag:value"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := typeEdges(t, tc.files)
			for member, want := range tc.want {
				if edges, ok := got[member]; !ok || !reflect.DeepEqual(calls(edges), want) {
					t.Errorf("%s calls = %v, want %v", member, calls(edges), want)
				}
			}
		})
	}
}

// TestParseFile_NestedTypesAreEntities: every type declared in a class, interface
// or annotation body is an entity its declarer contains, public when the declarer
// is an interface or annotation (JLS 9.5). The IDs are literals, so a change to
// how a nested type is identified shows here.
// spec: code-reference-resolution / A Java signature or field type binds to the nearest scope or to nothing
func TestParseFile_NestedTypesAreEntities(t *testing.T) {
	ents := parseTree(t, map[string]string{"a/A.java": `package a;
class Order {
    static class C {}
    interface I {}
    enum E { X }
    private record R(int n) {}
    @interface An {}
}
interface Codec {
    void run();
    class C { class Deep {} }
    interface I {}
    enum E { X }
    record R(int n) {}
    @interface An {}
}
@interface Info {
    int value();
    @interface Field { enum Type { A } }
}`})
	byID := map[string]*ast.CodeEntity{}
	var file *ast.CodeEntity
	for _, e := range ents {
		if byID[e.ID] != nil {
			t.Errorf("ID %s emitted twice", e.ID)
		}
		byID[e.ID] = e
		if e.Type == ast.TypeFile {
			file = e
		}
	}
	id := func(kind ast.CodeEntityType, instance string) string {
		return "acme.test-platform.test.java." + string(kind) + "." + instance
	}
	pub, priv := ast.VisibilityPublic, ast.VisibilityPrivate // package-private reads private
	for _, w := range []struct {
		id, container string
		kind          ast.CodeEntityType
		visibility    ast.Visibility
	}{
		{id(ast.TypeClass, "a-A-java-Order"), file.ID, ast.TypeClass, priv},
		{id(ast.TypeClass, "a-A-java-Order-C"), id(ast.TypeClass, "a-A-java-Order"), ast.TypeClass, priv},
		{id(ast.TypeInterface, "a-A-java-Order-I"), id(ast.TypeClass, "a-A-java-Order"), ast.TypeInterface, priv},
		{id(ast.TypeEnum, "a-A-java-Order-E"), id(ast.TypeClass, "a-A-java-Order"), ast.TypeEnum, priv},
		{id(ast.TypeStruct, "a-A-java-Order-R"), id(ast.TypeClass, "a-A-java-Order"), ast.TypeStruct, priv},
		{id(ast.TypeInterface, "a-A-java-Order-An"), id(ast.TypeClass, "a-A-java-Order"), ast.TypeInterface, priv},
		{id(ast.TypeInterface, "a-A-java-Codec"), file.ID, ast.TypeInterface, priv},
		{id(ast.TypeClass, "a-A-java-Codec-C"), id(ast.TypeInterface, "a-A-java-Codec"), ast.TypeClass, pub},
		{id(ast.TypeClass, "a-A-java-Codec-C-Deep"), id(ast.TypeClass, "a-A-java-Codec-C"), ast.TypeClass, priv},
		{id(ast.TypeInterface, "a-A-java-Codec-I"), id(ast.TypeInterface, "a-A-java-Codec"), ast.TypeInterface, pub},
		{id(ast.TypeEnum, "a-A-java-Codec-E"), id(ast.TypeInterface, "a-A-java-Codec"), ast.TypeEnum, pub},
		{id(ast.TypeStruct, "a-A-java-Codec-R"), id(ast.TypeInterface, "a-A-java-Codec"), ast.TypeStruct, pub},
		{id(ast.TypeInterface, "a-A-java-Codec-An"), id(ast.TypeInterface, "a-A-java-Codec"), ast.TypeInterface, pub},
		{id(ast.TypeInterface, "a-A-java-Info"), file.ID, ast.TypeInterface, priv},
		{id(ast.TypeInterface, "a-A-java-Info-Field"), id(ast.TypeInterface, "a-A-java-Info"), ast.TypeInterface, pub},
		{id(ast.TypeEnum, "a-A-java-Info-Field-Type"), id(ast.TypeInterface, "a-A-java-Info-Field"), ast.TypeEnum, pub},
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
		if c := byID[w.container]; c != nil && !containsID(c.Contains, w.id) {
			t.Errorf("%s does not list %s", w.container, w.id)
		}
	}
}

// TestParseFile_UncertainBuiltinKeepsMarker: under an unreadable ancestor a
// built-in name keeps its builtin marker, which names no entity.
// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestParseFile_UncertainBuiltinKeepsMarker(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "A.java")
	if err := os.WriteFile(path, []byte("import v.Base;\nclass A extends Base { String s; }"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := NewParser(testAuthority("acme"), "proj", root).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entities {
		if e.Name == "s" && !reflect.DeepEqual(e.References, []string{"builtin:String"}) {
			t.Errorf("s references = %v, want builtin:String", e.References)
		}
	}
}
