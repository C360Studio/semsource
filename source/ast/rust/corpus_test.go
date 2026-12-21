package rust

import (
	"context"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/source/ast"
)

// link is one call site and its target, "" when it got none.
type link struct {
	from         *ast.CodeEntity
	call, target string
}

// TestCorpusCounts reports what the parser links in a real checkout and fails
// on an edge to an ID nothing emitted. It reads and parses only. Run it with
// RUST_CORPUS=<checkout>; RUST_SAMPLE=<n> also lists n links drawn by a fixed
// seed, to check by hand.
// spec: code-call-graph / Rust calls link only where the path names the function
func TestCorpusCounts(t *testing.T) {
	root := os.Getenv("RUST_CORPUS")
	if root == "" {
		t.Skip("set RUST_CORPUS to a Rust checkout")
	}
	p := NewParser(testAuthority, "corpus", root)
	forms := map[string][2]int{}
	var links, unlinked []link
	p.onCall = func(from *ast.CodeEntity, form, text, target string) {
		n := forms[form]
		if target == "" {
			n[1]++
			if !strings.HasSuffix(form, "x.m()") {
				unlinked = append(unlinked, link{from, text, ""})
			}
		} else {
			n[0]++
			links = append(links, link{from, text, target})
		}
		forms[form] = n
	}

	kinds := map[ast.CodeEntityType]int{}
	byID := map[string]*ast.CodeEntity{}
	ix := index{t: t}
	files, tests := 0, 0
	ctx := ast.WithWalkScope(context.Background())
	start := time.Now()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || handler.IsDefaultExcludedDir(d.Name())) {
			return filepath.SkipDir
		}
		if d.IsDir() || filepath.Ext(path) != ".rs" {
			return nil
		}
		res, err := p.ParseFile(ctx, path)
		if err != nil {
			return err
		}
		files++
		ix.all = append(ix.all, res.Entities...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	broken := syntaxErrors(t, p, root)
	edges := map[string]int{}
	for _, e := range ix.all {
		if old := byID[e.ID]; old != nil {
			t.Errorf("%s emitted twice: %s:%d and %s:%d", e.ID, old.Path, old.StartLine, e.Path, e.StartLine)
		}
		byID[e.ID] = e
		kinds[e.Type]++
		if e.Test {
			tests++
		}
		edges["calls"] += len(e.Calls)
		edges["references"] += len(e.References)
		edges["implements"] += len(e.Implements)
	}
	ix.noDangling()

	t.Logf("%d files in %v, %d with a syntax error node; entities %v, %d marked test; edges %v",
		files, elapsed.Round(time.Millisecond), broken, kinds, tests, edges)
	names := make([]string, 0, len(forms))
	for f := range forms {
		names = append(names, f)
	}
	slices.Sort(names)
	for _, f := range names {
		t.Logf("%-18s linked %5d  not linked %5d", f, forms[f][0], forms[f][1])
	}
	var n int
	if _, err := fmt.Sscan(os.Getenv("RUST_SAMPLE"), &n); err == nil {
		listSample(t, n, links, unlinked, byID, ix)
	}
}

// listSample logs n links drawn by a fixed seed, then the calls left unlinked
// whose name some indexed function has: where a missing link would show.
func listSample(t *testing.T, n int, links, unlinked []link, byID map[string]*ast.CodeEntity, ix index) {
	rand.New(rand.NewSource(681)).Shuffle(len(links), func(i, j int) { links[i], links[j] = links[j], links[i] })
	for _, l := range links[:min(n, len(links))] {
		to := byID[l.target]
		t.Logf("%s:%d-%d %s: %s -> %s:%d %s", l.from.Path, l.from.StartLine, l.from.EndLine, l.from.Name, l.call, to.Path, to.StartLine, to.Signature)
	}
	callable := map[string]bool{}
	for _, e := range ix.all {
		callable[e.Name] = callable[e.Name] || e.Type == ast.TypeFunction || e.Type == ast.TypeMethod
	}
	misses := map[string]int{}
	for _, l := range unlinked {
		if callable[l.call[strings.LastIndexAny(l.call, ":.")+1:]] {
			misses[l.from.Path+" "+l.call]++
		}
	}
	for m, n := range misses {
		t.Logf("unlinked namesake: %3d %s", n, m)
	}
}

// syntaxErrors counts the files the grammar could not read in full.
func syntaxErrors(t *testing.T, p *Parser, root string) int {
	t.Helper()
	broken := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".rs" {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tree, err := p.parser.ParseCtx(context.Background(), nil, src)
		if err != nil {
			return err
		}
		defer tree.Close()
		if tree.RootNode().HasError() {
			broken++
			t.Logf("syntax error node in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return broken
}
