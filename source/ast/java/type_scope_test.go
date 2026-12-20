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

// typeEdges parses files and returns each wanted member's field, parameter and
// return edges as "role target", a target being the dotted path of the entity
// whose own emitted ID it equals, prefixed by its file. A builtin: or external:
// marker is left out, and any other ID no entity owns reads "dangling". Members
// are keyed the same way.
func typeEdges(t *testing.T, files map[string]string) map[string][]string {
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
		for role, ids := range map[string][]string{"field": e.References, "param": e.Parameters, "returns": e.Returns} {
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
		{"an in-tree type named like a basic one is unreadable", map[string]string{
			"a/A.java":     "package a;\nclass Node {}\nclass Mine extends Error { Node n; }",
			"a/Error.java": "package a;\npublic class Error {}",
			"b/B.java":     "package b;\nimport c.Number;\nclass Node {}\nclass Mine extends Number { Node n; }",
			"d/D.java":     "package d;\nclass Node {}\nclass Error {}\nclass Mine extends Error { Node n; }",
		}, map[string][]string{
			both + "Mine:n": {}, "b/B.java:Mine:n": {}, "d/D.java:Mine:n": {},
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
