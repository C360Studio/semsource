package java

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
)

// Java overload identity (fix-ast-id-collisions, design decisions 2 and 3).
//
// A name plus a scope is not an identity in Java: `visit(Text)` and
// `visit(Count)`, or the constructor `Foo(int)` and the method `void Foo(int)`,
// would otherwise share one entity ID and the graph would merge them. Every
// method and constructor therefore carries `-<6 hex>`, the first three bytes of
// SHA-256 over its erased signature. The discriminator goes on EVERY callable,
// never only on colliding ones, so adding an overload never re-identifies its
// siblings; parameter names are not part of the input, so renaming one keeps
// the ID.

// callableSig is one method or constructor's overload identity.
type callableSig struct {
	// key is the hash input: kind plus erased parameter types. Two declarations
	// with an equal key in one hierarchy are an override, not an overload.
	key   string
	types []string // the erased parameter types as written, in key's order
	// shapes keeps, per parameter, what erasure drops and an override check
	// needs (#824): which type variable it is and its type arguments.
	shapes []paramShape
	// generic marks a method with its own type parameters: an override check
	// on a substituted signature proves nothing about it.
	generic bool
	suffix  string // "-" + 6 hex chars of SHA-256(key)
	params  int    // declared parameter count, excluding a receiver parameter
	varargs bool   // last parameter is `T...`
	// access decides whether a subtype inherits the method: an interface's
	// static method counts as private.
	access fieldAccess
	// ifaceStatic marks an interface's non-private static method: never
	// inherited (access says private), yet callable on its declaring
	// interface from another type (java-cross-repository-calls, review round 1).
	ifaceStatic bool
	// implicit marks a member Java gives a record or enum with no declaration,
	// so no entity: a call that binds it gives no edge.
	implicit bool
}

// accepts reports whether a call with argc arguments can bind this callable by
// arity alone. A varargs callable with k parameters accepts k-1 or more.
func (s callableSig) accepts(argc int) bool {
	if s.varargs {
		return argc >= s.params-1
	}
	return argc == s.params
}

// callableSignature computes a declaration's overload identity. typeVars maps
// the enclosing types' type variables to their first bound; the declaration's
// own type parameters shadow them.
func callableSignature(decl *sitter.Node, content []byte, ctor bool, typeVars map[string]string) callableSig {
	own := typeVarBounds(decl.ChildByFieldName("type_parameters"), content, nil)
	vars := typeVarBounds(decl.ChildByFieldName("type_parameters"), content, typeVars)
	bounds := methodBounds(decl.ChildByFieldName("type_parameters"), content, vars)
	var types []string
	var shapes []paramShape
	sig := callableSig{}
	if params := decl.ChildByFieldName("parameters"); params != nil {
		for i := 0; i < int(params.NamedChildCount()); i++ {
			param := params.NamedChild(i)
			switch param.Type() {
			case "formal_parameter":
				if isReceiverParameter(param, content) {
					continue
				}
				text := sigTypeText(param.ChildByFieldName("type"), content, vars)
				// C-style `int x[]` puts the dimensions on the parameter.
				if dims := param.ChildByFieldName("dimensions"); dims != nil {
					text += strippedText(dims, content)
				}
				types = append(types, text)
				shapes = append(shapes, shapeOf(param.ChildByFieldName("type"), content, own, vars, bounds))
			case "spread_parameter":
				types = append(types, sigTypeText(spreadElementType(param), content, vars)+"[]")
				shapes = append(shapes, shapeOf(spreadElementType(param), content, own, vars, bounds))
				sig.varargs = true
			}
		}
	}
	kind := "method"
	if ctor {
		kind = "ctor"
	}
	sig.params = len(types)
	sig.types = types
	sig.shapes = shapes
	sig.generic = len(own) > 0
	sig.key = kind + "(" + strings.Join(types, ",") + ")"
	sum := sha256.Sum256([]byte(sig.key))
	sig.suffix = "-" + hex.EncodeToString(sum[:3])
	return sig
}

// paramShape is what a parameter type's erasure drops: the enclosing type's
// variable it is (`T`, `T[]`), whether it is a method's own type variable, and
// its type arguments as written (`<String>` of `List<String>`), with whether
// they name any type variable, and whether a qualifying type has arguments
// (`Container<String>.Entry`), which erasure and args both drop.
type paramShape struct {
	classVar  string
	methodVar bool
	bound     boundKind // a method variable's bound, for comparison only
	args      string
	argVars   bool
	qualified bool
}

// boundKind says how a method's own type variable erases for comparison
// (#834, review round 1 on #836): its written bound, read in the method's
// class; java.lang.Object when it has none; nothing proved when the bound is a
// variable or annotated.
type boundKind int

const (
	boundWritten boundKind = iota
	boundImplicit
	boundUnproved
)

// methodBounds classifies the type variables a method's type_parameters node
// declares; vars holds every variable in scope there, its own included.
func methodBounds(node *sitter.Node, content []byte, vars map[string]string) map[string]boundKind {
	out := make(map[string]boundKind)
	if node == nil {
		return out
	}
	implicit := implicitBounds(node, content)
	known := boundScopes(node, content, "", vars)
	for i := 0; i < int(node.NamedChildCount()); i++ {
		tp := node.NamedChild(i)
		if tp.Type() != "type_parameter" {
			continue
		}
		for j := 0; j < int(tp.NamedChildCount()); j++ {
			if c := tp.NamedChild(j); c.Type() == "type_identifier" {
				name := string(content[c.StartByte():c.EndByte()])
				switch _, ok := known[name]; {
				case implicit[name]:
					out[name] = boundImplicit
				case !ok:
					out[name] = boundUnproved
				}
			}
		}
	}
	return out
}

// shapeOf reads a parameter type's shape. own holds the method's own type
// variables, which shadow the enclosing ones; vars holds all in scope.
func shapeOf(n *sitter.Node, content []byte, own, vars map[string]string, bounds map[string]boundKind) paramShape {
	for n != nil && (n.Type() == "array_type" || n.Type() == "annotated_type") {
		if n.Type() == "array_type" {
			n = n.ChildByFieldName("element")
		} else {
			n = n.NamedChild(int(n.NamedChildCount()) - 1)
		}
	}
	var sh paramShape
	switch {
	case n == nil:
	case n.Type() == "type_identifier":
		name := string(content[n.StartByte():n.EndByte()])
		if _, ok := own[name]; ok {
			sh.methodVar = true
			sh.bound = bounds[name]
		} else if _, ok := vars[name]; ok {
			sh.classVar = name
		}
	default:
		sh.args, sh.argVars = typeArgsOf(n, content, vars)
		base := n
		if n.Type() == "generic_type" && n.NamedChildCount() > 0 {
			base = n.NamedChild(0)
		}
		sh.qualified = hasType(base, "type_arguments")
	}
	return sh
}

// hasType reports whether n or a node under it has the given type.
func hasType(n *sitter.Node, typ string) bool {
	if n.Type() == typ {
		return true
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if hasType(n.NamedChild(i), typ) {
			return true
		}
	}
	return false
}

// Tags typeArgsOf puts before a leaf: a type_identifier, or another named leaf.
const (
	argName  = '\x01'
	argOther = '\x02'
)

// typeArgsOf returns a generic type's type arguments as written, annotations,
// comments and spacing dropped, each leaf tagged by its node kind, and whether
// any name in them is one of vars. Empty for a type with none.
func typeArgsOf(n *sitter.Node, content []byte, vars map[string]string) (args string, hasVars bool) {
	if n.Type() != "generic_type" {
		return "", false
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		list := n.NamedChild(i)
		if list.Type() != "type_arguments" {
			continue
		}
		var b strings.Builder
		var walk func(*sitter.Node)
		walk = func(n *sitter.Node) {
			switch n.Type() {
			case "annotation", "marker_annotation", "line_comment", "block_comment":
				return
			case "type_identifier":
				_, v := vars[string(content[n.StartByte():n.EndByte()])]
				hasVars = hasVars || v
			}
			if n.ChildCount() == 0 {
				// Tagged by node kind, so provenArgs never reads a name by its
				// spelling: a type name, another named leaf, or a token.
				switch {
				case n.Type() == "type_identifier":
					b.WriteByte(argName)
				case n.IsNamed():
					b.WriteByte(argOther)
				}
				b.WriteString(strings.TrimSpace(string(content[n.StartByte():n.EndByte()])))
				b.WriteByte(' ')
				return
			}
			for j := 0; j < int(n.ChildCount()); j++ {
				walk(n.Child(j))
			}
		}
		walk(list)
		return b.String(), hasVars
	}
	return "", false
}

// callableID builds a method or constructor entity ID: the scoped instance the
// other entity kinds use, plus the overload discriminator. The definition and
// every call edge build it here, so an edge byte-matches its target.
func (p *Parser) callableID(scope []string, name, relPath, suffix string) string {
	instance := ast.BuildScopedInstanceID(relPath, scope, name, ast.TypeMethod) + suffix
	return p.authority.Build(entityid.SystemSlug(p.project), "java", string(ast.TypeMethod), instance)
}

// isReceiverParameter reports an explicit receiver parameter (`Foo this`),
// which is not part of the signature and takes no argument.
func isReceiverParameter(param *sitter.Node, content []byte) bool {
	name := param.ChildByFieldName("name")
	return name != nil && string(content[name.StartByte():name.EndByte()]) == "this"
}

// spreadElementType returns a varargs parameter's element type: its first named
// child that is not the modifiers or the declarator.
func spreadElementType(param *sitter.Node) *sitter.Node {
	for i := 0; i < int(param.NamedChildCount()); i++ {
		switch child := param.NamedChild(i); child.Type() {
		case "modifiers", "variable_declarator":
		default:
			return child
		}
	}
	return nil
}

// typeVarBounds extends outer with the type variables a type_parameters node
// declares, each mapped to its first bound's erased text (`Object` when
// unbounded). Returns outer itself when node declares nothing.
func typeVarBounds(node *sitter.Node, content []byte, outer map[string]string) map[string]string {
	if node == nil || node.NamedChildCount() == 0 {
		return outer
	}
	vars := make(map[string]string, len(outer)+int(node.NamedChildCount()))
	for k, v := range outer {
		vars[k] = v
	}
	for i := 0; i < int(node.NamedChildCount()); i++ {
		tp := node.NamedChild(i)
		if tp.Type() != "type_parameter" {
			continue
		}
		name, bound := "", "Object"
		for j := 0; j < int(tp.NamedChildCount()); j++ {
			child := tp.NamedChild(j)
			switch child.Type() {
			case "type_identifier":
				name = string(content[child.StartByte():child.EndByte()])
			case "type_bound":
				if child.NamedChildCount() > 0 {
					// Resolved against the variables declared so far, so
					// `<T, U extends T>` erases U to T's bound.
					bound = sigTypeText(child.NamedChild(0), content, vars)
				}
			}
		}
		if name != "" {
			vars[name] = bound
		}
	}
	return vars
}

// sigTypeText renders a declared type for the overload hash: type arguments and
// annotations removed, qualifiers as written, array dimensions kept, and a bare
// type variable replaced by its first bound.
func sigTypeText(n *sitter.Node, content []byte, typeVars map[string]string) string {
	if n == nil {
		return ""
	}
	switch n.Type() {
	case "type_identifier":
		name := string(content[n.StartByte():n.EndByte()])
		if bound, ok := typeVars[name]; ok {
			return bound
		}
		return name
	case "array_type":
		return sigTypeText(n.ChildByFieldName("element"), content, typeVars) +
			strippedText(n.ChildByFieldName("dimensions"), content)
	case "generic_type":
		// The base type is the first named child; the type arguments are erased.
		if n.NamedChildCount() > 0 {
			return sigTypeText(n.NamedChild(0), content, typeVars)
		}
	case "annotated_type":
		// The annotations precede the type, which is the last named child.
		if c := n.NamedChildCount(); c > 0 {
			return sigTypeText(n.NamedChild(int(c)-1), content, typeVars)
		}
	}
	return strippedText(n, content)
}

// strippedText concatenates a node's leaf tokens, dropping type arguments,
// annotations and comments, so whitespace and generics never reach the hash.
func strippedText(n *sitter.Node, content []byte) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*sitter.Node)
	walk = func(n *sitter.Node) {
		switch n.Type() {
		case "type_arguments", "annotation", "marker_annotation", "line_comment", "block_comment":
			return
		}
		if n.ChildCount() == 0 {
			b.WriteString(strings.TrimSpace(string(content[n.StartByte():n.EndByte()])))
			return
		}
		for i := 0; i < int(n.ChildCount()); i++ {
			walk(n.Child(i))
		}
	}
	walk(n)
	return b.String()
}

// argCount counts a call site's arguments: the named children of its
// argument_list, comments excluded. Returns -1 when there is no list.
func argCount(call *sitter.Node) int {
	args := call.ChildByFieldName("arguments")
	if args == nil {
		return -1
	}
	n := 0
	for i := 0; i < int(args.NamedChildCount()); i++ {
		switch args.NamedChild(i).Type() {
		case "line_comment", "block_comment":
		default:
			n++
		}
	}
	return n
}
