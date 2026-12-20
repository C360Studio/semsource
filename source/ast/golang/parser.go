// Package golang provides Go AST parsing and code entity extraction.
package golang

import (
	"context"
	"fmt"
	goast "go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
)

func init() {
	ast.DefaultRegistry.Register("go", []string{".go"},
		func(authority entityid.Authority, project, repoRoot string) ast.FileParser {
			return NewParser(authority, project, repoRoot)
		})
}

// Parser extracts code entities from Go source files
type Parser struct {
	// authority is the effective deployment authority for entity IDs
	authority entityid.Authority

	// project is the project name for entity IDs
	project string

	// repoRoot is the root directory of the repository
	repoRoot string

	// importMap holds the current file's imports, keyed by local name (alias or
	// last path segment), for type references' markers (typeNameToEntityID)
	importMap map[string]string

	// importSpecs, fileScope and filePkg describe the file being parsed for
	// method resolution: its imports with their explicit names, its file
	// scope (to tell a package-level type from a local one) and its package
	// clause (go-method-call-edges).
	importSpecs []goImport
	fileScope   *goast.Scope
	filePkg     string
	// fileRel, fileTypes and fileKey describe the file being parsed for bare
	// local type references (localTypeTarget): its repo-relative path, its
	// own top-level types by kind, and its build-constraint key.
	fileRel   string
	fileTypes map[string]ast.CodeEntityType
	fileKey   string

	// legacyImports is the same file's imports as base's fileImports keyed
	// them, for function-kind calls (funcCallImport, #642).
	legacyImports []legacyImport

	// admitDir, when set by the owning source, reports whether its walk
	// indexes a repo-relative directory; lookups never target one it skips.
	admitDir func(dir string) bool

	// admitFile, when set by the owning source, reports whether it publishes
	// a file's symbols (a per-file cap or asset guard may not).
	admitFile func(rel string, symbols int) bool

	// memo holds directory answers for the duration of one ParseFile.
	memo *parseMemo

	// peers, when set by the owning source, returns the package another
	// indexed repository admitted at an import path; call resolution consults
	// it for an import the caller's module has no package for
	// (go-cross-repository-call-edges D1).
	peers PeerLookup
	// peerRoot is the module path the caller's root go.mod declared when read
	// for this pass or parse; a root-module file's own-module check uses it
	// (go-cross-repository-call-edges R2-A, approval ruling 7529962718).
	peerRoot string
	// rootSupplied is set once an owning source has supplied the root claim
	// (SetPeers), whose pass-scoped answer, an empty one included, then
	// stands. A parser never given one reads the root go.mod itself (#641
	// review round 1): its own-module check runs whether or not peers exist.
	rootSupplied bool

	// pkgTypesCache memoizes each package directory's type and package-level
	// func declarations (name -> defining file [+ kind]), keyed by directory and
	// validated by a name+size+mtime signature (see imports.go), so a bulk index
	// parses each directory once and a watch edit rebuilds it. Persisted across
	// ParseFile calls; serialized per source path by ast-source's
	// parseFileWithWatcher lock (#44 D6).
	pkgTypesCache map[string]pkgTypesEntry

	// testDeclCache is pkgTypesCache's counterpart for a directory's internal
	// test declarations (testScan), consulted only when typing a local in an
	// internal test file (go-local-receiver-call-edges D3).
	testDeclCache map[string]testDeclEntry

	// recv is the receiver list of the function whose calls are being
	// extracted: rule (b) types a local from a parameter's field, never the
	// receiver's (go-local-receiver-call-edges D1).
	recv *goast.FieldList

	// walkFileDone, when set by a test, runs after each file ParseDirectory
	// parses, between files, as the component's per-file lock allows a watch
	// parse to run (go-test-implementers task 2.2a).
	walkFileDone func(path string)

	// modCache memoizes nearest-go.mod module mappings per directory (see
	// gomod.go), validated by a go.mod presence signature along the walk, under
	// the same per-source-path serialization as pkgTypesCache.
	modCache map[string]modOrigin
}

// NewParser creates a new Go AST parser
func NewParser(authority entityid.Authority, project, repoRoot string) *Parser {
	return &Parser{
		authority: authority,
		project:   project,
		repoRoot:  repoRoot,
	}
}

// ParseFile parses a single Go file and extracts code entities
func (p *Parser) ParseFile(ctx context.Context, filePath string) (*ast.ParseResult, error) {
	// Check for cancellation before starting potentially expensive file I/O.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Read file content
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	// Compute hash for change detection
	hash := ast.ComputeHash(content)

	p.memo = newParseMemo()
	p.memo.walk = ast.WalkScopeFrom(ctx)
	p.memo.ctx = ctx
	p.memo.failedScans = p.walkFailedScans()
	defer p.endParse()

	// Get relative path from repo root
	relPath, err := filepath.Rel(p.repoRoot, filePath)
	if err != nil {
		relPath = filePath
	}

	// Parse file
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, content, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse file: %w", err)
	}

	result := &ast.ParseResult{
		Path:     relPath,
		Hash:     hash,
		Package:  file.Name.Name,
		Imports:  make([]string, 0),
		Entities: make([]*ast.CodeEntity, 0),
	}

	// Build import map for type resolution
	p.importMap, p.legacyImports = fileImports(file), legacyImports(file)
	p.importSpecs = importSpecs(file)
	p.memo.rel, p.memo.imports = relPath, p.importSpecs
	p.fileScope, p.filePkg = file.Scope, file.Name.Name
	p.fileRel, p.fileKey, p.fileTypes = relPath, buildConstraintKey(file, filepath.Base(filePath)), fileTypeKinds(file)
	for _, imp := range file.Imports {
		result.Imports = append(result.Imports, strings.Trim(imp.Path.Value, `"`))
	}

	// Create file entity
	fileEntity := ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFile, filepath.Base(filePath), relPath)
	fileEntity.Package = file.Name.Name
	fileEntity.Hash = hash
	fileEntity.Imports = result.Imports
	fileEntity.StartLine = 1
	fileEntity.EndLine = fset.Position(file.End()).Line

	// Extract doc comment if present
	if file.Doc != nil {
		fileEntity.DocComment = file.Doc.Text()
	}

	result.FileEntity = fileEntity
	result.Entities = append(result.Entities, fileEntity)

	// Extract declarations
	childIDs := make([]string, 0)
	for _, decl := range file.Decls {
		entities := p.extractDeclaration(fset, decl, fileEntity.ID, relPath)
		for _, entity := range entities {
			entity.ContainedBy = fileEntity.ID
			result.Entities = append(result.Entities, entity)
			childIDs = append(childIDs, entity.ID)
		}
	}
	fileEntity.Contains = childIDs

	// Importer discovery stops at a cancellation; the parse reports it rather
	// than a result missing those edges (review round 1 finding 4).
	if p.memo.err != nil {
		return nil, p.memo.err
	}
	if p.memo.walk != nil && p.peerRoot != "" { // only a pass with a module claim builds a view
		result.GoDecls = p.passDeclsOf(relPath, file)
	}
	return result, nil
}

// ParseDirectory parses all Go files in a directory
func (p *Parser) ParseDirectory(ctx context.Context, dirPath string) ([]*ast.ParseResult, error) {
	var results []*ast.ParseResult
	// This walk owns its scope: its file parses share one importer discovery
	// per module (go-test-implementers D5).
	ctx = ast.WithWalkScope(ctx)

	skipped, err := inroot.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Check context cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Skip non-Go files and test files
		if info.IsDir() {
			if path != dirPath && (gitboundary.IsBoundary(path) || buildoutput.IsCargoTarget(path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		// Skip vendor and hidden directories
		relPath, _ := filepath.Rel(p.repoRoot, path)
		if strings.Contains(relPath, "vendor/") || strings.HasPrefix(filepath.Base(relPath), ".") {
			return nil
		}

		result, err := p.ParseFile(ctx, path)
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return cerr // a canceled parse ends the walk
			}
			// Log error but continue with other files
			return nil
		}

		results = append(results, result)
		if p.walkFileDone != nil {
			p.walkFileDone(path)
		}
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("walk directory: %w", err)
	}
	inroot.Report(slog.Default(), dirPath, skipped)

	return results, nil
}

// extractDeclaration extracts entities from a declaration
func (p *Parser) extractDeclaration(fset *token.FileSet, decl goast.Decl, _ /* parentID */, filePath string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	switch d := decl.(type) {
	case *goast.FuncDecl:
		if unaddressableFunc(d) {
			break
		}
		entity := p.extractFunction(fset, d, filePath)
		if entity != nil {
			entity.SetLiterals(funcLiterals(d))
			entities = append(entities, entity)
		}

	case *goast.GenDecl:
		switch d.Tok {
		case token.TYPE:
			for _, spec := range d.Specs {
				if ts, ok := spec.(*goast.TypeSpec); ok && ts.Name.Name != "_" {
					entity := p.extractTypeSpec(fset, ts, d.Doc, filePath)
					if entity != nil {
						entity.SetLiterals(typeLiterals(ts))
						entities = append(entities, entity)
						entities = append(entities, p.extractFields(fset, ts, filePath)...)
					}
				}
			}
		case token.CONST:
			for _, spec := range d.Specs {
				if vs, ok := spec.(*goast.ValueSpec); ok {
					for i, name := range vs.Names {
						if name.Name == "_" {
							continue // a blank binds nothing anyone can look up (#332)
						}
						entity := p.extractValueSpec(fset, name, vs, d.Doc, ast.TypeConst, filePath)
						if entity != nil {
							entity.SetLiterals(valueLiterals(vs, i))
							entities = append(entities, entity)
						}
					}
				}
			}
		case token.VAR:
			for _, spec := range d.Specs {
				if vs, ok := spec.(*goast.ValueSpec); ok {
					for i, name := range vs.Names {
						if name.Name == "_" {
							continue // a blank binds nothing anyone can look up (#332)
						}
						entity := p.extractValueSpec(fset, name, vs, d.Doc, ast.TypeVar, filePath)
						if entity != nil {
							entity.SetLiterals(valueLiterals(vs, i))
							entities = append(entities, entity)
						}
					}
				}
			}
		}
	}

	return entities
}

// unaddressableFunc reports a function declaration that names no symbol: a
// blank `func _()`, or a package `init`, of which a file may declare several
// and which nothing can call. Neither is emitted (#332, owner ruling Q4): any
// ID for them would have to come from source order, which rule 1 forbids.
func unaddressableFunc(fn *goast.FuncDecl) bool {
	if fn.Name.Name == "_" {
		return true
	}
	return fn.Name.Name == "init" && fn.Recv == nil
}

// extractFunction extracts a function or method entity
func (p *Parser) extractFunction(fset *token.FileSet, fn *goast.FuncDecl, filePath string) *ast.CodeEntity {
	name := fn.Name.Name
	entityType := ast.TypeFunction

	// Check if it's a method (has receiver). Methods inherit the receiver
	// type as their enclosing scope so two methods named "Get" on different
	// receivers in the same file get distinct entity IDs, generic receivers
	// included (#759). Functions are package-scoped and need no extra scope
	// segment.
	var receiverType string
	var scope []string
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		entityType = ast.TypeMethod
		receiverType = receiverTypeName(fn.Recv.List[0].Type)
		if receiverType != "" {
			scope = []string{receiverType}
		}
	}

	entity := ast.NewScopedCodeEntity(p.authority, "golang", p.project, entityType, scope, name, filePath)
	entity.StartLine = fset.Position(fn.Pos()).Line
	entity.EndLine = fset.Position(fn.End()).Line
	entity.Signature = renderGoSignature(fset, fn)

	if fn.Doc != nil {
		entity.DocComment = fn.Doc.Text()
	}

	// Extract receiver
	if receiverType != "" {
		entity.Receiver = p.typeNameToEntityID(receiverType, filePath)
	}

	// A name the function or its receiver binds as a type parameter is no
	// declaration's: its use gets no edge (#718).
	bound := typeParamNames(fn.Type.TypeParams, fn.Recv)

	// Extract parameter types - resolve to entity IDs
	// Note: Go AST groups parameters with same type, e.g., "a, b int" is one field with 2 names
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			typeName := p.extractTypeName(field.Type)
			if typeName != "" && !bound[typeName] {
				typeID, fallback := p.typeRef(typeName, filePath)
				// If field has no names (variadic or single anonymous), add once
				// If field has names, add once per name
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for i := 0; i < count; i++ {
					appendTypeRef(entity, ast.RefParameters, typeID, fallback)
				}
			}
		}
	}

	// Extract return types - resolve to entity IDs
	if fn.Type.Results != nil {
		for _, field := range fn.Type.Results.List {
			typeName := p.extractTypeName(field.Type)
			if typeName != "" && !bound[typeName] {
				target, fallback := p.typeRef(typeName, filePath)
				appendTypeRef(entity, ast.RefReturns, target, fallback)
			}
		}
	}

	// Extract function calls - resolve to entity IDs
	if fn.Body != nil {
		p.recv = fn.Recv
		calls := p.extractFunctionCalls(fn.Body, typedParams(fn), filePath)
		p.recv = nil
		entity.Calls = calls
	}

	return entity
}

// receiverTypeName is the bare name of the type a method is declared on: its
// receiver's type without parentheses, pointer or type arguments, so a renamed
// type parameter never changes the method's ID. "" for a receiver that names
// no type, which does not compile.
func receiverTypeName(expr goast.Expr) string {
	for {
		switch t := expr.(type) {
		case *goast.Ident:
			return t.Name
		case *goast.ParenExpr:
			expr = t.X
		case *goast.StarExpr:
			expr = t.X
		case *goast.IndexExpr:
			expr = t.X
		case *goast.IndexListExpr:
			expr = t.X
		default:
			return ""
		}
	}
}

// extractFields mints a field entity for each exported, named field of the
// struct type ts declares (go-field-entities D1, D2): scoped by the struct's
// name, titled by the field's, with signature "Name Type". Blank, embedded and
// unexported fields, and the fields of a nested anonymous struct, get none.
// The struct keeps its own edges (D5); a field's uses come only from the type
// checker (D3).
func (p *Parser) extractFields(fset *token.FileSet, ts *goast.TypeSpec, filePath string) []*ast.CodeEntity {
	var out []*ast.CodeEntity
	for _, f := range entityFields(ts) {
		e := ast.NewScopedCodeEntity(p.authority, "golang", p.project, ast.TypeField,
			[]string{ts.Name.Name}, f.name.Name, filePath)
		e.StartLine = fset.Position(f.name.Pos()).Line
		e.EndLine = fset.Position(f.field.End()).Line
		// The checker matches a use by the name's physical position, which a
		// //line directive cannot move or repeat (#722 review 1, finding 2).
		phys := fset.PositionFor(f.name.Pos(), false)
		e.NameLine, e.NameColumn = phys.Line, phys.Column
		e.Signature = renderGoField(fset, f.name, f.field.Type)
		switch {
		case f.field.Doc != nil:
			e.DocComment = f.field.Doc.Text()
		case f.field.Comment != nil:
			e.DocComment = f.field.Comment.Text()
		}
		out = append(out, e)
	}
	return out
}

// entityField is one field name extractFields mints an entity for.
type entityField struct {
	field *goast.Field
	name  *goast.Ident
}

// entityFields are the exported, named fields of the struct type ts declares,
// through any parentheses (type P (struct{ ... })); symbolCount counts the
// same list.
func entityFields(ts *goast.TypeSpec) []entityField {
	st, ok := goast.Unparen(ts.Type).(*goast.StructType)
	if !ok || st.Fields == nil {
		return nil
	}
	var out []entityField
	for _, field := range st.Fields.List {
		for _, name := range field.Names {
			if name.IsExported() { // a blank "_" is not exported
				out = append(out, entityField{field, name})
			}
		}
	}
	return out
}

// renderGoField is a field's "Name Type" as go/printer writes the type,
// unchanged (literal whitespace in it is part of the type), without its tag
// (a tag's text is #706's).
func renderGoField(fset *token.FileSet, name *goast.Ident, typ goast.Expr) string {
	var buf strings.Builder
	if err := printer.Fprint(&buf, fset, typ); err != nil {
		return name.Name
	}
	return name.Name + " " + buf.String()
}

// extractTypeSpec extracts a type (struct, interface, alias) entity
func (p *Parser) extractTypeSpec(fset *token.FileSet, ts *goast.TypeSpec, doc *goast.CommentGroup, filePath string) *ast.CodeEntity {
	name := ts.Name.Name
	var entityType ast.CodeEntityType
	// A name the generic type binds is no declaration's (#718).
	bound := typeParamNames(ts.TypeParams, nil)

	switch t := ts.Type.(type) {
	case *goast.StructType:
		entityType = ast.TypeStruct
		entity := ast.NewCodeEntity(p.authority, "golang", p.project, entityType, name, filePath)
		entity.StartLine = fset.Position(ts.Pos()).Line
		entity.EndLine = fset.Position(ts.End()).Line

		if doc != nil {
			entity.DocComment = doc.Text()
		}

		// Extract embedded types and field references
		if t.Fields != nil {
			for _, field := range t.Fields.List {
				typeName := p.extractTypeName(field.Type)
				if bound[typeName] {
					continue
				}
				if len(field.Names) == 0 && typeName != "" {
					// Embedded field - resolve to entity ID
					target, fallback := p.typeRef(typeName, filePath)
					appendTypeRef(entity, ast.RefEmbeds, target, fallback)
				} else if typeName != "" {
					// Regular field - track type reference as entity ID
					target, fallback := p.typeRef(typeName, filePath)
					appendTypeRef(entity, ast.RefReferences, target, fallback)
				}
			}
		}
		entity.Implements = p.implementsOf(ts, filePath)

		return entity

	case *goast.InterfaceType:
		entityType = ast.TypeInterface
		entity := ast.NewCodeEntity(p.authority, "golang", p.project, entityType, name, filePath)
		entity.StartLine = fset.Position(ts.Pos()).Line
		entity.EndLine = fset.Position(ts.End()).Line

		if doc != nil {
			entity.DocComment = doc.Text()
		}

		// Extract embedded interfaces
		if t.Methods != nil {
			for _, method := range t.Methods.List {
				if len(method.Names) == 0 {
					// Embedded interface - resolve to entity ID
					typeName := p.extractTypeName(method.Type)
					if typeName != "" && !bound[typeName] {
						target, fallback := p.typeRef(typeName, filePath)
						appendTypeRef(entity, ast.RefEmbeds, target, fallback)
					}
				}
			}
		}

		return entity

	default:
		// Type alias or other type definition
		entityType = ast.TypeType
		entity := ast.NewCodeEntity(p.authority, "golang", p.project, entityType, name, filePath)
		entity.StartLine = fset.Position(ts.Pos()).Line
		entity.EndLine = fset.Position(ts.End()).Line

		if doc != nil {
			entity.DocComment = doc.Text()
		}

		// Track the underlying type as a reference - resolve to entity ID
		typeName := p.extractTypeName(ts.Type)
		if typeName != "" && !bound[typeName] {
			target, fallback := p.typeRef(typeName, filePath)
			appendTypeRef(entity, ast.RefReferences, target, fallback)
		}
		entity.Implements = p.implementsOf(ts, filePath)

		return entity
	}
}

// typeParamNames returns the names a declaration binds as type parameters:
// those of tparams (a function's or a generic type's), and those a generic
// receiver names (`func (b *Box[U, V])`, parentheses allowed). The result is
// nil when none are bound.
func typeParamNames(tparams, recv *goast.FieldList) map[string]bool {
	var bound map[string]bool
	add := func(name string) {
		if name == "" || name == "_" {
			return
		}
		if bound == nil {
			bound = make(map[string]bool)
		}
		bound[name] = true
	}
	if tparams != nil {
		for _, field := range tparams.List {
			for _, n := range field.Names {
				add(n.Name)
			}
		}
	}
	if recv != nil && len(recv.List) > 0 {
		// Parentheses are legal around the receiver type, its star operand and
		// each index (`(Box[T])`, `*(Box[T])`, `Box[(T)]`).
		typ := goast.Unparen(recv.List[0].Type)
		if star, ok := typ.(*goast.StarExpr); ok {
			typ = goast.Unparen(star.X)
		}
		var indices []goast.Expr
		switch t := typ.(type) {
		case *goast.IndexExpr:
			indices = []goast.Expr{t.Index}
		case *goast.IndexListExpr:
			indices = t.Indices
		}
		for _, idx := range indices {
			if id, ok := goast.Unparen(idx).(*goast.Ident); ok {
				add(id.Name)
			}
		}
	}
	return bound
}

// extractValueSpec extracts a const or var entity
func (p *Parser) extractValueSpec(fset *token.FileSet, name *goast.Ident, vs *goast.ValueSpec, doc *goast.CommentGroup, entityType ast.CodeEntityType, filePath string) *ast.CodeEntity {
	entity := ast.NewCodeEntity(p.authority, "golang", p.project, entityType, name.Name, filePath)
	entity.StartLine = fset.Position(name.Pos()).Line
	entity.EndLine = fset.Position(vs.End()).Line

	if doc != nil {
		entity.DocComment = doc.Text()
	} else if vs.Doc != nil {
		entity.DocComment = vs.Doc.Text()
	}

	// Track type reference if present - resolve to entity ID
	if vs.Type != nil {
		typeName := p.extractTypeName(vs.Type)
		if typeName != "" {
			target, fallback := p.typeRef(typeName, filePath)
			appendTypeRef(entity, ast.RefReferences, target, fallback)
		}
	}

	return entity
}

// extractTypeName extracts the name from a type expression
func (p *Parser) extractTypeName(expr goast.Expr) string {
	switch t := expr.(type) {
	case *goast.Ident:
		return t.Name
	case *goast.SelectorExpr:
		// Package-qualified type: pkg.Type
		if x, ok := t.X.(*goast.Ident); ok {
			return x.Name + "." + t.Sel.Name
		}
	case *goast.StarExpr:
		// Pointer type: *Type
		return p.extractTypeName(t.X)
	case *goast.ArrayType:
		// Array/slice type: []Type
		return p.extractTypeName(t.Elt)
	case *goast.MapType:
		// Map type: map[K]V
		return "map"
	case *goast.ChanType:
		// Channel type
		return "chan"
	case *goast.FuncType:
		// Function type
		return "func"
	case *goast.InterfaceType:
		// Anonymous interface
		return "interface"
	case *goast.StructType:
		// Anonymous struct
		return "struct"
	}
	return ""
}

// extractFunctionCalls extracts function call references from a block. params
// are the receiver and parameter fields whose written types type a method
// call's receiver (see resolveMethodCall). Calls are deduplicated by target, so
// two receivers spelled alike can reach distinct methods (D6).
func (p *Parser) extractFunctionCalls(block *goast.BlockStmt, params map[*goast.Field]bool, filePath string) []string {
	var calls []string
	seen := make(map[string]bool)

	goast.Inspect(block, func(n goast.Node) bool {
		call, ok := n.(*goast.CallExpr)
		if !ok {
			return true
		}
		var target string
		switch fn := call.Fun.(type) {
		case *goast.Ident:
			// A bare callee whose ident resolves to anything but a
			// function declaration is not a definition we can edge to:
			// Kind==Var is a function-typed parameter or local (calling
			// it is the only way a Var appears as a callee), Kind==Typ is
			// a conversion. Both would mint a dangling function entity ID
			// (#143's graph.query "not found" class) — inert, per the
			// fails-inert contract.
			if fn.Obj != nil && fn.Obj.Kind != goast.Fun {
				return true
			}
			target = p.callNameToEntityID(fn.Name, filePath)
		case *goast.SelectorExpr:
			// The call's kind decides its resolver (review round 9). A
			// selector on an identifier with no same-file declaration is a
			// function-kind call site (pkg.F, or a value declared in a
			// sibling file): base's resolver, unchanged. Every other selector
			// is a method call.
			x, isIdent := fn.X.(*goast.Ident)
			if isIdent && x.Obj == nil {
				target = p.callNameToEntityID(x.Name+"."+fn.Sel.Name, filePath)
				break
			}
			if id := p.resolveMethodCall(fn, params, filePath); id != "" {
				target = id
				break
			}
			if !isIdent {
				// a.b.M() or f().M() whose receiver type is not confirmed:
				// no edge, and never the same-named package function (D6).
				return true
			}
			// A base ident the parser resolved to a same-file declaration is
			// a value, so this is a method call — never a package qualifier,
			// even when the name shadows an import alias. Keep the raw inert
			// form (same shape callNameToEntityID yields for non-import
			// qualifiers), bypassing import lookup entirely.
			target = x.Name + "." + fn.Sel.Name
		}
		if target != "" && !seen[target] {
			seen[target] = true
			calls = append(calls, target)
		}
		return true
	})

	return calls
}

// callNameToEntityID converts a function call name to an entity ID reference.
// For local functions (no package qualifier), creates an entity ID within the current project.
// For external functions (pkg.Func), resolves the import path and creates a reference ID.
func (p *Parser) callNameToEntityID(callName, filePath string) string {
	if callName == "" {
		return ""
	}

	// Check for package-qualified call (e.g., "pkg.Func")
	if idx := strings.Index(callName, "."); idx > 0 {
		pkgAlias := callName[:idx]
		funcPart := callName[idx+1:]

		// A qualifier that binds, by the packages' declared names, to exactly
		// one import another indexed repository serves resolves there first:
		// to the ID that repository admitted, or else to a marker naming the
		// bound import. The legacy name heuristic below keys imports by their
		// last path segment, so it could hand the call to a local package
		// the qualifier does not denote (go-cross-repository-call-edges D1,
		// review round 1 finding 3).
		if id, boundPath, served := p.peerFuncID(pkgAlias, funcPart, filePath); served {
			if id != "" {
				return id
			}
			return fmt.Sprintf("external:%s.%s", boundPath, funcPart)
		}

		// Function-kind calls otherwise resolve as before go-method-call-edges
		// (base 8bb2e46; review round 9), through base's import for the
		// qualifier unless that import provably does not bind it (#642).
		if pick, sameDef, ok := p.funcCallImport(pkgAlias, filePath); ok {
			importPath := pick.lit
			if sameDef {
				// Through a blank or dot import's key: base's ID, built from the
				// literal, stands only when it is the admitted definition of the
				// package the decoded path binds (review round 2).
				if dirRel, ok := p.inRepoImportDir(importPath, filePath); ok && !p.importUnresolved(importPath, filePath) {
					if def, ok := p.packageFuncs(dirRel)[funcPart]; ok && def == p.boundDefinition(pick.path, funcPart, filePath) {
						return ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFunction, funcPart, def).ID
					}
				}
				return callName
			}
			if p.importUnresolved(importPath, filePath) {
				// Withheld by the round-6 narrowing, peers or none (#641): no ID
				// from a directory the import path alone suggests.
				return fmt.Sprintf("external:%s.%s", importPath, funcPart)
			}
			// An import path inside this file's own module resolves to the
			// defining entity — byte-matching the definition's ID — when the
			// target package declares the function (D2). The declaration
			// requirement is the no-guessed-edges guarantee: an excluded
			// directory, a func-typed var, or a type conversion finds no
			// FuncDecl and stays an external marker.
			if dirRel, ok := p.inRepoImportDir(importPath, filePath); ok {
				if def, ok := p.packageFuncs(dirRel)[funcPart]; ok {
					return ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFunction, funcPart, def).ID
				}
			}
			// External function: create reference ID with import path
			return fmt.Sprintf("external:%s.%s", importPath, funcPart)
		}

		// Not a package-qualified call - might be a method call on a local variable
		// Return as-is for now (e.g., "u.Name" where u is a local var)
		return callName
	}

	// Local function (no package qualifier)
	// Skip built-in functions that don't need resolution
	if isBuiltinFunc(callName) {
		return fmt.Sprintf("builtin:%s", callName)
	}

	// Resolve within the package (same directory, possibly a sibling file) so the
	// edge byte-matches the definition's own ID (D1) — the same sibling scan type
	// references use. The same-file case degenerates to the previous behavior.
	if def, ok := p.packageFuncs(filepath.Dir(filePath))[callName]; ok {
		return ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFunction, callName, def).ID
	}

	// Undefined in the package (a dot import, a shadowed name): keep targeting
	// the caller's own path — inert (dropped) since no such entity exists, never
	// a wrong edge.
	return ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFunction, callName, filePath).ID
}

// legacyImport is one import as base's fileImports read it: its explicit name
// ("" when unaliased), its path literal with the double quotes trimmed (base's
// key and path, kept for base's candidate), and the path the compiler decodes
// from that literal ("" when it does not decode), read only as evidence.
type legacyImport struct{ name, lit, path string }

// legacyImports lists a file's imports for funcCallImport, in source order.
func legacyImports(f *goast.File) []legacyImport {
	out := make([]legacyImport, 0, len(f.Imports))
	for _, imp := range f.Imports {
		li := legacyImport{lit: strings.Trim(imp.Path.Value, `"`)}
		if path, err := strconv.Unquote(imp.Path.Value); err == nil {
			li.path = path
		}
		if imp.Name != nil {
			li.name = imp.Name.Name
		}
		out = append(out, li)
	}
	return out
}

// funcCallImport is base's import for a function-kind call's qualifier: the
// file's last import keyed by qual (alias, else the last segment of the
// trimmed literal; base's fileImports), whose literal is base's path. It
// is refused when evidence shows it does not bind qual (#642): an unaliased
// import whose known declared name is another, or an import other than the one
// the evidence binds qual to (bindingEvidence). A blank or dot import binds
// nothing; it stands only when a separate import binds qual to its path, and
// then sameDef asks the caller to keep base's target only when it is that
// package's admitted definition.
func (p *Parser) funcCallImport(qual, filePath string) (pick legacyImport, sameDef, ok bool) {
	found := false
	for _, imp := range p.legacyImports {
		key := imp.name
		if key == "" || key == "_" || key == "." {
			key = imp.lit[strings.LastIndex(imp.lit, "/")+1:]
		}
		if key == qual {
			pick, found = imp, true
		}
	}
	if !found {
		return legacyImport{}, false, false
	}
	if pick.path == "" {
		return pick, false, true // no decoded path to weigh: base's answer
	}
	bound, n := p.bindingEvidence(qual, filePath)
	if n > 1 || (n == 1 && bound != pick.path) {
		return legacyImport{}, false, false
	}
	switch pick.name {
	case "_", ".":
		return pick, true, n == 1
	case "":
		if name := p.evidenceName(pick.path, filePath); name != "" && name != qual {
			return legacyImport{}, false, false
		}
	}
	return pick, false, true
}

// bindingEvidence counts the imports of the file being parsed that bind qual
// by evidence, returning the decoded path of the last: an explicit alias, or
// an unaliased import whose evidenceName is qual. Blank and dot imports bind
// nothing.
func (p *Parser) bindingEvidence(qual, filePath string) (string, int) {
	var found string
	n := 0
	for _, imp := range p.importSpecs {
		switch imp.name {
		case "_", ".":
			continue
		case "":
			if p.evidenceName(imp.path, filePath) != qual {
				continue
			}
		default:
			if imp.name != qual {
				continue
			}
		}
		found = imp.path
		n++
	}
	return found, n
}

// evidenceName is the package name an unaliased import is known to declare:
// the agreed clause of the admitted directory it maps to in the caller's own
// module (methodImportDir, which declines a withheld import and a nested
// module), else the name of the package a peer eligible for this import serves
// (peerPackageFor); "" when unknown. A checkout that is registered but
// withheld for this caller is never evidence.
func (p *Parser) evidenceName(importPath, fromRel string) string {
	if dir, ok := p.methodImportDir(importPath, fromRel); ok && p.admitsDir(dir) {
		if name := p.packageScan(dir).pkgName; name != "" {
			return name
		}
	}
	if pkg := p.peerPackageFor(importPath, fromRel); pkg != nil {
		return pkg.Name
	}
	return ""
}

// boundDefinition is the file declaring function name in the package the
// decoded import path binds, resolved on its own: an admitted directory of the
// caller's own module (methodImportDir, which declines a withheld import and a
// nested module) holding exactly one declaration of name, with no build
// constraint, in an admitted file. A generic function counts: a call needs no
// instantiation to name it. "" when ownership or the declaration cannot be
// established (review round 2).
func (p *Parser) boundDefinition(boundPath, name, fromRel string) string {
	dir, ok := p.methodImportDir(boundPath, fromRel)
	if !ok || !p.admitsDir(dir) {
		return ""
	}
	scan := p.packageScan(dir)
	decls := scan.funcDecls[name]
	if len(decls) != 1 || decls[0].constrained || !p.admitsFile(decls[0].rel, scan.symbols[decls[0].rel]) {
		return ""
	}
	return decls[0].rel
}

// isBuiltinFunc returns true if the function is a Go built-in function
func isBuiltinFunc(name string) bool {
	switch name {
	case "append", "cap", "clear", "close", "complex", "copy",
		"delete", "imag", "len", "make", "max", "min", "new",
		"panic", "print", "println", "real", "recover":
		return true
	}
	return false
}

// typeRef resolves a written type name for a reference edge. A qualified
// name whose in-repo definition is certain (qualifiedTypeID) returns that
// definition's ID with base's value (typeNameToEntityID, verbatim) as its
// fallback, which a publisher withholding the definition restores; any other
// name returns base's value and no fallback (go-interface-implementers D5).
func (p *Parser) typeRef(typeName, filePath string) (target, fallback string) {
	base := p.typeNameToEntityID(typeName, filePath)
	if idx := strings.Index(typeName, "."); idx > 0 {
		if id, ok := p.qualifiedTypeID(typeName[:idx], typeName[idx+1:], filePath); ok {
			return id, base
		}
	}
	return base, ""
}

// typeNameToEntityID converts a type name to an entity ID reference.
// For local types (no package qualifier), it creates an entity ID within the current project.
// For external types (pkg.Type), it resolves the import path and creates a reference ID.
func (p *Parser) typeNameToEntityID(typeName, filePath string) string {
	if typeName == "" {
		return ""
	}

	// Check for package-qualified type (e.g., "pkg.Type")
	if idx := strings.Index(typeName, "."); idx > 0 {
		pkgAlias := typeName[:idx]
		typePart := typeName[idx+1:]

		// Look up the import path for this package alias
		if importPath, ok := p.importMap[pkgAlias]; ok {
			// External type: create reference ID with import path
			// Format: external:{import_path}.{type_name}
			return fmt.Sprintf("external:%s.%s", importPath, typePart)
		}

		// Package not found in imports - might be a method call on a local variable
		// Return as-is for now
		return typeName
	}

	// Local type (no package qualifier). A declared name wins over a
	// predeclared one of the same spelling (`type error struct{}`), and a
	// declaration the rule cannot pick gives no edge; only an undeclared
	// predeclared name is a builtin (review round 1, finding 3). The kind
	// words extractTypeName returns (map, chan, func, interface, struct) are
	// keywords, never declared.
	target, declared := p.localTypeTarget(typeName, filePath)
	if !declared && isBuiltinType(typeName) {
		return fmt.Sprintf("builtin:%s", typeName)
	}
	return target
}

// localTypeTarget resolves a bare local type name to its definition's ID
// (type-param-binding D1/D2): a top-level type of that name in the file being
// parsed; else, when that file belongs to the scanned package, the one
// declaration of that name in the package's own compiled files whose build
// constraint is empty or equal to the file's; else "", which gives no edge. So
// an external test package keeps its own types, a build variant never binds to
// another variant's declaration, and an ambiguous name binds to nothing.
//
// declared reports that the file or its package declares the name at all, so
// a predeclared spelling of it is shadowed even when no one declaration binds.
func (p *Parser) localTypeTarget(typeName, filePath string) (target string, declared bool) {
	if isTypeKindWord(typeName) {
		return "", false
	}
	if filePath != p.fileRel {
		return "", false
	}
	if kind, ok := p.fileTypes[typeName]; ok {
		return ast.NewCodeEntity(p.authority, "golang", p.project, kind, typeName, filePath).ID, true
	}
	scan := p.packageScan(filepath.Dir(filePath))
	if scan.pkgName == "" || p.filePkg != scan.pkgName {
		return "", false
	}
	cands := scan.typeCands[typeName]
	var pick *goTypeCand
	for i, c := range cands {
		if c.key != "" && c.key != p.fileKey {
			continue
		}
		if pick != nil {
			return "", true
		}
		pick = &cands[i]
	}
	if pick == nil {
		return "", len(cands) > 0
	}
	return ast.NewCodeEntity(p.authority, "golang", p.project, pick.kind, typeName, pick.rel).ID, true
}

// isTypeKindWord reports the kind words extractTypeName returns for a type
// literal: keywords no declaration can spell.
func isTypeKindWord(name string) bool {
	switch name {
	case "map", "chan", "func", "interface", "struct":
		return true
	}
	return false
}

// fileTypeKinds maps each top-level type a file declares to its kind.
func fileTypeKinds(file *goast.File) map[string]ast.CodeEntityType {
	kinds := make(map[string]ast.CodeEntityType)
	for _, decl := range file.Decls {
		gd, ok := decl.(*goast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			if ts, ok := spec.(*goast.TypeSpec); ok && ts.Name.Name != "_" {
				if _, seen := kinds[ts.Name.Name]; !seen {
					kinds[ts.Name.Name] = goTypeKind(ts.Type)
				}
			}
		}
	}
	return kinds
}

// renderGoSignature formats a Go function or method declaration without its
// body, producing a canonical signature string like
// "func (s *Server) Run(ctx context.Context) error". Uses go/printer so
// receiver, generics, variadics, and multi-return are rendered correctly.
func renderGoSignature(fset *token.FileSet, fn *goast.FuncDecl) string {
	if fn == nil || fn.Name == nil || fn.Type == nil {
		return ""
	}
	shell := &goast.FuncDecl{
		Recv: fn.Recv,
		Name: fn.Name,
		Type: fn.Type,
	}
	var buf strings.Builder
	if err := printer.Fprint(&buf, fset, shell); err != nil {
		return ""
	}
	return strings.Join(strings.Fields(buf.String()), " ")
}

// isBuiltinType returns true if the type is a Go built-in type
func isBuiltinType(name string) bool {
	switch name {
	case "bool", "byte", "complex64", "complex128",
		"error", "float32", "float64",
		"int", "int8", "int16", "int32", "int64",
		"rune", "string",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"any", "comparable",
		"map", "chan", "func", "interface", "struct":
		return true
	}
	return false
}

// appendTypeRef appends a type reference unless its target is "", which
// localTypeTarget returns for a name it cannot bind to one declaration: such a
// use gives no edge (type-param-binding D1).
func appendTypeRef(entity *ast.CodeEntity, list ast.RefList, target, fallback string) {
	if target == "" {
		return
	}
	entity.AppendRef(list, target, fallback)
}
