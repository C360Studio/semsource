package java

import (
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/source/ast"
)

// Nearest-scope binding of a bare field, parameter or return type
// (nearest-scope-type-binding D1). The name is looked up from the declaring
// type outward, through each enclosing type's own and inherited member types.
// Doubt ends the lookup with no edge: it never falls through to an outer type.

// memberType is one type declared directly in a class or interface body.
type memberType struct {
	kind   ast.CodeEntityType
	access fieldAccess
	// entity reports whether parser.go emits an entity for it. A nested record
	// or annotation, and any type in an interface body, has none: it shadows an
	// outer type of its name but gives no edge (#812).
	entity bool
}

// memberTypes reads the types a type declaration's body declares directly.
func memberTypes(node *sitter.Node, content []byte) map[string]memberType {
	body := node.ChildByFieldName("body")
	inInterface := node.Type() == "interface_declaration"
	if body == nil || !inInterface && node.Type() != "class_declaration" {
		return nil
	}
	types := make(map[string]memberType)
	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(i)
		mt := memberType{access: fieldAccessOf(child, content), entity: !inInterface}
		switch child.Type() {
		case "class_declaration":
			mt.kind = ast.TypeClass
		case "interface_declaration":
			mt.kind = ast.TypeInterface
		case "enum_declaration":
			mt.kind = ast.TypeEnum
		case "record_declaration", "annotation_type_declaration":
			mt.entity = false
		default:
			continue
		}
		if inInterface {
			mt.access = accessPublic
		}
		if name := child.ChildByFieldName("name"); name != nil {
			types[string(content[name.StartByte():name.EndByte()])] = mt
		}
	}
	return types
}

// superInterfaceNames reads an interface's extends clause, a child the grammar
// gives no field name.
func (p *Parser) superInterfaceNames(node *sitter.Node, content []byte) []string {
	var names []string
	for i := 0; i < int(node.NamedChildCount()); i++ {
		clause := node.NamedChild(i)
		if clause.Type() != "extends_interfaces" {
			continue
		}
		for j := 0; j < int(clause.NamedChildCount()); j++ {
			list := clause.NamedChild(j)
			for k := 0; k < int(list.NamedChildCount()); k++ {
				if name := p.extractTypeReference(list.NamedChild(k), content); name != "" {
					names = append(names, name)
				}
			}
		}
	}
	return names
}

// scopedTypeID looks name up as a member type from the type declared at scope
// outward. found is false when every level was read and none declares it; a
// found name with an empty ID must give no edge.
func (p *Parser) scopedTypeID(name string, scope []string) (id string, found bool) {
	for n := len(scope); n > 0; n-- {
		cm := p.selfByScope[strings.Join(scope[:n], ".")]
		if cm == nil {
			return "", true
		}
		if id, found = p.memberTypeID(name, classRef{cm: cm, rel: p.selfRel}); found {
			return id, true
		}
	}
	return "", false
}

// memberTypeID looks name up in start's own member types, then in its
// ancestors' visible ones, nearest level first. Two declarations at one level,
// or an unreadable ancestor before a match, leave the name uncertain.
func (p *Parser) memberTypeID(name string, start classRef) (id string, found bool) {
	if mt, ok := start.cm.memberTypes[name]; ok {
		return p.memberTypeEntityID(name, start, mt), true
	}
	visited := map[string]bool{classKey(start): true}
	level := []classRef{start}
	for depth := 0; depth < ancestorDepthCap; depth++ {
		next, unread := p.nextAncestors(level, visited, true)
		matches := 0
		for _, cr := range next {
			if mt, ok := cr.cm.memberTypes[name]; ok && fieldVisibleToSubclass(mt.access, cr.rel, start.rel) {
				matches++
				id = p.memberTypeEntityID(name, cr, mt)
			}
		}
		switch {
		case matches == 1:
			return id, true
		case matches > 1 || unread:
			return "", true
		case len(next) == 0:
			return "", false
		}
		level = next
	}
	return "", true
}

// memberTypeEntityID is the ID owner's member type was emitted with, or "" when
// it has no entity.
func (p *Parser) memberTypeEntityID(name string, owner classRef, mt memberType) string {
	if !mt.entity {
		return ""
	}
	return ast.NewScopedCodeEntity(p.authority, "java", p.project, mt.kind, owner.cm.methodScope, name, owner.rel).ID
}

// isJavaLangType reports a bare name that means the java.lang type on the
// built-in list: nothing in the referrer's file, imports or package declares
// it. None of the extendable ones has a member type a subclass inherits, so as
// an ancestor it counts as read (D2 A).
func (p *Parser) isJavaLangType(name, fromRelPath string) bool {
	if !isBuiltinType(name) || len(p.fileMembers(fromRelPath)[name]) > 0 {
		return false
	}
	if _, imported := p.importsFor(fromRelPath)[name]; imported {
		return false
	}
	_, _, inPackage := p.resolveJavaTypeIn(name, fromRelPath, nil)
	return !inPackage
}
