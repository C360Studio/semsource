package golang

import (
	"bufio"
	"context"
	"flag"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The function-parity test pins go-method-call-edges review round 9: function-
// kind calls resolve exactly as base 8bb2e46 does. testdata/function_parity.golden
// is base's answer, recorded from base, never written by hand:
//
//	git worktree add /tmp/base 8bb2e46
//	cp source/ast/golang/function_parity_test.go \
//	   source/ast/golang/function_parity_trees_test.go /tmp/base/source/ast/golang/
//	(cd /tmp/base && go test ./source/ast/golang/ -run TestFunctionParity -update-parity)
//	cp /tmp/base/source/ast/golang/testdata/function_parity.golden source/ast/golang/testdata/
//
// Both files use only what base also has. For every function entity of every
// tree in parityTrees, over function IDs and `external:` markers as sets:
//   - head minus base is empty;
//   - base minus head lies within callNameToEntityID(Sel) over the entity's
//     calls whose receiver is not a bare identifier: the bare-name fallback
//     the approved D6 removes (a.b.M() is a method call, never package M).
//
// One recorded answer was wrong and is excepted by literal (parityFixes).

// parityFixes are the base answers a ruled change corrects, by tree and
// entity: base's target may be missing and the replacement present, nothing
// else. go-local-fallback-honours-replace D3 (#641): the caller replaces
// example.org/probe/sub with ./actual-dep, so sub/sub.go's F is not the callee.
var parityFixes = map[string]struct{ base, head string }{
	"NestedModuleIsNotThisModule\tacme.test-platform.proj.golang.function.app-app-go-Use": {
		base: "acme.test-platform.proj.golang.function.sub-sub-go-F",
		head: "external:example.org/probe/sub.F",
	},
}

var updateParity = flag.Bool("update-parity", false, "record testdata/function_parity.golden (run on base 8bb2e46)")

const parityGolden = "testdata/function_parity.golden"

// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestFunctionParity(t *testing.T) {
	var lines []string
	allowed := map[string]map[string]bool{} // "tree\tentity" -> D6-removable targets
	got := map[string]map[string]bool{}     // "tree\tentity" -> targets
	names := make([]string, 0, len(parityTrees))
	for name := range parityTrees {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		root := writeParityTree(t, parityTrees[name])
		p := NewParser(testAuthority("acme"), "proj", root)
		rels := make([]string, 0, len(parityTrees[name]))
		for rel, src := range parityTrees[name] {
			if strings.HasSuffix(rel, ".go") && !strings.HasPrefix(src, "->") {
				rels = append(rels, rel)
			}
		}
		sort.Strings(rels)
		for _, rel := range rels {
			res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("%s: parse %s: %v", name, rel, err)
			}
			chains := nonIdentSelectorCalls(t, filepath.Join(root, rel))
			for _, e := range res.Entities {
				key := name + "\t" + e.ID
				for _, c := range e.Calls {
					if strings.Contains(c, ".golang.function.") || strings.HasPrefix(c, "external:") {
						if got[key] == nil {
							got[key] = map[string]bool{}
						}
						got[key][c] = true
						lines = append(lines, key+"\t"+c)
					}
				}
				for _, ch := range chains {
					if ch.line >= e.StartLine && ch.line <= e.EndLine {
						if allowed[key] == nil {
							allowed[key] = map[string]bool{}
						}
						allowed[key][p.callNameToEntityID(ch.sel, rel)] = true
					}
				}
			}
		}
	}
	sort.Strings(lines)
	if *updateParity {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(parityGolden, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	base := readParityGolden(t)
	for key, targets := range got {
		for c := range targets {
			if !base[key][c] && !(parityFixes[key].head == c && base[key][parityFixes[key].base]) {
				t.Errorf("%s: function target %s, which base never emitted", key, c)
			}
		}
	}
	for key, targets := range base {
		for c := range targets {
			if !got[key][c] && !allowed[key][c] && !(parityFixes[key].base == c && got[key][parityFixes[key].head]) {
				t.Errorf("%s: base's function target %s is missing and is not a D6 bare-name fallback", key, c)
			}
		}
	}
}

type parityChain struct {
	line int
	sel  string
}

// nonIdentSelectorCalls lists the calls in abs whose callee is a selector on
// anything but a bare identifier (a.b.M(), f().M()), with their lines.
func nonIdentSelectorCalls(t *testing.T, abs string) []parityChain {
	t.Helper()
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, abs, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", abs, err)
	}
	var out []parityChain
	goast.Inspect(f, func(n goast.Node) bool {
		call, ok := n.(*goast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*goast.SelectorExpr); ok {
			if _, isIdent := sel.X.(*goast.Ident); !isIdent {
				out = append(out, parityChain{line: fset.Position(call.Pos()).Line, sel: sel.Sel.Name})
			}
		}
		return true
	})
	return out
}

func readParityGolden(t *testing.T) map[string]map[string]bool {
	t.Helper()
	f, err := os.Open(parityGolden)
	if err != nil {
		t.Fatalf("open %s (record it on base, see the header): %v", parityGolden, err)
	}
	defer f.Close()
	out := map[string]map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		if len(parts) != 3 {
			continue
		}
		key := parts[0] + "\t" + parts[1]
		if out[key] == nil {
			out[key] = map[string]bool{}
		}
		out[key][parts[2]] = true
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// writeParityTree materialises a tree; a value "->target" is a symlink.
func writeParityTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if target, ok := strings.CutPrefix(src, "->"); ok {
			if err := os.Symlink(target, abs); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
