package main

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"slices"
	"sync"

	"github.com/c360studio/semsource/source/ast"
)

// span is a source range, inclusive of its start and exclusive of its end.
type span struct{ from, to token.Position }

func (s span) holds(line, col int) bool {
	after := line > s.from.Line || line == s.from.Line && col >= s.from.Column
	before := line < s.to.Line || line == s.to.Line && col < s.to.Column
	return after && before
}

// srcFile is one parsed source file and each node's parent.
type srcFile struct {
	fset    *token.FileSet
	file    *goast.File
	parents map[goast.Node]goast.Node
}

// files parses each source file once.
type files struct {
	mu sync.Mutex
	m  map[string]*srcFile
}

func (fs *files) get(path string) *srcFile {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if f, ok := fs.m[path]; ok {
		return f
	}
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, path, nil, goparser.SkipObjectResolution)
	var sf *srcFile
	if err == nil {
		sf = &srcFile{fset: fset, file: f, parents: map[goast.Node]goast.Node{}}
		var stack []goast.Node
		goast.Inspect(f, func(n goast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if len(stack) > 0 {
				sf.parents[n] = stack[len(stack)-1]
			}
			stack = append(stack, n)
			return true
		})
	}
	if fs.m == nil {
		fs.m = map[string]*srcFile{}
	}
	fs.m[path] = sf
	return sf
}

func (sf *srcFile) pos(p token.Pos) token.Position { return sf.fset.Position(p) }

func (sf *srcFile) nodeSpan(n goast.Node) span { return span{sf.pos(n.Pos()), sf.pos(n.End())} }

// owned is the ranges of src's own declaration, independently of the
// checker: a function's or type's whole declaration, a field's, and for one
// name of a var or const spec its name, the spec's type and its own value
// (every value when they do not pair up). Nil when no declaration of src's
// name starts on src's line.
func (sf *srcFile) owned(src entity) []span {
	var out []span
	goast.Inspect(sf.file, func(n goast.Node) bool {
		switch d := n.(type) {
		case *goast.FuncDecl:
			if d.Name.Name == src.Name && sf.pos(d.Pos()).Line == src.Start {
				out = append(out, sf.nodeSpan(d))
			}
		case *goast.TypeSpec:
			if d.Name.Name == src.Name && sf.pos(d.Name.Pos()).Line == src.Start {
				out = append(out, sf.nodeSpan(d))
			}
		case *goast.ValueSpec:
			for i, name := range d.Names {
				if name.Name != src.Name || sf.pos(name.Pos()).Line != src.Start {
					continue
				}
				out = append(out, sf.nodeSpan(name))
				if d.Type != nil {
					out = append(out, sf.nodeSpan(d.Type))
				}
				if len(d.Values) == len(d.Names) {
					out = append(out, sf.nodeSpan(d.Values[i]))
				} else {
					for _, v := range d.Values {
						out = append(out, sf.nodeSpan(v))
					}
				}
			}
		case *goast.Field:
			for _, name := range d.Names {
				if name.Name == src.Name && sf.pos(name.Pos()).Line == src.Start {
					out = append(out, sf.nodeSpan(d))
				}
			}
		}
		return true
	})
	return out
}

// identAt is the identifier starting at line and column.
// namesType reports whether the identifier at line and col is the name of
// a type declaration called name: gopls's implementation location for that
// type, and not another type declared on the same line.
func (sf *srcFile) namesType(line, col int, name string) bool {
	id := sf.identAt(line, col)
	if id == nil || id.Name != name {
		return false
	}
	ts, ok := sf.parents[id].(*goast.TypeSpec)
	return ok && ts.Name == id
}

func (sf *srcFile) identAt(line, col int) *goast.Ident {
	var found *goast.Ident
	goast.Inspect(sf.file, func(n goast.Node) bool {
		if found != nil {
			return false
		}
		if id, ok := n.(*goast.Ident); ok {
			if p := sf.pos(id.Pos()); p.Line == line && p.Column == col {
				found = id
			}
		}
		return true
	})
	return found
}

// typeKinds are the entity kinds a call cannot call: calling one converts.
var typeKinds = []string{string(ast.TypeStruct), string(ast.TypeInterface), string(ast.TypeType)}

// callRole reports whether id, a reference to a declaration of kind
// tgtKind, is the function a call calls: the call's callee (directly, as a
// selector's name, or as the generic function an index expression
// instantiates), and not a conversion or the indexing of a value.
func (sf *srcFile) callRole(id *goast.Ident, tgtKind string) bool {
	var node goast.Node = id
	if sel, ok := sf.parents[node].(*goast.SelectorExpr); ok && sel.Sel == id {
		node = sel
	}
	viaIndex := false
	switch ix := sf.parents[node].(type) {
	case *goast.IndexExpr:
		if ix.X == node {
			node, viaIndex = ix, true
		}
	case *goast.IndexListExpr:
		if ix.X == node {
			node, viaIndex = ix, true
		}
	}
	for {
		p, ok := sf.parents[node].(*goast.ParenExpr)
		if !ok {
			break
		}
		node = p
	}
	call, ok := sf.parents[node].(*goast.CallExpr)
	if !ok || call.Fun != node || slices.Contains(typeKinds, tgtKind) {
		return false
	}
	return !viaIndex || tgtKind == string(ast.TypeFunction) || tgtKind == string(ast.TypeMethod)
}

// judge reports whether one of locs, gopls's references to tgt (or, for
// implements, its implementations), witnesses edge from src declared in
// srcPath: for implements, the name of src's own type declaration; otherwise an
// identifier naming tgt inside src's own declaration, a call's callee for
// calls and anything else for uses (references and embeds take either).
func judge(sf *srcFile, srcPath string, src, tgt entity, pred string, locs []loc) bool {
	if sf == nil {
		return false
	}
	owned := sf.owned(src)
	for _, l := range locs {
		if l.file != srcPath {
			continue
		}
		if pred == ast.CodeImplements {
			if l.line == src.Start && sf.namesType(l.line, l.col, src.Name) {
				return true
			}
			continue
		}
		if !slices.ContainsFunc(owned, func(s span) bool { return s.holds(l.line, l.col) }) {
			continue
		}
		id := sf.identAt(l.line, l.col)
		if id == nil || id.Name != tgt.Name {
			continue
		}
		call := sf.callRole(id, tgt.Kind)
		switch pred {
		case ast.CodeCalls:
			if call {
				return true
			}
		case ast.CodeUses:
			if !call {
				return true
			}
		default:
			return true
		}
	}
	return false
}
