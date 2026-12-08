package doc

import (
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// maxMentions caps the mentions one passage records (doc-code-links D2): the
// lifecycle pass looks each one up on every run, so the cap bounds its cost.
const maxMentions = 64

// maxMentionBytes drops a mention longer than any identifier or repository
// path, so no mention triple grows with the document. A reference-style link's
// destination lives outside its passage, so the passage's own size does not
// bound it.
const maxMentionBytes = 512

// mention is one name or path the document writes as code. [start, end) is the
// source token a reader sees: a code span's text, or a link's text. A passage
// owns a mention only when it holds the whole token, so a token cut across two
// passages belongs to neither.
type mention struct {
	start, end int
	text       string
}

const (
	identPart = `[\p{L}_][\p{L}\p{N}_]*`
	pathPart  = `[\p{L}\p{N}_.\-]+`
)

var (
	// identifierForm matches `Name`, `a.b.Name`, `T.M` and `(*T).M`, each
	// optionally followed by `()`.
	identifierForm = regexp.MustCompile(`^(?:\(\*` + identPart + `\)\.` + identPart + `|` + identPart + `(?:\.` + identPart + `)*)(?:\(\))?$`)
	// pathForm matches a relative path of at least two segments, such as
	// `processor/supersession` or `pkg/café.go`. It admits no space: in this
	// repository's docs a backticked string with a space and a slash is a
	// command (`go test ./...`) about 120 times for each spaced path.
	pathForm = regexp.MustCompile(`^` + pathPart + `(?:/` + pathPart + `)+/?$`)
	// asciidocLink matches `link:target[`, `xref:target[` and `<<target>>` or
	// `<<target,text>>`. Exactly one of groups 1-3 is set.
	asciidocLink = regexp.MustCompile(`\blink:([^\[\s]+)\[|\bxref:([^\[\s]+)\[|<<([^>,\s]+)(?:,[^>]*)?>>`)
	// asciidocLiteralStyle matches a block style line that makes the next
	// paragraph literal: `[listing]`, `[source,go]`, `[literal]` and the like.
	asciidocLiteralStyle = regexp.MustCompile(`^\[(?:listing|literal|source|pass|comment|stem|latexmath|asciimath)(?:,[^\]]*)?\]$`)
)

// mentionsEnabled reports whether a document's format carries mentions: only
// Markdown and AsciiDoc mark text as code. A plain-text document gives none.
func mentionsEnabled(mimeType string) bool {
	return mimeType == "text/markdown" || mimeType == "text/asciidoc"
}

// documentMentions returns every mention in content, ordered by where its
// token ends: each inline code span outside literal blocks whose text is an
// identifier form or a path, and each relative link target, resolved from the
// directory of logicalPath. A target outside the indexed root is dropped; the
// root is rootPrefix, the key prefix of an object-store source, or the whole
// logical namespace when it is empty.
func documentMentions(content []byte, logicalPath, rootPrefix string, f docFormat) []mention {
	r := resolver{docDir: path.Dir(logicalPath), rootPrefix: rootPrefix}
	skip := frontMatterEnd(content)
	var out []mention
	if f == formatASCIIDoc {
		out = asciidocMentions(content, skip, r)
	} else {
		out = markdownMentions(content, skip, r)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].end < out[b].end })
	return out
}

// passageMentions returns the first maxMentions distinct mentions whose whole
// token lies in the passage's byte range, in document order. all is ordered by
// token end, as documentMentions returns it.
func passageMentions(all []mention, p passage) []string {
	var out []string
	seen := map[string]bool{}
	for i := sort.Search(len(all), func(i int) bool { return all[i].end > p.Start }); i < len(all) && all[i].end <= p.End; i++ {
		m := all[i]
		if m.start < p.Start || seen[m.text] {
			continue
		}
		seen[m.text] = true
		out = append(out, m.text)
		if len(out) == maxMentions {
			break
		}
	}
	return out
}

// frontMatterEnd returns the offset just past a leading front-matter block: a
// first line "---" closed by a later "---" or "..." line. A leading "---" with
// no closing line is a thematic break, and the result is 0.
func frontMatterEnd(content []byte) int {
	lines := scanLines(content)
	if len(lines) == 0 || strings.TrimSpace(lines[0].text) != "---" {
		return 0
	}
	for _, ln := range lines[1:] {
		if t := strings.TrimSpace(ln.text); t == "---" || t == "..." {
			return ln.end
		}
	}
	return 0
}

// markdownMentions reads Markdown with a CommonMark parser, so indented and
// fenced code blocks (in any container), escapes, angle and parenthesised
// destinations and reference-style links are read as CommonMark reads them.
func markdownMentions(content []byte, skip int, r resolver) []mention {
	var out []mention
	root := goldmark.DefaultParser().Parse(text.NewReader(content))
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *ast.CodeSpan:
			if !entering {
				return ast.WalkContinue, nil
			}
			start, end, value := inlineText(n, content)
			if end > start && start >= skip {
				if s, ok := spanMention(value); ok {
					out = append(out, mention{start: start, end: end, text: s})
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			// Recorded on leaving, after any code span in its text, which ends
			// where the link text ends: the span reads first.
			if entering {
				return ast.WalkContinue, nil
			}
			start, end, _ := inlineText(n, content)
			if end > start && start >= skip {
				dest := string(util.UnescapePunctuations(n.Destination))
				if t, ok := r.relative(dest); ok {
					out = append(out, mention{start: start, end: end, text: t})
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

// inlineText returns the source range covered by an inline node's text and the
// text itself, with each soft line break read as a space. A node with no text
// returns an empty range.
func inlineText(n ast.Node, source []byte) (int, int, string) {
	start, end := -1, -1
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		t, ok := c.(*ast.Text)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		if start < 0 {
			start = t.Segment.Start
		}
		end = t.Segment.Stop
		b.Write(t.Segment.Value(source))
		if t.SoftLineBreak() {
			b.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	if start < 0 {
		return 0, 0, ""
	}
	return start, end, b.String()
}

// asciidocMentions reads AsciiDoc line by line, outside delimited listing,
// literal, passthrough and comment blocks, paragraphs a literal block style
// marks, and single-line comments.
//
// shortcut: AsciiDoc code spans and links are read within one line; a span or
// link broken across lines is missed. Upgrade if a measured corpus shows them.
func asciidocMentions(content []byte, skip int, r resolver) []mention {
	var out []mention
	closer := ""         // the delimiter that ends the open block, or ""
	literalPara := false // inside a paragraph a block style made literal
	for _, ln := range scanLines(content) {
		trimmed := strings.TrimSpace(ln.text)
		opener := asciidocOpener(trimmed)
		switch {
		case ln.start < skip:
		case closer != "":
			if blockCloses(trimmed, closer) {
				closer = ""
			}
		case opener != "":
			closer = opener
			literalPara = false
		case literalPara:
			literalPara = trimmed != ""
		case asciidocLiteralStyle.MatchString(trimmed):
			literalPara = true
		case strings.HasPrefix(trimmed, "//"):
		default:
			out = append(out, asciidocLineMentions(ln, r)...)
		}
	}
	return out
}

// asciidocOpener returns the delimiter that closes the literal block a trimmed
// line opens, or "": a fence of three or more backticks or tildes, or four or
// more of '-', '.', '+' or '/'.
func asciidocOpener(trimmed string) string {
	for _, c := range []byte{'`', '~'} {
		if n := leadingRun(trimmed, c); n >= 3 {
			return trimmed[:n]
		}
	}
	for _, c := range []byte{'-', '.', '+', '/'} {
		if n := leadingRun(trimmed, c); n >= 4 && n == len(trimmed) {
			return trimmed
		}
	}
	return ""
}

// blockCloses reports whether a trimmed line closes the block opened by closer.
// A fence closes on a run at least as long of its own character with nothing
// after it; a delimiter closes on the same line exactly.
func blockCloses(trimmed, closer string) bool {
	c := closer[0]
	if c == '`' || c == '~' {
		n := leadingRun(trimmed, c)
		return n >= len(closer) && n == len(trimmed)
	}
	return trimmed == closer
}

func leadingRun(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

// asciidocLineMentions returns one prose line's code spans and links.
func asciidocLineMentions(ln line, r resolver) []mention {
	var out []mention
	t := ln.text
	// masked is the line with every code span blanked, so a link written inside
	// a span is not read as a link.
	masked := []byte(t)
	for i := 0; i < len(t); {
		if t[i] != '`' {
			i++
			continue
		}
		n := leadingRun(t[i:], '`')
		end := closingRun(t, i+n, n)
		if end < 0 {
			i += n // an unmatched run is literal text
			continue
		}
		value := strings.TrimSpace(t[i+n : end])
		if len(value) > 2 && value[0] == '+' && value[len(value)-1] == '+' {
			value = value[1 : len(value)-1] // a `+x+` passthrough
		}
		if s, ok := spanMention(value); ok {
			out = append(out, mention{start: ln.start + i, end: ln.start + end + n, text: s})
		}
		for j := i; j < end+n; j++ {
			masked[j] = '_'
		}
		i = end + n
	}
	for _, m := range asciidocLink.FindAllSubmatchIndex(masked, -1) {
		var target string
		var ok bool
		switch {
		case m[2] >= 0:
			target, ok = r.relative(t[m[2]:m[3]])
		case m[4] >= 0:
			target, ok = r.xref(t[m[4]:m[5]])
		default:
			target, ok = r.xref(t[m[6]:m[7]])
		}
		if ok {
			out = append(out, mention{start: ln.start + m[0], end: ln.start + m[1], text: target})
		}
	}
	return out
}

// closingRun returns the index of the next run of exactly n backticks at or
// after from, or -1.
func closingRun(t string, from, n int) int {
	for i := from; i < len(t); {
		if t[i] != '`' {
			i++
			continue
		}
		run := leadingRun(t[i:], '`')
		if run == n {
			return i
		}
		i += run
	}
	return -1
}

// spanMention returns a code span's trimmed text when it is an identifier form
// or a path, with a path's trailing slash dropped.
func spanMention(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) > maxMentionBytes {
		return "", false
	}
	if identifierForm.MatchString(s) {
		return s, true
	}
	if pathForm.MatchString(s) {
		return strings.TrimSuffix(s, "/"), true
	}
	return "", false
}

// resolver resolves link targets for one document.
type resolver struct {
	docDir     string
	rootPrefix string
}

// xref resolves an AsciiDoc cross reference. Only a reference to another
// document names a file: `other.adoc` or `other.adoc#section`. A bare `id` or
// `#id` is an anchor, and gives no mention.
func (r resolver) xref(target string) (string, bool) {
	file, _, hasFragment := strings.Cut(target, "#")
	if file == "" || (!hasFragment && path.Ext(file) != ".adoc") {
		return "", false
	}
	return r.relative(file)
}

// relative resolves a link target against the document's directory and
// reports it when it is a relative path that stays inside the indexed root.
// URLs, absolute paths and in-page anchors are not relative.
func (r resolver) relative(target string) (string, bool) {
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	if target == "" || strings.HasPrefix(target, "/") || strings.Contains(target, ":") {
		return "", false
	}
	if unescaped, err := url.PathUnescape(target); err == nil {
		target = unescaped
	}
	resolved := path.Join(r.docDir, target)
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") ||
		!strings.HasPrefix(resolved, r.rootPrefix) || len(resolved) > maxMentionBytes {
		return "", false
	}
	return resolved, true
}
