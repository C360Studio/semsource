// Command go-uses-trial measures #712's Go type-checked uses trial without a
// stack (go-type-checked-uses-trial task 3.3): it runs the hand parser and
// then the type checker over each repository of a corpus-rel.sh tree, with
// the other repositories as peers and the parser's import admission, as a
// deployment indexing the tree does, and reports the hand baseline beside the
// checked result, the 13 inventory entries, and every checked edge gopls
// does not witness: a reference to the target inside the source's own
// declaration, in the edge's role (judge.go).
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
	"maps"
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
	ID, Repo, Path, Name string
	Start, End           int
	Kind                 string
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

// parseRepo runs the hand parser over repo's Go files, with peers when
// lookup is set, and returns the parser, the results and the module roots.
func parseRepo(ctx context.Context, corpus, repo string, lookup golang.PeerLookup) (*golang.Parser, []*ast.ParseResult, []string, error) {
	root := filepath.Join(corpus, repo)
	auth := entityid.Authority{Org: "acme", Platform: "trial"}
	p := golang.NewParser(auth, repo, root)
	// The root module claim always rides along, as a deployment's pass gives
	// it: without it a parse records no declarations for a view.
	mod, err := golang.ReadRootModule(root)
	if err != nil {
		return nil, nil, nil, err
	}
	p.SetPeers(lookup, mod)
	var results []*ast.ParseResult
	var mods []string
	ctx = ast.WithWalkScope(ctx) // what a full pass parses in; BuildView reads it
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				mods = append(mods, path)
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
	return p, results, mods, err
}

// peerLookup is what a deployment indexing every repository gives repo: the
// other repositories' views, a package owned by the one module path that
// claims it (as ast-source's registry answers).
func peerLookup(views map[string]*golang.View, repo string) golang.PeerLookup {
	return func(importPath string) *golang.PeerPackage {
		var owner *golang.View
		for r, v := range views {
			if r == repo || v == nil || importPath != v.ModulePath && !strings.HasPrefix(importPath, v.ModulePath+"/") {
				continue
			}
			if owner != nil {
				return nil
			}
			owner = v
		}
		if owner == nil {
			return nil
		}
		return owner.Packages[importPath]
	}
}

// buildViews parses every repository once without peers, as each one's
// first pass does, and returns each one's view and every entity ID of the
// tree.
func buildViews(ctx context.Context, corpus string, repos []string) (map[string]*golang.View, map[string]bool) {
	views := map[string]*golang.View{}
	ids := map[string]bool{}
	for _, repo := range repos {
		p, results, _, err := parseRepo(ctx, corpus, repo, nil)
		if err != nil {
			log.Fatalf("%s: %v", repo, err)
		}
		for _, res := range results {
			for _, e := range res.Entities {
				if e.Type != ast.TypeFile && e.Type != ast.TypePackage {
					ids[e.ID] = true
				}
			}
		}
		mod, err := golang.ReadRootModule(filepath.Join(corpus, repo))
		if err != nil {
			continue
		}
		views[repo] = p.BuildView(results, mod)
	}
	return views, ids
}

// run parses repo with its peers, records the hand edges to any entity of
// the tree (ids), type-checks it through the parser's admission and records
// the edges after.
func run(ctx context.Context, corpus, repo string, lookup golang.PeerLookup, ids map[string]bool) (*repoRun, error) {
	root := filepath.Join(corpus, repo)
	p, results, mods, err := parseRepo(ctx, corpus, repo, lookup)
	if err != nil {
		return nil, err
	}
	r := &repoRun{Repo: repo, Files: len(results), entities: map[string]entity{},
		hand: map[edge]bool{}, after: map[edge]bool{}, checkedID: map[string]bool{}}
	for _, res := range results {
		for _, e := range res.Entities {
			if e.Type == ast.TypeFile || e.Type == ast.TypePackage {
				continue
			}
			r.entities[e.ID] = entity{e.ID, repo, filepath.ToSlash(res.Path), e.Name, e.StartLine, e.EndLine, string(e.Type)}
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
	for _, m := range mods {
		loads = append(loads, golang.CheckLoad{Dir: m, Pattern: "./..."})
	}
	sort.Slice(loads, func(i, j int) bool { return loads[i].Dir < loads[j].Dir })
	start := time.Now()
	r.Failures = golang.Check(ctx, golang.CheckConfig{Root: root, Loads: loads, Admission: p.Admission()}, results)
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
	file      string
	line, col int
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
		c, _ := strconv.Atoi(strings.SplitN(parts[2], "-", 2)[0])
		f := parts[0]
		if r, err := filepath.EvalSymlinks(f); err == nil {
			f = r
		}
		locs = append(locs, loc{f, n, c})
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

// verify asks gopls about every edge in edges, one query per target and
// querying module: a target of root's repository from its own declaration in
// its module; a peer's from the caller's module, at the declaration in the
// caller's own copy of the peer's module (what the caller compiles against).
// Each edge is then judged against the reported locations (judge).
func verify(gopls, corpus, root string, ents map[string]entity, edges []edge, workers int) []verdict {
	repo := filepath.Base(root)
	type job struct{ tgt, verb, modDir string }
	groups := map[job][]edge{}
	for _, e := range edges {
		j := job{tgt: e.Tgt, verb: queryVerb(e.Pred)}
		if ents[e.Tgt].Repo != repo {
			j.modDir = moduleDir(root, filepath.Join(root, ents[e.Src].Path))
		}
		groups[j] = append(groups[j], e)
	}
	jobs := make([]job, 0, len(groups))
	for j := range groups {
		jobs = append(jobs, j)
	}
	sort.Slice(jobs, func(i, k int) bool { return fmt.Sprint(jobs[i]) < fmt.Sprint(jobs[k]) })
	v := &verifier{gopls: gopls, corpus: corpus, root: root, ents: ents, srcs: &files{}, deps: &depDirs{}}
	v.realRoot, _ = filepath.EvalSymlinks(root)
	var mu sync.Mutex
	var out []verdict
	ch := make(chan job)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				vs := v.answer(j.tgt, j.verb, j.modDir, groups[j])
				mu.Lock()
				out = append(out, vs...)
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	wg.Wait()
	return out
}

// verifier is what verify's workers share.
type verifier struct {
	gopls, corpus, root, realRoot string
	ents                          map[string]entity
	srcs                          *files
	deps                          *depDirs
}

// answer runs one gopls query for target tgtID (from its own module, or
// from modDir for a peer) and judges every edge of group against it.
func (v *verifier) answer(tgtID, verb, modDir string, group []edge) []verdict {
	tgt := v.ents[tgtID]
	var file, dir string
	var line, col int
	var ok bool
	if modDir == "" {
		file, line, col, ok = position(filepath.Join(v.corpus, tgt.Repo), tgt)
		dir = moduleDir(filepath.Join(v.corpus, tgt.Repo), file)
	} else {
		file, line, col, ok = v.deps.position(v.corpus, modDir, tgt)
		dir = modDir
	}
	var locs []loc
	var qerr error
	if !ok {
		qerr = fmt.Errorf("no declaration position for %s", tgt.ID)
	} else {
		locs, qerr = goplsQuery(v.gopls, verb, dir, file, line, col)
	}
	vs := make([]verdict, 0, len(group))
	for _, e := range group {
		src := v.ents[e.Src]
		vd := verdict{Edge: e, Src: src, Tgt: tgt}
		if qerr != nil {
			vd.Err = qerr.Error()
		} else {
			srcFile := filepath.Join(v.realRoot, src.Path)
			vd.Reported = judge(v.srcs.get(srcFile), srcFile, src, tgt, e.Pred, locs)
		}
		vs = append(vs, vd)
	}
	return vs
}

// depDirs finds a peer's declaration in a caller module's copy of the peer.
type depDirs struct {
	mu   sync.Mutex
	dirs map[[2]string]string // (caller module dir, module path) -> its directory
}

// position is tgt's declaration in modDir's copy of tgt's repository module:
// the file at tgt's path under the directory the go command selects for the
// module, and the declaration of tgt's name (and receiver) there, which may
// sit on another line than in the corpus checkout.
func (d *depDirs) position(corpus, modDir string, tgt entity) (string, int, int, bool) {
	modPath, err := golang.ReadRootModule(filepath.Join(corpus, tgt.Repo))
	if err != nil {
		return "", 0, 0, false
	}
	key := [2]string{modDir, modPath}
	d.mu.Lock()
	dir, known := d.dirs[key]
	d.mu.Unlock()
	if !known {
		cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", modPath)
		cmd.Dir = modDir
		if b, err := cmd.Output(); err == nil {
			dir = strings.TrimSpace(string(b))
		}
		d.mu.Lock()
		if d.dirs == nil {
			d.dirs = map[[2]string]string{}
		}
		d.dirs[key] = dir
		d.mu.Unlock()
	}
	if dir == "" {
		return "", 0, 0, false
	}
	recv := receiverOf(filepath.Join(corpus, tgt.Repo, tgt.Path), tgt)
	file := filepath.Join(dir, tgt.Path)
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, file, nil, goparser.SkipObjectResolution)
	if err != nil {
		return "", 0, 0, false
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*goast.FuncDecl)
		if ok && fn.Name.Name == tgt.Name && recvName(fn) == recv {
			p := fset.Position(fn.Name.Pos())
			return file, p.Line, p.Column, true
		}
	}
	return "", 0, 0, false
}

// receiverOf is the receiver type name of the function tgt declares at its
// line in file, or "" for a function.
func receiverOf(file string, tgt entity) string {
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, file, nil, goparser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	for _, decl := range f.Decls {
		if fn, ok := decl.(*goast.FuncDecl); ok && fn.Name.Name == tgt.Name && fset.Position(fn.Pos()).Line == tgt.Start {
			return recvName(fn)
		}
	}
	return ""
}

func recvName(fn *goast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	t := fn.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *goast.StarExpr:
			t = x.X
			continue
		case *goast.IndexExpr:
			t = x.X
			continue
		case *goast.IndexListExpr:
			t = x.X
			continue
		case *goast.Ident:
			return x.Name
		}
		return ""
	}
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
		case len(res.Checked) == 0 && k.Repo != k.TgtRepo:
			res.Why = "target in another repository: peers map only functions and methods"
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
	only := flag.String("only", "", "ask gopls about this repository's edges only (the others still serve as peers)")
	flag.StringVar(&goplsPred, "pred", "", "ask gopls about edges of this predicate only (code.relationship.implements)")
	entries := flag.String("entries", strings.Join(the13, ","), "inventory entries to report, as key-file:ID, comma-separated")
	flag.Parse()
	if *corpus == "" {
		log.Fatal("-corpus is required")
	}
	ctx := context.Background()
	dirs, err := os.ReadDir(*corpus)
	if err != nil {
		log.Fatal(err)
	}
	var names []string
	for _, d := range dirs {
		if d.IsDir() {
			names = append(names, d.Name())
		}
	}
	views, ids := buildViews(ctx, *corpus, names)
	runs := map[string]*repoRun{}
	ents := map[string]entity{}
	for _, name := range names {
		r, err := run(ctx, *corpus, name, peerLookup(views, name), ids)
		if err != nil {
			log.Fatalf("%s: %v", name, err)
		}
		runs[name] = r
		maps.Copy(ents, r.entities)
	}
	report := map[string]any{}
	var repos []map[string]any
	for _, name := range names {
		r := runs[name]
		rep := summarize(r)
		if *gopls != "" && (*only == "" || *only == name) {
			compareGopls(rep, r, *corpus, ents, *gopls, *workers)
		}
		repos = append(repos, rep)
		log.Printf("%s: %d files, %d checked, %.1fs, %d failures", r.Repo, r.Files, r.Checked, r.Seconds, len(r.Failures))
	}
	report["repos"] = repos
	if ks, err := readKeys(*keys, strings.Split(*entries, ",")); err == nil {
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
// goplsPred limits the gopls comparison to one predicate's edges ("" asks
// about all of them).
var goplsPred string

func compareGopls(rep map[string]any, r *repoRun, corpus string, ents map[string]entity, gopls string, workers int) {
	root := filepath.Join(corpus, r.Repo)
	var checkedEdges, dropped []edge
	for e := range r.after {
		if r.checkedID[e.Src] && (goplsPred == "" || e.Pred == goplsPred) {
			checkedEdges = append(checkedEdges, e)
		}
	}
	retyped := 0
	for e := range r.hand {
		if !r.checkedID[e.Src] || r.after[e] || goplsPred != "" && e.Pred != goplsPred {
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
		t := tally(verify(gopls, corpus, root, ents, es, workers))
		log.Printf("%s %s: %d edges, %d reported, %d unreported, %d query errors",
			r.Repo, k, t["total"], t["reported"], t["unreported_count"], t["query_errors"])
		if n := t["query_errors"].(int); n > 0 && n == t["total"].(int) {
			log.Fatalf("%s: every gopls query failed, e.g. %v", r.Repo, t["errors_sample"])
		}
		rep[k] = t
	}
}
