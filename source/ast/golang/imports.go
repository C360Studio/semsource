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
// methods maps a receiver type name to its directly declared methods (name ->
// defining relPath), and fields maps a non-generic struct type name to its
// directly declared fields' written types, embedded fields under their type
// name (go-method-call-edges D1-D3). Neither records promotion.
type pkgTypesEntry struct {
	sig     string
	types   map[string]goLocalType
	funcs   map[string]string
	methods map[string]map[string]string
	fields  map[string]map[string]goDeclType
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
		sig:     sig.String(),
		types:   make(map[string]goLocalType),
		funcs:   make(map[string]string),
		methods: make(map[string]map[string]string),
		fields:  make(map[string]map[string]goDeclType),
	}
	fset := token.NewFileSet()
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
		entry.harvest(f, rel)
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
	imports := fileImports(f)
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
					harvestFields(entry.fields, ts, imports, rel)
				}
			}
		case *goast.FuncDecl:
			if d.Name == nil {
				continue
			}
			if d.Recv != nil {
				harvestMethod(entry.methods, d, rel)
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
func harvestFields(fields map[string]map[string]goDeclType, ts *goast.TypeSpec, imports map[string]string, rel string) {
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
	fields[ts.Name.Name] = m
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
	if _, exists := methods[id.Name][d.Name.Name]; !exists {
		methods[id.Name][d.Name.Name] = rel
	}
}
