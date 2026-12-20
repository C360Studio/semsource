// Package java provides Java AST parsing and code entity extraction using tree-sitter.
package java

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/java"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
)

func init() {
	ast.DefaultRegistry.Register("java", []string{".java"},
		func(authority entityid.Authority, project, repoRoot string) ast.FileParser {
			return NewParser(authority, project, repoRoot)
		})
}

// Parser extracts code entities from Java source files using tree-sitter.
type Parser struct {
	authority entityid.Authority
	project   string
	repoRoot  string
	parser    *sitter.Parser

	// Per-file resolver state, refreshed each ParseFile (see imports.go). Serialized
	// per source path by ast-source's parseFileWithWatcher lock (task #44 design D6).
	pkg        string                        // current file's package (dotted)
	importMap  map[string]string             // simpleName -> fully-qualified import
	localKinds map[string]ast.CodeEntityType // same-file type name -> kind (D5)

	// Call-resolution state (see calls.go). selfMembers/selfByScope index the file
	// being parsed and are refreshed each ParseFile. memberCache holds other files'
	// type indexes across the run, keyed by content hash so an edited file is
	// re-parsed rather than served stale. classFields is the enclosing class's
	// field types, saved and restored around nested class bodies.
	sourceRoots   map[string][]string  // layout glob -> sibling module source roots, this ParseFile only
	fqnMemo       map[string]fqnResult // (FQN, referrer) -> file, this ParseFile only
	ambiguousFQNs map[string]bool      // FQNs found under several source roots

	selfRel     string
	selfMembers map[string][]*classMembers
	selfByScope map[string]*classMembers
	memberCache map[string]cachedMembers
	classMemo   map[string]classResolution // type-name resolution, this ParseFile only
	classFields map[string]typedField
}

// NewParser creates a new Java AST parser.
func NewParser(authority entityid.Authority, project, repoRoot string) *Parser {
	p := sitter.NewParser()
	p.SetLanguage(java.GetLanguage())
	return &Parser{
		authority: authority,
		project:   project,
		repoRoot:  repoRoot,
		parser:    p,
	}
}

// ParseFile parses a single Java file and extracts code entities.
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

	// Extract package name
	packageName := p.extractPackageName(rootNode, content)

	// Refresh per-file resolver state used to point type references at the entity
	// ID of their DEFINITION (same-file, same-package, or imported) — see imports.go.
	p.pkg = packageName
	p.importMap = extractImportMap(rootNode, content)
	p.localKinds = extractLocalKinds(rootNode, content)

	// Refresh call-resolution state (calls.go). The memo is reallocated, not
	// reused, so an edited file is re-read rather than served from cache.
	p.selfRel = relPath
	p.selfMembers, p.selfByScope = p.collectFileMembers(rootNode, content)
	p.classFields = nil
	p.classMemo = make(map[string]classResolution)
	p.sourceRoots = make(map[string][]string)
	p.fqnMemo = make(map[string]fqnResult)
	p.ambiguousFQNs = make(map[string]bool)

	result := &ast.ParseResult{
		Path:     relPath,
		Hash:     hash,
		Package:  packageName,
		Imports:  make([]string, 0),
		Entities: make([]*ast.CodeEntity, 0),
	}

	// Create file entity
	fileEntity := ast.NewCodeEntity(p.authority, "java", p.project, ast.TypeFile, filepath.Base(filePath), relPath)
	fileEntity.Package = packageName
	fileEntity.Hash = hash
	fileEntity.StartLine = 1
	fileEntity.EndLine = int(rootNode.EndPoint().Row) + 1

	result.FileEntity = fileEntity
	result.Entities = append(result.Entities, fileEntity)

	// Extract entities and imports from the AST
	childIDs := make([]string, 0)
	for i := 0; i < int(rootNode.NamedChildCount()); i++ {
		child := rootNode.NamedChild(i)

		// Extract imports
		if imports := p.extractImports(child, content); len(imports) > 0 {
			result.Imports = append(result.Imports, imports...)
			fileEntity.Imports = append(fileEntity.Imports, imports...)
		}

		// Extract top-level entities
		entities := p.extractTopLevelNode(child, content, fileEntity.ID, relPath, nil)
		for i, entity := range entities {
			// Only set ContainedBy for the first entity (top-level)
			// Nested entities already have their ContainedBy set correctly
			if i == 0 {
				entity.ContainedBy = fileEntity.ID
				childIDs = append(childIDs, entity.ID)
			}
			result.Entities = append(result.Entities, entity)
		}
	}
	fileEntity.Contains = childIDs

	return result, nil
}

// ParseDirectory parses all Java files in a directory.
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

		// Skip directories and non-Java files
		if info.IsDir() {
			if path != dirPath && gitboundary.IsBoundary(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".java") {
			return nil
		}

		// Skip test files and build directories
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
		// Skip common Java build and dependency directories
		switch part {
		case "target", "build", "bin", "out", "classes",
			"node_modules", "vendor", ".gradle", ".mvn",
			"test-output", ".idea", ".settings":
			return true
		}
	}
	return false
}

// extractPackageName extracts the package name from the Java file.
func (p *Parser) extractPackageName(node *sitter.Node, content []byte) string {
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		if child.Type() == "package_declaration" {
			// Find the scoped_identifier or identifier node
			for j := 0; j < int(child.NamedChildCount()); j++ {
				pkgNode := child.NamedChild(j)
				if pkgNode.Type() == "scoped_identifier" || pkgNode.Type() == "identifier" {
					return string(content[pkgNode.StartByte():pkgNode.EndByte()])
				}
			}
		}
	}
	return ""
}

// extractImports extracts import statements from the AST.
func (p *Parser) extractImports(node *sitter.Node, content []byte) []string {
	if node.Type() != "import_declaration" {
		return nil
	}

	var imports []string
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		if child.Type() == "scoped_identifier" || child.Type() == "identifier" {
			importPath := string(content[child.StartByte():child.EndByte()])
			// Remove asterisk imports
			importPath = strings.TrimSuffix(importPath, ".*")
			imports = append(imports, importPath)
		}
	}
	return imports
}

// extractTopLevelNode extracts entities from a top-level AST node.
// Returns all entities including nested ones. The scope slice carries the
// chain of enclosing class names so nested entities (methods, fields, inner
// classes) get instance IDs that disambiguate same-named siblings across
// containers.
func (p *Parser) extractTopLevelNode(node *sitter.Node, content []byte, _ /* parentID */, filePath string, scope []string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	switch node.Type() {
	case "field_declaration":
		entities = append(entities, p.extractFieldDeclaration(node, content, filePath, scope)...)

	case "method_declaration":
		entity := p.extractMethod(node, content, filePath, "", scope)
		if entity != nil {
			entities = append(entities, entity)
		}

	default:
		entities = p.extractType(node, content, filePath, scope)
	}

	return entities
}

// typeDeclKind returns the entity kind a type declaration node gets; ok is false
// for any other node. The entity walk, the call index and the type-name lookups
// all read it, so they agree on which declarations are entities.
func typeDeclKind(nodeType string) (kind ast.CodeEntityType, ok bool) {
	switch nodeType {
	case "class_declaration":
		return ast.TypeClass, true
	case "interface_declaration", "annotation_type_declaration":
		return ast.TypeInterface, true // an annotation is an interface (JLS 9.6)
	case "enum_declaration":
		return ast.TypeEnum, true
	case "record_declaration":
		return ast.TypeStruct, true
	}
	return "", false
}

// extractType extracts a type declaration, itself first and then everything it
// contains, or nothing for any other node.
func (p *Parser) extractType(node *sitter.Node, content []byte, filePath string, scope []string) []*ast.CodeEntity {
	var entity *ast.CodeEntity
	switch kind, _ := typeDeclKind(node.Type()); kind {
	case ast.TypeClass:
		return p.extractClass(node, content, filePath, scope)
	case ast.TypeInterface:
		return p.extractInterface(node, content, filePath, scope)
	case ast.TypeEnum:
		entity = p.extractEnum(node, content, filePath, scope)
	case ast.TypeStruct:
		entity = p.extractRecord(node, content, filePath, scope)
	}
	if entity == nil {
		return nil
	}
	return []*ast.CodeEntity{entity}
}

// extractClass extracts a class entity and all its members.
// Returns all entities including the class itself and nested entities.
// scope is the chain of containing class/interface names; methods, fields,
// and inner classes inherit `scope + [thisClass]` as their own scope.
func (p *Parser) extractClass(node *sitter.Node, content []byte, filePath string, scope []string) []*ast.CodeEntity {
	// Get class name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeClass, scope, name, filePath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.extractVisibility(node, content)

	entity.DocComment = p.docCommentWithMetadata(node, content,
		strings.Join(p.extractAnnotations(node, content), "\n"))

	// Extract superclass (extends) — a class extends a class.
	if superclass := node.ChildByFieldName("superclass"); superclass != nil {
		superName := p.extractTypeReference(superclass, content)
		if superName != "" {
			entity.Extends = append(entity.Extends, p.hierarchyRefID(superName, ast.TypeClass, filePath))
		}
	}

	// Extract interfaces (implements) — each names an interface.
	for _, ifaceName := range p.extractInterfaceNames(node, content) {
		entity.Implements = append(entity.Implements, p.hierarchyRefID(ifaceName, ast.TypeInterface, filePath))
	}

	// Extract body members (methods, fields, inner classes)
	// Returns all child entities
	allEntities := []*ast.CodeEntity{entity}
	if body := node.ChildByFieldName("body"); body != nil {
		childScope := extendScope(scope, name)
		childEntities := p.extractClassBody(body, content, entity, filePath, childScope)
		allEntities = append(allEntities, childEntities...)
	}

	return allEntities
}

// extendScope returns a new scope slice with name appended. A fresh
// underlying array is allocated so the parent scope is never mutated by
// later appends from a sibling subtree.
func extendScope(scope []string, name string) []string {
	out := make([]string, 0, len(scope)+1)
	out = append(out, scope...)
	out = append(out, name)
	return out
}

// extractInterface extracts an interface entity and all its members.
// Returns all entities including the interface itself and nested entities.
func (p *Parser) extractInterface(node *sitter.Node, content []byte, filePath string, scope []string) []*ast.CodeEntity {
	// Get interface name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeInterface, scope, name, filePath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.extractVisibility(node, content)

	entity.DocComment = p.docCommentWithMetadata(node, content,
		strings.Join(p.extractAnnotations(node, content), "\n"))

	// Extract extended interfaces — an interface extends interfaces.
	if extends := node.ChildByFieldName("extends"); extends != nil {
		for i := 0; i < int(extends.NamedChildCount()); i++ {
			extNode := extends.NamedChild(i)
			if extNode.Type() == "type_list" {
				for j := 0; j < int(extNode.NamedChildCount()); j++ {
					if extName := p.extractTypeReference(extNode.NamedChild(j), content); extName != "" {
						entity.Extends = append(entity.Extends, p.hierarchyRefID(extName, ast.TypeInterface, filePath))
					}
				}
				continue
			}
			if extName := p.extractTypeReference(extNode, content); extName != "" {
				entity.Extends = append(entity.Extends, p.hierarchyRefID(extName, ast.TypeInterface, filePath))
			}
		}
	}

	// Extract body (method signatures and nested types)
	allEntities := []*ast.CodeEntity{entity}
	if body := node.ChildByFieldName("body"); body != nil {
		childIDs := make([]string, 0)
		childScope := extendScope(scope, name)

		// An interface declares constants, not instance fields; scoping the table
		// to this body keeps an enclosing class's fields out of a default
		// method's receiver resolution. No inherited merge here — constants
		// stay out of receiver typing entirely.
		prevFields := p.classFields
		p.classFields = ownFieldTable(p.collectFieldTypes(body, content), p.selfRel)
		defer func() { p.classFields = prevFields }()
		for i := 0; i < int(body.NamedChildCount()); i++ {
			child := body.NamedChild(i)
			if child.Type() == "method_declaration" {
				method := p.extractMethod(child, content, filePath, entity.ID, childScope)
				if method != nil {
					method.ContainedBy = entity.ID
					childIDs = append(childIDs, method.ID)
					allEntities = append(allEntities, method)
				}
				continue
			}
			if nested := p.extractType(child, content, filePath, childScope); len(nested) > 0 {
				nested[0].ContainedBy = entity.ID
				nested[0].Visibility = ast.VisibilityPublic // implicitly (JLS 9.5)
				childIDs = append(childIDs, nested[0].ID)
				allEntities = append(allEntities, nested...)
			}
		}
		entity.Contains = childIDs
	}

	return allEntities
}

// extractEnum extracts an enum entity.
func (p *Parser) extractEnum(node *sitter.Node, content []byte, filePath string, scope []string) *ast.CodeEntity {
	// Get enum name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeEnum, scope, name, filePath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.extractVisibility(node, content)

	entity.DocComment = p.docCommentWithMetadata(node, content,
		strings.Join(p.extractAnnotations(node, content), "\n"))

	// Extract implemented interfaces
	for _, ifaceName := range p.extractInterfaceNames(node, content) {
		entity.Implements = append(entity.Implements, p.hierarchyRefID(ifaceName, ast.TypeInterface, filePath))
	}

	return entity
}

// extractRecord extracts a record entity (Java 14+).
func (p *Parser) extractRecord(node *sitter.Node, content []byte, filePath string, scope []string) *ast.CodeEntity {
	// Get record name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeStruct, scope, name, filePath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.extractVisibility(node, content)

	entity.DocComment = p.docCommentWithMetadata(node, content,
		strings.Join(p.extractAnnotations(node, content), "\n"))

	// Extract implemented interfaces
	for _, ifaceName := range p.extractInterfaceNames(node, content) {
		entity.Implements = append(entity.Implements, p.hierarchyRefID(ifaceName, ast.TypeInterface, filePath))
	}

	return entity
}

// extractMethod extracts a method entity.
func (p *Parser) extractMethod(node *sitter.Node, content []byte, filePath string, receiverID string, scope []string) *ast.CodeEntity {
	// Get method name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeMethod, scope, name, filePath)
	entity.ID = p.callableID(scope, name, filePath, p.signatureIn(node, content, false, scope).suffix)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.extractVisibility(node, content)

	if receiverID != "" {
		entity.Receiver = receiverID
	}

	entity.DocComment = p.docCommentWithMetadata(node, content,
		joinAnnotationsAndModifiers(
			p.extractAnnotations(node, content),
			p.extractModifiers(node, content)))
	entity.Signature = renderMethodSignature(node, content)
	bound := p.typeVarsAt(node, content, scope)

	// Extract parameters
	if params := node.ChildByFieldName("parameters"); params != nil {
		entity.Parameters = p.extractParameters(params, content, filePath, bound, scope)
	}

	// Extract return type
	if returnType := node.ChildByFieldName("type"); returnType != nil {
		typeName := p.extractTypeReference(returnType, content)
		if _, isVar := bound[typeName]; typeName != "" && typeName != "void" && !isVar {
			if id := p.typeRefID(typeName, filePath, scope); id != "" {
				entity.Returns = append(entity.Returns, id)
			}
		}
	}

	// Extract resolved call edges from the body (see calls.go). Abstract and
	// interface methods have no body and simply contribute none.
	if body := node.ChildByFieldName("body"); body != nil {
		entity.Calls = p.extractCalls(body, content, p.callScopeFor(node, content, filePath, scope))
	}

	return entity
}

// extractFieldDeclaration extracts field entities from a field declaration.
func (p *Parser) extractFieldDeclaration(node *sitter.Node, content []byte, filePath string, scope []string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	// Get field type
	typeNode := node.ChildByFieldName("type")
	if typeNode == nil {
		return nil
	}
	typeName := p.extractTypeReference(typeNode, content)
	if _, isVar := p.typeVarsAt(nil, content, scope)[typeName]; isVar {
		typeName = "" // an enclosing type's type variable: no edge (#718)
	}
	typeID := p.typeRefID(typeName, filePath, scope)

	// Extract visibility and modifiers
	visibility := p.extractVisibility(node, content)
	modifiers := p.extractModifiers(node, content)
	metadata := strings.Join(modifiers, " ")
	javadoc := ast.PrecedingDocComment(node, content, "block_comment")

	// A field declaration can have multiple declarators
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		if child.Type() == "variable_declarator" {
			nameNode := child.ChildByFieldName("name")
			if nameNode == nil {
				continue
			}
			name := string(content[nameNode.StartByte():nameNode.EndByte()])

			entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeVar, scope, name, filePath)
			entity.StartLine = int(node.StartPoint().Row) + 1
			entity.EndLine = int(node.EndPoint().Row) + 1
			entity.Visibility = visibility

			if typeID != "" {
				entity.References = append(entity.References, typeID)
			}

			entity.DocComment = ast.CombineDocComment(javadoc, metadata)

			entities = append(entities, entity)
		}
	}

	return entities
}

// extractClassBody extracts members from a class body.
// Returns all child entities and updates classEntity.Contains.
// scope already includes the containing class's name; it is propagated
// straight through to direct child methods/fields and extended for nested
// types' own bodies.
func (p *Parser) extractClassBody(body *sitter.Node, content []byte, classEntity *ast.CodeEntity, filePath string, scope []string) []*ast.CodeEntity {
	childIDs := make([]string, 0)
	allChildEntities := make([]*ast.CodeEntity, 0)

	// This class's field types back call-receiver resolution for its methods
	// (calls.go). Saved and restored so a nested class body does not leak its
	// fields to the enclosing class's remaining methods, or vice versa.
	// Inherited (non-private) ancestor fields join the table through the same
	// supers walk declaringClass uses — a subclass body references them bare,
	// exactly like own fields (#141, the OSH rootPerm gap).
	prevFields := p.classFields
	selfRef := classRef{cm: p.selfByScope[strings.Join(scope, ".")], rel: p.selfRel}
	p.classFields = p.classFieldsWithInherited(selfRef, p.collectFieldTypes(body, content))
	defer func() { p.classFields = prevFields }()

	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(i)

		switch child.Type() {
		case "method_declaration":
			method := p.extractMethod(child, content, filePath, classEntity.ID, scope)
			if method != nil {
				method.ContainedBy = classEntity.ID
				childIDs = append(childIDs, method.ID)
				allChildEntities = append(allChildEntities, method)
			}

		case "constructor_declaration":
			ctor := p.extractConstructor(child, content, filePath, classEntity.ID, scope)
			if ctor != nil {
				ctor.ContainedBy = classEntity.ID
				childIDs = append(childIDs, ctor.ID)
				allChildEntities = append(allChildEntities, ctor)
			}

		case "field_declaration":
			fields := p.extractFieldDeclaration(child, content, filePath, scope)
			for _, field := range fields {
				field.ContainedBy = classEntity.ID
				childIDs = append(childIDs, field.ID)
				allChildEntities = append(allChildEntities, field)
			}

		default:
			if nested := p.extractType(child, content, filePath, scope); len(nested) > 0 {
				nested[0].ContainedBy = classEntity.ID
				childIDs = append(childIDs, nested[0].ID)
				allChildEntities = append(allChildEntities, nested...)
			}
		}
	}

	classEntity.Contains = childIDs
	return allChildEntities
}

// extractConstructor extracts a constructor entity.
func (p *Parser) extractConstructor(node *sitter.Node, content []byte, filePath string, receiverID string, scope []string) *ast.CodeEntity {
	// Get constructor name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	entity := ast.NewScopedCodeEntity(p.authority, "java", p.project, ast.TypeMethod, scope, name, filePath)
	entity.ID = p.callableID(scope, name, filePath, p.signatureIn(node, content, true, scope).suffix)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	entity.Visibility = p.extractVisibility(node, content)
	entity.Receiver = receiverID

	entity.DocComment = p.docCommentWithMetadata(node, content,
		joinAnnotationsAndModifiers(
			p.extractAnnotations(node, content),
			p.extractModifiers(node, content)))
	entity.Signature = renderMethodSignature(node, content)

	// Extract parameters
	if params := node.ChildByFieldName("parameters"); params != nil {
		entity.Parameters = p.extractParameters(params, content, filePath, p.typeVarsAt(node, content, scope), scope)
	}

	if body := node.ChildByFieldName("body"); body != nil {
		entity.Calls = p.extractCalls(body, content, p.callScopeFor(node, content, filePath, scope))
	}

	return entity
}

// signatureIn computes a callable's overload identity with the type variables
// of the type declared at scope, the same view collectTypeMembers records for
// call resolution.
func (p *Parser) signatureIn(node *sitter.Node, content []byte, ctor bool, scope []string) callableSig {
	var typeVars map[string]string
	if cm := p.selfByScope[strings.Join(scope, ".")]; cm != nil {
		typeVars = cm.typeVars
	}
	return callableSignature(node, content, ctor, typeVars)
}

// typeVarsAt returns the type variables in scope at a member of the type
// declared at scope: every enclosing type's (collectTypeMembers' view) plus,
// when decl is a generic method or constructor, its own. A use of one names no
// declaration, so it gets no edge (#718).
func (p *Parser) typeVarsAt(decl *sitter.Node, content []byte, scope []string) map[string]string {
	var outer map[string]string
	if cm := p.selfByScope[strings.Join(scope, ".")]; cm != nil {
		outer = cm.typeVars
	}
	if decl == nil {
		return outer
	}
	return typeVarBounds(decl.ChildByFieldName("type_parameters"), content, outer)
}

// extractParameters extracts parameter type entity IDs, skipping a type
// variable in bound.
func (p *Parser) extractParameters(params *sitter.Node, content []byte, filePath string, bound map[string]string, scope []string) []string {
	var paramTypes []string

	for i := 0; i < int(params.NamedChildCount()); i++ {
		child := params.NamedChild(i)
		var typeNode *sitter.Node
		switch child.Type() {
		case "formal_parameter":
			typeNode = child.ChildByFieldName("type")
		case "spread_parameter":
			typeNode = spreadElementType(child) // `T...` has no type field
		}
		typeName := p.extractTypeReference(typeNode, content)
		if _, isVar := bound[typeName]; isVar {
			continue
		}
		if id := p.typeRefID(typeName, filePath, scope); id != "" {
			paramTypes = append(paramTypes, id)
		}
	}

	return paramTypes
}

// extractVisibility extracts visibility from modifiers.
func (p *Parser) extractVisibility(node *sitter.Node, content []byte) ast.Visibility {
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "modifiers" {
			modText := string(content[child.StartByte():child.EndByte()])
			if strings.Contains(modText, "public") {
				return ast.VisibilityPublic
			} else if strings.Contains(modText, "private") {
				return ast.VisibilityPrivate
			} else if strings.Contains(modText, "protected") {
				return ast.VisibilityPrivate // Protected is treated as private for simplicity
			}
		}
	}
	// Default to package-private (treated as private)
	return ast.VisibilityPrivate
}

// extractModifiers extracts modifier keywords (static, final, abstract, etc.).
func (p *Parser) extractModifiers(node *sitter.Node, content []byte) []string {
	var modifiers []string

	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "modifiers" {
			for j := 0; j < int(child.ChildCount()); j++ {
				mod := child.Child(j)
				modText := string(content[mod.StartByte():mod.EndByte()])
				modText = strings.TrimSpace(modText)
				// Filter out access modifiers (already captured in Visibility) and empty strings
				if modText != "" && modText != "public" && modText != "private" && modText != "protected" {
					modifiers = append(modifiers, modText)
				}
			}
		}
	}

	return modifiers
}

// joinAnnotationsAndModifiers renders an annotations/modifiers metadata block
// in the legacy "annotations\nmodifiers" shape, omitting either side when
// empty. Annotations are newline-separated, modifiers space-separated.
func joinAnnotationsAndModifiers(annotations, modifiers []string) string {
	parts := make([]string, 0, 2)
	if len(annotations) > 0 {
		parts = append(parts, strings.Join(annotations, "\n"))
	}
	if len(modifiers) > 0 {
		parts = append(parts, strings.Join(modifiers, " "))
	}
	return strings.Join(parts, "\n")
}

// renderMethodSignature builds a concise signature string for a Java method
// or constructor by slicing source from the method name through the parameter
// list (and `throws` clause when present). Returns "" when the layout is
// unexpected. Annotations and modifiers are intentionally excluded so the
// signature stays focused on shape.
func renderMethodSignature(node *sitter.Node, content []byte) string {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return ""
	}
	end := uint32(0)
	if params := node.ChildByFieldName("parameters"); params != nil {
		end = params.EndByte()
	}
	if throws := node.ChildByFieldName("throws"); throws != nil && throws.EndByte() > end {
		end = throws.EndByte()
	}
	if end <= nameNode.StartByte() {
		return ""
	}

	prefix := ""
	if returnType := node.ChildByFieldName("type"); returnType != nil {
		prefix = strings.TrimSpace(string(content[returnType.StartByte():returnType.EndByte()])) + " "
	}
	body := strings.TrimSpace(string(content[nameNode.StartByte():end]))
	return strings.Join(strings.Fields(prefix+body), " ")
}

// docCommentWithMetadata combines a preceding Javadoc block (if any) with the
// supplied annotations/modifiers metadata string. Either or both sides may be
// empty. Doc body leads, metadata follows after a blank line so semantic
// search benefits from natural-language content while existing assertions on
// annotations and modifiers continue to hold.
func (p *Parser) docCommentWithMetadata(node *sitter.Node, content []byte, metadata string) string {
	doc := ast.PrecedingDocComment(node, content, "block_comment")
	return ast.CombineDocComment(doc, metadata)
}

// extractAnnotations extracts annotation strings.
func (p *Parser) extractAnnotations(node *sitter.Node, content []byte) []string {
	var annotations []string

	// Check all children, not just named children
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		childType := child.Type()
		if childType == "marker_annotation" || childType == "annotation" {
			annText := strings.TrimSpace(string(content[child.StartByte():child.EndByte()]))
			annotations = append(annotations, annText)
		}
		// Also check inside modifiers node
		if childType == "modifiers" {
			for j := 0; j < int(child.ChildCount()); j++ {
				modChild := child.Child(j)
				if modChild.Type() == "marker_annotation" || modChild.Type() == "annotation" {
					annText := strings.TrimSpace(string(content[modChild.StartByte():modChild.EndByte()]))
					annotations = append(annotations, annText)
				}
			}
		}
	}

	return annotations
}

// extractTypeReference extracts a type name from a type node, stripping generics.
func (p *Parser) extractTypeReference(typeNode *sitter.Node, content []byte) string {
	if typeNode == nil {
		return ""
	}

	switch typeNode.Type() {
	case "type_identifier":
		return string(content[typeNode.StartByte():typeNode.EndByte()])

	case "scoped_type_identifier":
		return string(content[typeNode.StartByte():typeNode.EndByte()])

	case "superclass":
		// `extends Foo` — the type is the (only) named child; the `extends`
		// keyword is anonymous. Without this, the raw clause text ("extends Foo")
		// leaks into the entity ID and the edge dangles.
		if typeNode.NamedChildCount() > 0 {
			return p.extractTypeReference(typeNode.NamedChild(0), content)
		}

	case "generic_type":
		// Extract base type, ignoring type parameters
		// Try both "type" and the first named child
		if baseType := typeNode.ChildByFieldName("type"); baseType != nil {
			return p.extractTypeReference(baseType, content)
		}
		// Fallback: get first named child
		if typeNode.NamedChildCount() > 0 {
			return p.extractTypeReference(typeNode.NamedChild(0), content)
		}

	case "array_type":
		// Extract element type
		if elemType := typeNode.ChildByFieldName("element"); elemType != nil {
			return p.extractTypeReference(elemType, content)
		}

	case "void_type":
		return "void"

	default:
		// For primitive types and others, use the raw text
		return string(content[typeNode.StartByte():typeNode.EndByte()])
	}

	return ""
}

// extractInterfaceNames returns the simple names in a type's `implements` clause
// (or an enum/record's interfaces). The `interfaces` field is a `super_interfaces`
// node wrapping a `type_list`; the individual type names are the list's children,
// so a naive walk of the field's direct children yields the whole clause text and
// mis-reads multi-interface declarations.
func (p *Parser) extractInterfaceNames(node *sitter.Node, content []byte) []string {
	interfaces := node.ChildByFieldName("interfaces")
	if interfaces == nil {
		return nil
	}
	var names []string
	collect := func(list *sitter.Node) {
		for i := 0; i < int(list.NamedChildCount()); i++ {
			if name := p.extractTypeReference(list.NamedChild(i), content); name != "" {
				names = append(names, name)
			}
		}
	}
	for i := 0; i < int(interfaces.NamedChildCount()); i++ {
		child := interfaces.NamedChild(i)
		if child.Type() == "type_list" {
			collect(child)
			return names
		}
	}
	// No wrapping type_list — treat the field's own children as the type list.
	collect(interfaces)
	return names
}

// isBuiltinType returns true if the type is a Java built-in type.
func isBuiltinType(name string) bool {
	switch name {
	case "boolean", "byte", "char", "short", "int", "long", "float", "double",
		"void", "Boolean", "Byte", "Character", "Short", "Integer", "Long", "Float", "Double",
		"String", "Object", "Class", "Enum", "Void",
		"Number", "CharSequence", "Comparable", "Cloneable", "Iterable",
		"Throwable", "Exception", "RuntimeException", "Error":
		return true
	}
	return false
}
