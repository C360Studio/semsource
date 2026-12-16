package golang

import (
	"fmt"
	goast "go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/c360studio/semsource/source/ast"
)

// goLocalType records where a same-package type is defined and its real kind, so
// a bare type reference resolves to the entity ID of its DEFINITION — with the
// correct kind segment (struct/interface/type) and, when it lives in a sibling
// file, that file's path (task #46, code-reference-resolution).
type goLocalType struct {
	relPath string
	kind    ast.CodeEntityType
}

// pkgTypesEntry caches one package directory's declaration maps behind a content
// signature so the directory is re-parsed only when a source file is added,
// removed, or edited — not once per file in the package. One scan harvests both
// type declarations and package-level functions (go-callgraph-recall D1): funcs
// maps a `Recv == nil` FuncDecl's name to its defining relPath so calls resolve
// to the definition's own entity ID, cross-file and cross-package alike.
//
// For method resolution (go-method-call-edges D1-D3), harvested only from files
// of the directory's package (pkgName, the name every candidate file declares;
// "" when they disagree): methods maps a receiver type name to its directly declared methods
// (name -> defining relPath, "" when competing files declare it, as build
// variants do), and fields maps a non-generic struct type name to its directly
// declared fields' written types, embedded fields under their type name.
// ambiguousTypes names types declared in more than one file. Neither table
// records promotion.
//
// For implementers and qualified type references (go-interface-implementers
// D3-D5), decls keeps each type's first own-package declaration and
// methodDecls each method's declaration; either counts only where the tables
// above already show it unique and unconstrained (ambiguousTypes unset, a
// non-empty methods entry). importPaths is every import path of the package's
// own files: the in-repo packages whose interfaces its types are checked
// against.
type pkgTypesEntry struct {
	sig            string
	pkgName        string
	types          map[string]goLocalType
	funcs          map[string]string
	funcDecls      map[string][]goFuncDecl // every own-package declaration of each package function
	methods        map[string]map[string]string
	fields         map[string]map[string]goDeclType
	ambiguousTypes map[string]bool
	symbols        map[string]int // relPath -> symbol entities ParseFile mints for it
	// failed is set when the scan could not read the directory or one of its
	// production files; such a scan is never cached, and it leaves the
	// package's ownership unknown (localPackage; round-5 ruling 7532080306).
	failed      bool
	decls       map[string]goTypeDecl
	methodDecls map[string]map[string]goMethodDecl
	importPaths map[string]bool
	// methodSeen records every own-package method declaration, constrained or
	// not, by receiver type name with parentheses removed. Only the
	// test-implementer path reads it, as competitor evidence
	// (go-test-implementers D1, review round 1 finding 1).
	methodSeen map[string]map[string]bool
	// typeCands lists every top-level type declaration of the package's own
	// compiled files by name, with its file's build-constraint key, for bare
	// local type references (localTypeTarget, type-param-binding D1/D2).
	typeCands map[string][]goTypeCand
	// valueDecls is every own-package declaration of each package constant
	// and variable. Only BuildView reads it (link-cross-repo-go-uses D1).
	valueDecls map[string][]goValueDecl
	// genericMethods is methods for receivers with type parameters
	// (`*Box[T]`). Only BuildView reads it: the hand resolver links no call on
	// a generic type of its own repository (#755).
	genericMethods map[string]map[string]string
}

// goValueDecl is one package-level constant or variable declaration.
type goValueDecl struct {
	rel         string
	kind        ast.CodeEntityType
	constrained bool
}

// goTypeCand is one declaration of a type name in a package's own files.
type goTypeCand struct {
	rel  string
	kind ast.CodeEntityType
	key  string
}

// packageTypes returns the top-level type declarations of the package (= the
// directory) containing fromRelPath, mapping name -> (defining relPath, kind).
// A bare Go type name refers to a type in the SAME package, which may live in a
// different file, so resolution needs a sibling scan (go/parser, declarations
// only).
func (p *Parser) packageTypes(fromRelPath string) map[string]goLocalType {
	return p.packageScan(filepath.Dir(fromRelPath)).types
}

// packageFuncs returns the package-level function declarations (name -> defining
// relPath) of the package at the repo-relative directory dirRel. Methods are
// excluded — a bare or package-qualified call name can only denote a `Recv ==
// nil` function.
func (p *Parser) packageFuncs(dirRel string) map[string]string {
	return p.packageScan(dirRel).funcs
}

// packageScan parses the declarations of every production Go file in one
// package directory, harvesting types and package-level funcs in a single pass.
// The scan is cached per directory on the Parser behind a name+size+mtime
// signature: a bulk index of an N-file package re-parses each directory once (not
// N times), and a watch edit to any sibling changes the signature and rebuilds, so
// the maps also stay fresh. `_test.go` files are excluded — production code cannot
// reference a test-only declaration, and an external `p_test` declaration must
// never shadow the production definition it doubles.
func (p *Parser) packageScan(dir string) pkgTypesEntry {
	if p.memo == nil {
		return p.scanPackage(dir)
	}
	if e, ok := p.memo.scans[dir]; ok {
		return e
	}
	e := p.walkScan(dir)
	p.memo.scans[dir] = e
	return e
}

// failedScansKey keys a parser's table of failed package scans in a walk's
// scope.
type failedScansKey struct{ p *Parser }

// failedScans is one parser's table of failed package scans for one walk.
type failedScans struct {
	mu sync.Mutex
	m  map[string]pkgTypesEntry
}

// walkFailedScans returns this parser's table of failed scans for the walk the
// parse belongs to, or nil outside a walk. It is fetched when ParseFile starts,
// never from inside another walk-scope build, whose lock it would wait on.
func (p *Parser) walkFailedScans() *failedScans {
	if p.memo.walk == nil {
		return nil
	}
	v, _ := p.memo.walk.Value(failedScansKey{p: p}, func() (any, error) {
		return &failedScans{m: make(map[string]pkgTypesEntry)}, nil
	})
	return v.(*failedScans)
}

// walkScan is scanPackage, except that inside a walk a failed scan is kept
// for the rest of the walk. It is never cached across passes (round-5 ruling
// 7532080306), but without this every sibling file's parse would scan the
// directory again: quadratic in a testdata directory of fixtures that do not
// parse. The next pass or watch parse retries it.
func (p *Parser) walkScan(dir string) pkgTypesEntry {
	fs := p.memo.failedScans
	if fs == nil {
		return p.scanPackage(dir)
	}
	fs.mu.Lock()
	e, ok := fs.m[dir]
	fs.mu.Unlock()
	if ok {
		return e
	}
	if e = p.scanPackage(dir); e.failed {
		fs.mu.Lock()
		fs.m[dir] = e
		fs.mu.Unlock()
	}
	return e
}

// scanPackage is packageScan without the per-parse memo.
func (p *Parser) scanPackage(dir string) pkgTypesEntry {
	absDir := filepath.Join(p.repoRoot, dir)
	// A package directory reached through a link out of the root is never
	// scanned: the walk never reads it, so its names are not definitions.
	// A link that cannot be resolved leaves the package's ownership unknown
	// (round-6 ruling 7533520338): the scan fails and is retried.
	if inside, err := inRootTarget(p.repoRoot, absDir); err != nil {
		return pkgTypesEntry{failed: true}
	} else if !inside {
		return pkgTypesEntry{}
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return pkgTypesEntry{failed: !isAbsent(err)}
	}

	var goFiles []os.DirEntry
	var sig strings.Builder
	failed := false
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		// The walk skips a link that leaves the root; harvesting names from it
		// would read outside the root and aim edges at entities never minted.
		// A confirmed outside or dangling link stays excluded; one whose
		// target cannot be looked up fails the scan (ownership unknown).
		if e.Type()&os.ModeSymlink != 0 {
			inside, err := inRootTarget(p.repoRoot, filepath.Join(absDir, e.Name()))
			if err != nil {
				failed = true
				continue
			}
			if !inside {
				continue
			}
		}
		goFiles = append(goFiles, e)
		// Sign the file the parser reads: an admitted in-root link is signed
		// by its target, so editing the target rebuilds the scan.
		info, ierr := e.Info()
		if ierr == nil && e.Type()&os.ModeSymlink != 0 {
			info, ierr = os.Stat(filepath.Join(absDir, e.Name()))
		}
		if ierr == nil {
			fmt.Fprintf(&sig, "%s:%d:%d;", e.Name(), info.Size(), info.ModTime().UnixNano())
		} else if !isAbsent(ierr) { // a file removed since ReadDir is simply gone
			failed = true
		}
	}

	if p.pkgTypesCache == nil {
		p.pkgTypesCache = make(map[string]pkgTypesEntry)
	}
	if cached, ok := p.pkgTypesCache[dir]; ok && cached.sig == sig.String() && !failed {
		return cached
	}

	entry := newPkgTypesEntry(sig.String())
	fset := token.NewFileSet()
	var files []*goast.File
	var rels []string
	for _, e := range goFiles {
		abs := filepath.Join(absDir, e.Name())
		f, perr := parser.ParseFile(fset, abs, nil, parser.SkipObjectResolution|parser.ParseComments)
		if perr != nil {
			failed = true
			continue
		}
		rel, rerr := filepath.Rel(p.repoRoot, abs)
		if rerr != nil {
			rel = abs
		}
		files = append(files, f)
		rels = append(rels, rel)
	}
	entry.harvestFiles(files, rels)
	if failed {
		entry.failed = true
		return entry // retried by the next parse, whatever the signature
	}
	p.pkgTypesCache[dir] = entry
	return entry
}

// newPkgTypesEntry is an empty package scan behind signature sig.
func newPkgTypesEntry(sig string) pkgTypesEntry {
	return pkgTypesEntry{
		sig:            sig,
		types:          make(map[string]goLocalType),
		funcs:          make(map[string]string),
		funcDecls:      make(map[string][]goFuncDecl),
		methods:        make(map[string]map[string]string),
		fields:         make(map[string]map[string]goDeclType),
		ambiguousTypes: make(map[string]bool),
		symbols:        make(map[string]int),
		decls:          make(map[string]goTypeDecl),
		methodDecls:    make(map[string]map[string]goMethodDecl),
		importPaths:    make(map[string]bool),
		methodSeen:     make(map[string]map[string]bool),
		typeCands:      make(map[string][]goTypeCand),
		valueDecls:     make(map[string][]goValueDecl),
		genericMethods: make(map[string]map[string]string),
	}
}

// harvestFiles fills entry from one package directory's parsed production
// files (rels: their repo-relative paths): the package name the candidates
// agree on, then each file's declarations.
func (entry *pkgTypesEntry) harvestFiles(files []*goast.File, rels []string) {
	constrained := make([]bool, len(files))
	for i, f := range files {
		constrained[i] = buildConstrained(f, filepath.Base(rels[i]))
	}
	entry.pkgName = packageName(files, rels, constrained)
	for i, f := range files {
		entry.harvest(f, rels[i], constrained[i])
		entry.harvestTypeCands(f, rels[i])
	}
}

// harvestTypeCands records f's top-level type declarations as candidates for
// bare local type references, when f is one of the package's own compiled
// files.
func (entry *pkgTypesEntry) harvestTypeCands(f *goast.File, rel string) {
	base := filepath.Base(rel)
	if entry.pkgName == "" || f.Name.Name != entry.pkgName || goIgnoredName(base) {
		return
	}
	key := buildConstraintKey(f, base)
	for _, decl := range f.Decls {
		gd, ok := decl.(*goast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			if ts, ok := spec.(*goast.TypeSpec); ok && ts.Name.Name != "_" {
				entry.typeCands[ts.Name.Name] = append(entry.typeCands[ts.Name.Name], goTypeCand{rel: rel, kind: goTypeKind(ts.Type), key: key})
			}
		}
	}
}

// packageName is the name the package's files declare, set only when every
// candidate agrees: the files every build compiles, else every selectable file.
// An ignored file name and a `package documentation` file, which go/build
// ignores, never count. Any disagreement leaves it "" and no build rule decides
// between them (go-method-call-edges review rounds 7 and 9). It serves method
// resolution only; function-kind calls never read it.
func packageName(files []*goast.File, rels []string, constrained []bool) string {
	var plain, selectable []*goast.File
	for i, f := range files {
		if goIgnoredName(filepath.Base(rels[i])) || f.Name.Name == "documentation" {
			continue
		}
		selectable = append(selectable, f)
		if !constrained[i] {
			plain = append(plain, f)
		}
	}
	if len(plain) == 0 {
		plain = selectable
	}
	name := ""
	for _, f := range plain {
		switch {
		case name == "":
			name = f.Name.Name
		case f.Name.Name != name:
			return ""
		}
	}
	return name
}

// goTypeKind classifies a type spec's underlying expression, matching how
// extractTypeSpec classifies a definition (struct / interface / everything-else).
func goTypeKind(expr goast.Expr) ast.CodeEntityType {
	switch expr.(type) {
	case *goast.StructType:
		return ast.TypeStruct
	case *goast.InterfaceType:
		return ast.TypeInterface
	default:
		return ast.TypeType
	}
}

// harvest records one file's top-level declarations; the first declaration
// of a name wins.
//
// For the method and field tables only files of the directory's package that
// the go tool compiles count (no `_`/`.`-prefixed name). A declaration in a
// build-constrained file exists in some builds only, so it never resolves: its
// type is marked ambiguous and its method recorded as "" (review round 2).
func (entry pkgTypesEntry) harvest(f *goast.File, rel string, constrained bool) {
	ownPackage := entry.pkgName != "" && f.Name.Name == entry.pkgName && !goIgnoredName(filepath.Base(rel))
	imports := importSpecs(f)
	entry.symbols[rel] = symbolCount(f)
	if ownPackage {
		for _, imp := range imports {
			entry.importPaths[imp.path] = true
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *goast.GenDecl:
			if ownPackage {
				entry.harvestValues(d, rel, constrained)
			}
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*goast.TypeSpec)
				if !ok {
					continue
				}
				if _, exists := entry.types[ts.Name.Name]; !exists {
					entry.types[ts.Name.Name] = goLocalType{relPath: rel, kind: goTypeKind(ts.Type)}
				}
				if ownPackage {
					// A blank type binds nothing and is never published.
					if _, seen := entry.decls[ts.Name.Name]; !seen && ts.Name.Name != "_" {
						entry.decls[ts.Name.Name] = goTypeDecl{rel: rel, spec: ts, imports: imports}
					}
					entry.harvestFields(ts, imports, rel, constrained)
				}
			}
		case *goast.FuncDecl:
			if d.Name == nil {
				continue
			}
			if d.Recv != nil {
				if ownPackage {
					harvestMethod(entry.methods, entry.genericMethods, d, rel, constrained)
					entry.recordMethodDecl(d, rel, imports)
					if t, ok := recvTypeName(d); ok {
						if entry.methodSeen[t] == nil {
							entry.methodSeen[t] = make(map[string]bool)
						}
						entry.methodSeen[t][d.Name.Name] = true
					}
				}
				continue
			}
			if _, exists := entry.funcs[d.Name.Name]; !exists {
				entry.funcs[d.Name.Name] = rel
			}
			if ownPackage {
				entry.funcDecls[d.Name.Name] = append(entry.funcDecls[d.Name.Name], newFuncDecl(d, rel, imports, constrained))
			}
		}
	}
}

// harvestValues records the names a const or var declaration declares.
func (entry pkgTypesEntry) harvestValues(d *goast.GenDecl, rel string, constrained bool) {
	var kind ast.CodeEntityType
	switch d.Tok {
	case token.CONST:
		kind = ast.TypeConst
	case token.VAR:
		kind = ast.TypeVar
	default:
		return
	}
	for _, spec := range d.Specs {
		vs, ok := spec.(*goast.ValueSpec)
		if !ok {
			continue
		}
		for _, n := range vs.Names {
			if n.Name != "_" {
				entry.valueDecls[n.Name] = append(entry.valueDecls[n.Name], goValueDecl{rel: rel, kind: kind, constrained: constrained})
			}
		}
	}
}

// harvestFields records the directly declared fields of a non-generic struct
// type: each named field under its name, an embedded field under its type
// name, with the written type when it is a named type (see declaredType).
func (entry pkgTypesEntry) harvestFields(ts *goast.TypeSpec, imports []goImport, rel string, constrained bool) {
	harvestStructFields(entry.fields, entry.ambiguousTypes, ts, imports, rel, constrained)
}

// harvestStructFields is harvestFields over explicit tables, shared with the
// internal test declarations (testDeclEntry).
func harvestStructFields(fields map[string]map[string]goDeclType, ambiguous map[string]bool, ts *goast.TypeSpec, imports []goImport, rel string, constrained bool) {
	name := ts.Name.Name
	if _, seen := fields[name]; seen || constrained || ambiguous[name] {
		// A second or build-constrained declaration (a build variant): the
		// type is not the same in every build, so neither its fields nor its
		// methods are trusted.
		ambiguous[name] = true
		delete(fields, name)
		return
	}
	fields[name] = nil // declared; its fields follow when it is a struct
	st, ok := ts.Type.(*goast.StructType)
	// A generic struct's fields may be typed by its type parameters. No
	// resolvable chain reaches them today (only its own generic methods could,
	// and those resolve nothing); the guard keeps it that way.
	if !ok || ts.TypeParams != nil || st.Fields == nil {
		return
	}
	m := make(map[string]goDeclType)
	for _, field := range st.Fields.List {
		t, ok := declaredType(field.Type, imports, rel)
		if !ok {
			continue
		}
		if len(field.Names) == 0 {
			m[t.name] = t
			continue
		}
		for _, n := range field.Names {
			m[n.Name] = t
		}
	}
	fields[name] = m
}

// recvTypeName returns the receiver's base type name when the receiver is a
// legal method receiver: one field with at most one name, whose type is T or
// *T with any parentheses around the whole or the pointee (`(T)`, `*(T)`,
// `(*T)`). Anything else (`**T`, `*(*T)`, two names or fields, a generic,
// qualified or composite type) reports false: the test-implementer path's
// reading of methods and production competitors (review rounds 1 and 2,
// finding 1). The production tables keep harvestMethod's reading.
func recvTypeName(d *goast.FuncDecl) (string, bool) {
	if d.Recv == nil || len(d.Recv.List) != 1 || d.Name.Name == "_" {
		return "", false
	}
	field := d.Recv.List[0]
	if len(field.Names) > 1 {
		return "", false
	}
	recv := goast.Unparen(field.Type)
	if star, ok := recv.(*goast.StarExpr); ok {
		recv = goast.Unparen(star.X)
	}
	id, ok := recv.(*goast.Ident)
	if !ok {
		return "", false
	}
	return id.Name, true
}

// harvestMethod records a method under its receiver's type name, in generic
// when the receiver has type parameters (`*Box[T]`) and in methods otherwise.
// A blank method is not recorded.
func harvestMethod(methods, generic map[string]map[string]string, d *goast.FuncDecl, rel string, constrained bool) {
	if len(d.Recv.List) == 0 || d.Name.Name == "_" {
		return
	}
	recv := d.Recv.List[0].Type
	if s, ok := recv.(*goast.StarExpr); ok {
		recv = s.X
	}
	switch t := recv.(type) {
	case *goast.IndexExpr:
		recv, methods = t.X, generic
	case *goast.IndexListExpr:
		recv, methods = t.X, generic
	}
	id, ok := recv.(*goast.Ident)
	if !ok {
		return
	}
	if methods[id.Name] == nil {
		methods[id.Name] = make(map[string]string)
	}
	if constrained {
		methods[id.Name][d.Name.Name] = "" // declared in some builds only
		return
	}
	if prev, exists := methods[id.Name][d.Name.Name]; exists && prev != rel {
		methods[id.Name][d.Name.Name] = "" // competing declarations: build variants
		return
	} else if exists {
		return
	}
	methods[id.Name][d.Name.Name] = rel
}

// symbolCount is how many symbol entities ParseFile mints for f, counted as
// extractDeclaration counts them, so a source's per-file symbol cap can be
// applied to a lookup target before an edge names it.
func symbolCount(f *goast.File) int {
	n := 0
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *goast.FuncDecl:
			if !unaddressableFunc(d) {
				n++
			}
		case *goast.GenDecl:
			for _, spec := range d.Specs {
				switch sp := spec.(type) {
				case *goast.TypeSpec:
					if sp.Name.Name != "_" {
						n += 1 + len(entityFields(sp))
					}
				case *goast.ValueSpec:
					if d.Tok != token.CONST && d.Tok != token.VAR {
						continue
					}
					for _, name := range sp.Names {
						if name.Name != "_" {
							n++
						}
					}
				}
			}
		}
	}
	return n
}
