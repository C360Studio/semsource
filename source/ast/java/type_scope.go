package java

import (
	"slices"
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
}

// memberTypes reads the types a type declaration's body declares directly.
func memberTypes(node *sitter.Node, content []byte) map[string]memberType {
	body := memberBody(node)
	kind, _ := typeDeclKind(node.Type())
	if body == nil {
		return nil
	}
	types := make(map[string]memberType)
	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(i)
		childKind, ok := typeDeclKind(child.Type())
		if !ok {
			continue
		}
		mt := memberType{kind: childKind, access: fieldAccessOf(child, content)}
		if kind == ast.TypeInterface {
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
	return p.typeNames(superInterfaceNodes(node), content)
}

// superInterfaceNodes returns the types an interface's extends clause lists.
func superInterfaceNodes(node *sitter.Node) []*sitter.Node {
	var types []*sitter.Node
	for i := 0; i < int(node.NamedChildCount()); i++ {
		clause := node.NamedChild(i)
		if clause.Type() != "extends_interfaces" {
			continue
		}
		for j := 0; j < int(clause.NamedChildCount()); j++ {
			list := clause.NamedChild(j)
			for k := 0; k < int(list.NamedChildCount()); k++ {
				types = append(types, list.NamedChild(k))
			}
		}
	}
	return types
}

// typeNames returns each type's name as extractTypeReference reads it,
// skipping one it cannot read.
func (p *Parser) typeNames(types []*sitter.Node, content []byte) []string {
	var names []string
	for _, t := range types {
		if name := p.extractTypeReference(t, content); name != "" {
			names = append(names, name)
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

// memberTypeID is the ID of the member type name denotes from start, "" when the
// lookup is uncertain; found is false when no level declares it.
func (p *Parser) memberTypeID(name string, start classRef) (id string, found bool) {
	owner, mt, found := p.memberTypeOwner(name, start, true)
	if owner.cm == nil {
		return "", found
	}
	return p.memberTypeEntityID(name, owner, mt), true
}

// memberTypeOwner looks name up in start's own member types, then in its
// ancestors' visible ones, nearest level first, and returns the type declaring
// it. found with no owner means uncertain: two declarations at one level or, for
// strict, an unreadable ancestor before a match. A call is not strict: there such
// an ancestor contributes nothing, as in methodCandidates.
func (p *Parser) memberTypeOwner(name string, start classRef, strict bool) (owner classRef, mt memberType, found bool) {
	if mt, ok := start.cm.memberTypes[name]; ok {
		return start, mt, true
	}
	visited := map[string]bool{classKey(start): true}
	level := []classRef{start}
	for depth := 0; depth < ancestorDepthCap; depth++ {
		next, unread := p.nextAncestors(level, visited, name)
		matches := 0
		for _, cr := range next {
			m, ok := cr.cm.memberTypes[name]
			if !ok {
				continue
			}
			switch p.memberTypeVisible(m.access, cr, start) {
			case typesDistinct:
				continue
			case typesUnknown:
				return classRef{}, memberType{}, true
			}
			matches++
			owner, mt = cr, m
		}
		switch {
		case matches == 1:
			return owner, mt, true
		case matches > 1 || unread && strict:
			return classRef{}, memberType{}, true
		case len(next) == 0:
			return classRef{}, memberType{}, false
		}
		level = next
	}
	return classRef{}, memberType{}, true
}

// memberTypeVisible applies Java's access rules to a member type ancestor cr
// declares, as seen from start: typesSame when start inherits it, typesDistinct
// when it does not, typesUnknown when that cannot be shown. A package-private
// one is declared by a class (an interface's members are public), so it can
// reach start only along start's superclass chain, and only while every class
// on the way is in its declared package (inherited), not its directory: a
// module splits one package across source roots (#808). Interfaces beside the
// chain play no part (review round 2 on #835).
func (p *Parser) memberTypeVisible(access fieldAccess, cr, start classRef) typeMatch {
	switch access {
	case accessPrivate:
		return typesDistinct
	case accessPackagePrivate:
	default:
		return typesSame
	}
	chain := p.superclassChain(start)
	k := slices.IndexFunc(chain, func(c classRef) bool { return classKey(c) == classKey(cr) })
	switch {
	case k < 0:
		return typesUnknown
	case p.inherited(access, cr, chain[:k]):
		return typesSame
	}
	return typesDistinct
}

// memberTypeEntityID is the ID owner's member type was emitted with.
func (p *Parser) memberTypeEntityID(name string, owner classRef, mt memberType) string {
	return ast.NewScopedCodeEntity(p.authority, "java", p.project, mt.kind, owner.cm.methodScope, name, owner.rel).ID
}

// isJavaLangType reports a bare name in by's header that means the java.lang
// type on the built-in list: no enclosing type, nor the file, its imports or its
// package, declares it. None of the extendable ones has a member type a subclass
// inherits, so as an ancestor it counts as read (D2 A). A lookup of a builtin
// spelling does not take it (readsAsJavaLang).
func (p *Parser) isJavaLangType(name string, by classRef) bool {
	if !isBuiltinType(name) {
		return false
	}
	types := p.fileMembers(by.rel)
	for scope := outerScope(by.cm.scope()); scope != ""; scope = outerScope(scope) {
		if types[scope] == nil {
			return false
		}
		if _, _, found := p.memberTypeOwner(name, classRef{cm: types[scope], rel: by.rel}, false); found {
			return false
		}
	}
	if types[name] != nil {
		return false
	}
	if _, imported := p.importsFor(by.rel)[name]; imported {
		return false
	}
	_, _, inPackage, doubt := p.resolveJavaTypeIn(name, by.rel, nil)
	return !inPackage && !doubt
}
