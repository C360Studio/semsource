package doc

import (
	"bytes"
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

// mention is one name or path the document writes as code. [start, end) is the
// whole source token: a code span with its backticks, a link from its '[' to
// its closing ')' or ']', an AsciiDoc macro from its name to its ']'. A passage
// owns a mention only when it holds the whole token, so a token cut across two
// passages belongs to neither, and an inline token is never longer than the
// passage that holds it.
type mention struct {
	start, end int
	text       string
}

const (
	identPart = `[\p{L}_][\p{L}\p{N}_]*`
	pathPart  = `[\p{L}\p{N}_.\-]+`
	// spacedPart is a path segment that may hold single spaces.
	spacedPart = `(?:[\p{L}\p{N}_\-]+(?: [\p{L}\p{N}_][\p{L}\p{N}_\-]*)* )?[\p{L}\p{N}_.][\p{L}\p{N}_.\-]*`
)

var (
	// identifierForm matches `Name`, `a.b.Name`, `T.M` and `(*T).M`, each
	// optionally followed by `()`.
	identifierForm = regexp.MustCompile(`^(?:\(\*` + identPart + `\)\.` + identPart + `|` + identPart + `(?:\.` + identPart + `)*)(?:\(\))?$`)
	// pathForm matches a relative path of at least two segments, such as
	// `processor/supersession` or `pkg/café.go`, or one file name with an
	// extension, such as `docker-compose.yml`. It admits no space; see
	// spacedPathForm.
	pathForm = regexp.MustCompile(`^(?:` + pathPart + `(?:/` + pathPart + `)+/?|[\p{L}\p{N}_][\p{L}\p{N}_.\-]*\.\p{L}[\p{L}\p{N}]*)$`)
	// spacedPathForm matches a path whose later segments hold single spaces,
	// such as `internal/my file.go` or `docs/Design Notes/a.md` (#626). A
	// backticked string with a space and a slash is far more often a command
	// (`go test ./...`, `git worktree add -b x/y`), so the first segment holds
	// no space, the last ends in a file extension, a word before a space holds
	// no dot and a word after one starts with no dash.
	//
	// shortcut: a command led by a relative executable and ending in a file
	// argument (`bin/tool run cfg.json`) reads as a path, and a spaced first
	// segment (`My Docs/a.md`) is missed; neither occurs in this repository's
	// docs. Upgrade if an adopter corpus measures either.
	spacedPathForm = regexp.MustCompile(`^` + pathPart + `(?:/` + spacedPart + `)*/` + spacedPart + `\.\p{L}[\p{L}\p{N}]*$`)
	// variantFileForm matches a single extensionless file name that is a
	// well-known build file stem, a dash and a variant, such as
	// `Dockerfile-dev` or `Jenkinsfile-release` (#627). Any other hyphenated
	// word with no slash and no extension is a label, flag or version in real
	// docs (`gate-change-approved`, `v1.0.0-beta.15`), so only these stems
	// read as files.
	//
	// shortcut: an extensionless hyphenated name with another stem, such as a
	// script `run-tests`, is missed. Upgrade if an adopter corpus measures one.
	variantFileForm = regexp.MustCompile(`^(?:Dockerfile|Containerfile|Makefile|Jenkinsfile|Procfile|Vagrantfile)-[\p{L}\p{N}_][\p{L}\p{N}_.\-]*$`)
	// asciidocLink matches a complete `link:target[text]`, `xref:target[text]`,
	// `<<target>>` or `<<target,text>>`. Group 1 is a preceding backslash,
	// which escapes the macro. Exactly one of groups 2-4 is set.
	asciidocLink = regexp.MustCompile(`(\\?)(?:\blink:([^\[\s]+)\[[^\]]*\]|\bxref:([^\[\s]+)\[[^\]]*\]|<<([^>,\s]+)(?:,[^>]*)?>>)`)
	// asciidocLiteralStyle matches a block style line that makes the next
	// block literal: `[listing]`, `[source,go]`, `[literal]` and the like.
	asciidocLiteralStyle = regexp.MustCompile(`^\[(?:listing|literal|source|pass|comment|stem|latexmath|asciimath)(?:,[^\]]*)?\]$`)
	// asciidocListItem matches a list item marker, which keeps an indented
	// line a list item rather than a literal paragraph.
	asciidocListItem = regexp.MustCompile(`^(?:\*+|-|\.+|\d+\.)\s`)
)

// mentionsEnabled reports whether a document's format carries mentions: only
// Markdown and AsciiDoc mark text as code. A plain-text document gives none.
func mentionsEnabled(mimeType string) bool {
	return mimeType == "text/markdown" || mimeType == "text/asciidoc"
}

// documentMentions returns every mention in content, ordered by where its
// token ends: each inline code span outside literal content whose text is an
// identifier form or a path, and each relative link target, resolved from the
// directory of logicalPath. A target outside the indexed root is dropped; the
// root is rootPrefix, the key prefix of an object-store source, or the whole
// logical namespace when it is empty. Front matter is cut off before the body
// is read, so nothing in it opens a block or defines a link for the body.
func documentMentions(content []byte, logicalPath, rootPrefix string, f docFormat) []mention {
	r := resolver{docDir: path.Dir(logicalPath), rootPrefix: rootPrefix}
	skip := frontMatterEnd(content)
	body := content[skip:]
	var out []mention
	if f == formatASCIIDoc {
		out = asciidocMentions(body, r)
	} else {
		out = markdownMentions(body, r)
	}
	for i := range out {
		out[i].start += skip
		out[i].end += skip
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
// first line "---" closed by a later "---" or "..." line. Delimiters start in
// the first column: an indented "---" is content of a YAML block scalar, not
// the end of the front matter. A leading "---" with no closing line is a
// thematic break, and the result is 0.
func frontMatterEnd(content []byte) int {
	lines := scanLines(content)
	if len(lines) == 0 || strings.TrimRight(lines[0].text, " \t") != "---" {
		return 0
	}
	for _, ln := range lines[1:] {
		if t := strings.TrimRight(ln.text, " \t"); t == "---" || t == "..." {
			return ln.end
		}
	}
	return 0
}

// markdownMentions reads Markdown with a CommonMark parser, so indented and
// fenced code blocks (in any container), escapes, entity references, angle and
// parenthesised destinations and reference-style links are read as CommonMark
// reads them. Images are not links, so an image's source gives no mention.
func markdownMentions(content []byte, r resolver) []mention {
	var out []mention
	root := goldmark.DefaultParser().Parse(text.NewReader(content))
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *ast.CodeSpan:
			if !entering {
				return ast.WalkContinue, nil
			}
			if start, end, value, ok := codeSpanToken(n, content); ok {
				if s, ok := spanMention(value); ok {
					out = append(out, mention{start: start, end: end, text: s})
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			// Recorded on leaving, after any code span in its text, which ends
			// before the link does: the span reads first.
			if entering {
				return ast.WalkContinue, nil
			}
			dest := util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(n.Destination)))
			if t, ok := r.relative(string(dest)); ok {
				start, end := linkToken(n, content)
				out = append(out, mention{start: start, end: end, text: t})
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

// codeSpanToken returns a code span's whole source range, backticks included,
// and its text with each line ending read as a space, as CommonMark reads it:
// the parser keeps the line ending in the text segment. An empty span is not a
// token.
func codeSpanToken(n *ast.CodeSpan, source []byte) (int, int, string, bool) {
	first, last, ok := textBounds(n)
	if !ok {
		return 0, 0, "", false
	}
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			v := t.Segment.Value(source)
			trimmed := bytes.TrimRight(v, "\r\n")
			b.Write(trimmed)
			if len(trimmed) < len(v) || t.SoftLineBreak() {
				b.WriteByte(' ')
			}
		}
	}
	start := first
	for start > 0 && source[start-1] == ' ' {
		start--
	}
	ticks := 0
	for start > 0 && source[start-1] == '`' {
		start--
		ticks++
	}
	end := last
	for end < len(source) && source[end] == ' ' {
		end++
	}
	for closing := 0; closing < ticks && end < len(source) && source[end] == '`'; closing++ {
		end++
	}
	return start, end, b.String(), true
}

// linkToken returns a link's whole source range, from its '[' to its closing
// ')' or ']', for any label, an empty or image-only one included. The parser
// keeps no position for a link, so the range is the gap between the text of
// its neighbours (or its block's edges), narrowed to the first '[' and the
// last ')' or ']' in that gap: nothing but the link and the inline markup
// around it lies there.
func linkToken(n ast.Node, source []byte) (int, int) {
	lo, hi := blockBounds(n)
	for cur := n; ; cur = cur.Parent() {
		found := false
		for p := cur.PreviousSibling(); p != nil && !found; p = p.PreviousSibling() {
			if _, last, ok := textBounds(p); ok {
				lo, found = last, true
			}
		}
		if found || cur.Parent() == nil || cur.Parent().Type() == ast.TypeBlock {
			break
		}
	}
	for cur := n; ; cur = cur.Parent() {
		found := false
		for s := cur.NextSibling(); s != nil && !found; s = s.NextSibling() {
			if first, _, ok := textBounds(s); ok {
				hi, found = first, true
			}
		}
		if found || cur.Parent() == nil || cur.Parent().Type() == ast.TypeBlock {
			break
		}
	}
	if i := bytes.IndexByte(source[lo:hi], '['); i >= 0 {
		lo += i
	}
	if j := bytes.LastIndexAny(source[lo:hi], ")]"); j >= 0 {
		hi = lo + j + 1
	}
	return lo, hi
}

// textBounds returns the first and last source offsets of the text inside an
// inline node, itself included.
func textBounds(n ast.Node) (int, int, bool) {
	first, last := -1, -1
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			if first < 0 {
				first = t.Segment.Start
			}
			last = t.Segment.Stop
		}
		return ast.WalkContinue, nil
	})
	return first, last, first >= 0
}

// blockBounds returns the source range of the lines of the block holding n.
func blockBounds(n ast.Node) (int, int) {
	for b := n.Parent(); b != nil; b = b.Parent() {
		if b.Type() != ast.TypeBlock {
			continue
		}
		lines := b.Lines()
		if lines.Len() == 0 {
			break
		}
		return lines.At(0).Start, lines.At(lines.Len() - 1).Stop
	}
	return 0, 0
}

// asciidocMentions reads AsciiDoc line by line, outside delimited listing,
// literal, passthrough and comment blocks, blocks and paragraphs a literal
// block style marks, indented literal paragraphs, and single-line comments.
//
// shortcut: AsciiDoc code spans and links are read within one line; a span or
// link broken across lines is missed. Upgrade if a measured corpus shows them.
func asciidocMentions(content []byte, r resolver) []mention {
	var out []mention
	closer := ""         // the delimiter that ends the open literal block, or ""
	styled := false      // the previous line was a literal block style
	literalPara := false // inside a literal paragraph, which ends at a blank line
	paragraphStart := true
	for _, ln := range scanLines(content) {
		trimmed := strings.TrimSpace(ln.text)
		blank := trimmed == ""
		// A delimiter starts in the first column: an indented "----" is the
		// content of a block or of a literal paragraph, never its boundary.
		// Only trailing blanks are ignored.
		unindented := strings.TrimRight(ln.text, " \t")
		opener := asciidocOpener(unindented)
		startsParagraph := paragraphStart
		paragraphStart = blank
		switch {
		case closer != "":
			if blockCloses(unindented, closer) {
				closer = ""
				paragraphStart = true
			}
		case styled:
			// The style applies to the block that follows it: a delimited
			// block, an open block ("--"), or a paragraph.
			styled = false
			switch {
			case opener != "":
				closer = opener
			case unindented == "--":
				closer = "--"
			default:
				literalPara = !blank
			}
		case literalPara:
			// A literal paragraph runs to its blank line; a fence written in
			// it is shown, not opened.
			literalPara = !blank
		case opener != "":
			closer = opener
		case blank:
		case asciidocLiteralStyle.MatchString(trimmed):
			styled = true
		case startsParagraph && isIndent(ln.text[0]) && !asciidocListItem.MatchString(trimmed):
			literalPara = true // an indented literal paragraph
		case strings.HasPrefix(trimmed, "//"):
		default:
			out = append(out, asciidocLineMentions(ln, r)...)
		}
	}
	return out
}

func isIndent(c byte) bool { return c == ' ' || c == '\t' }

// asciidocOpener returns the delimiter that closes the literal block a line
// (trailing blanks trimmed) opens, or "": a fence of three or more backticks or tildes, or four or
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

// blockCloses reports whether a line (trailing blanks trimmed) closes the block
// opened by closer.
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
		if m[3] > m[2] {
			continue // an escaped macro is literal text
		}
		var target string
		var ok bool
		switch {
		case m[4] >= 0:
			target, ok = r.relative(t[m[4]:m[5]])
		case m[6] >= 0:
			target, ok = r.xref(t[m[6]:m[7]])
		default:
			target, ok = r.xref(t[m[8]:m[9]])
		}
		if ok {
			out = append(out, mention{start: ln.start + m[3], end: ln.start + m[1], text: target})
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
// or a path, with a path's trailing slash dropped. An identifier form is
// spelled identifierPrefix and the identifier, which no cleaned link target
// (it never holds //) and no path span (it needs a segment after each slash)
// can produce (D2 as amended on PR #631); a bare one predates that spelling.
func spanMention(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if identifierForm.MatchString(s) {
		return identifierPrefix + s, true
	}
	if pathForm.MatchString(s) || spacedPathForm.MatchString(s) || variantFileForm.MatchString(s) {
		return strings.TrimSuffix(s, "/"), true
	}
	return "", false
}

// identifierPrefix starts a recorded identifier mention; the lifecycle pass's
// linker reads the same spelling.
const identifierPrefix = "id//"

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
//
// A reference-style link's destination is written in its definition, which
// can lie outside the passage that uses it, so the passage's own size does not
// bound it. The bound is the passage hard max instead: a recorded mention is
// never longer than the text one passage may publish.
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
		!strings.HasPrefix(resolved, r.rootPrefix) || len(resolved) > defaultBounds.hardMax {
		return "", false
	}
	// A root-level name such as Start or main.go would read as an identifier,
	// so a link to it keeps the ./ that says it is a path (D2 as amended on
	// PR #631). Every other target holds a slash or is no identifier.
	if identifierForm.MatchString(resolved) {
		resolved = "./" + resolved
	}
	return resolved, true
}
