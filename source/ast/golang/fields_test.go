package golang

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// fieldFixture holds the shapes go-field-entities D1-D3 judge: an exported
// tagged field, unexported, embedded, blank and nested anonymous fields, two
// names on one line, a field sharing its line and name with its struct, and an
// outer and an inner field sharing a line and a name.
var fieldFixture = map[string]string{
	"go.mod": "module example.com/fc\n\ngo 1.22\n",
	"config/config.go": `package config

// Base is embedded.
type Base struct{ B int }

// Config is the config.
type Config struct {
	// SourceRoots is the allowlist.
	SourceRoots []string ` + "`json:\"source_roots\"`" + `
	secret      string
	Base
	_     int
	Inner struct{ X int }
	A, b  int // a pair
}

type T struct{ T int }

type Outer struct{ X int; Inner struct{ X int } }

type W struct{ Config }

type Box[V any] struct{ Val V }

type H struct{ Run func() int }
`,
	"config/use.go": `package config

func mcpConfig(cfg Config) []string { return cfg.SourceRoots }

func newConfig(r []string) Config { return Config{SourceRoots: r} }

func wrap(w W) []string { return w.SourceRoots }

func box(b Box[string]) string { return b.Val }

func read(x T) int { return x.T }

func getOuter(o Outer) int { return o.X }

func getInner(o Outer) int { return o.Inner.X }

func private(c Config) string { return c.secret }

func call(h H) int { return h.Run() }
`,
	"broken/broken.go": `package broken

type S struct{ F int }

func get(s S) int { return s.F + undefined }
`,
}

// The oracle: field IDs written out by hand from the documented shape
// <org>.<platform>.<system>.golang.field.<path>-<Struct>-<Field>.
const fieldIDPrefix = "acme.test-platform.proj.golang.field."

func fieldsOf(results []*ast.ParseResult) map[string]*ast.CodeEntity {
	out := map[string]*ast.CodeEntity{}
	for _, r := range results {
		for _, e := range r.Entities {
			if e.Type == ast.TypeField {
				out[e.ID] = e
			}
		}
	}
	return out
}

// spec: code-call-graph / Exported Go struct fields are entities
func TestFieldEntitiesForExportedNamedFields(t *testing.T) {
	root := writeModule(t, fieldFixture)
	results := parseModule(t, root)
	fields := fieldsOf(results)

	want := []string{
		"config-config-go-Base-B",
		"config-config-go-Config-SourceRoots",
		"config-config-go-Config-Inner",
		"config-config-go-Config-A",
		"config-config-go-T-T",
		"config-config-go-Outer-X",
		"config-config-go-Outer-Inner",
		"config-config-go-Box-Val",
		"config-config-go-H-Run",
		"broken-broken-go-S-F",
	}
	var got []string
	for id := range fields {
		got = append(got, id)
	}
	for i := range want {
		want[i] = fieldIDPrefix + want[i]
	}
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("field entities =\n%v\nwant\n%v", got, want)
	}

	sr := fields[fieldIDPrefix+"config-config-go-Config-SourceRoots"]
	if sr.Name != "SourceRoots" || sr.Signature != "SourceRoots []string" || sr.DocComment != "SourceRoots is the allowlist.\n" ||
		sr.StartLine != 9 || sr.NameColumn != 2 || sr.Path != "config/config.go" {
		t.Errorf("SourceRoots = name %q sig %q doc %q line %d col %d path %q", sr.Name, sr.Signature, sr.DocComment,
			sr.StartLine, sr.NameColumn, sr.Path)
	}
	if a := fields[fieldIDPrefix+"config-config-go-Config-A"]; a.DocComment != "a pair\n" || a.Signature != "A int" {
		t.Errorf("A = doc %q sig %q, want the line comment and \"A int\"", a.DocComment, a.Signature)
	}
	// Outer.X and the inner X share line 19; only the outer one has a node,
	// and Outer.Inner sits on the same line at its own column.
	ox, oi := fields[fieldIDPrefix+"config-config-go-Outer-X"], fields[fieldIDPrefix+"config-config-go-Outer-Inner"]
	if ox.StartLine != 19 || ox.NameColumn != 20 || oi.StartLine != 19 || oi.NameColumn != 27 {
		t.Errorf("Outer fields at %d:%d and %d:%d, want 19:20 and 19:27", ox.StartLine, ox.NameColumn, oi.StartLine, oi.NameColumn)
	}
	for _, r := range results {
		if r.Path != "config/config.go" {
			continue
		}
		for _, e := range r.Entities {
			if e.Type == ast.TypeField && e.ContainedBy != r.FileEntity.ID {
				t.Errorf("%s contained by %q, want its file", e.ID, e.ContainedBy)
			}
		}
	}
}

// spec: code-call-graph / Exported Go struct fields are entities
func TestFieldEntitiesLeaveOtherEntitiesUnchanged(t *testing.T) {
	root := writeModule(t, fieldFixture)
	results := parseModule(t, root)

	// Hand-listed from main before go-field-entities: every non-field entity
	// of config/config.go and its references and embeds.
	const p = "acme.test-platform.proj.golang."
	want := map[string][2][]string{
		p + "file.config-config-go":          {nil, nil},
		p + "struct.config-config-go-Base":   {{"builtin:int"}, nil},
		p + "struct.config-config-go-Config": {{"builtin:string", "builtin:string", "builtin:int", "builtin:struct", "builtin:int"}, {p + "struct.config-config-go-Base"}},
		p + "struct.config-config-go-T":      {{"builtin:int"}, nil},
		p + "struct.config-config-go-Outer":  {{"builtin:int", "builtin:struct"}, nil},
		p + "struct.config-config-go-W":      {nil, {p + "struct.config-config-go-Config"}},
		p + "struct.config-config-go-Box":    {nil, nil},
		p + "struct.config-config-go-H":      {{"builtin:func"}, nil},
	}
	got := map[string][2][]string{}
	for _, r := range results {
		if r.Path != "config/config.go" {
			continue
		}
		for _, e := range r.Entities {
			if e.Type != ast.TypeField {
				got[e.ID] = [2][]string{e.References, e.Embeds}
			}
		}
	}
	if len(got) != len(want) {
		t.Fatalf("non-field entities = %v, want %v", got, want)
	}
	for id, w := range want {
		g, ok := got[id]
		if !ok || !slices.Equal(g[0], w[0]) || !slices.Equal(g[1], w[1]) {
			t.Errorf("%s: references, embeds = %v, want %v", id, g, w)
		}
	}
}

// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckLinksFieldUsesByExactPosition(t *testing.T) {
	needGo(t)
	root := writeModule(t, fieldFixture)
	results := parseModule(t, root)
	if f := checkModule(t, root, results); len(f) != 1 || f[0].Reason == "" {
		t.Fatalf("failures = %v, want broken's only", f)
	}

	const p = "acme.test-platform.proj.golang."
	fn := func(name string) string { return p + "function.config-use-go-" + name }
	st := func(name string) string { return p + "struct.config-config-go-" + name }
	fd := func(s, f string) string { return fieldIDPrefix + "config-config-go-" + s + "-" + f }
	cases := []struct {
		src  string
		want []string
	}{
		{fn("mcpConfig"), []string{st("Config"), fd("Config", "SourceRoots")}},
		{fn("newConfig"), []string{st("Config"), fd("Config", "SourceRoots")}},
		{fn("wrap"), []string{st("W"), fd("Config", "SourceRoots")}},
		{fn("box"), []string{st("Box"), fd("Box", "Val")}},
		// The field T.T shares file, line and name with the type T: both link.
		{fn("read"), []string{st("T"), fd("T", "T")}},
		// The outer X links; the inner X, on the same line, links nothing, and
		// the Inner selector links Outer.Inner.
		{fn("getOuter"), []string{st("Outer"), fd("Outer", "X")}},
		{fn("getInner"), []string{st("Outer"), fd("Outer", "Inner")}},
		{fn("private"), []string{st("Config")}},
		// A call through a func-typed field uses the field; it calls nothing.
		{fn("call"), []string{st("H"), fd("H", "Run")}},
	}
	for _, tc := range cases {
		e := entityByID(results, tc.src)
		if e == nil {
			t.Fatalf("no entity %s", tc.src)
		}
		got := slices.Clone(e.Uses)
		slices.Sort(got)
		want := slices.Clone(tc.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: Uses = %v, want %v", tc.src, got, want)
		}
		if len(e.Calls) != 0 {
			t.Errorf("%s: Calls = %v, want none", tc.src, e.Calls)
		}
	}

	// A field of a package that does not type-check keeps its node and gains
	// no dependent.
	f := fieldIDPrefix + "broken-broken-go-S-F"
	if entityByID(results, f) == nil {
		t.Fatalf("no field entity %s", f)
	}
	for _, r := range results {
		for _, e := range r.Entities {
			if slices.Contains(e.Uses, f) || slices.Contains(e.Calls, f) {
				t.Errorf("%s links the unchecked field %s", e.ID, f)
			}
			if e.Type == ast.TypeField && len(e.Uses)+len(e.Calls)+len(e.References)+len(e.Embeds) != 0 {
				t.Errorf("field %s has outgoing edges", e.ID)
			}
		}
	}
}

// A watch re-check holds only the edited package's results; fields of other
// files reach it through CheckConfig.Decls with their name columns, so a use
// still matches by exact position (go-field-entities D3).
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckLinksFieldUsesThroughDeclIndex(t *testing.T) {
	needGo(t)
	root := writeModule(t, fieldFixture)
	results := parseModule(t, root)
	var use, others []*ast.ParseResult
	for _, r := range results {
		if r.Path == "config/use.go" {
			use = append(use, r)
		} else {
			others = append(others, r)
		}
	}
	Check(context.Background(), CheckConfig{Root: root, Loads: []CheckLoad{{Dir: root, Pattern: "./config"}},
		Decls: DeclsOf(others)}, use)

	const p = "acme.test-platform.proj.golang."
	for src, want := range map[string]string{
		"read":     fieldIDPrefix + "config-config-go-T-T",
		"getOuter": fieldIDPrefix + "config-config-go-Outer-X",
		"getInner": fieldIDPrefix + "config-config-go-Outer-Inner",
	} {
		e := entityByID(use, p+"function.config-use-go-"+src)
		if e == nil || !slices.Contains(e.Uses, want) {
			t.Errorf("%s: Uses = %v, want %s", src, e.Uses, want)
		}
		if src == "getInner" && slices.Contains(e.Uses, fieldIDPrefix+"config-config-go-Outer-X") {
			t.Errorf("getInner links the outer X: %v", e.Uses)
		}
	}
}

// fieldOwnerFixture puts the field owners in their own package, with X at
// column 1, so a load that reads config from export data would see synthetic
// columns (#722 review 1, finding 1).
var fieldOwnerFixture = map[string]string{
	"go.mod": "module example.com/fo\n\ngo 1.22\n",
	"config/config.go": `package config

type Config struct{ SourceRoots []string }

type Outer struct {
X int; Inner struct{ X int }
}
`,
	"use/use.go": `package use

import "example.com/fo/config"

func roots(c config.Config) []string { return c.SourceRoots }

func outer(o config.Outer) int { return o.X }

func inner(o config.Outer) int { return o.Inner.X }
`,
}

// splitResults is results split into the file rel and the rest.
func splitResults(results []*ast.ParseResult, rel string) (picked, rest []*ast.ParseResult) {
	for _, r := range results {
		if r.Path == rel {
			picked = append(picked, r)
		} else {
			rest = append(rest, r)
		}
	}
	return picked, rest
}

// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckFieldUsesMatchOnlyOwnersLoadedFromSource(t *testing.T) {
	needGo(t)
	const p = "acme.test-platform.proj.golang."
	fd := func(s, f string) string { return fieldIDPrefix + "config-config-go-" + s + "-" + f }
	fn := func(name string) string { return p + "function.use-use-go-" + name }
	for _, tc := range []struct {
		name string
		load CheckLoad
		want map[string][]string
	}{
		// The watch re-check before the fix: config only from export data.
		// No field matches, and none is mis-targeted.
		{"owner from export data", CheckLoad{Pattern: "./use"}, map[string][]string{
			"roots": nil, "outer": nil, "inner": nil}},
		// recheckLoad's load: the owner's package loaded from source beside it.
		{"owner from source", CheckLoad{Pattern: "./use", Also: []string{"./config"}}, map[string][]string{
			"roots": {fd("Config", "SourceRoots")}, "outer": {fd("Outer", "X")}, "inner": {fd("Outer", "Inner")}}},
	} {
		root := writeModule(t, fieldOwnerFixture)
		use, others := splitResults(parseModule(t, root), "use/use.go")
		tc.load.Dir = root
		Check(context.Background(), CheckConfig{Root: root, Loads: []CheckLoad{tc.load}, Decls: DeclsOf(others)}, use)
		for src, want := range tc.want {
			e := entityByID(use, fn(src))
			var got []string
			for _, u := range e.Uses {
				if strings.HasPrefix(u, fieldIDPrefix) {
					got = append(got, u)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s field uses = %v, want %v", tc.name, src, got, want)
			}
		}
	}
}

// lineDirectiveFixture moves Outer's line with a //line directive, so the
// adjusted positions of the outer and inner X are the same 40:1 (#722 review
// 1, finding 2); the readers sit in their own file, so the DeclIndex path is
// exercised too.
var lineDirectiveFixture = map[string]string{
	"go.mod":       "module example.com/ld\n\ngo 1.22\n",
	"demo/demo.go": "package demo\n\n//line demo.go:40\ntype Outer struct{ X int; Inner struct{ X int } }\n",
	"demo/read.go": `package demo

func outer(o Outer) int { return o.X }

func inner(o Outer) int { return o.Inner.X }
`,
}

// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckFieldUsesIgnoreLineDirectives(t *testing.T) {
	needGo(t)
	const p = "acme.test-platform.proj.golang."
	ox, oi := fieldIDPrefix+"demo-demo-go-Outer-X", fieldIDPrefix+"demo-demo-go-Outer-Inner"
	want := map[string][]string{"outer": {ox}, "inner": {oi}}
	for _, path := range []string{"whole pass", "decl index"} {
		root := writeModule(t, lineDirectiveFixture)
		results := parseModule(t, root)
		cfg := CheckConfig{Root: root, Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}
		checked := results
		if path == "decl index" {
			read, others := splitResults(results, "demo/read.go")
			cfg.Decls, checked = DeclsOf(others), read
		}
		Check(context.Background(), cfg, checked)
		for src, w := range want {
			e := entityByID(results, p+"function.demo-read-go-"+src)
			var got []string
			for _, u := range e.Uses {
				if strings.HasPrefix(u, fieldIDPrefix) {
					got = append(got, u)
				}
			}
			if !slices.Equal(got, w) {
				t.Errorf("%s: %s field uses = %v, want %v", path, src, got, w)
			}
		}
	}
}

// spec: code-call-graph / Exported Go struct fields are entities
func TestFieldEntitiesThroughParenthesesKeepLiteralSignatures(t *testing.T) {
	needGo(t)
	root := writeModule(t, map[string]string{
		"go.mod": "module example.com/pp\n\ngo 1.22\n",
		"pp/pp.go": "package pp\n\ntype P (struct{ Value int })\n\ntype Q = (struct{ W int })\n\n" +
			"type S struct {\n\tF [len(\"a  b\")]int\n\tG [len(`x  y`)]int\n}\n\n" +
			"func pv(p P) int { return p.Value }\n\nfunc qw(q Q) int { return q.W }\n",
	})
	results := parseModule(t, root)
	fields := fieldsOf(results)
	for id, sig := range map[string]string{
		"pp-pp-go-P-Value": "Value int",
		"pp-pp-go-Q-W":     "W int",
		"pp-pp-go-S-F":     `F [len("a  b")]int`,
		"pp-pp-go-S-G":     "G [len(`x  y`)]int",
	} {
		e := fields[fieldIDPrefix+id]
		if e == nil || e.Signature != sig {
			t.Errorf("%s: entity %v, want signature %q", id, e, sig)
		}
	}
	if f := checkModule(t, root, results); len(f) != 0 {
		t.Fatalf("failures = %v", f)
	}
	const p = "acme.test-platform.proj.golang.function.pp-pp-go-"
	for src, want := range map[string]string{"pv": fieldIDPrefix + "pp-pp-go-P-Value", "qw": fieldIDPrefix + "pp-pp-go-Q-W"} {
		if e := entityByID(results, p+src); e == nil || !slices.Contains(e.Uses, want) {
			t.Errorf("%s: Uses = %v, want %s", src, e.Uses, want)
		}
	}
}

// fieldUses is e's uses that name a field entity.
func fieldUses(e *ast.CodeEntity) []string {
	var out []string
	for _, u := range e.Uses {
		if strings.HasPrefix(u, fieldIDPrefix) {
			out = append(out, u)
		}
	}
	return out
}

// checkUse runs one load over a fresh parse of root, as ast-source's loads
// give it: a seed or sweep ("./..." with the field owner beside it, as
// moduleLoads gives) or a watch re-check of ./use with the owner beside it
// (recheckLoad), and returns use.Read's field uses. mod is the module
// directory under root ("" for root), owner the owner's directory in it.
// exportOnly leaves the owner out of Also.
func checkUse(t *testing.T, root, mod, owner string, recheck, exportOnly bool) []string {
	t.Helper()
	results := parseModule(t, root)
	dir := filepath.Join(root, mod)
	also := []string{"./" + owner}
	if exportOnly {
		also = nil
	}
	cfg := CheckConfig{Root: root, Loads: []CheckLoad{{Dir: dir, Pattern: "./...", Also: also}}}
	checked := results
	useRel := filepath.ToSlash(filepath.Join(mod, "use/use.go"))
	if recheck {
		use, others := splitResults(results, useRel)
		cfg.Loads = []CheckLoad{{Dir: dir, Pattern: "./use", Also: also}}
		cfg.Decls, checked = DeclsOf(others), use
	}
	Check(context.Background(), cfg, checked)
	for _, r := range results {
		if r.Path != useRel {
			continue
		}
		for _, e := range r.Entities {
			if e.Name == "Read" {
				return fieldUses(e)
			}
		}
	}
	t.Fatal("no Read entity")
	return nil
}

// fieldIDOf is the ID the parser minted for the field name in the file rel.
func fieldIDOf(t *testing.T, root, rel, name string) string {
	t.Helper()
	for _, r := range parseModule(t, root) {
		if r.Path != rel {
			continue
		}
		for _, e := range r.Entities {
			if e.Type == ast.TypeField && e.Name == name {
				return e.ID
			}
		}
	}
	t.Fatalf("no field %s in %s", name, rel)
	return ""
}

// A field of a package that failed type checking, in its own files or only in
// its test variant, has no incoming checked edge on a seed or a re-check, and
// gains it once the error is fixed (#722 review 2, finding 2).
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckFieldOfAFailedPackageHasNoIncomingEdge(t *testing.T) {
	needGo(t)
	const good = "package config\n\ntype Config struct{ SourceRoots []string }\n"
	field := fieldIDPrefix + "config-config-go-Config-SourceRoots"
	for _, tc := range []struct{ name, file, src string }{
		{"error in the package", "config/bad.go", "package config\n\nfunc Bad(c Config) int { return len(c.SourceRoots) + missing }\n"},
		{"error in its test variant", "config/config_test.go", "package config\n\nvar _ = missing\n"},
	} {
		root := writeModule(t, map[string]string{
			"go.mod":           "module example.com/fe\n\ngo 1.22\n",
			"config/config.go": good,
			tc.file:            tc.src,
			"use/use.go":       "package use\n\nimport \"example.com/fe/config\"\n\nfunc Read(c config.Config) []string { return c.SourceRoots }\n",
		})
		for _, recheck := range []bool{false, true} {
			if got := checkUse(t, root, "", "config", recheck, false); len(got) != 0 {
				t.Errorf("%s, recheck %v: field uses %v, want none", tc.name, recheck, got)
			}
		}
		if err := os.Remove(filepath.Join(root, tc.file)); err != nil {
			t.Fatal(err)
		}
		for _, recheck := range []bool{false, true} {
			if got := checkUse(t, root, "", "config", recheck, false); !slices.Equal(got, []string{field}) {
				t.Errorf("%s fixed, recheck %v: field uses %v, want %s", tc.name, recheck, got, field)
			}
		}
	}
}

// A field owner the go command's ./... skips (testdata/, a _ directory) is
// loaded from source beside ./... on a seed and a sweep as on an importer's
// re-check, so all three give the same edge; left out of the load (export data
// only), it gives none on any (#722 review 2, finding 1; judge ruling on review
// 3). A normal owner behaves the same.
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckFieldUsesAgreeBetweenSeedAndRecheck(t *testing.T) {
	needGo(t)
	for _, owner := range []string{"config", "testdata/config", "_config"} {
		root := writeModule(t, map[string]string{
			"go.mod":             "module example.com/sw\n\ngo 1.22\n",
			owner + "/config.go": "package config\n\ntype Config struct{ SourceRoots []string }\n",
			"use/use.go": "package use\n\nimport \"example.com/sw/" + owner + "\"\n\n" +
				"func Read(c config.Config) []string { return c.SourceRoots }\n",
		})
		want := []string{fieldIDOf(t, root, owner+"/config.go", "SourceRoots")}
		for _, exportOnly := range []bool{false, true} {
			if exportOnly && owner == "config" {
				continue // ./... itself loads an ordinary owner from source
			}
			w := want
			if exportOnly {
				w = nil
			}
			for i, recheck := range []bool{false, true, false} { // seed, importer edit, sweep
				if got := checkUse(t, root, "", owner, recheck, exportOnly); !slices.Equal(got, w) {
					t.Errorf("%s export-only %v step %d: field uses %v, want %v", owner, exportOnly, i, got, w)
				}
			}
		}
	}
}

// A module whose go.mod sits below a directory ./... would skip from the watch
// root (_services/api) is an ordinary module to the go command: its field uses
// link on a seed, an importer's re-check and a sweep, as an ordinary control's
// do (judge ruling on #722 review 3). The IDs keep the watch-relative path (the
// leading _ is sanitized with its hash suffix, as for every entity).
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckFieldUsesInAModuleBelowASkippedLookingDirectory(t *testing.T) {
	needGo(t)
	for _, tc := range []struct{ mod, want string }{
		{"_services/api", fieldIDPrefix + "services-api-config-config-go-f8e3475b-Config-SourceRoots"},
		{"services/api", fieldIDPrefix + "services-api-config-config-go-Config-SourceRoots"},
	} {
		root := writeModule(t, map[string]string{
			tc.mod + "/go.mod":           "module example.com/api\n\ngo 1.22\n",
			tc.mod + "/config/config.go": "package config\n\ntype Config struct{ SourceRoots []string }\n",
			tc.mod + "/use/use.go": "package use\n\nimport \"example.com/api/config\"\n\n" +
				"func Read(c config.Config) []string { return c.SourceRoots }\n",
		})
		if got := fieldIDOf(t, root, tc.mod+"/config/config.go", "SourceRoots"); got != tc.want {
			t.Fatalf("%s: field ID %s, want %s", tc.mod, got, tc.want)
		}
		for i, recheck := range []bool{false, true, false} { // seed, importer edit, sweep
			if got := checkUse(t, root, tc.mod, "config", recheck, false); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("%s step %d: field uses %v, want %s", tc.mod, i, got, tc.want)
			}
		}
	}
}

// entityNamed is the entity named name in the file rel.
func entityNamed(t *testing.T, results []*ast.ParseResult, rel, name string) *ast.CodeEntity {
	t.Helper()
	for _, r := range results {
		if r.Path != rel {
			continue
		}
		for _, e := range r.Entities {
			if e.Name == name && e.Type != ast.TypeFile {
				return e
			}
		}
	}
	t.Fatalf("no %s in %s", name, rel)
	return nil
}

// A package loaded beside ./... only to find field owners gets normal checked
// edges: an implementer elsewhere links its interface, and its own functions
// are checked (owner ruling on #722 review 4: "#722: allow the extra correct
// links"). The field use stays.
// spec: code-call-graph / Exported Go struct fields are entities
func TestFieldOwnerLoadedBesideTheWildcardGetsCheckedEdges(t *testing.T) {
	needGo(t)
	root := writeModule(t, map[string]string{
		"go.mod": "module example.com/demo\n\ngo 1.22\n",
		"testdata/config/config.go": "package config\n\ntype Config struct{ SourceRoots []string }\n\n" +
			"type Doer interface{ Do() }\n\nconst K = 42\n\nfunc Read() int { return K }\n",
		"use/use.go": "package use\n\nimport \"example.com/demo/testdata/config\"\n\ntype Impl struct{}\n\n" +
			"func (Impl) Do() {}\n\nfunc Roots(c config.Config) []string { return c.SourceRoots }\n",
	})
	results := parseModule(t, root)
	Check(context.Background(), CheckConfig{Root: root, Loads: []CheckLoad{
		{Dir: root, Pattern: "./...", Also: []string{"./testdata/config"}}}}, results)

	const cfg = "testdata/config/config.go"
	doer, k := entityNamed(t, results, cfg, "Doer").ID, entityNamed(t, results, cfg, "K").ID
	if impl := entityNamed(t, results, "use/use.go", "Impl"); !slices.Contains(impl.Implements, doer) {
		t.Errorf("Impl implements %v, want %s", impl.Implements, doer)
	}
	if read := entityNamed(t, results, cfg, "Read"); read.Provider != ast.ProviderChecked || !slices.Contains(read.Uses, k) {
		t.Errorf("Read provider %q uses %v, want checked with %s", read.Provider, read.Uses, k)
	}
	want := []string{fieldIDPrefix + "testdata-config-config-go-Config-SourceRoots"}
	if got := fieldUses(entityNamed(t, results, "use/use.go", "Roots")); !slices.Equal(got, want) {
		t.Errorf("Roots field uses %v, want %v", got, want)
	}
}
