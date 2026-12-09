package golang

import (
	"fmt"
	goast "go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/c360studio/semsource/internal/inroot"
)

// goFuncDecl is one package-level function declaration: its file, its
// signature and that file's imports, against which its result types bind.
// constrained and generic are recorded rather than filtered, so a competitor
// that is unusable still makes a usable declaration ambiguous
// (go-local-receiver-call-edges D2).
type goFuncDecl struct {
	rel         string
	ft          *goast.FuncType
	imports     []goImport
	constrained bool
	generic     bool
}

func newFuncDecl(d *goast.FuncDecl, rel string, imports []goImport, constrained bool) goFuncDecl {
	return goFuncDecl{rel: rel, ft: d.Type, imports: imports, constrained: constrained, generic: d.Type.TypeParams != nil}
}

// uniqueFunc returns the declaration when exactly one file declares the name,
// unconstrained and non-generic. Every declaration was counted first, so the
// answer does not depend on scan order.
func uniqueFunc(decls []goFuncDecl) (goFuncDecl, bool) {
	if len(decls) != 1 || decls[0].constrained || decls[0].generic {
		return goFuncDecl{}, false
	}
	return decls[0], true
}

// testDeclEntry holds a directory's internal test declarations: package
// functions and struct fields from `_test.go` files whose package clause is the
// directory's package. External `p_test` files never contribute. It is cached
// behind its own signature, apart from the production scan, whose tables stay
// built from production files alone (go-local-receiver-call-edges D3).
type testDeclEntry struct {
	sig       string
	funcs     map[string][]goFuncDecl
	fields    map[string]map[string]goDeclType
	ambiguous map[string]bool
	// decls and methods serve the test-implementer match
	// (go-test-implementers D1): a type's first declaration and its directly
	// declared methods; ambiguous (types) and badMethods mark a second or
	// build-constrained declaration, counted before any filtering.
	decls      map[string]goTypeDecl
	methods    map[string]map[string]goMethodDecl
	badMethods map[string]map[string]bool
}

// declares reports whether any internal test file declares type name.
func (e testDeclEntry) declares(name string) bool {
	_, ok := e.fields[name]
	return ok || e.ambiguous[name]
}

// uniqueType returns name's declaration when the internal test files declare
// it exactly once, unconstrained.
func (e testDeclEntry) uniqueType(name string) (goTypeDecl, bool) {
	d, ok := e.decls[name]
	if !ok || e.ambiguous[name] {
		return goTypeDecl{}, false
	}
	return d, true
}

// uniqueMethod returns method m declared directly on test type t, when the
// internal test files declare it exactly once, unconstrained.
func (e testDeclEntry) uniqueMethod(t, m string) (goMethodDecl, bool) {
	d, ok := e.methods[t][m]
	if !ok || e.badMethods[t][m] {
		return goMethodDecl{}, false
	}
	return d, true
}

// harvestMethod records a test file's method declaration (D1): a second or
// constrained declaration marks the method bad, whichever comes first.
func (e testDeclEntry) harvestMethod(d *goast.FuncDecl, rel string, imports []goImport, constrained bool) {
	t, ok := recvTypeName(d)
	if !ok {
		return // a generic receiver: the type is generic and never qualifies
	}
	m := d.Name.Name
	if e.methods[t] == nil {
		e.methods[t] = make(map[string]goMethodDecl)
		e.badMethods[t] = make(map[string]bool)
	}
	if _, seen := e.methods[t][m]; seen || constrained {
		e.badMethods[t][m] = true
	}
	if _, seen := e.methods[t][m]; !seen {
		e.methods[t][m] = goMethodDecl{rel: rel, ft: d.Type, imports: imports}
	}
}

// localType types a short-declared local from its initializer
// (go-local-receiver-call-edges D1, D2): (a) one call to a package function,
// of this package or of a uniquely bound in-repo import, whose declared result
// at the local's position is a named type; (b) in an internal test only, a
// field declared directly on an explicitly typed parameter's type. Any other
// initializer, or any doubt, reports false.
func (p *Parser) localType(local *goast.Ident, as *goast.AssignStmt, params map[*goast.Field]bool, filePath string) (goDeclType, bool) {
	if as.Tok != token.DEFINE || len(as.Rhs) != 1 {
		return goDeclType{}, false
	}
	if strings.HasSuffix(filePath, "_test.go") && !p.internalTest(filePath) {
		return goDeclType{}, false // an external test package types no local (D1)
	}
	pos := slices.IndexFunc(as.Lhs, func(e goast.Expr) bool {
		id, ok := e.(*goast.Ident)
		return ok && id.Obj == local.Obj
	})
	if pos < 0 {
		return goDeclType{}, false
	}
	switch rhs := as.Rhs[0].(type) {
	case *goast.CallExpr:
		if fn, ok := p.peerInitializer(rhs, filePath); ok {
			return peerResult(fn, pos, len(as.Lhs))
		}
		fn, ok := p.initializerFunc(rhs, filePath)
		if !ok {
			return goDeclType{}, false
		}
		return resultType(fn, pos, len(as.Lhs))
	case *goast.SelectorExpr:
		if len(as.Lhs) != 1 || !p.internalTest(filePath) {
			return goDeclType{}, false
		}
		return p.paramFieldType(rhs, params, filePath)
	}
	return goDeclType{}, false
}

// initializerFunc finds the declaration a call's callee binds to: a bare name
// that no local shadows, in this package (and, for an internal test, its
// internal test files), or `q.F` where q has no same-file declaration and
// exactly one import of the file binds it (uniqueBinding) to an admitted
// in-repo package of this module.
func (p *Parser) initializerFunc(call *goast.CallExpr, filePath string) (goFuncDecl, bool) {
	switch fn := call.Fun.(type) {
	case *goast.Ident:
		if fn.Obj != nil && fn.Obj.Kind != goast.Fun {
			return goFuncDecl{}, false // a local variable, type or constant
		}
		dir := filepath.Dir(filePath)
		scan := p.packageScan(dir)
		if scan.pkgName == "" || scan.pkgName != p.filePkg {
			return goFuncDecl{}, false // an external test package, or no agreed package
		}
		decls := scan.funcDecls[fn.Name]
		if p.internalTest(filePath) {
			decls = append(slices.Clone(decls), p.testScan(dir, scan.pkgName).funcs[fn.Name]...)
		}
		return uniqueFunc(decls)
	case *goast.SelectorExpr:
		q, ok := fn.X.(*goast.Ident)
		if !ok || q.Obj != nil {
			return goFuncDecl{}, false
		}
		path, ok := p.uniqueBinding(q.Name, p.importSpecs, filePath)
		if !ok {
			return goFuncDecl{}, false
		}
		dir, ok := p.methodImportDir(path, filePath)
		if !ok || !p.admitsDir(dir) {
			return goFuncDecl{}, false
		}
		return uniqueFunc(p.packageScan(dir).funcDecls[fn.Sel.Name])
	}
	return goFuncDecl{}, false
}

// uniqueBinding returns the import path qual binds when exactly one of the
// imports of the file at fromRel binds it: explicit aliases and the declared
// package names of unaliased admitted in-repo imports count together; blank
// and dot imports bind nothing. Unlike resolveQualifier it never stops at the
// first alias, so a duplicate binding reports false (judge ruling on PR #586,
// comment 7457910085).
func (p *Parser) uniqueBinding(qual string, imports []goImport, fromRel string) (string, bool) {
	found, matches := p.bindings(qual, imports, fromRel)
	return found, matches == 1
}

// bindings counts the imports of the file at fromRel that bind qual by an
// explicit alias or a known declared package name (uniqueBinding), and
// returns the last one found.
func (p *Parser) bindings(qual string, imports []goImport, fromRel string) (string, int) {
	var found string
	matches := 0
	for _, imp := range imports {
		switch imp.name {
		case "_", ".":
			continue
		case "":
			// With peers, the import's owner is settled first, from current
			// module evidence, and only that owner's declared name is compared
			// (round-5 ruling 7532080306). An import of unknown ownership binds
			// nothing: if its package is named qual, no other unaliased import
			// of a compiling file is, so qual stays unbound; other qualifiers
			// are unaffected.
			if p.peers != nil {
				local, known := p.importIsLocal(imp.path, fromRel)
				if !known {
					continue
				}
				if !local {
					// A withheld import may still bind here by the peer's name:
					// binding only counts uniqueness, and peerPackageFor,
					// methodImportDir and the legacy function path then
					// withhold every target through it.
					if pkg := p.peers(imp.path); pkg != nil && pkg.Name == qual {
						// The agreed name of a package another indexed
						// repository serves (go-cross-repository-call-edges D1).
						found = imp.path
						matches++
					}
					continue
				}
			}
			dir, ok := p.methodImportDir(imp.path, fromRel)
			if ok && p.admitsDir(dir) && p.packageScan(dir).pkgName == qual {
				found = imp.path
				matches++
			}
		default:
			if imp.name == qual {
				found = imp.path
				matches++
			}
		}
	}
	return found, matches
}

// uniqueTypeDir is typeDir for a typed local's path: a qualifier must bind
// through exactly one import of the file that wrote the type (uniqueBinding),
// at the parameter, every field hop and the final receiver (review round 1).
func (p *Parser) uniqueTypeDir(t goDeclType) (string, bool) {
	if t.qual == "" {
		return filepath.Dir(t.fromRel), true
	}
	path, ok := p.uniqueBinding(t.qual, t.imports, t.fromRel)
	if !ok {
		return "", false
	}
	dir, ok := p.methodImportDir(path, t.fromRel)
	if !ok || !p.admitsDir(dir) {
		return "", false
	}
	return dir, true
}

// declaredFields returns the directly declared fields of type name in dir.
// With withTests (an internal test's own package on the local path) the
// package's internal test declarations count too: a name declared in both, or
// ambiguous in either, has none.
func (p *Parser) declaredFields(name, dir string, withTests bool) (map[string]goDeclType, bool) {
	scan := p.packageScan(dir)
	fields, declared := scan.fields[name]
	ambiguous := scan.ambiguousTypes[name]
	if withTests {
		ts := p.testScan(dir, scan.pkgName)
		if testFields, inTest := ts.fields[name]; inTest || ts.ambiguous[name] {
			if declared || ambiguous || !inTest {
				return nil, false
			}
			return testFields, true
		}
	}
	if !declared || ambiguous {
		return nil, false
	}
	return fields, true
}

// resultType reads the declared result at pos when the function's results,
// expanded per name, number exactly n: the written type must be a named type
// (declaredType), bound against the declaring file's imports.
func resultType(fn goFuncDecl, pos, n int) (goDeclType, bool) {
	var results []goast.Expr
	if fn.ft.Results != nil {
		for _, f := range fn.ft.Results.List {
			for range max(len(f.Names), 1) {
				results = append(results, f.Type)
			}
		}
	}
	if len(results) != n {
		return goDeclType{}, false
	}
	return declaredType(results[pos], fn.imports, fn.rel)
}

// paramFieldType is rule (b): `y.f` where y is an explicitly typed parameter
// (never the receiver) and f is declared directly on y's type. For a type of
// the caller's own package the internal test declarations are visible too; a
// name declared in both, or ambiguous in either, types nothing.
func (p *Parser) paramFieldType(sel *goast.SelectorExpr, params map[*goast.Field]bool, filePath string) (goDeclType, bool) {
	y, ok := sel.X.(*goast.Ident)
	if !ok || y.Obj == nil || y.Obj.Kind != goast.Var {
		return goDeclType{}, false
	}
	field, ok := y.Obj.Decl.(*goast.Field)
	if !ok || !params[field] || p.isReceiver(field) {
		return goDeclType{}, false
	}
	pt, ok := p.paramType(field.Type, filePath)
	if !ok {
		return goDeclType{}, false
	}
	loc, ok := p.locateType(pt, p.uniqueTypeDir)
	if !ok {
		return goDeclType{}, false
	}
	fields, ok := p.fieldsAt(loc, pt.name, loc.peer == nil && pt.qual == "" && loc.dir == filepath.Dir(filePath))
	if !ok {
		return goDeclType{}, false
	}
	t, ok := fields[sel.Sel.Name]
	return t, ok
}

// isReceiver reports whether field is the receiver of the function whose calls
// are being extracted.
func (p *Parser) isReceiver(field *goast.Field) bool {
	return p.recv != nil && slices.Contains(p.recv.List, field)
}

// internalTest reports whether the file being parsed is a `_test.go` file of
// its directory's own package (not an external `p_test` package).
func (p *Parser) internalTest(filePath string) bool {
	if !strings.HasSuffix(filePath, "_test.go") || p.filePkg == "" {
		return false
	}
	return p.packageScan(filepath.Dir(filePath)).pkgName == p.filePkg
}

// testScan returns dir's internal test declarations, memoized per parse and
// cached behind a signature of its test files and the package name.
func (p *Parser) testScan(dir, pkgName string) testDeclEntry {
	if p.memo != nil {
		if e, ok := p.memo.testScans[dir]; ok {
			return e
		}
	}
	e := p.scanTests(dir, pkgName)
	if p.memo != nil {
		p.memo.testScans[dir] = e
	}
	return e
}

// scanTests is testScan without the per-parse memo.
func (p *Parser) scanTests(dir, pkgName string) testDeclEntry {
	absDir := filepath.Join(p.repoRoot, dir)
	if pkgName == "" || inroot.Escapes(p.repoRoot, absDir) {
		return testDeclEntry{}
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return testDeclEntry{}
	}
	var names []string
	var sig strings.Builder
	sig.WriteString(pkgName + ";")
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") || goIgnoredName(e.Name()) {
			continue
		}
		abs := filepath.Join(absDir, e.Name())
		if e.Type()&os.ModeSymlink != 0 && inroot.Escapes(p.repoRoot, abs) {
			continue
		}
		info, ierr := os.Stat(abs)
		if ierr != nil {
			continue
		}
		names = append(names, e.Name())
		fmt.Fprintf(&sig, "%s:%d:%d;", e.Name(), info.Size(), info.ModTime().UnixNano())
	}
	if p.testDeclCache == nil {
		p.testDeclCache = make(map[string]testDeclEntry)
	}
	if cached, ok := p.testDeclCache[dir]; ok && cached.sig == sig.String() {
		return cached
	}
	entry := testDeclEntry{
		sig:       sig.String(),
		funcs:     make(map[string][]goFuncDecl),
		fields:    make(map[string]map[string]goDeclType),
		ambiguous: make(map[string]bool),

		decls:      make(map[string]goTypeDecl),
		methods:    make(map[string]map[string]goMethodDecl),
		badMethods: make(map[string]map[string]bool),
	}
	fset := token.NewFileSet()
	for _, name := range names {
		abs := filepath.Join(absDir, name)
		f, perr := parser.ParseFile(fset, abs, nil, parser.SkipObjectResolution|parser.ParseComments)
		if perr != nil || f.Name.Name != pkgName {
			continue
		}
		rel := filepath.Join(dir, name)
		imports := importSpecs(f)
		constrained := buildConstrained(f, name)
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *goast.FuncDecl:
				if d.Name == nil {
					continue
				}
				if d.Recv == nil {
					entry.funcs[d.Name.Name] = append(entry.funcs[d.Name.Name], newFuncDecl(d, rel, imports, constrained))
				} else {
					entry.harvestMethod(d, rel, imports, constrained)
				}
			case *goast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					if ts, ok := spec.(*goast.TypeSpec); ok && ts.Name.Name != "_" {
						if _, seen := entry.decls[ts.Name.Name]; !seen {
							entry.decls[ts.Name.Name] = goTypeDecl{rel: rel, spec: ts, imports: imports}
						}
						harvestStructFields(entry.fields, entry.ambiguous, ts, imports, rel, constrained)
					}
				}
			}
		}
	}
	p.testDeclCache[dir] = entry
	return entry
}
