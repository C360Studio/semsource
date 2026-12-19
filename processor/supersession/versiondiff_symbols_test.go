package supersession

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
	_ "github.com/c360studio/semsource/source/ast/c"
	_ "github.com/c360studio/semsource/source/ast/cpp"
	_ "github.com/c360studio/semsource/source/ast/golang"
	_ "github.com/c360studio/semsource/source/ast/java"
	_ "github.com/c360studio/semsource/source/ast/python"
	_ "github.com/c360studio/semsource/source/ast/rust"
	_ "github.com/c360studio/semsource/source/ast/svelte"
	_ "github.com/c360studio/semsource/source/ast/ts"
)

// pin is a commit-hash version: its system is 36 bytes longer than main's.
const pin = "0123456789012345678901234567890123456789"

// member is one symbol of a same-named set: its whole ID instance, hand-written
// as the parser builds it, and its body.
type member struct{ instance, body string }

// membersAt are the candidates of ms at version. They share every fact but the
// ID, so only the ID tells them apart.
func membersAt(version, domain, ctype, path, name string, ms []member) []candidate {
	var out []candidate
	for _, m := range ms {
		out = append(out, candidate{
			id:  entityid.Build("acme", "semsource", storedSystem("svc", version), domain, ctype, m.instance),
			org: "acme", project: "svc", version: version, path: path, name: name, ctype: ctype, pkg: "p",
			bodyHash: m.body, bodyHashKind: "bodykey",
		})
	}
	return out
}

// listedAs renders a change list as "status from to" lines in its own order.
func listedAs(changes []Change) []string {
	out := []string{}
	for _, ch := range changes {
		out = append(out, strings.Join([]string{ch.Status, ch.FromID, ch.ToID}, " "))
	}
	return out
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestVersionDiffComparesSameNamedSymbolsSeparately(t *testing.T) {
	// deep is a path whose symbols fit under main and are cut under pin.
	deep := strings.Repeat("d", 182)
	for _, tt := range []struct {
		name          string
		domain, ctype string
		title         string
		from, to      []member
		changed       []string // instances
		removed       []string
		added         []string
		unchanged     int
		cut           bool // run main against pin, where one side cuts every ID
	}{
		{name: "one method of two changed", domain: "golang", ctype: "method", title: "Get",
			from: []member{{"a-go-A-Get", "1"}, {"a-go-B-Get", "1"}}, to: []member{{"a-go-A-Get", "2"}, {"a-go-B-Get", "1"}},
			changed: []string{"a-go-A-Get"}, unchanged: 1},
		{name: "one method of two deleted", domain: "golang", ctype: "method", title: "Get",
			from: []member{{"a-go-A-Get", "1"}, {"a-go-B-Get", "1"}}, to: []member{{"a-go-B-Get", "1"}},
			removed: []string{"a-go-A-Get"}, unchanged: 1},
		{name: "one struct field of two added", domain: "golang", ctype: "field", title: "Name",
			from: []member{{"a-go-A-Name", "1"}}, to: []member{{"a-go-A-Name", "1"}, {"a-go-B-Name", "1"}},
			added: []string{"a-go-B-Name"}, unchanged: 1},
		{name: "a Java overload deleted", domain: "java", ctype: "method", title: "get",
			from: []member{{"A-java-A-get-0a1b2c", "1"}, {"A-java-A-get-3d4e5f", "1"}}, to: []member{{"A-java-A-get-3d4e5f", "1"}},
			removed: []string{"A-java-A-get-0a1b2c"}, unchanged: 1},
		{name: "a Java parameter type changed", domain: "java", ctype: "method", title: "get",
			from: []member{{"A-java-A-get-0a1b2c", "1"}}, to: []member{{"A-java-A-get-3d4e5f", "1"}},
			removed: []string{"A-java-A-get-0a1b2c"}, added: []string{"A-java-A-get-3d4e5f"}},
		{name: "names ending in one hash: __init__ of two classes", domain: "python", ctype: "method", title: "__init__",
			from: []member{{"a-py-A-init__-759f8df0", "1"}, {"a-py-B-init__-759f8df0", "1"}}, to: []member{{"a-py-A-init__-759f8df0", "2"}, {"a-py-B-init__-759f8df0", "1"}},
			changed: []string{"a-py-A-init__-759f8df0"}, unchanged: 1},
		{name: "the same, cut", cut: true, domain: "python", ctype: "method", title: "__init__",
			from: []member{{deep + "-A-init__-759f8df0", "1"}, {deep + "-B-init__-759f8df0", "1"}}, to: []member{{deep + "-A-init__-759f8df0", "2"}, {deep + "-B-init__-759f8df0", "1"}},
			changed: []string{deep + "-A-init__-759f8df0"}, unchanged: 1},
		{name: "_get on two Go types, cut", cut: true, domain: "golang", ctype: "method", title: "_get",
			from: []member{{deep + "-A-get-bf5faa53", "1"}, {deep + "-B-get-bf5faa53", "1"}}, to: []member{{deep + "-A-get-bf5faa53", "2"}, {deep + "-B-get-bf5faa53", "1"}},
			changed: []string{deep + "-A-get-bf5faa53"}, unchanged: 1},
		{name: "private setters of two classes, cut", cut: true, domain: "python", ctype: "method", title: "_connection",
			from: []member{{deep + "-A-connection-setter-9aea0b78", "1"}, {deep + "-B-connection-setter-9aea0b78", "1"}}, to: []member{{deep + "-A-connection-setter-9aea0b78", "2"}, {deep + "-B-connection-setter-9aea0b78", "1"}},
			changed: []string{deep + "-A-connection-setter-9aea0b78"}, unchanged: 1},
		{name: "a plain name, a Java overload and an accessor, cut", cut: true, domain: "typescript", ctype: "method", title: "_x",
			from: []member{{deep + "-Get", "1"}, {deep + "-get-0a1b2c", "1"}, {deep + "-x-get-5b85f69b", "1"}, {deep + "-connection-deleter-3e069181", "1"}},
			to:   []member{{deep + "-Get", "1"}, {deep + "-get-0a1b2c", "1"}, {deep + "-x-get-5b85f69b", "1"}, {deep + "-connection-deleter-3e069181", "1"}}, unchanged: 4},
		{name: "claimed twice: the full text wins", cut: true, domain: "golang", ctype: "method", title: "Run",
			// The second one's digest is the hash of the first one's whole text,
			// so reusing it gives the first one's ID at pin.
			from: []member{{deep + "-Get", "1"}, {deep + "zz-" + digestAtPin(deep+"-Get"), "1"}}, to: []member{{deep + "-Get", "1"}},
			removed: []string{deep + "zz-" + digestAtPin(deep+"-Get")}, unchanged: 1},
		{name: "claimed twice by digest: neither gets it", cut: true, domain: "golang", ctype: "method", title: "Run",
			from: []member{{deep + "yy-" + digestAtPin(deep+"-Get"), "1"}, {deep + "zz-" + digestAtPin(deep+"-Get"), "1"}}, to: []member{{deep + "-Get", "1"}},
			removed: []string{deep + "yy-" + digestAtPin(deep+"-Get"), deep + "zz-" + digestAtPin(deep+"-Get")}, added: []string{deep + "-Get"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v1, v2 := "v1", "v2"
			if tt.cut {
				v1, v2 = "main", pin
			}
			path := "a"
			all := append(membersAt(v1, tt.domain, tt.ctype, path, tt.title, tt.from), membersAt(v2, tt.domain, tt.ctype, path, tt.title, tt.to)...)
			for _, c := range all {
				if whole := slices.ContainsFunc(append(slices.Clone(tt.from), tt.to...), func(m member) bool { return strings.HasSuffix(c.id, "."+m.instance) }); whole == (tt.cut && c.version == pin) {
					t.Fatalf("fixture: %s whole = %v", c.id, whole)
				}
			}
			id := func(version, instance string) string {
				return membersAt(version, tt.domain, tt.ctype, path, tt.title, []member{{instance: instance}})[0].id
			}
			for _, dir := range []struct {
				from, to        string
				gone, fresh     []string
				goneIn, freshIn string
			}{{v1, v2, tt.removed, tt.added, v1, v2}, {v2, v1, tt.added, tt.removed, v2, v1}} {
				var want []string
				for _, i := range tt.changed {
					want = append(want, statusChanged+" "+id(dir.from, i)+" "+id(dir.to, i))
				}
				for _, i := range dir.gone {
					want = append(want, statusRemoved+" "+id(dir.goneIn, i)+" ")
				}
				for _, i := range dir.fresh {
					want = append(want, statusAdded+"  "+id(dir.freshIn, i))
				}
				slices.Sort(want)
				for range 2 {
					slices.Reverse(all)
					changes, counts, _ := diffCandidates(all, "svc", dir.from, dir.to)
					got := listedAs(changes)
					slices.Sort(got)
					if !slices.Equal(got, want) || counts.Unchanged != tt.unchanged {
						t.Errorf("%s to %s: unchanged %d, changes\n  %s\nwant %d\n  %s", dir.from, dir.to, counts.Unchanged, strings.Join(got, "\n  "), tt.unchanged, strings.Join(want, "\n  "))
					}
				}
			}
		})
	}
}

// digestAtPin is the hash Build ends instance with where it is cut, at pin.
func digestAtPin(instance string) string {
	id := entityid.Build("acme", "semsource", storedSystem("svc", pin), "golang", "method", instance)
	return id[len(id)-8:]
}

// spec: version-change-detection / Unconfirmed entries are counted in the note
func TestVersionDiffCountsRefusedClaimantsUnconfirmed(t *testing.T) {
	deep := strings.Repeat("d", 182)
	hash := digestAtPin(deep + "-Get")
	entity := func(version, instance string) gtypes.EntityState {
		return versionedEntity(entityid.Build("acme", "semsource", storedSystem("svc", version), "golang", "method", instance), version, "a", "Run", "method", "main", "b")
	}
	entities := []gtypes.EntityState{entity("main", deep+"yy-"+hash), entity("main", deep+"zz-"+hash), entity(pin, deep+"-Get")}
	for _, req := range []VersionDiffRequest{{Project: "svc", From: "main", To: pin}, {Project: "svc", From: pin, To: "main"}} {
		resp, _ := diffEntities(context.Background(), &storeReader{}, entities, req, "", "", maxConfirmReads)
		if want := wantCaveat + "; 3" + unconfirm; resp.Note != want {
			t.Errorf("note = %q, want %q", resp.Note, want)
		}
	}
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestVersionDiffListsSameNamedSymbolsInOneOrder(t *testing.T) {
	var ms []member
	for _, typ := range []string{"C", "A", "E", "B", "D"} {
		ms = append(ms, member{"a-go-" + typ + "-Get", "1"})
	}
	all := append(membersAt("v1", "golang", "method", "a.go", "Get", ms),
		membersAt("v2", "golang", "method", "a.go", "Get", []member{{"a-go-Z-Get", "1"}, {"a-go-Y-Get", "1"}})...)
	want := []string{
		"added  acme.semsource.svc-v2.golang.method.a-go-Y-Get",
		"added  acme.semsource.svc-v2.golang.method.a-go-Z-Get",
		"removed acme.semsource.svc-v1.golang.method.a-go-A-Get ",
		"removed acme.semsource.svc-v1.golang.method.a-go-B-Get ",
		"removed acme.semsource.svc-v1.golang.method.a-go-C-Get ",
		"removed acme.semsource.svc-v1.golang.method.a-go-D-Get ",
		"removed acme.semsource.svc-v1.golang.method.a-go-E-Get ",
	}
	for i := range 20 {
		all = append(all[1:], all[0])
		changes, _, _ := diffCandidates(all, "svc", "v1", "v2")
		if got := listedAs(changes); !slices.Equal(got, want) {
			t.Fatalf("order %d:\n  %s\nwant\n  %s", i, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
	}
}

// A page boundary during a write can list one entity twice.
//
// spec: version-change-detection / A version diff compares a symbol only with itself
func TestVersionDiffTakesAnEntityListedTwiceAsOne(t *testing.T) {
	get := []member{{"a-go-A-Get", "1"}}
	all := append(membersAt("v1", "golang", "method", "a.go", "Get", append(get, get...)), membersAt("v2", "golang", "method", "a.go", "Get", append(get, get...))...)
	if _, counts, _ := diffCandidates(all, "svc", "v1", "v2"); counts != (DiffCounts{Unchanged: 1}) {
		t.Fatalf("counts = %+v, want one unchanged", counts)
	}
}

// parsedSource is a project as ast-source publishes it.
type parsedSource struct{ org, platform, project string }

// parsed runs lang's parser over files (path to text) at version. The body
// hash is the entity's lines, so a moved but unedited symbol is unchanged.
func (s parsedSource) parsed(t *testing.T, lang, version string, files map[string]string) []candidate {
	t.Helper()
	dir := t.TempDir()
	parser, err := semsourceast.DefaultRegistry.CreateParser(lang, entityid.Authority{Org: s.org, Platform: s.platform}, storedSystem(s.project, version), dir)
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out []candidate
	for path, text := range files {
		result, err := parser.ParseFile(context.Background(), filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(text, "\n")
		for _, e := range result.Entities {
			e.Project, e.Version = s.project, version
			body := strings.Join(lines[max(e.StartLine-1, 0):min(e.EndLine, len(lines))], "\n")
			triples := append(e.Triples(), message.Triple{Subject: e.ID, Predicate: semsourceast.CodeBodyKey, Object: "code:" + body})
			if c, ok := candidateFromEntity(gtypes.EntityState{ID: e.ID, Triples: triples}); ok {
				out = append(out, c)
			}
		}
	}
	slices.SortFunc(out, func(a, b candidate) int { return cmp.Or(strings.Compare(a.name, b.name), strings.Compare(a.id, b.id)) })
	if len(out) == 0 {
		t.Fatalf("fixture: %s parsed no versioned entity", lang)
	}
	return out
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestVersionDiffComparesAMethodWhereverItsTypeIs(t *testing.T) {
	src := parsedSource{"acme", "semsource", "svc"}
	method := "package p\n\nfunc (A) Get() int { return 1 }\n\nfunc (B) Get() int { return 2 }\n"
	types := "package p\n\ntype A struct{}\n\ntype B struct{}\n"
	for _, tt := range []struct {
		name     string
		from, to map[string]string
	}{
		{"type in another file", map[string]string{"m.go": method, "t.go": types}, map[string]string{"m.go": method, "t.go": types}},
		{"type moved to another file", map[string]string{"m.go": method, "t.go": types}, map[string]string{"m.go": method, "u.go": types}},
		{"type declared once per build", map[string]string{"m.go": method, "t_linux.go": types, "t_darwin.go": types}, map[string]string{"m.go": method, "t_linux.go": types, "t_darwin.go": types}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			all := append(src.parsed(t, "go", "v1", tt.from), src.parsed(t, "go", "v2", tt.to)...)
			all = slices.DeleteFunc(all, func(c candidate) bool { return c.ctype != "method" })
			changes, counts, _ := diffCandidates(all, "svc", "v1", "v2")
			if want := (DiffCounts{Unchanged: 2}); counts != want {
				t.Fatalf("counts = %+v, want %+v; changes %+v", counts, want, changes)
			}
		})
	}
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestVersionDiffNeverMatchesAnotherTypesAlteredName(t *testing.T) {
	const (
		browser = "export class Browser { $(s: string) { return s } }\n"
		context = "export class BrowserContext { $(s: string) { return s } }\n"
		outer   = "export class A { static $() { return 1 } }\n"
		inner   = "export namespace A { export class staticHost { static $() { return 1 } } }\n"
	)
	studio := parsedSource{"studio", "browser-automation-prod-a1b2c3", "github.com/acme/browser-automation"}
	acme := parsedSource{"acme", "semsource-a1b2c3", "github.com/acme/analytics-platform"}
	for _, tt := range []struct {
		name          string
		src           parsedSource
		path          string
		atMain, atPin string
		onlyMain      int
		onlyPin       int
		unchanged     int
	}{
		{"deleted at pin", studio, "packages/browser-automation/src/integrations/webdriver/remote/commands/element/selectors/browser-element.ts", browser + context, browser, 1, 0, 1},
		{"deleted at main", studio, "packages/browser-automation/src/integrations/webdriver/remote/commands/element/selectors/browser-element.ts", browser, browser + context, 0, 1, 1},
		{"one each", studio, "packages/browser-automation/src/integrations/webdriver/remote/commands/element/selectors/browser-element.ts", context, browser, 1, 1, 0},
		{"a static one each", acme, strings.Repeat("d", 119) + ".ts", inner, outer, 1, 1, 0},
		{"a static one deleted at pin", acme, strings.Repeat("d", 119) + ".ts", outer + inner, outer, 1, 0, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			all := append(tt.src.parsed(t, "typescript", "main", map[string]string{tt.path: tt.atMain}),
				tt.src.parsed(t, "typescript", pin, map[string]string{tt.path: tt.atPin})...)
			all = slices.DeleteFunc(all, func(c candidate) bool { return c.ctype != "method" })
			for range 2 {
				slices.Reverse(all)
				_, counts, _ := diffCandidates(all, tt.src.project, "main", pin)
				if want := (DiffCounts{Removed: tt.onlyMain, Added: tt.onlyPin, Unchanged: tt.unchanged}); counts != want {
					t.Errorf("main to pin: counts = %+v, want %+v", counts, want)
				}
				_, counts, _ = diffCandidates(all, tt.src.project, pin, "main")
				if want := (DiffCounts{Added: tt.onlyMain, Removed: tt.onlyPin, Unchanged: tt.unchanged}); counts != want {
					t.Errorf("pin to main: counts = %+v, want %+v", counts, want)
				}
			}
		})
	}
}

// probeFiles has, for each parser, every form the end of its IDs can take.
var probeFiles = []struct{ lang, file, text string }{
	{"go", "x.go", "package p\n\ntype A struct{ Name string; É int }\ntype B struct{ Name string }\ntype _C[T any] struct{}\nfunc (A) _get() {}\nfunc (B) _get() {}\nfunc (*_C[T]) Get() {}\nfunc ________________z________________() {}\nfunc Run() {}\nconst _k = 1\nvar É = 2\ntype I interface{ M() }\ntype F func()\n"},
	{"python", "__init__.py", "_K = 1\ndef _f():\n    pass\nclass Pool:\n    def __init__(self):\n        pass\n    @property\n    def _connection(self):\n        return 1\n    @_connection.setter\n    def _connection(self, v):\n        pass\n    @_connection.deleter\n    def _connection(self):\n        pass\n    @property\n    def x(self):\n        return 1\n    @x.setter\n    def x(self, v):\n        pass\nclass Tool:\n    def __init__(self):\n        pass\n    @property\n    def _connection(self):\n        return 1\n    @_connection.setter\n    def _connection(self, v):\n        pass\n"},
	{"typescript", "+page.ts", "export class A {\n  #p = 1;\n  get _x() { return 1 }\n  set _x(v) {}\n  static _x() {}\n  static get $y() { return 1 }\n  $() {}\n  #q() {}\n  get #r() { return 1 }\n  [Symbol.iterator]() {}\n  'quo ted'() {}\n  constructor() {}\n}\nexport class B {\n  get _x() { return 1 }\n  set _x(v) {}\n  $() {}\n}\nnamespace $N { export function _f() {} export const c = 1 }\nexport function $f() {}\nexport const _k = 1\nexport let l = 2\nexport enum _E { A }\nexport interface $I { a: number }\nexport type _T = string\nexport const g = () => 1\n"},
	{"java", "X.java", "package p;\npublic class X {\n  int _a;\n  int $b;\n  X() {}\n  X(int i) {}\n  void $m(int a) {}\n  void $m(String a) {}\n  void é() {}\n  class _In { void m() {} }\n  interface _Itf { void n(); }\n  enum _E { P }\n  record _R(int a) {}\n}\n"},
	{"cpp", "x.cpp", "namespace _n {\nclass A { public: A(); ~A(); bool operator==(const A& o); int _v; };\nA::A() {}\nA::~A() {}\nbool A::operator==(const A& o) { return true; }\nint _f(int a) { return a; }\nint _f(long a) { return 1; }\ntemplate <typename T> T id(T t) { return t; }\nstruct _S { int a; };\nenum _E { Q };\n}\n"},
	{"c", "x.c", "#define _M 1\nstruct _s { int a; };\nenum _e { Q };\ntypedef int _t;\nstatic int _v = 1;\nint _f(int a) { return a; }\nint g(void) { return 1; }\n"},
	{"rust", "mod.rs", "struct _A;\nenum _E { Q }\npub trait Tr<T> { const _K: u8; fn _m(&self); }\nimpl<T> Tr<T> for _A { fn _m(&self) {} }\nimpl Tr<u8> for _A { fn _m(&self) {} }\nimpl _A { fn _m(&self) {} }\nimpl Tr<(u8, &'static str)> for Vec<_A> { fn _m(&self) {} }\nmod _n { fn _f() {} pub struct _A; impl _A { fn _m() {} } }\nfn r#match() {}\nfn é() {}\ntype _T = u8;\nstatic _S: u8 = 0;\n"},
	{"svelte", "+page.svelte", "<script lang=\"ts\">\n  export let _p = 1;\n  const $c = 2;\n  let { _q } = $props();\n  interface _I { a: number }\n  type $T = string;\n  function _f() {}\n  const h = () => 1;\n</script>\n<p>x</p>\n"},
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestCorrespondenceHoldsForEveryParsersIDs(t *testing.T) {
	versions := []string{"main", "v2.0.7-rc.1", pin}
	src := parsedSource{"acme", "semsource-a1b2c3", "github.com/acme/analytics-platform"}
	for _, probe := range probeFiles {
		t.Run(probe.lang, func(t *testing.T) {
			cutInOne := 0
			for length := 40; length <= 160; length += 8 {
				files := map[string]string{"_private/" + strings.Repeat("d", length) + "/" + probe.file: probe.text}
				// One letter per segment: no ID is cut, so whole[i] is the full
				// text of the symbol that every parse lists at place i.
				whole := parsedSource{"o", "p", "q"}.parsed(t, probe.lang, "v", files)
				for _, c := range whole {
					if len(c.id) >= 256 {
						t.Fatalf("fixture: %s is cut", c.id)
					}
				}
				place := map[string]int{} // ID -> symbol
				byVersion := make([][]candidate, len(versions))
				for v, version := range versions {
					byVersion[v] = src.parsed(t, probe.lang, version, files)
					if len(byVersion[v]) != len(whole) {
						t.Fatalf("fixture: %d and %d symbols", len(byVersion[v]), len(whole))
					}
				}
				for i, w := range whole {
					instance := strings.SplitN(w.id, ".", 6)[5]
					var ids []string
					for v, version := range versions {
						parts := strings.SplitN(w.id, ".", 6)
						id := entityid.Build(src.org, src.platform, storedSystem(src.project, version), parts[3], parts[4], instance)
						place[id] = i
						ids = append(ids, strings.SplitN(id, ".", 6)[5])
						if !slices.ContainsFunc(byVersion[v], func(c candidate) bool { return c.id == id }) {
							t.Fatalf("fixture: no %s", id)
						}
					}
					if ids[0] == instance && ids[2] != instance {
						cutInOne++
					}
					// A file's hash is its path's, and the path is in the key.
					if _, cut := entityid.UnderSystem(w.id, w.name, strings.Repeat("s", 200)); cut != "" && w.ctype != "file" {
						t.Errorf("the title %q does not explain the hash of the whole %s", w.name, w.id)
					}
				}
				for missing := range versions {
					for _, odd := range []int{0, 1} {
						var all []candidate
						members := map[int]int{}
						for v := range versions {
							for _, c := range byVersion[v] {
								if i := place[c.id]; v != missing || i%2 == odd {
									all = append(all, c)
									members[i]++
								}
							}
						}
						for _, group := range groupByCorrespondence(all) {
							i := place[group[0].id]
							for _, c := range group {
								if place[c.id] != i {
									t.Errorf("%s grouped with %s", c.id, group[0].id)
								}
							}
							if len(group) != members[i] {
								t.Errorf("%s: %d of its %d versions grouped", whole[i].id, len(group), members[i])
							}
						}
					}
				}
			}
			if cutInOne == 0 {
				t.Fatal("fixture: no ID is cut at one version only")
			}
		})
	}
}
