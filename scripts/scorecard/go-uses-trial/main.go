// Command go-uses-trial measures #712's Go type-checked uses trial without a
// stack (go-type-checked-uses-trial task 3.3): it runs the hand parser and
// then the type checker over each repository of a corpus-rel.sh tree, and
// reports the hand baseline beside the checked result, the 13 inventory
// entries, and every checked edge gopls does not report.
//
//	go run ./scripts/scorecard/go-uses-trial -corpus <corpus-rel tree> -gopls <gopls> -keys scripts/scorecard/results/rel-v1 -out report.json
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// skipDirs mirrors what an ast-source walk leaves out of a Go path.
var skipDirs = map[string]bool{"vendor": true, "testdata": true, "node_modules": true, ".git": true}

type entity struct {
	ID, Path, Name string
	Start, End     int
	Kind           string
}

type edge struct {
	Pred, Src, Tgt string
}

type repoRun struct {
	Repo      string
	Seconds   float64
	Failures  []golang.CheckFailure
	Files     int
	Checked   int
	entities  map[string]entity
	hand      map[edge]bool // in-pass hand edges, all files
	after     map[edge]bool // in-pass edges after the check, all files
	checkedID map[string]bool
}

var walked = []string{ast.CodeCalls, ast.CodeUses, ast.CodeReferences, ast.CodeEmbeds, ast.CodeImplements}

func edgesOf(e *ast.CodeEntity, ids map[string]bool) []edge {
	var out []edge
	add := func(pred string, list []string) {
		for _, t := range list {
			if ids[t] {
				out = append(out, edge{pred, e.ID, t})
			}
		}
	}
	add(ast.CodeCalls, e.Calls)
	add(ast.CodeUses, e.Uses)
	add(ast.CodeReferences, e.References)
	add(ast.CodeEmbeds, e.Embeds)
	add(ast.CodeImplements, e.Implements)
	return out
}

func run(ctx context.Context, corpus, repo string) (*repoRun, error) {
	root := filepath.Join(corpus, repo)
	auth := entityid.Authority{Org: "acme", Platform: "trial"}
	p := golang.NewParser(auth, repo, root)
	var results []*ast.ParseResult
	mods := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				mods[path] = true
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		res, err := p.ParseFile(ctx, path)
		if err == nil && res != nil {
			results = append(results, res)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r := &repoRun{Repo: repo, Files: len(results), entities: map[string]entity{},
		hand: map[edge]bool{}, after: map[edge]bool{}, checkedID: map[string]bool{}}
	ids := map[string]bool{}
	for _, res := range results {
		for _, e := range res.Entities {
			if e.Type == ast.TypeFile || e.Type == ast.TypePackage {
				continue
			}
			ids[e.ID] = true
			r.entities[e.ID] = entity{e.ID, filepath.ToSlash(res.Path), e.Name, e.StartLine, e.EndLine, string(e.Type)}
		}
	}
	for _, res := range results {
		for _, e := range res.Entities {
			for _, ed := range edgesOf(e, ids) {
				r.hand[ed] = true
			}
		}
	}
	var loads []golang.CheckLoad
	for m := range mods {
		loads = append(loads, golang.CheckLoad{Dir: m, Pattern: "./..."})
	}
	sort.Slice(loads, func(i, j int) bool { return loads[i].Dir < loads[j].Dir })
	start := time.Now()
	r.Failures = golang.Check(ctx, golang.CheckConfig{Root: root, Loads: loads}, results)
	r.Seconds = time.Since(start).Seconds()
	for _, res := range results {
		checked := false
		for _, e := range res.Entities {
			if e.Provider == ast.ProviderChecked {
				checked = true
				r.checkedID[e.ID] = true
			}
			for _, ed := range edgesOf(e, ids) {
				r.after[ed] = true
			}
		}
		if checked {
			r.Checked++
		}
	}
	return r, nil
}

// position is the file, line and column of a declaration's name.
func position(root string, e entity) (string, int, int, bool) {
	file := filepath.Join(root, e.Path)
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, file, nil, goparser.SkipObjectResolution)
	if err != nil {
		return "", 0, 0, false
	}
	var col int
	goast.Inspect(f, func(n goast.Node) bool {
		id, ok := n.(*goast.Ident)
		if ok && col == 0 && id.Name == e.Name {
			pos := fset.Position(id.Pos())
			if pos.Line == e.Start && isDecl(f, id) {
				col = pos.Column
			}
		}
		return col == 0
	})
	return file, e.Start, col, col > 0
}

func isDecl(f *goast.File, id *goast.Ident) bool {
	found := false
	goast.Inspect(f, func(n goast.Node) bool {
		switch d := n.(type) {
		case *goast.FuncDecl:
			found = found || d.Name == id
		case *goast.TypeSpec:
			found = found || d.Name == id
		case *goast.ValueSpec:
			found = found || slices.Contains(d.Names, id)
		}
		return !found
	})
	return found
}

// loc is one gopls location.
type loc struct {
	file string
	line int
}

// goplsQuery runs gopls references or implementation at pos from the
// declaring module and returns the locations it reports.
// goplsRemote is the -remote gopls daemon every query shares ("auto" needs a
// writable socket directory; a sandbox may need "unix;<path>").
var goplsRemote = "auto"

func goplsQuery(gopls, verb, dir string, file string, line, col int) ([]loc, error) {
	cmd := exec.Command(gopls, "-remote="+goplsRemote, verb, fmt.Sprintf("%s:%d:%d", file, line, col))
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s:%d:%d: %w", verb, file, line, col, err)
	}
	var locs []loc
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ":")
		if len(parts) < 3 {
			continue
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		f := parts[0]
		if r, err := filepath.EvalSymlinks(f); err == nil {
			f = r
		}
		locs = append(locs, loc{f, n})
	}
	return locs, nil
}

func moduleDir(root, file string) string {
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		if dir == root || filepath.Dir(dir) == dir {
			return root
		}
		dir = filepath.Dir(dir)
	}
}

type verdict struct {
	Edge     edge
	Src, Tgt entity
	Reported bool
	Err      string `json:",omitempty"`
}

// verify asks gopls about every edge in edges, one query per target.
func verify(gopls, root string, ents map[string]entity, edges []edge, workers int) []verdict {
	byTgt := map[string][]edge{}
	for _, e := range edges {
		byTgt[e.Tgt+"|"+queryVerb(e.Pred)] = append(byTgt[e.Tgt+"|"+queryVerb(e.Pred)], e)
	}
	keys := make([]string, 0, len(byTgt))
	for k := range byTgt {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	realRoot, _ := filepath.EvalSymlinks(root)
	var mu sync.Mutex
	var out []verdict
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range jobs {
				group := byTgt[k]
				tgt := ents[group[0].Tgt]
				file, line, col, ok := position(root, tgt)
				var locs []loc
				var qerr error
				if !ok {
					qerr = fmt.Errorf("no declaration position for %s", tgt.ID)
				} else {
					locs, qerr = goplsQuery(gopls, queryVerb(group[0].Pred), moduleDir(root, file), file, line, col)
				}
				var vs []verdict
				for _, e := range group {
					src := ents[e.Src]
					v := verdict{Edge: e, Src: src, Tgt: tgt}
					if qerr != nil {
						v.Err = qerr.Error()
					} else {
						srcFile := filepath.Join(realRoot, src.Path)
						for _, l := range locs {
							if l.file != srcFile {
								continue
							}
							if e.Pred == ast.CodeImplements && l.line == src.Start ||
								e.Pred != ast.CodeImplements && l.line >= src.Start && l.line <= src.End {
								v.Reported = true
								break
							}
						}
					}
					vs = append(vs, v)
				}
				mu.Lock()
				out = append(out, vs...)
				mu.Unlock()
			}
		}()
	}
	for _, k := range keys {
		jobs <- k
	}
	close(jobs)
	wg.Wait()
	return out
}

func queryVerb(pred string) string {
	if pred == ast.CodeImplements {
		return "implementation"
	}
	return "references"
}

// keyEntry is one inventory key entry the trial must find.
type keyEntry struct {
	ID, Repo, Path, Symbol string
	TgtRepo, TgtPath, Tgt  string
}

func readKeys(dir string, want []string) ([]keyEntry, error) {
	var out []keyEntry
	files, _ := filepath.Glob(filepath.Join(dir, "inventory-key*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var k struct {
			Entries []struct {
				ID          string          `json:"id"`
				Repo        string          `json:"repo"`
				Path        string          `json:"path"`
				Symbol      string          `json:"symbol"`
				DependentOf json.RawMessage `json:"dependent_of"`
			} `json:"entries"`
		}
		if err := json.Unmarshal(b, &k); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		for _, e := range k.Entries {
			if !slices.Contains(want, filepath.Base(f)+":"+e.ID) {
				continue
			}
			ke := keyEntry{ID: e.ID, Repo: e.Repo, Path: e.Path, Symbol: e.Symbol}
			var named struct{ Repo, Path, Name string }
			var bare string
			if json.Unmarshal(e.DependentOf, &named) == nil && named.Name != "" {
				ke.TgtRepo, ke.TgtPath, ke.Tgt = named.Repo, named.Path, named.Name
			} else if json.Unmarshal(e.DependentOf, &bare) == nil {
				// I01's seeds: semsource's manifest payload and its type.
				ke.TgtRepo, ke.TgtPath, ke.Tgt = "github-com-c360studio-semsource", "processor/source-manifest/payloads.go", bare
			}
			out = append(out, ke)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// the13 are #712's entries: I01 K1 K2 K3 K5, I02 H1-H7, I04 E8 E11.
var the13 = []string{
	"inventory-key.json:K1", "inventory-key.json:K2", "inventory-key.json:K3", "inventory-key.json:K5",
	"inventory-key-I02.json:H1", "inventory-key-I02.json:H2", "inventory-key-I02.json:H3", "inventory-key-I02.json:H4",
	"inventory-key-I02.json:H5", "inventory-key-I02.json:H6", "inventory-key-I02.json:H7",
	"inventory-key-I04.json:E8", "inventory-key-I04.json:E11",
}

type entryResult struct {
	keyEntry
	Hand, Checked []string // predicates linking the entry to its target
	Why           string   `json:",omitempty"`
}

func findEntries(runs map[string]*repoRun, keys []keyEntry) []entryResult {
	var out []entryResult
	for _, k := range keys {
		res := entryResult{keyEntry: k}
		r, t := runs[k.Repo], runs[k.TgtRepo]
		if r == nil || t == nil {
			res.Why = "repository not in the run"
			out = append(out, res)
			continue
		}
		var srcs, tgts []string
		for id, e := range r.entities {
			if e.Path == k.Path && e.Name == k.Symbol {
				srcs = append(srcs, id)
			}
		}
		for id, e := range t.entities {
			if e.Path == k.TgtPath && e.Name == k.Tgt {
				tgts = append(tgts, id)
			}
		}
		for _, s := range srcs {
			for _, tg := range tgts {
				for _, p := range walked {
					if r.hand[edge{p, s, tg}] {
						res.Hand = append(res.Hand, p)
					}
					if r.after[edge{p, s, tg}] {
						res.Checked = append(res.Checked, p)
					}
				}
			}
		}
		switch {
		case len(srcs) == 0 || len(tgts) == 0:
			res.Why = fmt.Sprintf("entity not found (sources %d, targets %d)", len(srcs), len(tgts))
		case k.Repo != k.TgtRepo:
			res.Why = "target in another repository: no in-pass edge; the trial maps only peer functions and methods"
		case len(res.Checked) == 0 && !r.checkedID[srcs[0]]:
			res.Why = "source file did not type-check"
		}
		out = append(out, res)
	}
	return out
}

func main() {
	corpus := flag.String("corpus", "", "corpus-rel.sh tree")
	gopls := flag.String("gopls", "", "gopls binary (empty skips the gopls comparison)")
	keys := flag.String("keys", "scripts/scorecard/results/rel-v1", "inventory key directory")
	out := flag.String("out", "go-uses-trial.json", "report path")
	workers := flag.Int("workers", 4, "parallel gopls queries")
	flag.StringVar(&goplsRemote, "remote", goplsRemote, "gopls -remote daemon for every query")
	flag.Parse()
	if *corpus == "" {
		log.Fatal("-corpus is required")
	}
	ctx := context.Background()
	dirs, err := os.ReadDir(*corpus)
	if err != nil {
		log.Fatal(err)
	}
	runs := map[string]*repoRun{}
	report := map[string]any{}
	var repos []map[string]any
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		r, err := run(ctx, *corpus, d.Name())
		if err != nil {
			log.Fatalf("%s: %v", d.Name(), err)
		}
		runs[d.Name()] = r
		rep := summarize(r)
		if *gopls != "" {
			compareGopls(rep, r, filepath.Join(*corpus, r.Repo), *gopls, *workers)
		}
		repos = append(repos, rep)
		log.Printf("%s: %d files, %d checked, %.1fs, %d failures", r.Repo, r.Files, r.Checked, r.Seconds, len(r.Failures))
	}
	report["repos"] = repos
	if ks, err := readKeys(*keys, the13); err == nil {
		report["entries"] = findEntries(runs, ks)
	} else {
		report["entries_error"] = err.Error()
	}
	b, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
}

func summarize(r *repoRun) map[string]any {
	count := func(m map[edge]bool) map[string]int {
		c := map[string]int{}
		for e := range m {
			c[e.Pred]++
		}
		return c
	}
	var reasons []string
	for _, f := range r.Failures {
		reasons = append(reasons, f.Reason)
	}
	return map[string]any{
		"repo": r.Repo, "files": r.Files, "files_checked": r.Checked, "check_seconds": r.Seconds,
		"failures": reasons, "hand_edges": count(r.hand), "edges_after": count(r.after),
	}
}

// tally counts verdicts and keeps every unreported one.
func tally(vs []verdict) map[string]any {
	reported, errs := 0, 0
	var unreported, errored, reportedSample []verdict
	for _, v := range vs {
		switch {
		case v.Err != "":
			errs++
			if len(errored) < 20 {
				errored = append(errored, v)
			}
		case v.Reported:
			reported++
			if len(reportedSample) < 50 {
				reportedSample = append(reportedSample, v)
			}
		default:
			unreported = append(unreported, v)
		}
	}
	sort.Slice(unreported, func(i, j int) bool {
		return unreported[i].Edge.Src+unreported[i].Edge.Tgt < unreported[j].Edge.Src+unreported[j].Edge.Tgt
	})
	return map[string]any{"total": len(vs), "reported": reported, "unreported_count": len(unreported),
		"query_errors": errs, "unreported": unreported, "errors_sample": errored,
		"reported_sample": reportedSample}
}

// compareGopls asks gopls about every checked edge and every hand edge the
// check dropped, and records the tallies in rep.
func compareGopls(rep map[string]any, r *repoRun, root, gopls string, workers int) {
	var checkedEdges, dropped []edge
	for e := range r.after {
		if r.checkedID[e.Src] {
			checkedEdges = append(checkedEdges, e)
		}
	}
	retyped := 0
	for e := range r.hand {
		if !r.checkedID[e.Src] || r.after[e] {
			continue
		}
		// A hand edge whose pair the checker keeps under another
		// predicate (a hand reference that is a checked use) is
		// retyped, not lost.
		if slices.ContainsFunc(walked, func(p string) bool { return r.after[edge{p, e.Src, e.Tgt}] }) {
			retyped++
			continue
		}
		dropped = append(dropped, e)
	}
	rep["dropped_hand_retyped"] = retyped
	log.Printf("%s: gopls over %d checked edges and %d dropped hand edges", r.Repo, len(checkedEdges), len(dropped))
	for _, k := range []string{"gopls_checked", "gopls_dropped_hand"} {
		es := checkedEdges
		if k == "gopls_dropped_hand" {
			es = dropped
		}
		t := tally(verify(gopls, root, r.entities, es, workers))
		log.Printf("%s %s: %d edges, %d reported, %d unreported, %d query errors",
			r.Repo, k, t["total"], t["reported"], t["unreported_count"], t["query_errors"])
		if n := t["query_errors"].(int); n > 0 && n == t["total"].(int) {
			log.Fatalf("%s: every gopls query failed, e.g. %v", r.Repo, t["errors_sample"])
		}
		rep[k] = t
	}
}
