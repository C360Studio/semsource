package rust

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
)

// typeRef is a type argument as written.
type typeRef struct {
	path  []string // nil when it is not a plain path
	args  []typeRef
	label string // its normalized text
	lit   bool   // a primitive type or a literal const argument
}

// typeArgs reads the type arguments written on a path, or nil when it has
// none. params are the type parameters in scope. Lifetimes never pick an impl.
func typeArgs(n *sitter.Node, params []string, src []byte) []typeRef {
	if n == nil {
		return nil
	}
	switch n.Type() {
	case "scoped_identifier", "scoped_type_identifier":
		return typeArgs(n.ChildByFieldName("path"), params, src)
	case "generic_type", "generic_type_with_turbofish":
	default:
		return nil
	}
	var out []typeRef
	eachNamed(n.ChildByFieldName("type_arguments"), func(a *sitter.Node) {
		if a.Type() == "lifetime" || isComment(a) {
			return
		}
		out = append(out, typeRef{
			path:  pathOf(a, src),
			args:  typeArgs(a, params, src),
			label: typeLabel(a, params, src),
			lit:   a.Type() == "primitive_type" || strings.HasSuffix(a.Type(), "_literal"),
		})
	})
	return out
}

type typKind int

const (
	typDefault typKind = iota // left out where a type is written: the parameter's default
	typInfer                  // `_`
	typParam                  // a parameter of the impl block: any type fits
	typRigid                  // a parameter in scope at the call: fits only typParam
	typKnown                  // key and args name it
)

// typ is a type argument once its names are resolved. Two of them are the same
// type only when that is certain.
type typ struct {
	kind typKind
	key  string
	args []typ
}

// stdTypes need no import, so the name alone says which type it is.
var stdTypes = []string{"String", "Vec", "Option", "Box"}

// bindParams gives each parameter name the same kind.
func bindParams(params []string, kind typKind) map[string]typ {
	out := make(map[string]typ, len(params))
	for _, p := range params {
		out[p] = typ{kind: kind, key: p}
	}
	return out
}

// typeArgs resolves the arguments refs written in module m. The result is never
// nil: nil stands for arguments a call leaves the compiler to infer.
func (r *resolver) typeArgs(refs []typeRef, m *mod, bound map[string]typ, first lookup) []typ {
	out := make([]typ, 0, len(refs))
	for _, ref := range refs {
		out = append(out, r.typeArg(ref, m, bound, first))
	}
	return out
}

func (r *resolver) typeArg(ref typeRef, m *mod, bound map[string]typ, first lookup) typ {
	switch {
	case ref.label == "_" && (ref.path == nil || ref.path[0] == "_"):
		return typ{kind: typInfer}
	case ref.lit:
		return typ{kind: typKnown, key: ref.label}
	case ref.path == nil:
		return typ{kind: typKnown, key: fmt.Sprintf("%p %s", m, ref.label)}
	}
	if len(ref.path) == 1 {
		name := ref.path[0]
		if t, ok := bound[name]; ok {
			return t
		}
		if f := first(name, nsType); len(f.defs) == 0 && !f.hard && slices.Contains(stdTypes, name) {
			return typ{kind: typKnown, key: name, args: r.typeArgs(ref.args, m, bound, first)}
		}
	}
	args := r.typeArgs(ref.args, m, bound, first)
	f := r.unalias(r.walk(m, ref.path, nil, nsType, first), args)
	if !f.unknown && len(f.defs) == 1 && f.defs[0].item != nil {
		return typ{kind: typKnown, key: f.defs[0].item.id, args: f.defs[0].args}
	}
	// Another crate's type: the same one only to the same text in one module.
	return typ{kind: typKnown, key: fmt.Sprintf("%p %s", m, strings.Join(ref.path, "::")), args: args}
}

// fits reports whether an impl block whose self type has the arguments impl
// certainly covers the type with the arguments args, of n parameters.
func (r *resolver) fits(args, impl []typ, n int) bool {
	if args == nil {
		return true
	}
	seen := map[string]typ{}
	for i := range n {
		if !r.covers(argAt(args, i), argAt(impl, i), seen) {
			return false
		}
	}
	return true
}

func argAt(args []typ, i int) typ {
	if i < len(args) {
		return args[i]
	}
	return typ{}
}

func (r *resolver) covers(arg, impl typ, seen map[string]typ) bool {
	if r.steps++; r.steps > maxSteps {
		return false
	}
	if arg.kind == typInfer {
		return true
	}
	if impl.kind == typParam {
		first, again := seen[impl.key]
		seen[impl.key] = arg
		return !again || first.kind == typInfer || reflect.DeepEqual(first, arg)
	}
	if arg.kind != impl.kind || arg.key != impl.key {
		return false
	}
	for i := range max(len(arg.args), len(impl.args)) {
		if !r.covers(argAt(arg.args, i), argAt(impl.args, i), seen) {
			return false
		}
	}
	return true
}
