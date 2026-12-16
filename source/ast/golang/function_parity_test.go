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
// Recorded answers a ruled change corrects are excepted by literal (parityFixes).

// parityFix is one base answer a ruled change corrects for one entity: base's
// target may be missing and head, when set, present; with head empty it is a
// removal and nothing replaces it.
type parityFix struct{ base, head string }

// parityFixes are the base answers ruled changes correct, by tree and entity;
// nothing else may differ.
//   - go-local-fallback-honours-replace D3 (#641): the caller replaces
//     example.org/probe/sub with ./actual-dep, so sub/sub.go's F is not the
//     callee.
//   - go-qualifier-binds-declared-name (#642; judge rulings 7538632125 and
//     7538726327, which compiled each tree): base's last-segment pick did not
//     bind the qualifier, so the answer is removed and never redirected. The
//     pick was a blank import (Call, UseW, CallerMany2, the reg and comp
//     callers), a dot import whose recorded F is a build-ignored generator's
//     (Callerdot1, Callerdot2), an import declaring cfg where `config` is a
//     package variable (Use), or b/yaml, declaring yamlb, where a/yaml binds
//     yaml (UseB).
var parityFixes = map[string][]parityFix{
	"NestedModuleIsNotThisModule\tacme.test-platform.proj.golang.function.app-app-go-Use": {{
		base: "acme.test-platform.proj.golang.function.sub-sub-go-F",
		head: "external:example.org/probe/sub.F",
	}},
	"QualifierBindsLikeTheCompiler\tacme.test-platform.proj.golang.function.c-c-go-Call": {{
		base: "acme.test-platform.proj.golang.function.actual-a-go-F",
	}},
	"FallbackNeverBindsABlankImport\tacme.test-platform.proj.golang.function.usew-w_linux-go-UseW": {{
		base: "acme.test-platform.proj.golang.function.actualw-a-go-F",
	}},
	"FallbackKeepsOnlyAnAuthorizedBasePick\tacme.test-platform.proj.golang.function.many2-c_linux-go-CallerMany2": {{
		base: "acme.test-platform.proj.golang.function.regf-q-r-go-F",
	}},
	"FallbackSkipsADirectoryNotDeclaringTheQualifier\tacme.test-platform.proj.golang.function.reg1-c_linux-go-Callerreg1": {{
		base: "external:example.org/probe/reg/q.F",
	}},
	"FallbackSkipsADirectoryNotDeclaringTheQualifier\tacme.test-platform.proj.golang.function.reg2-c_linux-go-Callerreg2": {{
		base: "external:example.org/probe/reg/q.F",
	}},
	"R9SegmentCompetition\tacme.test-platform.proj.golang.function.comp1-c_linux-go-Call1": {{
		base: "external:example.org/probe/reg/q.F",
	}},
	"R9SegmentCompetition\tacme.test-platform.proj.golang.function.comp2-c_linux-go-Call2": {{
		base: "external:example.org/probe/reg/q.F",
	}},
	"FallbackSkipsADirectoryNotDeclaringTheQualifier\tacme.test-platform.proj.golang.function.dot1-c_linux-go-Callerdot1": {{
		base: "acme.test-platform.proj.golang.function.a-q-gen-go-F",
	}},
	"FallbackSkipsADirectoryNotDeclaringTheQualifier\tacme.test-platform.proj.golang.function.dot2-c_linux-go-Callerdot2": {{
		base: "acme.test-platform.proj.golang.function.a-q-gen-go-F",
	}},
	"OneNameDirectoryKeepsItsVeto\tacme.test-platform.proj.golang.function.app-a-go-Use": {{
		base: "acme.test-platform.proj.golang.function.config-c-go-Load",
	}},
	"SharedSegmentBindsTheDeclaredName#2\tacme.test-platform.proj.golang.function.useb-b_linux-go-UseB": {{
		base: "external:example.org/probe/b/yaml.F",
	}},
}

// fixedHead reports whether a ruled fix for key introduces head c in place of
// a base answer.
func fixedHead(key, c string, base map[string]bool) bool {
	for _, f := range parityFixes[key] {
		if f.head != "" && f.head == c && base[f.base] {
			return true
		}
	}
	return false
}

// fixedBase reports whether a ruled fix for key excuses base answer c: a
// removal, or a replacement whose head is present.
func fixedBase(key, c string, got map[string]bool) bool {
	for _, f := range parityFixes[key] {
		if f.base == c && (f.head == "" || got[f.head]) {
			return true
		}
	}
	return false
}

// parityRenamed maps a recorded entity to the ID it has now, where a ruled
// identity break (#759: a generic type's method is scoped by its type) renamed
// it. Its recorded targets are still compared.
var parityRenamed = map[string]string{
	"UnsupportedReceiversInert\tacme.test-platform.proj.golang.method.p-p-go-OnGeneric": "UnsupportedReceiversInert\tacme.test-platform.proj.golang.method.p-p-go-Box-OnGeneric",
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

	compareParity(t, readParityGolden(t), got, allowed)
}

// compareParity checks head (got) against base's recording, as the header
// states, and that no ruled removal reappears.
func compareParity(t *testing.T, base, got, allowed map[string]map[string]bool) {
	t.Helper()
	for key, targets := range got {
		for c := range targets {
			if !base[key][c] && !fixedHead(key, c, base[key]) {
				t.Errorf("%s: function target %s, which base never emitted", key, c)
			}
		}
	}
	for key, targets := range base {
		for c := range targets {
			if !got[key][c] && !allowed[key][c] && !fixedBase(key, c, got[key]) {
				t.Errorf("%s: base's function target %s is missing and is not a D6 bare-name fallback", key, c)
			}
		}
	}
	for key, fixes := range parityFixes {
		for _, f := range fixes {
			if f.head == "" && got[key][f.base] {
				t.Errorf("%s: function target %s, which a ruled change removed", key, f.base)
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
		if now, ok := parityRenamed[key]; ok {
			key = now
		}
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
