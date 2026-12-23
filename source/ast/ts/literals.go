package ts

import (
	"html"
	"strconv"
	"strings"
	"unicode/utf16"

	sitter "github.com/smacker/go-tree-sitter"
)

// Literals returns the string and template literal values under the given
// nodes, in source order, decoded as JavaScript decodes them and unbounded
// (CodeEntity.SetLiterals bounds them, ts-literal-search D1). A template with
// substitutions yields each static part between them as its own value (D2);
// literals inside a substitution are walked like any other expression. Nil
// nodes are skipped. Shared with the Svelte script parser.
func Literals(source []byte, nodes ...*sitter.Node) []string {
	var out []string
	for _, n := range nodes {
		if n != nil {
			out = collectLiterals(n, source, out)
		}
	}
	return out
}

func collectLiterals(n *sitter.Node, source []byte, out []string) []string {
	switch n.Type() {
	case "string":
		var b literalBuilder
		for i := 0; i < int(n.ChildCount()); i++ {
			b.add(n.Child(i), source)
		}
		return append(out, b.String())
	case "template_string":
		b := literalBuilder{template: true}
		for i := 0; i < int(n.ChildCount()); i++ {
			c := n.Child(i)
			if c.Type() != "template_substitution" {
				b.add(c, source)
				continue
			}
			if b.Len() > 0 {
				out = append(out, b.String())
			}
			b = literalBuilder{template: true}
			out = collectLiterals(c, source, out)
		}
		// An empty value (a template ending in a substitution) is left to
		// BoundLiterals, which drops it.
		return append(out, b.String())
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		out = collectLiterals(n.Child(i), source, out)
	}
	return out
}

// literalBuilder accumulates a literal's fragments and decoded escapes,
// joining a \uD83D\uDE00 surrogate pair into one character. A lone surrogate
// is written as an invalid byte, so BoundLiterals drops the whole value rather
// than store a replacement character no source spells.
type literalBuilder struct {
	strings.Builder
	high     rune // pending high surrogate, or 0
	template bool // a template's physical line breaks evaluate to LF
}

// lineBreaks normalizes a template's physical CRLF and CR to LF, as
// JavaScript evaluates them; an explicit \r escape is an escape_sequence and
// keeps its CR.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func (b *literalBuilder) add(n *sitter.Node, source []byte) {
	switch n.Type() {
	case "string_fragment":
		b.flushHigh()
		if b.template {
			b.WriteString(lineBreaks.Replace(n.Content(source)))
		} else {
			b.WriteString(n.Content(source))
		}
	case "html_character_reference":
		// Only a quoted JSX attribute holds one (&amp;, &#38;): JSX decodes it.
		b.flushHigh()
		b.WriteString(html.UnescapeString(n.Content(source)))
	case "escape_sequence":
		r, text := decodeEscape(n.Content(source))
		switch {
		case r >= 0xD800 && r < 0xDC00:
			b.flushHigh()
			b.high = r
		case r >= 0xDC00 && r < 0xE000:
			if b.high != 0 {
				b.WriteRune(utf16.DecodeRune(b.high, r))
				b.high = 0
			} else {
				b.WriteByte(0xFF)
			}
		default:
			b.flushHigh()
			b.WriteString(text)
		}
	}
}

func (b *literalBuilder) flushHigh() {
	if b.high != 0 {
		b.WriteByte(0xFF)
		b.high = 0
	}
}

func (b *literalBuilder) String() string {
	b.flushHigh()
	return b.Builder.String()
}

// decodeEscape decodes one JavaScript escape sequence (including its
// backslash). It returns the code point when the escape names one by number
// (\x, \u), so the caller can pair surrogates, else -1; text is the decoded
// value. A line continuation decodes to nothing; an escape JavaScript does
// not define yields the escaped character itself, as JavaScript does.
func decodeEscape(s string) (r rune, text string) {
	if len(s) < 2 || s[0] != '\\' {
		return -1, s
	}
	body := s[1:]
	switch body {
	case "n":
		return -1, "\n"
	case "t":
		return -1, "\t"
	case "r":
		return -1, "\r"
	case "b":
		return -1, "\b"
	case "f":
		return -1, "\f"
	case "v":
		return -1, "\v"
	case "0":
		return -1, "\x00"
	case "\n", "\r\n", "\r", "\u2028", "\u2029":
		return -1, ""
	}
	var hex string
	switch {
	case body[0] == 'x' && len(body) == 3:
		hex = body[1:]
	case strings.HasPrefix(body, "u{") && strings.HasSuffix(body, "}"):
		hex = body[2 : len(body)-1]
	case body[0] == 'u' && len(body) == 5:
		hex = body[1:]
	default:
		return -1, body
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || v > 0x10FFFF {
		return -1, body
	}
	return rune(v), string(rune(v))
}

// BindingDefaultLiterals returns the literals of every default expression on
// the path from a destructured binding up to its pattern root, innermost first
// (D3): in `let { endpoint = "/runs", title = "Runs" } = $props()`, endpoint
// gets "/runs" and never its sibling's "Runs".
func BindingDefaultLiterals(binding, pattern *sitter.Node, source []byte) []string {
	var out []string
	for n := binding; n != nil && !sameNode(n, pattern); {
		parent := n.Parent()
		if parent == nil {
			break
		}
		switch parent.Type() {
		case "object_assignment_pattern", "assignment_pattern":
			if left := parent.ChildByFieldName("left"); left != nil && sameNode(left, n) {
				out = append(out, Literals(source, parent.ChildByFieldName("right"))...)
			}
		}
		n = parent
	}
	return out
}

// sameNode compares nodes by type and byte range; a parent and its only child
// can share a range, so the type separates them.
func sameNode(a, b *sitter.Node) bool {
	return a.StartByte() == b.StartByte() && a.EndByte() == b.EndByte() && a.Type() == b.Type()
}

// DestructuredLiterals returns, for each binding of a destructuring
// declarator, its own defaults' literals plus those of the shared initializer
// (D3). The type annotation is not shared: in
// `let { mode = "light" }: { mode?: "light" | "dark" } = $props()` its member
// types describe single bindings, so copying it would give every sibling them.
func DestructuredLiterals(binding, pattern, declarator *sitter.Node, source []byte) []string {
	own := BindingDefaultLiterals(binding, pattern, source)
	return append(own, Literals(source, declarator.ChildByFieldName("value"))...)
}

// ClassLiterals returns a class declaration's literals without those of the
// methods minted as their own entities (D3): field initializers, arrow-function
// fields and the constructor, which is never minted, stay on the class.
func ClassLiterals(class *sitter.Node, source []byte) []string {
	var out []string
	// `@Controller("/api") export class Api`: the export statement holds the
	// class's decorators.
	if parent := class.Parent(); parent != nil && parent.Type() == "export_statement" {
		for i := 0; i < int(parent.ChildCount()); i++ {
			if c := parent.Child(i); c.Type() == "decorator" {
				out = collectLiterals(c, source, out)
			}
		}
	}
	for i := 0; i < int(class.ChildCount()); i++ {
		c := class.Child(i)
		if c.Type() != "class_body" {
			out = collectLiterals(c, source, out)
			continue
		}
		for j := 0; j < int(c.ChildCount()); j++ {
			m := c.Child(j)
			// The TS grammar puts a member's decorators before it in the class
			// body; a minted method's go to the method (MemberDecorators).
			if m.Type() == "decorator" || m.Type() == "comment" || isMintedMethod(m, source) {
				continue
			}
			for _, d := range MemberDecorators(m) {
				out = collectLiterals(d, source, out)
			}
			out = collectLiterals(m, source, out)
		}
	}
	return out
}

func isMintedMethod(n *sitter.Node, source []byte) bool {
	if n.Type() != "method_definition" {
		return false
	}
	name := n.ChildByFieldName("name")
	return name != nil && name.Content(source) != "constructor"
}

// MemberDecorators returns the decorators the TS grammar places before a class
// member as its preceding siblings in the class body, in source order; the JS
// grammar nests them in the member, which walking the member already covers.
func MemberDecorators(member *sitter.Node) []*sitter.Node {
	var ds []*sitter.Node
	for s := member.PrevSibling(); s != nil; s = s.PrevSibling() {
		if s.Type() == "comment" {
			continue
		}
		if s.Type() != "decorator" {
			break
		}
		ds = append([]*sitter.Node{s}, ds...)
	}
	return ds
}

// TopLevelLiterals returns the literals of root's statements that no minted
// declaration holds (D3): every statement except imports, re-exports,
// namespace, module and ambient containers (their members are minted), and
// the declarations minted reports. An export wrapping a declaration counts as
// that declaration.
func TopLevelLiterals(root *sitter.Node, source []byte, minted func(*sitter.Node) bool) []string {
	var out []string
	for i := 0; i < int(root.NamedChildCount()); i++ {
		stmt := root.NamedChild(i)
		switch stmt.Type() {
		case "import_statement", "ambient_declaration", "module", "internal_module":
			continue
		case "export_statement":
			if stmt.ChildByFieldName("source") != nil {
				continue // export … from "./x": the specifier is an import edge
			}
			if d := stmt.ChildByFieldName("declaration"); d != nil && (minted(d) || isContainer(d)) {
				continue
			}
		case "expression_statement":
			if stmt.NamedChildCount() == 1 && isContainer(stmt.NamedChild(0)) {
				continue
			}
		default:
			if minted(stmt) {
				continue
			}
		}
		out = collectLiterals(stmt, source, out)
	}
	return out
}

func isContainer(n *sitter.Node) bool {
	switch n.Type() {
	case "internal_module", "module", "ambient_declaration":
		return true
	}
	return false
}
