package golang

import (
	goast "go/ast"
	"path/filepath"
	"sort"
	"strings"

	"github.com/c360studio/semsource/source/ast"
)

// goTypeDecl is a type's own-package declaration as the package scan read it:
// the declaring file, the spec, and that file's imports, against which the
// spec's written types bind (go-interface-implementers D3-D5).
type goTypeDecl struct {
	rel     string
	spec    *goast.TypeSpec
	imports []goImport
}

// goMethodDecl is a method's declaration: its file, its signature and that
// file's imports.
type goMethodDecl struct {
	rel     string
	ft      *goast.FuncType
	imports []goImport
}

// recordMethodDecl keeps the declaration of the method harvestMethod just
// recorded for this file. It is read only while methods still names this file
// (a competing or constrained declaration blanks that entry).
func (entry pkgTypesEntry) recordMethodDecl(d *goast.FuncDecl, rel string, imports []goImport) {
	if len(d.Recv.List) == 0 {
		return
	}
	recv := d.Recv.List[0].Type
	if s, ok := recv.(*goast.StarExpr); ok {
		recv = s.X
	}
	id, ok := recv.(*goast.Ident)
	if !ok || entry.methods[id.Name][d.Name.Name] != rel {
		return
	}
	if entry.methodDecls[id.Name] == nil {
		entry.methodDecls[id.Name] = make(map[string]goMethodDecl)
	}
	if _, seen := entry.methodDecls[id.Name][d.Name.Name]; !seen {
		entry.methodDecls[id.Name][d.Name.Name] = goMethodDecl{rel: rel, ft: d.Type, imports: imports}
	}
}

// uniqueDecl returns name's declaration when the package declares it exactly
// once, in an unconstrained file of its own package: the scan's existing
// ambiguity evidence, with no build-file selection of its own (D5).
func (entry pkgTypesEntry) uniqueDecl(name string) (goTypeDecl, bool) {
	d, ok := entry.decls[name]
	if !ok || entry.ambiguousTypes[name] {
		return goTypeDecl{}, false
	}
	return d, true
}

// ownDeclares reports whether an own-package production file the go tool
// compiles declares type name, in any build: the evidence uniqueDecl reads,
// which ignored and foreign-package files never enter.
func (entry pkgTypesEntry) ownDeclares(name string) bool {
	_, ok := entry.decls[name]
	return ok || entry.ambiguousTypes[name]
}

// uniqueMethod returns the declaration of method m declared directly on type
// t, when exactly one unconstrained own-package file declares it.
func (entry pkgTypesEntry) uniqueMethod(t, m string) (goMethodDecl, bool) {
	rel := entry.methods[t][m]
	if rel == "" {
		return goMethodDecl{}, false
	}
	d, ok := entry.methodDecls[t][m]
	if !ok || d.rel != rel {
		return goMethodDecl{}, false
	}
	return d, true
}

// qualifiedTypeID returns the definition ID of `q.N` when q binds strictly
// (resolveQualifier) to an admitted in-repo directory whose package declares N
// exactly once, unconstrained, in a file the source publishes. Any doubt
// reports false and the caller runs base's lookup verbatim (D5).
func (p *Parser) qualifiedTypeID(q, n, filePath string) (string, bool) {
	path, ok := p.resolveQualifier(q, p.importSpecs, filePath)
	if !ok {
		return "", false
	}
	dir, ok := p.methodImportDir(path, filePath)
	if !ok || !p.admitsDir(dir) {
		return "", false
	}
	scan := p.packageScan(dir)
	d, ok := scan.uniqueDecl(n)
	if !ok || !p.admitsFile(d.rel, scan.symbols[d.rel]) {
		return "", false
	}
	return ast.NewCodeEntity(p.authority, "golang", p.project, goTypeKind(d.spec.Type), n, d.rel).ID, true
}

// implementsOf returns the interfaces the type declared by ts in filePath
// implements, by D1-D4: ts must be the package's unique unconstrained
// declaration of a non-generic, non-alias, non-interface type; each candidate
// interface (own package, or an admitted in-repo package the type's package
// imports) must be non-generic, declared the same way in a published file, and
// made only of explicitly declared methods; and each of its methods must be
// declared directly on the type with a signature of supported, identical
// types. Promotion, embedded interfaces and type-set elements are never
// followed: any doubt gives no edge.
func (p *Parser) implementsOf(ts *goast.TypeSpec, filePath string) []string {
	if ts.TypeParams != nil || ts.Assign.IsValid() {
		return nil
	}
	if _, isIface := ts.Type.(*goast.InterfaceType); isIface {
		return nil
	}
	if p.internalTest(filePath) {
		return p.testImplementsOf(ts, filePath)
	}
	dir := filepath.Dir(filePath)
	scan := p.packageScan(dir)
	if scan.pkgName == "" || scan.pkgName != p.filePkg {
		return nil
	}
	name := ts.Name.Name
	if d, ok := scan.uniqueDecl(name); !ok || d.rel != filePath || len(scan.methods[name]) == 0 {
		return nil
	}
	methodOf := func(m string) (goMethodDecl, bool) { return scan.uniqueMethod(name, m) }
	return p.matchInterfaces(dir, methodOf, p.candidateDirs(dir, scan, filePath), keyRules{}, keyRules{})
}

// testImplementsOf is implementsOf for a type declared in a same-package
// internal test file (go-test-implementers D1-D3): the type and its methods
// come from the directory's internal test declarations, each declared once,
// unconstrained, with no production declaration of the name; candidates add
// the type's package's direct importers (D2); both signatures bind strictly
// in their declaring files, and the test method's bare names see the test
// declarations first (D3). Production types never reach this path.
func (p *Parser) testImplementsOf(ts *goast.TypeSpec, filePath string) []string {
	dir := filepath.Dir(filePath)
	scan := p.packageScan(dir)
	name := ts.Name.Name
	// Own-package evidence only: an ignored or foreign-package file's type
	// of this name is not a competitor (review round 1 finding 2).
	if scan.ownDeclares(name) {
		return nil
	}
	tests := p.testScan(dir, scan.pkgName)
	if d, ok := tests.uniqueType(name); !ok || d.rel != filePath || len(tests.methods[name]) == 0 {
		return nil
	}
	// A production declaration of a needed method, constrained or not, is a
	// competitor (review round 1 finding 1).
	methodOf := func(m string) (goMethodDecl, bool) {
		if scan.methodSeen[name][m] {
			return goMethodDecl{}, false
		}
		return tests.uniqueMethod(name, m)
	}
	cands := p.candidateDirs(dir, scan, filePath)
	seen := make(map[string]bool, len(cands))
	for _, c := range cands {
		seen[c] = true
	}
	var extra []string
	for _, imp := range p.importersOf(filepath.Clean(dir)) {
		if !seen[imp] {
			seen[imp] = true
			extra = append(extra, imp)
		}
	}
	sort.Strings(extra)
	return p.matchInterfaces(dir, methodOf, append(cands, extra...),
		keyRules{strict: true}, keyRules{strict: true, shadow: &tests})
}

// matchInterfaces returns the IDs of the interfaces in dirs that the type in
// directory dir, whose methods methodOf returns, satisfies: iface rules key the
// interface's signatures, impl rules the type's.
func (p *Parser) matchInterfaces(dir string, methodOf func(string) (goMethodDecl, bool), dirs []string, iface, impl keyRules) []string {
	var out []string
	for _, cdir := range dirs {
		cscan := p.packageScan(cdir)
		names := make([]string, 0, len(cscan.decls))
		for n := range cscan.decls {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, iname := range names {
			idecl, ok := cscan.uniqueDecl(iname)
			if !ok {
				continue
			}
			// Cheap checks first: the file probe runs only for an
			// interface the type satisfies (review round 1, finding 3).
			if _, isIface := idecl.spec.Type.(*goast.InterfaceType); !isIface {
				continue
			}
			if !p.satisfies(methodOf, dir, idecl, cdir, iface, impl) || !p.admitsFile(idecl.rel, cscan.symbols[idecl.rel]) {
				continue
			}
			out = append(out, ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeInterface, iname, idecl.rel).ID)
		}
	}
	return out
}

// candidateDirs is the type's own directory followed by each admitted in-repo
// directory an import of its package's own files reaches (D2), sorted.
func (p *Parser) candidateDirs(dir string, scan pkgTypesEntry, filePath string) []string {
	seen := map[string]bool{filepath.Clean(dir): true}
	var imported []string
	for path := range scan.importPaths {
		d, ok := p.methodImportDir(path, filePath)
		if !ok {
			continue
		}
		d = filepath.Clean(d)
		if seen[d] || !p.admitsDir(d) {
			continue
		}
		seen[d] = true
		imported = append(imported, d)
	}
	sort.Strings(imported)
	return append([]string{filepath.Clean(dir)}, imported...)
}

// satisfies reports whether the type in directory tdir whose directly
// declared methods methodOf returns declares every method of the interface
// idecl (directory idir) with an identical supported signature (D3, D4),
// keying the interface's signatures by iface and the type's by impl.
func (p *Parser) satisfies(methodOf func(string) (goMethodDecl, bool), tdir string, idecl goTypeDecl, idir string, iface, impl keyRules) bool {
	if idecl.spec.TypeParams != nil || idecl.spec.Assign.IsValid() {
		return false
	}
	it, ok := idecl.spec.Type.(*goast.InterfaceType)
	if !ok || it.Methods == nil || len(it.Methods.List) == 0 {
		return false
	}
	seen := make(map[string]bool)
	for _, field := range it.Methods.List {
		// An embedded interface or a type-set element has no name: the
		// interface is skipped whole, never assembled (D3).
		if len(field.Names) != 1 {
			return false
		}
		ft, ok := field.Type.(*goast.FuncType)
		if !ok {
			return false
		}
		m := field.Names[0].Name
		if m == "_" || seen[m] {
			return false
		}
		seen[m] = true
		if !goast.IsExported(m) && filepath.Clean(tdir) != filepath.Clean(idir) {
			return false // an unexported method belongs to its own package
		}
		tm, ok := methodOf(m)
		if !ok {
			return false
		}
		want, ok := p.signatureKey(ft, idecl.imports, idecl.rel, iface)
		if !ok {
			return false
		}
		got, ok := p.signatureKey(tm.ft, tm.imports, tm.rel, impl)
		if !ok || got != want {
			return false
		}
	}
	return true
}

// keyRules selects how typeKey binds names. The zero value is the production
// rule. On the test-implementer path (go-test-implementers D3) strict binds a
// qualifier only through exactly one import (uniqueBinding), and shadow, the
// directory's internal test declarations, makes a bare name any of them
// declares unsupported before a production or predeclared type is accepted.
type keyRules struct {
	strict bool
	shadow *testDeclEntry
}

// signatureKey renders a signature's parameter and result types, each
// normalized in its declaring file (typeKey); names are dropped and a grouped
// `a, b T` counts twice. Any unsupported type, a variadic or type parameters
// report false (D4).
func (p *Parser) signatureKey(ft *goast.FuncType, imports []goImport, rel string, r keyRules) (string, bool) {
	if ft == nil || ft.TypeParams != nil {
		return "", false
	}
	var b strings.Builder
	list := func(fl *goast.FieldList) bool {
		b.WriteByte('(')
		if fl != nil {
			for _, f := range fl.List {
				k, ok := p.typeKey(f.Type, imports, rel, r)
				if !ok {
					return false
				}
				n := len(f.Names)
				if n == 0 {
					n = 1
				}
				for i := 0; i < n; i++ {
					b.WriteString(k)
					b.WriteByte(',')
				}
			}
		}
		b.WriteByte(')')
		return true
	}
	if !list(ft.Params) || !list(ft.Results) {
		return "", false
	}
	return b.String(), true
}

// typeKey normalizes a written type in its declaring file to a string that
// identifies the type, or reports false (D4). Supported: a named type of the
// file's package declared exactly once, unconstrained (`dir:<dir>.N`); a
// predeclared type the package does not redeclare (`N`); `q.N` bound strictly
// to an admitted in-repo package declaring N the same way (`dir:<dir>.N`), or
// by explicit alias to an external path (`path:<path>.N`); and a slice of one
// of those. Everything else is unsupported until a named case needs it.
func (p *Parser) typeKey(expr goast.Expr, imports []goImport, rel string, r keyRules) (string, bool) {
	switch t := expr.(type) {
	case *goast.Ident:
		if r.shadow != nil && r.shadow.declares(t.Name) {
			return "", false
		}
		dir := filepath.Clean(filepath.Dir(rel))
		scan := p.packageScan(dir)
		declared := false
		if r.strict {
			declared = scan.ownDeclares(t.Name) // review round 1 finding 2
		} else {
			_, declared = scan.types[t.Name]
		}
		if declared {
			if _, ok := scan.uniqueDecl(t.Name); !ok {
				return "", false
			}
			return "dir:" + dir + "." + t.Name, true
		}
		if predeclaredType(t.Name) {
			return t.Name, true
		}
		return "", false
	case *goast.SelectorExpr:
		q, ok := t.X.(*goast.Ident)
		if !ok {
			return "", false
		}
		var path string
		if r.strict {
			path, ok = p.uniqueBinding(q.Name, imports, rel)
		} else {
			path, ok = p.resolveQualifier(q.Name, imports, rel)
		}
		if !ok {
			return "", false
		}
		if dir, inRepo := p.methodImportDir(path, rel); inRepo {
			if !p.admitsDir(dir) {
				return "", false
			}
			if _, ok := p.packageScan(dir).uniqueDecl(t.Sel.Name); !ok {
				return "", false
			}
			return "dir:" + filepath.Clean(dir) + "." + t.Sel.Name, true
		}
		if !explicitAlias(q.Name, imports) {
			return "", false
		}
		return "path:" + path + "." + t.Sel.Name, true
	case *goast.ArrayType:
		if t.Len != nil {
			return "", false
		}
		switch t.Elt.(type) {
		case *goast.Ident, *goast.SelectorExpr:
		default:
			return "", false
		}
		k, ok := p.typeKey(t.Elt, imports, rel, r)
		if !ok {
			return "", false
		}
		return "[]" + k, true
	}
	return "", false
}

// explicitAlias reports whether an import binds q by an explicit name.
func explicitAlias(q string, imports []goImport) bool {
	for _, imp := range imports {
		if imp.name == q {
			return true
		}
	}
	return false
}

// predeclaredType reports Go's predeclared type names usable in a signature.
func predeclaredType(name string) bool {
	switch name {
	case "bool", "byte", "complex64", "complex128", "error", "float32", "float64",
		"int", "int8", "int16", "int32", "int64", "rune", "string",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "any":
		return true
	}
	return false
}
