package golang

import (
	goast "go/ast"
	"go/token"
	"reflect"
	"strconv"
	"strings"
)

// funcLiterals returns the string literals a function or method holds, in
// source order, unbounded (CodeEntity.SetLiterals bounds them). A literal inside
// a method belongs to the method, never to its receiver type, because only the
// method's own declaration is walked.
func funcLiterals(fn *goast.FuncDecl) []string {
	return stringLiterals(fn, false)
}

// typeLiterals returns a type declaration's string literals in source order,
// with each struct field tag key as key:"name" at its field (go-literal-search
// D2): the form an agent copies from source finds the struct, while the raw
// composite tag and an ignored name ("-") are never recorded.
func typeLiterals(ts *goast.TypeSpec) []string {
	return stringLiterals(ts, true)
}

// valueLiterals returns the literals of the i-th name of a var or const spec:
// the declared type's (shared by every name, field tags excluded), then the
// initializer's. With as many values as names each name takes only its own
// initializer; with one multi-value initializer every name takes it.
func valueLiterals(vs *goast.ValueSpec, i int) []string {
	var values []string
	if vs.Type != nil {
		values = stringLiterals(vs.Type, false)
	}
	if len(vs.Values) == len(vs.Names) {
		return append(values, stringLiterals(vs.Values[i], false)...)
	}
	for _, v := range vs.Values {
		values = append(values, stringLiterals(v, false)...)
	}
	return values
}

// stringLiterals returns every string literal under n, unquoted, in source
// order. A struct field tag is itself a string literal and is never recorded
// raw, which would index the whole composite tag and ignored names; with tags,
// its normalized keys are recorded at the field instead.
func stringLiterals(n goast.Node, tags bool) []string {
	var out []string
	goast.Inspect(n, func(node goast.Node) bool {
		switch x := node.(type) {
		case *goast.Field:
			// Field names hold no literal; walk the type, then the tag's keys.
			if x.Type != nil {
				out = append(out, stringLiterals(x.Type, tags)...)
			}
			if tags && x.Tag != nil {
				out = append(out, tagKeyValues(x.Tag)...)
			}
			return false
		case *goast.BasicLit:
			if x.Kind == token.STRING {
				if v, err := strconv.Unquote(x.Value); err == nil {
					out = append(out, v)
				}
			}
		}
		return true
	})
	return out
}

// tagKeyValues returns key:"name" for every key of a field tag, with options
// after the first comma cut and the name quoted as Go source spells it; an
// empty name or "-" adds nothing.
func tagKeyValues(lit *goast.BasicLit) []string {
	raw, err := strconv.Unquote(lit.Value)
	if err != nil {
		return nil
	}
	tag := reflect.StructTag(raw)
	var out []string
	for _, key := range tagKeys(raw) {
		name, _, _ := strings.Cut(tag.Get(key), ",")
		if name == "" || name == "-" {
			continue
		}
		out = append(out, key+":"+strconv.Quote(name))
	}
	return out
}

// tagKeys returns the keys of a conventional struct tag (key:"value" pairs
// separated by spaces), in order, stopping at the first malformed pair as
// reflect.StructTag.Lookup does.
func tagKeys(tag string) []string {
	var keys []string
	for tag != "" {
		i := 0
		for i < len(tag) && tag[i] == ' ' {
			i++
		}
		tag = tag[i:]
		if tag == "" {
			break
		}
		i = 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		key := tag[:i]
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		keys = append(keys, key)
		tag = tag[i+1:]
	}
	return keys
}
