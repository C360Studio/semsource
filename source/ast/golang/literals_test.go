package golang

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
		"}\n\n" +
		"func (T) M() string { return \"m\" }\n\n" +
		"var a, b = \"x\", \"y\"\n\n" +
		"var c, d = pair(\"both\")\n\n" +
		"const K = \"graph.query.entity\"\n\n" +
		"func pair(s string) (string, string) { return s, s }\n"
	got := parseLiterals(t, code)

	var want64 []string
	for i := range 64 {
		want64 = append(want64, fmt.Sprintf("v%02d", i))
	}
	cases := map[string][]string{
		"F":    {"a.b", "c d"},
		"Big":  want64,
		"T":    {`json:"index_interval"`, `schema:"type:string"`, `yaml:"c"`},
		"M":    {"m"},
		"a":    {"x"},
		"b":    {"y"},
		"c":    {"both"},
		"d":    {"both"},
		"K":    {"graph.query.entity"},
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
	kept, dropped := ast.BoundLiterals([]string{"a", "a", "", strings.Repeat("x", 201), "b"})
	if !slices.Equal(kept, []string{"a", "b"}) || dropped != 2 {
		t.Errorf("kept %q dropped %d, want [a b] and 2", kept, dropped)
	}
}
