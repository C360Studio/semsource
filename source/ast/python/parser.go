// Package python provides Python AST parsing and code entity extraction using tree-sitter.
package python

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/python"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
)

func init() {
	ast.DefaultRegistry.Register("python", []string{".py"},
		func(authority entityid.Authority, project, repoRoot string) ast.FileParser {
			return NewParser(authority, project, repoRoot)
		})
}

// Parser extracts code entities from Python source files using tree-sitter.
//
// A Parser instance is NOT safe for concurrent ParseFile calls: both the embedded
// tree-sitter parser and the imports field below are per-file mutable state. The
// sole caller (ast-source's parseFileWithWatcher) serializes ParseFile per source
// path with a mutex, so the watcher and periodic-reindex goroutines never
// interleave two files on one instance. imports holds the file currently being
// parsed's import bindings, refreshed at the top of every ParseFile, so
// typeNameToEntityID can resolve a cross-file reference to its defining module
// (task #44) without threading state through the extraction call chain.
type Parser struct {
	authority  entityid.Authority
	project    string
	repoRoot   string
	parser     *sitter.Parser
	imports    map[string]importBinding
	localFuncs map[string]bool // module-level function names, for bare-call resolution (task #45)
	// typeVars holds the module-level names bound to a typing TypeVar at the
	// statement being extracted, in source order (#718).
	typeVars map[string]bool
	// bindings lists the module's bindings of each name, and classBindings those
	// of the class body being extracted (bindings.go).
	bindings      map[string][]nameBinding
	classBindings map[string][]nameBinding

	// Per-file resolution memos, reset each ParseFile. moduleRelPathMemo caches
	// module→file lookups (a call-heavy file resolves the same import many times);
	// moduleFuncsMemo caches a resolved module's parsed top-level function names,
	// used to confirm an imported callee is a function before emitting a call edge.
	moduleRelPathMemo map[string]moduleRelPath
	moduleFuncsMemo   map[string]map[string]bool

	// stubs marks the current file's @overload stubs, which give way to the
	// implementation in the same-ID fold.
	stubs map[*ast.CodeEntity]bool
	// members maps each of the current file's class entities to its methods,
	// so a shadowed class's members can be dropped with it.
	members map[*ast.CodeEntity][]*ast.CodeEntity
}

// moduleRelPath is a memoized module→file resolution result.
type moduleRelPath struct {
	relPath string
	ok      bool
}

// NewParser creates a new Python AST parser.
func NewParser(authority entityid.Authority, project, repoRoot string) *Parser {
	p := sitter.NewParser()
	p.SetLanguage(python.GetLanguage())
	return &Parser{
		authority: authority,
		project:   project,
		repoRoot:  repoRoot,
		parser:    p,
	}
}

// ParseFile parses a single Python file and extracts code entities.
func (p *Parser) ParseFile(ctx context.Context, filePath string) (*ast.ParseResult, error) {
	// Read file content
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	// Compute hash for change detection
	hash := ast.ComputeHash(content)

	// Get relative path from repo root
	relPath, err := filepath.Rel(p.repoRoot, filePath)
	if err != nil {
		relPath = filePath
	}

	// Parse with tree-sitter
	tree, err := p.parser.ParseCtx(ctx, nil, content)
	if err != nil {
		return nil, fmt.Errorf("parse file: %w", err)
	}
	defer tree.Close()

	rootNode := tree.RootNode()

	// Pass 1: collect this file's import bindings so type references extracted
	// below resolve to the entity IDs of their definitions in other modules
	// (task #44). Refreshed per file; the caller serializes ParseFile per instance.
	p.imports = extractImportBindings(rootNode, content)

	// Also collect module-level function names so a bare `foo()` call is resolved
	// only when it names a real local function (else builtin/instantiation → inert,
	// task #45). Refreshed per file alongside the import bindings.
	p.localFuncs = extractLocalFunctions(rootNode, content)
	p.typeVars = map[string]bool{}
	p.bindings, p.classBindings = p.collectBindings(rootNode, content), nil
	p.moduleRelPathMemo = make(map[string]moduleRelPath)
	p.moduleFuncsMemo = make(map[string]map[string]bool)

	// Determine module/package name from file path
	moduleName := p.extractModuleName(relPath)

	result := &ast.ParseResult{
		Path:     relPath,
		Hash:     hash,
		Package:  moduleName,
		Imports:  make([]string, 0),
		Entities: make([]*ast.CodeEntity, 0),
	}

	// Create file entity
	fileEntity := ast.NewCodeEntity(p.authority, "python", p.project, ast.TypeFile, filepath.Base(filePath), relPath)
	fileEntity.Package = moduleName
	fileEntity.Hash = hash
	fileEntity.StartLine = 1
	fileEntity.EndLine = int(rootNode.EndPoint().Row) + 1

	// Extract file-level docstring
	if docstring := p.extractModuleDocstring(rootNode, content); docstring != "" {
		fileEntity.DocComment = docstring
	}

	result.FileEntity = fileEntity
	result.Entities = append(result.Entities, fileEntity)

	// Extract entities from the AST
	p.stubs = map[*ast.CodeEntity]bool{}
	p.members = map[*ast.CodeEntity][]*ast.CodeEntity{}
	childIDs := make([]string, 0)
	for i := 0; i < int(rootNode.NamedChildCount()); i++ {
		child := rootNode.NamedChild(i)
		entities := p.extractNode(child, content, fileEntity.ID, relPath)
		for _, entity := range entities {
			entity.ContainedBy = fileEntity.ID
			result.Entities = append(result.Entities, entity)
			childIDs = append(childIDs, entity.ID)
		}

		// Extract imports
		if imports := p.extractImports(child, content); len(imports) > 0 {
			result.Imports = append(result.Imports, imports...)
			fileEntity.Imports = append(fileEntity.Imports, imports...)
		}
	}
	fileEntity.Contains = childIDs

	// A name bound twice in one scope is one symbol, and Python runs the last
	// binding, so a later definition replaces an earlier one. An @overload stub
	// never replaces anything: the implementation carries the symbol, and a
	// stub-only name keeps its first stub (#338).
	result.Entities = ast.FoldDeclarations(p.dropShadowedMembers(result.Entities), func(candidate, _ *ast.CodeEntity) bool {
		return !p.stubs[candidate]
	})
	p.stubs, p.members = nil, nil

	return result, nil
}

// ParseDirectory parses all Python files in a directory.
func (p *Parser) ParseDirectory(ctx context.Context, dirPath string) ([]*ast.ParseResult, error) {
	var results []*ast.ParseResult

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

		// Skip directories and non-Python files
		if info.IsDir() {
			if path != dirPath && (gitboundary.IsBoundary(path) || buildoutput.IsCargoTarget(path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".py") {
			return nil
		}

		// Skip test files and virtual env directories
		relPath, _ := filepath.Rel(p.repoRoot, path)
		if p.shouldSkipPath(relPath) {
			return nil
		}

		result, err := p.ParseFile(ctx, path)
		if err != nil {
			// Log error but continue with other files
			return nil
		}

		results = append(results, result)
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("walk directory: %w", err)
	}
	inroot.Report(slog.Default(), dirPath, skipped)

	return results, nil
}

// shouldSkipPath returns true if the path should be skipped during directory parsing.
func (p *Parser) shouldSkipPath(relPath string) bool {
	parts := strings.Split(relPath, string(filepath.Separator))
	for _, part := range parts {
		// Skip hidden directories
		if strings.HasPrefix(part, ".") {
			return true
		}
		// Skip common Python virtual environments and build directories
		switch part {
		case "venv", ".venv", "env", ".env", "__pycache__", ".pytest_cache",
			"node_modules", "vendor", "dist", "build", ".tox", ".eggs",
			"site-packages", ".mypy_cache":
			return true
		}
	}
	return false
}

// extractModuleName extracts the module name from the file path.
func (p *Parser) extractModuleName(relPath string) string {
	// Remove .py extension
	modPath := strings.TrimSuffix(relPath, ".py")
	// Convert path separators to dots
	modPath = strings.ReplaceAll(modPath, string(filepath.Separator), ".")
	// Handle __init__.py specially
	modPath = strings.TrimSuffix(modPath, ".__init__")
	return modPath
}

// extractModuleDocstring extracts the module-level docstring if present.
func (p *Parser) extractModuleDocstring(node *sitter.Node, content []byte) string {
	if node.NamedChildCount() == 0 {
		return ""
	}

	firstChild := node.NamedChild(0)
	if firstChild.Type() == "expression_statement" && firstChild.NamedChildCount() > 0 {
		expr := firstChild.NamedChild(0)
		if expr.Type() == "string" {
			return p.extractStringContent(expr, content)
		}
	}
	return ""
}

// extractNode extracts entities from a top-level AST node.
func (p *Parser) extractNode(node *sitter.Node, content []byte, _ /* parentID */, filePath string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity
	// The statement is read under the bindings active before it, and rebinds
	// its names after: `value: T` after `T = TypeVar("T")` names the TypeVar,
	// and a class's own body still sees what its name meant before the class
	// statement completes (review round 1, finding 2).
	defer p.trackTypeVar(node, content)

	switch node.Type() {
	case "class_definition":
		classEntities := p.extractClass(node, content, filePath)
		entities = append(entities, classEntities...)

	case "function_definition":
		entity := p.extractFunction(node, content, filePath, false, nil, nil)
		if entity != nil {
			entities = append(entities, entity)
		}

	case "decorated_definition":
		// Handle decorated classes and functions
		definition := p.findDefinitionInDecorated(node)
		if definition != nil {
			decorators := p.extractDecorators(node, content)
			switch definition.Type() {
			case "class_definition":
				classEntities := p.extractClass(definition, content, filePath)
				if len(classEntities) > 0 {
					// Add decorator info to doc comment of the class entity (first in list)
					if len(decorators) > 0 {
						classEntities[0].DocComment = p.prependDecorators(classEntities[0].DocComment, decorators)
					}
					// Check for dataclass decorator
					for _, dec := range decorators {
						if dec == "@dataclass" || strings.HasPrefix(dec, "@dataclass(") {
							classEntities[0].Type = ast.TypeStruct
						}
					}
					entities = append(entities, classEntities...)
				}
			case "function_definition":
				entity := p.extractFunction(definition, content, filePath, false, nil, nil)
				if entity != nil {
					p.markStub(entity, node, content)
					if len(decorators) > 0 {
						entity.DocComment = p.prependDecorators(entity.DocComment, decorators)
					}
					entities = append(entities, entity)
				}
			}
		}

	case "expression_statement":
		// Module-level assignments (constants, variables)
		entities = append(entities, p.extractAssignment(node, content, filePath)...)
	}

	return entities
}

// extractClass extracts a class entity and all its method entities.
// Returns all entities including the class itself and nested entities.
func (p *Parser) extractClass(node *sitter.Node, content []byte, filePath string) []*ast.CodeEntity {
	// Get class name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	// Class scope is just the class itself; methods within will inherit it.
	classScope := []string{name}

	entity := ast.NewCodeEntity(p.authority, "python", p.project, ast.TypeClass, name, filePath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.determineVisibility(name)

	entity.Extends = p.baseClassIDs(node, content, filePath, entity.ID)

	// Extract docstring
	if body := node.ChildByFieldName("body"); body != nil {
		entity.DocComment = p.extractBodyDocstring(body, content)
	}

	// Collect all entities (class + methods)
	allEntities := []*ast.CodeEntity{entity}

	// Extract methods and class variables. methodNames gates self/cls call
	// resolution to methods actually defined on this class (task #45).
	if body := node.ChildByFieldName("body"); body != nil {
		p.classBindings = p.collectBindings(body, content)
		defer func() { p.classBindings = nil }()
		methodNames := classMethodNames(node, content)
		methodIDs := make([]string, 0)
		for i := 0; i < int(body.NamedChildCount()); i++ {
			child := body.NamedChild(i)
			switch child.Type() {
			case "function_definition":
				method := p.extractFunction(child, content, filePath, true, classScope, methodNames)
				if method != nil {
					method.ContainedBy = entity.ID
					method.Receiver = entity.ID
					methodIDs = append(methodIDs, method.ID)
					allEntities = append(allEntities, method)
				}
			case "decorated_definition":
				if def := p.findDefinitionInDecorated(child); def != nil {
					if def.Type() == "function_definition" {
						decorators := p.extractDecorators(child, content)
						method := p.extractFunction(def, content, filePath, true, classScope, methodNames)
						if method != nil {
							p.markStub(method, child, content)
							if suffix := accessorSuffix(child, content, method.Name); suffix != "" {
								method.ID = ast.NewScopedCodeEntity(p.authority, "python", p.project, ast.TypeMethod, classScope, method.Name+suffix, filePath).ID
							}
							method.ContainedBy = entity.ID
							method.Receiver = entity.ID
							if len(decorators) > 0 {
								method.DocComment = p.prependDecorators(method.DocComment, decorators)
							}
							methodIDs = append(methodIDs, method.ID)
							allEntities = append(allEntities, method)
						}
					}
				}
			}
		}
		entity.Contains = methodIDs
	}
	if p.members != nil {
		p.members[entity] = allEntities[1:]
	}

	return allEntities
}

// baseClassIDs resolves a class statement's base list. classID is the class's
// own ID: a redefinition (`class A(A)`) shares it, and gets no self edge.
func (p *Parser) baseClassIDs(node *sitter.Node, content []byte, filePath, classID string) []string {
	argList := node.ChildByFieldName("superclasses")
	if argList == nil {
		return nil
	}
	var ids []string
	for i := 0; i < int(argList.NamedChildCount()); i++ {
		baseName := nodeText(argList.NamedChild(i), content)
		// Filter out metaclass and other keyword arguments
		if strings.Contains(baseName, "=") {
			continue
		}
		if id := p.baseID(baseName, filePath, node.StartByte()); id != "" && id != classID {
			ids = append(ids, id)
		}
	}
	return ids
}

// extractFunction extracts a function or method entity. scope is the chain
// of containing class names; pass nil for module-level functions. classMethods is
// the enclosing class's method set (nil for module-level), used to resolve
// self/cls call sites in the body.
func (p *Parser) extractFunction(node *sitter.Node, content []byte, filePath string, isMethod bool, scope []string, classMethods map[string]bool) *ast.CodeEntity {
	// Get function name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entityType := ast.TypeFunction
	if isMethod {
		entityType = ast.TypeMethod
	}

	entity := ast.NewScopedCodeEntity(p.authority, "python", p.project, entityType, scope, name, filePath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.determineVisibility(name)
	entity.Signature = renderPythonSignature(node, content)

	bound := p.typeParamsInScope(node, content)

	// Extract parameters
	if params := node.ChildByFieldName("parameters"); params != nil {
		entity.Parameters = p.extractParameters(params, content, filePath, bound)
	}

	// Extract return type annotation
	if returnType := node.ChildByFieldName("return_type"); returnType != nil {
		typeStr := string(content[returnType.StartByte():returnType.EndByte()])
		if !bound[annotationName(typeStr)] {
			if id := p.annotationID(typeStr, filePath); id != "" {
				entity.Returns = append(entity.Returns, id)
			}
		}
	}

	// Extract docstring and call sites (task #45). The call walk covers the whole
	// body — nested blocks, comprehensions, and nested defs (which are not separate
	// entities) — attributing their calls to this function.
	if body := node.ChildByFieldName("body"); body != nil {
		entity.DocComment = p.extractBodyDocstring(body, content)
		entity.Calls = p.extractCalls(node, body, content, filePath, scope, classMethods)
	}

	// Check if async
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "async" {
			if entity.DocComment != "" {
				entity.DocComment = "async\n" + entity.DocComment
			} else {
				entity.DocComment = "async"
			}
			break
		}
	}

	return entity
}

// typeParamsInScope returns the names a type parameter binds at a function:
// those PEP 695 `type_parameters` of the function and its enclosing classes and
// functions declare, and the module-level typing TypeVars active at it. A use of
// one names no declaration, so it gets no edge (#718).
func (p *Parser) typeParamsInScope(node *sitter.Node, content []byte) map[string]bool {
	bound := make(map[string]bool, len(p.typeVars))
	for name := range p.typeVars {
		bound[name] = true
	}
	for n := node; n != nil; n = n.Parent() {
		tps := n.ChildByFieldName("type_parameters")
		if tps == nil {
			continue
		}
		for i := 0; i < int(tps.NamedChildCount()); i++ {
			if id := firstIdentifier(tps.NamedChild(i)); id != nil {
				bound[nodeText(id, content)] = true
			}
		}
	}
	return bound
}

// firstIdentifier returns the leftmost identifier at or under n: a type
// parameter's name in `T`, `T: int`, `*Ts` or `**P`.
func firstIdentifier(n *sitter.Node) *sitter.Node {
	if n == nil || n.Type() == "identifier" {
		return n
	}
	if n.NamedChildCount() == 0 {
		return nil
	}
	return firstIdentifier(n.NamedChild(0))
}

// trackTypeVar keeps p.typeVars current at a module-level statement: `T =
// TypeVar(...)`, with TypeVar imported from typing (or `typing.TypeVar`), binds
// T as a type variable; any other assignment to T, or a class or def named T,
// ends that binding.
func (p *Parser) trackTypeVar(node *sitter.Node, content []byte) {
	switch node.Type() {
	case "decorated_definition":
		if def := p.findDefinitionInDecorated(node); def != nil {
			p.trackTypeVar(def, content)
		}
	case "class_definition", "function_definition":
		if name := node.ChildByFieldName("name"); name != nil {
			delete(p.typeVars, nodeText(name, content))
		}
	case "expression_statement":
		for i := 0; i < int(node.NamedChildCount()); i++ {
			asg := node.NamedChild(i)
			if asg.Type() != "assignment" {
				continue
			}
			left := unparenPy(asg.ChildByFieldName("left"))
			// An annotation without a value (`T: TypeVar`) binds nothing.
			if left == nil || left.Type() != "identifier" || asg.ChildByFieldName("right") == nil {
				continue
			}
			name := nodeText(left, content)
			delete(p.typeVars, name)
			if p.assignsTypeVar(asg, content) {
				p.typeVars[name] = true
			}
		}
	}
}

// assignsTypeVar reports an assignment of a typing TypeVar to one name.
func (p *Parser) assignsTypeVar(asg *sitter.Node, content []byte) bool {
	left := unparenPy(asg.ChildByFieldName("left"))
	right := unparenPy(asg.ChildByFieldName("right"))
	if left == nil || left.Type() != "identifier" || right == nil || right.Type() != "call" {
		return false
	}
	module, origin, level, ok := lookupBinding(dottedName(right.ChildByFieldName("function"), content), p.imports)
	return ok && module == "typing" && origin == "TypeVar" && level == 0
}

// unparenPy returns the expression n's grouping parentheses wrap, skipping
// comments inside them; n itself when it is not parenthesized (review round 2).
// The grammar reads a parenthesized assignment target `(T)` as a tuple_pattern
// of one element; unwrapping `(T,)` too only drops T's binding, which that
// statement rebinds anyway.
func unparenPy(n *sitter.Node) *sitter.Node {
	for n != nil && (n.Type() == "parenthesized_expression" || n.Type() == "tuple_pattern") {
		var inner *sitter.Node
		elems := 0
		for i := 0; i < int(n.NamedChildCount()); i++ {
			if c := n.NamedChild(i); c.Type() != "comment" {
				elems++
				inner = c
			}
		}
		if elems != 1 {
			return n
		}
		n = inner
	}
	return n
}

// dottedName spells a callee from its identifier and attribute parts, through
// grouping parentheses and whitespace (`(typing) . TypeVar` is
// "typing.TypeVar"); "" for any other expression.
func dottedName(n *sitter.Node, content []byte) string {
	n = unparenPy(n)
	if n == nil {
		return ""
	}
	switch n.Type() {
	case "identifier":
		return nodeText(n, content)
	case "attribute":
		obj, attr := dottedName(n.ChildByFieldName("object"), content), n.ChildByFieldName("attribute")
		if obj == "" || attr == nil {
			return ""
		}
		return obj + "." + nodeText(attr, content)
	}
	return ""
}

// annotationName is the bare name an annotation writes, without whitespace or
// the quotes of a forward reference; a subscripted or dotted annotation keeps
// its full text, so it never equals a type parameter's name.
func annotationName(typeStr string) string {
	return strings.Trim(strings.TrimSpace(typeStr), `"'`)
}

// extractParameters extracts parameter type annotations, skipping a type
// parameter in bound.
func (p *Parser) extractParameters(node *sitter.Node, content []byte, filePath string, bound map[string]bool) []string {
	var params []string
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		switch child.Type() {
		case "typed_parameter", "typed_default_parameter":
			// Extract the type annotation
			typeNode := child.ChildByFieldName("type")
			if typeNode != nil {
				typeStr := string(content[typeNode.StartByte():typeNode.EndByte()])
				if bound[annotationName(typeStr)] {
					continue
				}
				if id := p.annotationID(typeStr, filePath); id != "" {
					params = append(params, id)
				}
			}
		case "identifier":
			// Untyped parameter - use "any"
			params = append(params, "builtin:any")
		}
	}
	return params
}

// extractAssignment extracts module-level variable/constant assignments.
func (p *Parser) extractAssignment(node *sitter.Node, content []byte, filePath string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	// Look for assignment inside expression_statement
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		if child.Type() == "assignment" {
			left := child.ChildByFieldName("left")
			if left == nil {
				continue
			}

			var name string
			switch left.Type() {
			case "identifier":
				name = string(content[left.StartByte():left.EndByte()])
			case "pattern_list":
				// Multiple assignment, skip for now
				continue
			}

			if name == "" {
				continue
			}

			// Determine if it's a constant (all caps) or variable
			entityType := ast.TypeVar
			if isAllCaps(name) {
				entityType = ast.TypeConst
			}

			entity := ast.NewCodeEntity(p.authority, "python", p.project, entityType, name, filePath)
			entity.StartLine = int(node.StartPoint().Row) + 1
			entity.EndLine = int(node.EndPoint().Row) + 1
			entity.Visibility = p.determineVisibility(name)

			// Check for type annotation; an active module-level TypeVar names
			// no declaration, so it gives no edge (#718).
			if typeNode := child.ChildByFieldName("type"); typeNode != nil {
				typeStr := string(content[typeNode.StartByte():typeNode.EndByte()])
				if id := p.annotationID(typeStr, filePath); id != "" && !p.typeVars[annotationName(typeStr)] {
					entity.References = append(entity.References, id)
				}
			}

			entities = append(entities, entity)
		}
	}

	return entities
}

// extractImports extracts import statements.
func (p *Parser) extractImports(node *sitter.Node, content []byte) []string {
	var imports []string

	switch node.Type() {
	case "import_statement":
		// import foo, bar
		for i := 0; i < int(node.NamedChildCount()); i++ {
			child := node.NamedChild(i)
			if child.Type() == "dotted_name" || child.Type() == "aliased_import" {
				importName := string(content[child.StartByte():child.EndByte()])
				// Strip alias if present
				if idx := strings.Index(importName, " as "); idx != -1 {
					importName = importName[:idx]
				}
				imports = append(imports, importName)
			}
		}

	case "import_from_statement":
		// from foo import bar
		moduleNode := node.ChildByFieldName("module_name")
		if moduleNode != nil {
			moduleName := string(content[moduleNode.StartByte():moduleNode.EndByte()])
			imports = append(imports, moduleName)
		}
	}

	return imports
}

// dropShadowedMembers removes the methods of a class that a later same-named
// class rebinds. Python's final class has only the later body's members, so
// an earlier body's methods must not survive the fold as members of it.
func (p *Parser) dropShadowedMembers(entities []*ast.CodeEntity) []*ast.CodeEntity {
	survivor := map[string]*ast.CodeEntity{}
	for _, e := range entities {
		if _, seen := survivor[e.ID]; !seen || !p.stubs[e] {
			survivor[e.ID] = e
		}
	}
	shadowed := map[*ast.CodeEntity]bool{}
	for class, methods := range p.members {
		if survivor[class.ID] == class {
			continue
		}
		class.Contains = nil
		for _, m := range methods {
			shadowed[m] = true
		}
	}
	if len(shadowed) == 0 {
		return entities
	}
	out := make([]*ast.CodeEntity, 0, len(entities))
	kept := map[string]bool{}
	for _, e := range entities {
		if !shadowed[e] {
			out = append(out, e)
			kept[e.ID] = true
		}
	}
	// The file entity lists every method ID too; a dropped method's ID must
	// leave it unless a surviving entity still carries that ID.
	for _, e := range out {
		ids := e.Contains[:0:0]
		for _, id := range e.Contains {
			if kept[id] {
				ids = append(ids, id)
			}
		}
		e.Contains = ids
	}
	return out
}

// markStub records an @overload stub, spelled bare or module-qualified
// (@typing.overload). decorated is the decorated_definition node.
func (p *Parser) markStub(entity *ast.CodeEntity, decorated *sitter.Node, content []byte) {
	for _, expr := range decoratorExprs(decorated) {
		if expr.Type() == "call" {
			expr = unwrapParens(expr.ChildByFieldName("function"))
		}
		if lastName(expr, content) == "overload" {
			if p.stubs != nil {
				p.stubs[entity] = true
			}
			return
		}
	}
}

// accessorSuffix is the instance discriminator for a property's setter and
// deleter, which Python requires to share the getter's name. The getter is the
// property itself and keeps the plain name. Applied to every setter and
// deleter, never only to colliding ones, so adding a setter never
// re-identifies the getter (#338, the #331 precedent). The decorator is read
// from its syntax tree, so spacing, parentheses and comments do not matter.
func accessorSuffix(decorated *sitter.Node, content []byte, name string) string {
	for _, expr := range decoratorExprs(decorated) {
		if expr.Type() != "attribute" {
			continue
		}
		obj := unwrapParens(expr.ChildByFieldName("object"))
		if obj == nil || obj.Type() != "identifier" || obj.Content(content) != name {
			continue
		}
		switch lastName(expr, content) {
		case "setter":
			return "-setter"
		case "deleter":
			return "-deleter"
		}
	}
	return ""
}

// decoratorExprs returns each decorator's expression, parentheses removed.
func decoratorExprs(decorated *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := 0; i < int(decorated.NamedChildCount()); i++ {
		dec := decorated.NamedChild(i)
		if dec.Type() != "decorator" {
			continue
		}
		for j := 0; j < int(dec.NamedChildCount()); j++ {
			if c := dec.NamedChild(j); c.Type() != "comment" {
				out = append(out, unwrapParens(c))
				break
			}
		}
	}
	return out
}

func unwrapParens(n *sitter.Node) *sitter.Node {
	for n != nil && n.Type() == "parenthesized_expression" && n.NamedChildCount() > 0 {
		n = n.NamedChild(0)
	}
	return n
}

// lastName is an identifier's text, or an attribute's final name.
func lastName(n *sitter.Node, content []byte) string {
	switch {
	case n == nil:
		return ""
	case n.Type() == "identifier":
		return n.Content(content)
	case n.Type() == "attribute":
		if a := n.ChildByFieldName("attribute"); a != nil {
			return a.Content(content)
		}
	}
	return ""
}

// extractDecorators extracts decorator names from a decorated definition.
func (p *Parser) extractDecorators(node *sitter.Node, content []byte) []string {
	var decorators []string
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		if child.Type() == "decorator" {
			decText := strings.TrimSpace(string(content[child.StartByte():child.EndByte()]))
			decorators = append(decorators, decText)
		}
	}
	return decorators
}

// findDefinitionInDecorated finds the actual definition node inside a decorated_definition.
func (p *Parser) findDefinitionInDecorated(node *sitter.Node) *sitter.Node {
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		switch child.Type() {
		case "class_definition", "function_definition":
			return child
		}
	}
	return nil
}

// extractBodyDocstring extracts the docstring from a function/class body.
func (p *Parser) extractBodyDocstring(body *sitter.Node, content []byte) string {
	if body.NamedChildCount() == 0 {
		return ""
	}

	firstChild := body.NamedChild(0)
	if firstChild.Type() == "expression_statement" && firstChild.NamedChildCount() > 0 {
		expr := firstChild.NamedChild(0)
		if expr.Type() == "string" {
			return p.extractStringContent(expr, content)
		}
	}
	return ""
}

// extractStringContent extracts the actual string content, removing quotes.
func (p *Parser) extractStringContent(node *sitter.Node, content []byte) string {
	raw := string(content[node.StartByte():node.EndByte()])
	// Remove triple quotes
	raw = strings.TrimPrefix(raw, `"""`)
	raw = strings.TrimSuffix(raw, `"""`)
	raw = strings.TrimPrefix(raw, `'''`)
	raw = strings.TrimSuffix(raw, `'''`)
	// Remove single quotes
	raw = strings.TrimPrefix(raw, `"`)
	raw = strings.TrimSuffix(raw, `"`)
	raw = strings.TrimPrefix(raw, `'`)
	raw = strings.TrimSuffix(raw, `'`)
	return strings.TrimSpace(raw)
}

// prependDecorators adds decorator info to the beginning of a docstring.
func (p *Parser) prependDecorators(docstring string, decorators []string) string {
	decStr := strings.Join(decorators, "\n")
	if docstring == "" {
		return decStr
	}
	return decStr + "\n" + docstring
}

// determineVisibility determines visibility based on Python naming conventions.
func (p *Parser) determineVisibility(name string) ast.Visibility {
	if strings.HasPrefix(name, "_") {
		return ast.VisibilityPrivate
	}
	return ast.VisibilityPublic
}

// typeNameToEntityID converts a Python type name to an entity ID reference.
func (p *Parser) typeNameToEntityID(typeName, filePath string) string {
	if typeName == "" {
		return ""
	}

	// Clean up the type name
	typeName = strings.TrimSpace(typeName)

	// Handle generic types like List[int], Dict[str, Any]
	if idx := strings.Index(typeName, "["); idx != -1 {
		baseName := typeName[:idx]
		if isBuiltinType(baseName) {
			return fmt.Sprintf("builtin:%s", baseName)
		}
	}

	// Handle Optional, Union with subscripts
	if strings.HasPrefix(typeName, "Optional[") || strings.HasPrefix(typeName, "Union[") {
		baseName := typeName[:strings.Index(typeName, "[")]
		return fmt.Sprintf("builtin:%s", baseName)
	}

	// Check for built-in types
	if isBuiltinType(typeName) {
		return fmt.Sprintf("builtin:%s", typeName)
	}

	// Cross-file: if the name (bare, or dotted via a bound module/alias) was
	// imported, resolve it against the DEFINING module. An in-tree module yields
	// the definition's entity ID, built through the same NewCodeEntity/TypeClass
	// path as the definition so ref-id == def-id (task #44). An imported name whose
	// module is NOT in-tree (stdlib / third-party) is left external — never a
	// fabricated same-file id that no entity owns (spec: unresolved stays inert,
	// never a wrong entity).
	if module, origin, level, imported := lookupBinding(typeName, p.imports); imported {
		return p.importedTypeID(typeName, filePath, module, origin, level)
	}

	// Module-qualified but not import-bound (e.g. fully-qualified third-party):
	// leave it as an external marker rather than guess an in-tree entity.
	if idx := strings.LastIndex(typeName, "."); idx > 0 {
		return fmt.Sprintf("external:%s", typeName)
	}

	// Local type — Python classes ARE the type entities, so resolve to the class
	// entity ID built EXACTLY as the definition does (NewCodeEntity/TypeClass).
	// The previous "type"-segment + raw-project construction matched no emitted
	// entity (the parser never creates a TypeType entity), so every extends/
	// reference edge dangled and code_impact/relations saw nothing (task #43).
	// Bare local names are resolved class-only (a class is the only resolvable
	// same-file target); a non-class name — a local TypeVar/alias — yields an inert
	// dangling id the engine simply drops.
	return ast.NewCodeEntity(p.authority, "python", p.project, ast.TypeClass, typeName, filePath).ID
}

// importedTypeID is the entity ID of the class an import binds typeName to:
// origin in an in-tree module. An out-of-tree module, or a plain `import m` used
// bare, is external, never a fabricated same-file id.
func (p *Parser) importedTypeID(typeName, filePath, module, origin string, level int) string {
	if origin != "" {
		if defRel, ok := p.moduleToRelPath(module, filePath, level); ok {
			return ast.NewCodeEntity(p.authority, "python", p.project, ast.TypeClass, origin, defRel).ID
		}
	}
	return fmt.Sprintf("external:%s", typeName)
}

// isBuiltinType returns true if the type is a Python built-in type.
func isBuiltinType(name string) bool {
	switch name {
	case "int", "float", "str", "bool", "bytes", "bytearray",
		"list", "List", "dict", "Dict", "set", "Set", "frozenset", "FrozenSet",
		"tuple", "Tuple", "type", "Type", "object", "None", "NoneType",
		"Any", "Optional", "Union", "Callable", "Awaitable", "Coroutine",
		"Iterator", "Iterable", "Generator", "AsyncIterator", "AsyncIterable", "AsyncGenerator",
		"Sequence", "Mapping", "MutableMapping", "MutableSequence", "MutableSet",
		"TypeVar", "Generic", "Protocol", "Final", "Literal", "ClassVar",
		"IO", "TextIO", "BinaryIO", "Pattern", "Match",
		"ContextManager", "AsyncContextManager":
		return true
	}
	return false
}

// renderPythonSignature builds a `name(params) -> return` style signature
// string for a Python function/method by slicing source from the name node
// through parameters and (when present) the return-type annotation. Body is
// excluded. Whitespace is collapsed.
func renderPythonSignature(node *sitter.Node, content []byte) string {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return ""
	}
	end := uint32(0)
	if params := node.ChildByFieldName("parameters"); params != nil {
		end = params.EndByte()
	}
	if returnType := node.ChildByFieldName("return_type"); returnType != nil && returnType.EndByte() > end {
		end = returnType.EndByte()
	}
	if end <= nameNode.StartByte() {
		return ""
	}
	body := string(content[nameNode.StartByte():end])
	// Tree-sitter Python omits the `->` arrow from the return_type field span,
	// so re-insert it when a return type is present and not already preceded
	// by an arrow.
	if returnType := node.ChildByFieldName("return_type"); returnType != nil {
		if params := node.ChildByFieldName("parameters"); params != nil {
			gap := strings.TrimSpace(string(content[params.EndByte():returnType.StartByte()]))
			if !strings.Contains(gap, "->") {
				prefix := string(content[nameNode.StartByte():params.EndByte()])
				ret := string(content[returnType.StartByte():returnType.EndByte()])
				body = prefix + " -> " + ret
			}
		}
	}
	return strings.Join(strings.Fields(body), " ")
}

// isAllCaps returns true if the string is all uppercase (constant naming convention).
func isAllCaps(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			return false
		}
	}
	return true
}
