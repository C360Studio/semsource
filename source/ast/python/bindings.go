package python

import (
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/source/ast"
)

// Which definition a bare type name denotes when a module reuses the name
// (nearest-scope-type-binding D1, D4). Emulating Python's bindings exactly is a
// non-goal: an annotation binds only a name its module binds once, and a base
// class takes the latest unconditional binding before its class statement.

// nameBinding is one statement binding a name in a module or class body.
type nameBinding struct {
	end   uint32         // where the binding statement ends
	imp   *importBinding // what an import bound the name to
	class bool           // a class statement
	plain bool           // not inside if, try, for, with or another block
}

// bindingCollector gathers one scope's bindings in source order.
type bindingCollector struct {
	p       *Parser
	content []byte
	module  bool
	out     map[string][]nameBinding
}

// collectBindings lists, in source order, every binding the block at root makes
// in its own scope. Function, lambda and class bodies are other scopes. A
// module-level typing TypeVar is left out: trackTypeVar suppresses its uses
// until a class takes the name, and from there the class is what it means.
// shortcut: a star import, a match capture and a function's global assignment
// are not counted, revisit if a real module rebinds a class name with one.
func (p *Parser) collectBindings(root *sitter.Node, content []byte) map[string][]nameBinding {
	c := bindingCollector{p: p, content: content, module: root.Type() == "module", out: make(map[string][]nameBinding)}
	c.walk(root, true)
	return c.out
}

// walk records the bindings at and under n; plain is false inside a compound
// statement's block.
func (c *bindingCollector) walk(n *sitter.Node, plain bool) {
	b := nameBinding{end: n.EndByte(), plain: plain}
	switch n.Type() {
	case "import_statement", "import_from_statement":
		c.imports(n, b)
		return
	case "class_definition", "function_definition":
		b.class = n.Type() == "class_definition"
		c.targets(n.ChildByFieldName("name"), b)
		return
	case "lambda":
		return
	case "type_alias_statement":
		c.targets(firstIdentifier(n), b)
		return
	case "as_pattern_target", "delete_statement":
		c.targets(n, b)
		return
	case "assignment":
		// An annotation without a value (`x: T`) binds nothing.
		typeVar := plain && c.module && c.p.assignsTypeVar(n, c.content)
		if n.ChildByFieldName("right") != nil && !typeVar {
			c.targets(n.ChildByFieldName("left"), b)
		}
	case "augmented_assignment", "for_statement":
		c.targets(n.ChildByFieldName("left"), b)
	case "named_expression":
		c.targets(n.ChildByFieldName("name"), b)
	}
	switch n.Type() {
	case "module", "block", "expression_statement", "decorated_definition":
	default:
		plain = false
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c.walk(n.NamedChild(i), plain)
	}
}

// imports records each name an import statement binds; `import a.b` binds a.
func (c *bindingCollector) imports(n *sitter.Node, b nameBinding) {
	names := make(map[string]importBinding)
	if n.Type() == "import_statement" {
		addImportStatement(n, c.content, names)
	} else {
		addImportFromStatement(n, c.content, names)
	}
	for name, imp := range names {
		b.imp = &imp
		name, _, _ = strings.Cut(name, ".")
		c.out[name] = append(c.out[name], b)
	}
}

// targets records each name an assignment target binds; an attribute or a
// subscript binds none.
func (c *bindingCollector) targets(n *sitter.Node, b nameBinding) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "identifier":
		name := nodeText(n, c.content)
		c.out[name] = append(c.out[name], b)
	case "attribute", "subscript":
	default:
		for i := 0; i < int(n.NamedChildCount()); i++ {
			c.targets(n.NamedChild(i), b)
		}
	}
}

// annotationID resolves an annotation, or returns "" for a bare name the module
// binds more than once or the enclosing class body binds: which definition it
// means is uncertain, so it gives no edge.
func (p *Parser) annotationID(typeStr, filePath string) string {
	name := strings.TrimSpace(typeStr)
	if !isBuiltinType(name) && (len(p.bindings[name]) > 1 || len(p.classBindings[name]) > 0) {
		return ""
	}
	return p.typeNameToEntityID(typeStr, filePath)
}

// baseID resolves a base class written in the class statement starting at
// start. A name bound more than once takes its latest binding before it.
func (p *Parser) baseID(baseName, filePath string, start uint32) string {
	name := strings.TrimSpace(baseName)
	if isBuiltinType(name) || len(p.bindings[name]) < 2 {
		return p.typeNameToEntityID(baseName, filePath)
	}
	var latest nameBinding
	for _, b := range p.bindings[name] {
		if b.end <= start {
			latest = b
		}
	}
	switch {
	case !latest.plain:
		return ""
	case latest.imp != nil:
		return p.importedTypeID(name, filePath, latest.imp.module, latest.imp.origin, latest.imp.level)
	case latest.class:
		return ast.NewCodeEntity(p.authority, "python", p.project, ast.TypeClass, name, filePath).ID
	}
	return ""
}
