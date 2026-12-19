package rust

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
)

var testAuthority = entityid.Authority{Org: "acme", Platform: "test"}

// tree is a source: root-relative path → content.
type tree map[string]string

func (tr tree) write(t *testing.T, root string) {
	t.Helper()
	for rel, content := range tr {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// index is every entity of a parsed source.
type index struct {
	t   *testing.T
	all []*ast.CodeEntity
}

// parseAll parses every .rs file under root in one walk, in the given order.
func parseAll(t *testing.T, p *Parser, root string, reverse bool) index {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".rs") {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if reverse {
		slices.Reverse(files)
	}
	ctx := ast.WithWalkScope(context.Background())
	ix := index{t: t}
	for _, f := range files {
		res, err := p.ParseFile(ctx, f)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		ix.all = append(ix.all, res.Entities...)
	}
	return ix
}

func parseTree(t *testing.T, tr tree) index {
	t.Helper()
	root := t.TempDir()
	tr.write(t, root)
	return parseAll(t, NewParser(testAuthority, "proj", root), root, false)
}

// get finds one entity by "path#Name", or "path#Name@line" when a name repeats.
func (ix index) get(ref string) *ast.CodeEntity {
	ix.t.Helper()
	path, name, _ := strings.Cut(ref, "#")
	name, line, hasLine := strings.Cut(name, "@")
	var hit *ast.CodeEntity
	for _, e := range ix.all {
		if e.Path != filepath.FromSlash(path) || e.Name != name || e.Type == ast.TypeFile {
			continue
		}
		if hasLine && line != itoa(e.StartLine) {
			continue
		}
		if hit != nil {
			ix.t.Fatalf("%s names more than one entity; add @line", ref)
		}
		hit = e
	}
	if hit == nil {
		ix.t.Fatalf("no entity %s", ref)
	}
	return hit
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// wantCalls checks that from calls exactly the named definitions, by the ID
// each definition itself emitted.
func (ix index) wantCalls(from string, to ...string) {
	ix.t.Helper()
	want := []string{}
	for _, ref := range to {
		want = append(want, ix.get(ref).ID)
	}
	got := slices.Clone(ix.get(from).Calls)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		ix.t.Errorf("%s calls\n  %v\nwant\n  %v", from, got, want)
	}
}

// noDangling checks that every edge names an entity the parse emitted.
func (ix index) noDangling() {
	ix.t.Helper()
	ids := map[string]bool{}
	for _, e := range ix.all {
		ids[e.ID] = true
	}
	for _, e := range ix.all {
		for _, to := range slices.Concat(e.Calls, e.References, e.Implements, e.Contains) {
			if !ids[to] {
				ix.t.Errorf("%s has an edge to %s, which nothing emitted", e.ID, to)
			}
		}
	}
}
