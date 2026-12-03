package golang

import (
	"fmt"
	goast "go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/internal/inroot"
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
// of the directory's package (pkgName, the name most files declare; "" on a
// tie): methods maps a receiver type name to its directly declared methods
// (name -> defining relPath, "" when competing files declare it, as build
// variants do), and fields maps a non-generic struct type name to its directly
// declared fields' written types, embedded fields under their type name.
// ambiguousTypes names types declared in more than one file. Neither table
// records promotion.
type pkgTypesEntry struct {
	sig            string
	pkgName        string
	types          map[string]goLocalType
	funcs          map[string]string
	methods        map[string]map[string]string
	fields         map[string]map[string]goDeclType
	ambiguousTypes map[string]bool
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
	e := p.scanPackage(dir)
	p.memo.scans[dir] = e
	return e
}

// scanPackage is packageScan without the per-parse memo.
func (p *Parser) scanPackage(dir string) pkgTypesEntry {
	absDir := filepath.Join(p.repoRoot, dir)
	// A package directory reached through a link out of the root is never
	// scanned: the walk never reads it, so its names are not definitions.
	if inroot.Escapes(p.repoRoot, absDir) {
		return pkgTypesEntry{}
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return pkgTypesEntry{}
	}

	var goFiles []os.DirEntry
	var sig strings.Builder
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		// The walk skips a link that leaves the root; harvesting names from it
		// would read outside the root and aim edges at entities never minted.
		if e.Type()&os.ModeSymlink != 0 && inroot.Escapes(p.repoRoot, filepath.Join(absDir, e.Name())) {
			continue
		}
		goFiles = append(goFiles, e)
		if info, ierr := e.Info(); ierr == nil {
			fmt.Fprintf(&sig, "%s:%d:%d;", e.Name(), info.Size(), info.ModTime().UnixNano())
		}
	}

	if p.pkgTypesCache == nil {
		p.pkgTypesCache = make(map[string]pkgTypesEntry)
	}
	if cached, ok := p.pkgTypesCache[dir]; ok && cached.sig == sig.String() {
		return cached
	}

	entry := pkgTypesEntry{
		sig:            sig.String(),
		types:          make(map[string]goLocalType),
		funcs:          make(map[string]string),
		methods:        make(map[string]map[string]string),
		fields:         make(map[string]map[string]goDeclType),
		ambiguousTypes: make(map[string]bool),
	}
	fset := token.NewFileSet()
	var files []*goast.File
	var rels []string
	for _, e := range goFiles {
		abs := filepath.Join(absDir, e.Name())
		f, perr := parser.ParseFile(fset, abs, nil, parser.SkipObjectResolution)
		if perr != nil {
			continue
		}
		rel, rerr := filepath.Rel(p.repoRoot, abs)
		if rerr != nil {
			rel = abs
		}
		files = append(files, f)
		rels = append(rels, rel)
	}
	entry.pkgName = majorityPackage(files)
	for i, f := range files {
		entry.harvest(f, rels[i])
	}
	p.pkgTypesCache[dir] = entry
	return entry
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
func (entry pkgTypesEntry) harvest(f *goast.File, rel string) {
	ownPackage := entry.pkgName != "" && f.Name.Name == entry.pkgName
	imports := importSpecs(f)
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *goast.GenDecl:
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
					entry.harvestFields(ts, imports, rel)
				}
			}
		case *goast.FuncDecl:
			if d.Name == nil {
				continue
			}
			if d.Recv != nil {
				if ownPackage {
					harvestMethod(entry.methods, d, rel)
				}
				continue
			}
			if _, exists := entry.funcs[d.Name.Name]; !exists {
				entry.funcs[d.Name.Name] = rel
			}
		}
	}
}

// harvestFields records the directly declared fields of a non-generic struct
// type: each named field under its name, an embedded field under its type
// name, with the written type when it is a named type (see declaredType).
func (entry pkgTypesEntry) harvestFields(ts *goast.TypeSpec, imports []goImport, rel string) {
	name := ts.Name.Name
	if _, seen := entry.fields[name]; seen || entry.ambiguousTypes[name] {
		// A second declaration (a build variant): no field of it is
		// trusted, whichever file a build would pick.
		entry.ambiguousTypes[name] = true
		delete(entry.fields, name)
		return
	}
	entry.fields[name] = nil // declared; its fields follow when it is a struct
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
	entry.fields[name] = m
}

// harvestMethod records a method under its receiver's type name. A blank
// method is not recorded, nor a method on a generic type, whose receiver
// (`*Box[T]`) is no bare ident.
func harvestMethod(methods map[string]map[string]string, d *goast.FuncDecl, rel string) {
	if len(d.Recv.List) == 0 || d.Name.Name == "_" {
		return
	}
	recv := d.Recv.List[0].Type
	if s, ok := recv.(*goast.StarExpr); ok {
		recv = s.X
	}
	id, ok := recv.(*goast.Ident)
	if !ok {
		return
	}
	if methods[id.Name] == nil {
		methods[id.Name] = make(map[string]string)
	}
	if prev, exists := methods[id.Name][d.Name.Name]; exists && prev != rel {
		methods[id.Name][d.Name.Name] = "" // competing declarations: build variants
		return
	} else if exists {
		return
	}
	methods[id.Name][d.Name.Name] = rel
}

// majorityPackage is the package name most files declare, or "" on a tie: a
// stray `package main` generator beside a library names nothing.
func majorityPackage(files []*goast.File) string {
	counts := make(map[string]int)
	for _, f := range files {
		counts[f.Name.Name]++
	}
	best, bestN, tie := "", 0, false
	for name, n := range counts {
		switch {
		case n > bestN:
			best, bestN, tie = name, n, false
		case n == bestN:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}
