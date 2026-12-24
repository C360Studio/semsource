// Package svelte provides Svelte 5 AST parsing and code entity extraction using tree-sitter.
// It supports full runes awareness ($state, $props, $derived, $effect) and template component tracking.
package svelte

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/ts"
	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/svelte"
	"github.com/smacker/go-tree-sitter/typescript/typescript"
)

func init() {
	ast.DefaultRegistry.Register("svelte", []string{".svelte"},
		func(authority entityid.Authority, project, repoRoot string) ast.FileParser {
			return NewParser(authority, project, repoRoot)
		})
}

// Parser extracts code entities from Svelte source files using tree-sitter
type Parser struct {
	authority entityid.Authority
	project   string
	repoRoot  string

	// callResolver drives call-graph extraction (design D3) over a component's
	// script block. A script block parses as its own tree-sitter tree, rooted
	// exactly like a standalone .ts file's, so the ts package's resolution pass
	// (ts/calls.go) applies unchanged — this Parser just refreshes it against
	// the script's root before each script's entities are walked. It is a
	// single instance reused across every file this Parser parses (matching
	// ts.Parser's own reuse across a directory walk), not a fresh one per file.
	callResolver *ts.Parser
}

// NewParser creates a new Svelte parser
func NewParser(authority entityid.Authority, project, repoRoot string) *Parser {
	return &Parser{
		authority:    authority,
		project:      project,
		repoRoot:     repoRoot,
		callResolver: ts.NewParser(authority, project, repoRoot),
	}
}

// ParseFile parses a single Svelte file and extracts code entities
func (p *Parser) ParseFile(ctx context.Context, filePath string) (*ast.ParseResult, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	hash := ast.ComputeHash(content)

	relPath, err := filepath.Rel(p.repoRoot, filePath)
	if err != nil {
		relPath = filePath
	}

	// Parse with tree-sitter Svelte grammar
	parser := sitter.NewParser()
	parser.SetLanguage(svelte.GetLanguage())

	tree, err := parser.ParseCtx(ctx, nil, content)
	if err != nil {
		return nil, fmt.Errorf("parse svelte: %w", err)
	}
	defer tree.Close()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	parseResult := &ast.ParseResult{
		Path:     relPath,
		Hash:     hash,
		Imports:  make([]string, 0),
		Entities: make([]*ast.CodeEntity, 0),
	}

	// Parse the Svelte tree to extract entities
	rootNode := tree.RootNode()
	p.populateEntities(ctx, parseResult, rootNode, content, filePath, relPath, hash)

	return parseResult, nil
}

// populateEntities builds all code entities from the parsed Svelte tree and populates parseResult.
func (p *Parser) populateEntities(ctx context.Context, parseResult *ast.ParseResult, rootNode *sitter.Node, content []byte, filePath, relPath, hash string) {
	// Extract script content and detect language FIRST (needed for all entities)
	scriptContent, scriptLang := p.extractScriptContent(rootNode, content)
	if scriptLang == "" {
		scriptLang = "typescript" // default for Svelte 5 projects
	}

	// Create file entity with svelte as the domain; the script language is stored in Language field
	fileEntity := ast.NewCodeEntity(p.authority, "svelte", p.project, ast.TypeFile, filepath.Base(filePath), relPath)
	fileEntity.Hash = hash
	fileEntity.Language = scriptLang
	fileEntity.Framework = "svelte"
	fileEntity.StartLine = 1
	fileEntity.EndLine = countLines(content)

	parseResult.FileEntity = fileEntity
	parseResult.Entities = append(parseResult.Entities, fileEntity)

	// Extract component entity from the file
	componentName := extractComponentName(filePath)
	componentEntity := p.createComponentEntity(componentName, relPath, scriptLang)
	componentEntity.ContainedBy = fileEntity.ID
	componentEntity.StartLine = 1
	componentEntity.EndLine = countLines(content)

	// Parse script content if present
	if scriptContent != nil {
		// Parse script block with TypeScript parser
		scriptEntities, imports, topLiterals := p.parseScriptBlock(ctx, scriptContent, scriptLang, relPath, componentEntity.ID)
		componentEntity.SetLiterals(topLiterals)

		// Extract runes from script
		runeInfo := extractRunes(scriptContent)
		componentEntity.DocComment = runeInfo.ToDocComment()

		// Add imports to file entity
		fileEntity.Imports = imports
		parseResult.Imports = imports

		// Add script entities with svelte framework marker
		for _, entity := range scriptEntities {
			entity.Framework = "svelte"
			parseResult.Entities = append(parseResult.Entities, entity)
			componentEntity.Contains = append(componentEntity.Contains, entity.ID)
		}
	}

	// Extract template component usage. A tag links only to the component a
	// top-level script (instance or module, in either order) default-imports
	// from an in-tree .svelte file; a file without a script links nothing.
	// shortcut: a package component, a dotted tag (`<UI.Button>`), a dynamic
	// component (`<svelte:component this={x}>`, `{@const C = ...}`) and
	// `import { default as X }` stay unlinked; upgrade when a corpus needs them.
	if imports := p.componentImports(ctx, rootNode, content); len(imports) > 0 {
		for _, tag := range p.extractTemplateUsage(rootNode, content) {
			if spec, ok := imports[tag]; ok {
				if target, ok := p.callResolver.ResolveComponentImport(spec, relPath); ok {
					componentEntity.References = append(componentEntity.References, p.componentEntityID(target))
				}
			}
		}
	}

	parseResult.Entities = append(parseResult.Entities, componentEntity)
	fileEntity.Contains = append(fileEntity.Contains, componentEntity.ID)
}

// ParseDirectory parses all Svelte files in a directory
func (p *Parser) ParseDirectory(ctx context.Context, dirPath string) ([]*ast.ParseResult, error) {
	var results []*ast.ParseResult

	skipped, err := inroot.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if info.IsDir() {
			base := filepath.Base(path)
			// Skip common non-source directories
			if base == "node_modules" || base == "dist" || base == ".svelte-kit" ||
				base == "build" || base == "coverage" || base == ".turbo" ||
				base == ".next" || strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			if path != dirPath && (gitboundary.IsBoundary(path) || buildoutput.IsCargoTarget(path)) {
				return filepath.SkipDir
			}
			return nil
		}

		if !strings.HasSuffix(path, ".svelte") {
			return nil
		}

		result, err := p.ParseFile(ctx, path)
		if err != nil {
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

// createComponentEntity creates a component entity for a Svelte file
func (p *Parser) createComponentEntity(name, path, lang string) *ast.CodeEntity {
	entity := ast.NewCodeEntity(p.authority, "svelte", p.project, ast.TypeComponent, name, path)
	entity.Language = lang                   // typescript or javascript (script block language)
	entity.Framework = "svelte"              // Svelte is the framework
	entity.Visibility = ast.VisibilityPublic // Svelte components are typically public
	return entity
}

// extractScriptContent extracts the <script> tag content from a Svelte file
func (p *Parser) extractScriptContent(root *sitter.Node, source []byte) ([]byte, string) {
	cursor := sitter.NewTreeCursor(root)
	defer cursor.Close()

	return p.findScriptContent(cursor, source)
}

// findScriptContent recursively searches for script_element nodes
func (p *Parser) findScriptContent(cursor *sitter.TreeCursor, source []byte) ([]byte, string) {
	node := cursor.CurrentNode()

	if node.Type() == "script_element" {
		// Find the raw_text child which contains the script content
		for i := 0; i < int(node.ChildCount()); i++ {
			child := node.Child(i)
			if child.Type() == "raw_text" {
				content := child.Content(source)
				// Determine language from start_tag attributes
				lang := p.extractScriptLang(node, source)
				return []byte(content), lang
			}
		}
	}

	if cursor.GoToFirstChild() {
		for {
			content, lang := p.findScriptContent(cursor, source)
			if content != nil {
				return content, lang
			}
			if !cursor.GoToNextSibling() {
				break
			}
		}
		cursor.GoToParent()
	}

	return nil, ""
}

// extractScriptLang extracts the lang attribute from a script tag
func (p *Parser) extractScriptLang(scriptNode *sitter.Node, source []byte) string {
	for i := 0; i < int(scriptNode.ChildCount()); i++ {
		child := scriptNode.Child(i)
		if child.Type() == "start_tag" {
			// Look for lang attribute
			for j := 0; j < int(child.ChildCount()); j++ {
				attr := child.Child(j)
				if attr.Type() == "attribute" {
					attrText := attr.Content(source)
					if strings.Contains(attrText, "lang=") {
						if strings.Contains(attrText, "ts") || strings.Contains(attrText, "typescript") {
							return "typescript"
						}
					}
				}
			}
		}
	}
	return "javascript"
}

// parseScriptBlock parses the script content as TypeScript/JavaScript
// The third result is the literals of the script's top-level statements that
// no script entity holds; the component entity holds them (ts-literal-search D3).
func (p *Parser) parseScriptBlock(ctx context.Context, scriptContent []byte, lang, filePath, parentID string) ([]*ast.CodeEntity, []string, []string) {
	var entities []*ast.CodeEntity
	var imports []string

	// Parse with TypeScript grammar
	parser := sitter.NewParser()
	parser.SetLanguage(typescript.GetLanguage())

	tree, err := parser.ParseCtx(ctx, nil, scriptContent)
	if err != nil {
		return entities, imports, nil
	}
	defer tree.Close()

	// Check context after parsing
	select {
	case <-ctx.Done():
		return entities, imports, nil
	default:
	}

	rootNode := tree.RootNode()

	// Refresh call-resolution state (design D3) against the script's own root
	// before entities are walked, exactly like ts.Parser.ParseFile does for a
	// whole .ts file — see calls.go's field comment on ts.Parser.
	p.callResolver.PrepareCallResolution(rootNode, scriptContent)

	// Extract imports
	imports = p.extractImports(rootNode, scriptContent)

	// Extract functions, classes, etc.
	entities = p.extractScriptEntities(rootNode, scriptContent, filePath, lang, parentID)

	return entities, imports, ts.TopLevelLiterals(rootNode, scriptContent, mintsEntities)
}

// mintsEntities reports whether walkScriptNode mints entities for a top-level
// statement, whose literals those entities then hold instead of the component.
func mintsEntities(n *sitter.Node) bool {
	switch n.Type() {
	case "function_declaration", "interface_declaration", "type_alias_declaration", "lexical_declaration", "variable_declaration":
		return true
	}
	return false
}

// extractImports extracts import statements from TypeScript/JavaScript
func (p *Parser) extractImports(node *sitter.Node, source []byte) []string {
	var imports []string
	seen := make(map[string]bool)

	cursor := sitter.NewTreeCursor(node)
	defer cursor.Close()

	p.walkImports(cursor, source, &imports, seen)

	return imports
}

// walkImports walks the tree to find import statements
func (p *Parser) walkImports(cursor *sitter.TreeCursor, source []byte, imports *[]string, seen map[string]bool) {
	node := cursor.CurrentNode()

	if node.Type() == "import_statement" {
		sourceNode := node.ChildByFieldName("source")
		if sourceNode != nil {
			importPath := strings.Trim(nodeText(sourceNode, source), `'"`)
			if !seen[importPath] {
				seen[importPath] = true
				*imports = append(*imports, importPath)
			}
		}
	}

	if cursor.GoToFirstChild() {
		for {
			p.walkImports(cursor, source, imports, seen)
			if !cursor.GoToNextSibling() {
				break
			}
		}
		cursor.GoToParent()
	}
}

// extractScriptEntities extracts entities from script content
func (p *Parser) extractScriptEntities(node *sitter.Node, source []byte, filePath, lang, parentID string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	cursor := sitter.NewTreeCursor(node)
	defer cursor.Close()

	entities = append(entities, p.walkScriptNode(cursor, source, filePath, lang, parentID)...)

	return entities
}

// walkScriptNode recursively walks the AST and extracts entities
func (p *Parser) walkScriptNode(cursor *sitter.TreeCursor, source []byte, filePath, lang, parentID string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	node := cursor.CurrentNode()
	nodeType := node.Type()
	if p.callResolver.IsNamespaceLocal(node) {
		return nil // a merged namespace body's private (ts.nsFrame)
	}

	switch nodeType {
	case "function_declaration":
		entity := p.extractFunction(node, source, filePath, lang, parentID)
		if entity != nil {
			entities = append(entities, entity)
		}

	case "interface_declaration":
		entity := p.extractInterface(node, source, filePath, lang, parentID)
		if entity != nil {
			entities = append(entities, entity)
		}

	case "type_alias_declaration":
		entity := p.extractTypeAlias(node, source, filePath, lang, parentID)
		if entity != nil {
			entities = append(entities, entity)
		}

	case "lexical_declaration", "variable_declaration":
		varEntities := p.extractVariableDeclaration(node, source, filePath, lang, parentID)
		entities = append(entities, varEntities...)
	}

	// Declarations local to a function, method, static block or module-level
	// block are not emitted (#331, #329), and namespace members are scoped by
	// their namespace chain — the same rules as the TS parser's.
	if ts.IsLocalScope(node) {
		return entities
	}
	// The namespace stack lives on the shared call resolver, so a bare call
	// inside a namespace resolves to the namespace's own member, and entity
	// IDs read their scope from it; empty at the script's top level.
	defer p.callResolver.EnterNamespace(node, source)()

	if cursor.GoToFirstChild() {
		for {
			entities = append(entities, p.walkScriptNode(cursor, source, filePath, lang, parentID)...)
			if !cursor.GoToNextSibling() {
				break
			}
		}
		cursor.GoToParent()
	}

	return entities
}

// extractFunction extracts a function entity
func (p *Parser) extractFunction(node *sitter.Node, source []byte, filePath, lang, parentID string) *ast.CodeEntity {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nodeText(nameNode, source)
	lineNum := int(node.StartPoint().Row) + 1
	endLine := int(node.EndPoint().Row) + 1

	entity := ast.NewScopedCodeEntity(p.authority, "svelte", p.project, ast.TypeFunction, p.callResolver.NamespaceScope(), name, filePath)
	entity.Language = lang
	entity.ContainedBy = parentID
	entity.StartLine = lineNum
	entity.EndLine = endLine
	entity.Visibility = ast.VisibilityPrivate // Functions in script are component-private

	var metadata string
	if p.hasModifier(node, "async") {
		metadata = "Async function"
	}
	entity.DocComment = ast.CombineDocComment(ast.PrecedingJSDoc(node, source), metadata)
	entity.Signature = ast.RenderTSFunctionSignature(node, source)
	entity.SetLiterals(ts.Literals(source, node))

	// Resolved call edges from the body (design D3), via the shared ts pass.
	// lang is fixed to "svelte" (not the script's ts/js lang) because that is
	// the domain this entity's own ID was just built with above — the edge
	// must byte-match it, not the script-language convention a plain .ts file
	// would use.
	if bodyNode := node.ChildByFieldName("body"); bodyNode != nil {
		entity.Calls = p.callResolver.ExtractCalls(node.ChildByFieldName("parameters"), bodyNode, source, filePath, "svelte", nil, nil)
	}

	return entity
}

// extractInterface extracts an interface entity
func (p *Parser) extractInterface(node *sitter.Node, source []byte, filePath, lang, parentID string) *ast.CodeEntity {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nodeText(nameNode, source)
	lineNum := int(node.StartPoint().Row) + 1
	endLine := int(node.EndPoint().Row) + 1

	entity := ast.NewScopedCodeEntity(p.authority, "svelte", p.project, ast.TypeInterface, p.callResolver.NamespaceScope(), name, filePath)
	entity.Language = lang
	entity.ContainedBy = parentID
	entity.StartLine = lineNum
	entity.EndLine = endLine
	entity.Visibility = ast.VisibilityPrivate
	entity.DocComment = ast.PrecedingJSDoc(node, source)
	entity.SetLiterals(ts.Literals(source, node))

	return entity
}

// extractTypeAlias extracts a type alias entity
func (p *Parser) extractTypeAlias(node *sitter.Node, source []byte, filePath, lang, parentID string) *ast.CodeEntity {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nodeText(nameNode, source)
	lineNum := int(node.StartPoint().Row) + 1
	endLine := int(node.EndPoint().Row) + 1

	entity := ast.NewScopedCodeEntity(p.authority, "svelte", p.project, ast.TypeType, p.callResolver.NamespaceScope(), name, filePath)
	entity.Language = lang
	entity.ContainedBy = parentID
	entity.StartLine = lineNum
	entity.EndLine = endLine
	entity.Visibility = ast.VisibilityPrivate
	entity.DocComment = ast.PrecedingJSDoc(node, source)
	entity.SetLiterals(ts.Literals(source, node))

	return entity
}

// extractVariableDeclaration extracts const/let/var declarations
func (p *Parser) extractVariableDeclaration(node *sitter.Node, source []byte, filePath, lang, parentID string) []*ast.CodeEntity {
	var entities []*ast.CodeEntity

	kind := "const"
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		switch child.Type() {
		case "const":
			kind = "const"
		case "let":
			kind = "let"
		case "var":
			kind = "var"
		}
	}

	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "variable_declarator" {
			entities = append(entities,
				p.extractVariableDeclarator(child, source, filePath, lang, parentID, kind, node)...)
		}
	}

	return entities
}

// extractVariableDeclarator extracts the entities a single variable declarator
// declares. The declarationNode is the enclosing lexical_declaration /
// variable_declaration because JSDoc comments precede that wrapper rather than
// the inner declarator.
//
// A destructuring pattern binds several names, so this returns a slice. That
// case carries extra weight in Svelte: `let { a, b } = $props()` is the
// canonical runes idiom for declaring component props, so treating the pattern
// as one name left virtually every component's props unsearchable.
func (p *Parser) extractVariableDeclarator(node *sitter.Node, source []byte, filePath, lang, parentID, kind string, declarationNode *sitter.Node) []*ast.CodeEntity {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	if ast.IsDestructuringPattern(nameNode) {
		return p.destructuredEntities(nameNode, source, filePath, lang, parentID, kind, declarationNode)
	}

	entity := p.simpleDeclaratorEntity(node, nameNode, source, filePath, lang, parentID, kind, declarationNode)
	if entity == nil {
		return nil
	}
	return []*ast.CodeEntity{entity}
}

// destructuredEntities emits one entity per name bound by a destructuring
// pattern, each carrying the declaration's kind and doc comment. Line numbers
// come from the binding itself so a multi-line props pattern points at the
// individual prop rather than the whole statement.
func (p *Parser) destructuredEntities(patternNode *sitter.Node, source []byte, filePath, lang, parentID, kind string, declarationNode *sitter.Node) []*ast.CodeEntity {
	entityType := ast.TypeVar
	if kind == "const" {
		entityType = ast.TypeConst
	}
	docComment := ast.CombineDocComment(ast.PrecedingJSDoc(declarationNode, source), "")

	var bindings []*sitter.Node
	ast.CollectPatternBindings(patternNode, &bindings)

	entities := make([]*ast.CodeEntity, 0, len(bindings))
	for _, binding := range bindings {
		name := nodeText(binding, source)
		if name == "" {
			continue
		}
		entity := ast.NewScopedCodeEntity(p.authority, "svelte", p.project, entityType, p.callResolver.NamespaceScope(), name, filePath)
		entity.Language = lang
		entity.ContainedBy = parentID
		entity.StartLine = int(binding.StartPoint().Row) + 1
		entity.EndLine = int(binding.EndPoint().Row) + 1
		entity.Visibility = ast.VisibilityPrivate
		entity.DocComment = docComment
		entity.SetLiterals(ts.DestructuredLiterals(binding, patternNode, patternNode.Parent(), source))
		entities = append(entities, entity)
	}
	return entities
}

// simpleDeclaratorEntity builds the entity for a declarator that binds a single
// plain identifier.
func (p *Parser) simpleDeclaratorEntity(node, nameNode *sitter.Node, source []byte, filePath, lang, parentID, kind string, declarationNode *sitter.Node) *ast.CodeEntity {
	name := nodeText(nameNode, source)
	valueNode := node.ChildByFieldName("value")

	isArrowFunc := valueNode != nil && valueNode.Type() == "arrow_function"

	lineNum := int(node.StartPoint().Row) + 1
	endLine := int(node.EndPoint().Row) + 1

	var entity *ast.CodeEntity
	var metadata string
	switch {
	case isArrowFunc:
		entity = ast.NewScopedCodeEntity(p.authority, "svelte", p.project, ast.TypeFunction, p.callResolver.NamespaceScope(), name, filePath)
		metadata = "Arrow function"
		entity.Signature = ast.RenderTSArrowSignature(name, valueNode, source)
		// Resolved call edges from the arrow body (design D3), via the shared ts
		// pass; domain fixed to "svelte" for the same reason as extractFunction.
		if bodyNode := valueNode.ChildByFieldName("body"); bodyNode != nil {
			entity.Calls = p.callResolver.ExtractCalls(ts.ArrowParamsNode(valueNode), bodyNode, source, filePath, "svelte", nil, nil)
		}
	case kind == "const":
		entity = ast.NewScopedCodeEntity(p.authority, "svelte", p.project, ast.TypeConst, p.callResolver.NamespaceScope(), name, filePath)
	default:
		entity = ast.NewScopedCodeEntity(p.authority, "svelte", p.project, ast.TypeVar, p.callResolver.NamespaceScope(), name, filePath)
	}

	entity.Language = lang
	entity.ContainedBy = parentID
	entity.StartLine = lineNum
	entity.EndLine = endLine
	entity.Visibility = ast.VisibilityPrivate
	entity.DocComment = ast.CombineDocComment(ast.PrecedingJSDoc(declarationNode, source), metadata)
	entity.SetLiterals(ts.Literals(source, node))

	return entity
}

// extractTemplateUsage extracts component usage from the template section
func (p *Parser) extractTemplateUsage(root *sitter.Node, source []byte) []string {
	var components []string
	seen := make(map[string]bool)

	cursor := sitter.NewTreeCursor(root)
	defer cursor.Close()

	p.walkTemplateForComponents(cursor, source, &components, seen)

	return components
}

// walkTemplateForComponents finds component usage in template
func (p *Parser) walkTemplateForComponents(cursor *sitter.TreeCursor, source []byte, components *[]string, seen map[string]bool) {
	node := cursor.CurrentNode()

	// Look for element nodes that start with uppercase (component convention)
	if node.Type() == "element" || node.Type() == "self_closing_element" {
		// Find the tag name
		for i := 0; i < int(node.ChildCount()); i++ {
			child := node.Child(i)
			if child.Type() == "start_tag" || child.Type() == "self_closing_tag" {
				tagName := p.extractTagName(child, source)
				if tagName != "" && isComponentName(tagName) && !seen[tagName] {
					seen[tagName] = true
					*components = append(*components, tagName)
				}
			}
		}
	}

	if cursor.GoToFirstChild() {
		for {
			p.walkTemplateForComponents(cursor, source, components, seen)
			if !cursor.GoToNextSibling() {
				break
			}
		}
		cursor.GoToParent()
	}
}

// extractTagName extracts the tag name from a start_tag or self_closing_tag
func (p *Parser) extractTagName(tagNode *sitter.Node, source []byte) string {
	for i := 0; i < int(tagNode.ChildCount()); i++ {
		child := tagNode.Child(i)
		if child.Type() == "tag_name" {
			return child.Content(source)
		}
	}
	return ""
}

// componentImports merges the default imports of every top-level script
// block, since markup sees both the instance and the module script's bindings.
// Script entities still come from the first script only (extractScriptContent).
func (p *Parser) componentImports(ctx context.Context, root *sitter.Node, source []byte) map[string]string {
	imports := make(map[string]string)
	for i := 0; i < int(root.NamedChildCount()); i++ {
		script := root.NamedChild(i)
		if script.Type() != "script_element" {
			continue
		}
		raw := findNamedChild(script, "raw_text")
		if raw == nil {
			continue
		}
		code := []byte(raw.Content(source))
		parser := sitter.NewParser()
		parser.SetLanguage(typescript.GetLanguage())
		tree, err := parser.ParseCtx(ctx, nil, code)
		if err != nil {
			return nil // cancelled: link nothing rather than half the uses
		}
		for name, spec := range ts.DefaultImports(tree.RootNode(), code) {
			imports[name] = spec
		}
		tree.Close()
	}
	return imports
}

// findNamedChild returns n's first named child of type typ, or nil.
func findNamedChild(n *sitter.Node, typ string) *sitter.Node {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if c := n.NamedChild(i); c.Type() == typ {
			return c
		}
	}
	return nil
}

// componentEntityID is the ID createComponentEntity gives the component
// declared by the .svelte file at relPath.
func (p *Parser) componentEntityID(relPath string) string {
	return p.createComponentEntity(extractComponentName(relPath), relPath, "").ID
}

// hasModifier checks if a node has a specific modifier
func (p *Parser) hasModifier(node *sitter.Node, modifier string) bool {
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == modifier {
			return true
		}
	}
	return false
}

// isComponentName returns true if the name follows component naming (PascalCase)
func isComponentName(name string) bool {
	if len(name) == 0 {
		return false
	}
	// Components start with uppercase letter
	first := name[0]
	return first >= 'A' && first <= 'Z'
}

// extractComponentName extracts a component name from the file path
func extractComponentName(filePath string) string {
	base := filepath.Base(filePath)
	return strings.TrimSuffix(base, ".svelte")
}

// nodeText returns the text content of a node
func nodeText(node *sitter.Node, source []byte) string {
	return node.Content(source)
}

// countLines counts the total number of lines in content
func countLines(content []byte) int {
	count := 1
	for _, b := range content {
		if b == '\n' {
			count++
		}
	}
	return count
}
