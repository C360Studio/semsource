package golang

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/source/ast"
)

// parseLiterals parses code as one file and returns each named entity's
// recorded literals, read back from its emitted triples.
func parseLiterals(t *testing.T, code string) map[string][]string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "lits.go")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := NewParser(testAuthority("acme"), "test", dir).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, e := range res.Entities {
		if e == res.FileEntity {
			continue
		}
		var vals []string
		for _, tr := range e.Triples() {
			if strings.HasPrefix(tr.Predicate, ast.CodeLiteralPrefix) {
				vals = append(vals, tr.Object.(string))
			}
		}
		got[e.Name] = vals
	}
	return got
}

// TestGoLiterals pins what each Go declaration records (go-literal-search D2).
// Expected values are hand-written literals.
// spec: code-reference-resolution / Go symbols record their string literals and struct tags
func TestGoLiterals(t *testing.T) {
	long := strings.Repeat("z", 201)
	var many []string
	for i := range 70 {
		many = append(many, fmt.Sprintf("%q", fmt.Sprintf("v%02d", i)))
	}
	code := "package p\n\n" +
		"func F() { _ = \"a.b\"; _ = \"a.b\"; _ = `c d`; _ = \"\" }\n\n" +
		"func Big() { _ = \"" + long + "\"; _ = []string{" + strings.Join(many, ", ") + "} }\n\n" +
		"type T struct {\n" +
		"\tA int `json:\"index_interval,omitempty\" schema:\"type:string\"`\n" +
		"\tB int `json:\"-\"`\n" +
		"\tC int `json:\",omitempty\" yaml:\"c\"`\n" +
		"\tD int `json:\"index_interval\"`\n" +
		"\tE int `schema:\"one\\\"two,opt\" yaml:\"back\\\\slash\"`\n" +
		"}\n\n" +
		"func (T) M() string { return \"m\" }\n\n" +
		"var a, b = \"x\", \"y\"\n\n" +
		"var c, d = pair(\"both\")\n\n" +
		"const K = \"graph.query.entity\"\n\n" +
		"const Bin = \"\\x81\\xb1\"\n\n" +
		"const Rep = \"\\uFFFD\\uFFFD\"\n\n" +
		"var V [len(\"size\")]byte\n\n" +
		"var g, h [len(\"ty\")]string = [2]string{\"g1\"}, [2]string{\"h1\"}\n\n" +
		"var S struct {\n\tX int `json:\"x\"`\n}\n\n" +
		"func pair(s string) (string, string) { return s, s }\n"
	got := parseLiterals(t, code)

	var want64 []string
	for i := range 64 {
		want64 = append(want64, fmt.Sprintf("v%02d", i))
	}
	cases := map[string][]string{
		"F":    {"a.b", "c d"},
		"Big":  want64,
		"T":    {`json:"index_interval"`, `schema:"type:string"`, `yaml:"c"`, `schema:"one\"two"`, `yaml:"back\\slash"`},
		"M":    {"m"},
		"a":    {"x"},
		"b":    {"y"},
		"c":    {"both"},
		"d":    {"both"},
		"K":    {"graph.query.entity"},
		"Bin":  nil,
		"Rep":  {"\uFFFD\uFFFD"},
		"V":    {"size"},
		"g":    {"ty", "g1"},
		"h":    {"ty", "h1"},
		"S":    nil,
		"pair": nil,
	}
	for name, want := range cases {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s records %q, want %q", name, got[name], want)
		}
	}
	for _, raw := range []string{`json:"index_interval,omitempty" schema:"type:string"`, `json:"-"`, "-"} {
		if slices.Contains(got["T"], raw) {
			t.Errorf("T records %q; raw and ignored tags must not be recorded", raw)
		}
	}
}

// TestBoundLiterals checks dedupe before the cap: a repeated value does not
// use up a slot, and the drop count names distinct values left out.
// spec: code-reference-resolution / Go symbols record their string literals and struct tags
func TestBoundLiterals(t *testing.T) {
	kept, dropped := ast.BoundLiterals([]string{"a", "a", "", strings.Repeat("x", 201), "\x81\xb1", "b"})
	if !slices.Equal(kept, []string{"a", "b"}) || dropped != 3 {
		t.Errorf("kept %q dropped %d, want [a b] and 3", kept, dropped)
	}
}

// TestLiteralTriplesSurviveJSON pins that a literal reaches the graph as the
// same text and never as an edge: an entity-ID-shaped literal stays a string
// (xsd:string), and a genuine replacement-character string and an escaped tag
// name keep their bytes through the JSON the graph stores.
// spec: code-reference-resolution / Go symbols record their string literals and struct tags
func TestLiteralTriplesSurviveJSON(t *testing.T) {
	code := "package p\n\n" +
		"const E = \"acme.platform.repo.golang.function.Target\"\n\n" +
		"const R = \"\\uFFFD\"\n\n" +
		"type T struct {\n\tA int `schema:\"one\\\"two\"`\n}\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "lits.go")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := NewParser(testAuthority("acme"), "test", dir).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, e := range res.Entities {
		for _, tr := range e.Triples() {
			if !strings.HasPrefix(tr.Predicate, ast.CodeLiteralPrefix) {
				continue
			}
			raw, err := json.Marshal(tr)
			if err != nil {
				t.Fatal(err)
			}
			var back message.Triple
			if err := json.Unmarshal(raw, &back); err != nil {
				t.Fatal(err)
			}
			if back.Object != tr.Object || back.IsRelationship() {
				t.Errorf("literal %q came back as %q (relationship %v)", tr.Object, back.Object, back.IsRelationship())
			}
			seen = append(seen, back.Object.(string))
		}
	}
	slices.Sort(seen)
	if want := []string{"acme.platform.repo.golang.function.Target", `schema:"one\"two"`, "\uFFFD"}; !slices.Equal(seen, want) {
		t.Errorf("literals %q, want %q", seen, want)
	}
}
