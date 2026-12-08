package doc

import (
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// maxMentions caps the mentions one passage records (doc-code-links D2): the
// lifecycle pass looks each one up on every run, so the cap bounds its cost.
const maxMentions = 64

// mention is one name or path the document writes as code, at the byte offset
// it was found. The offset decides which passage owns it and its order there.
type mention struct {
	offset int
	text   string
}

var (
	// identifierForm matches `Name`, `a.b.Name`, `T.M` and `(*T).M`, each
	// optionally followed by `()`.
	identifierForm = regexp.MustCompile(`^(?:\(\*[A-Za-z_][A-Za-z0-9_]*\)\.[A-Za-z_][A-Za-z0-9_]*|[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)(?:\(\))?$`)
	// pathForm matches a relative path of at least two segments, such as
	// `processor/supersession` or `handler/doc/entities.go/`.
	pathForm = regexp.MustCompile(`^[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+/?$`)
	// markdownLink matches an inline link `[text](target)` or `[text](target "title")`.
	// Group 1 is a leading "!", which makes it an image, not a link.
	markdownLink = regexp.MustCompile(`(!?)\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	// asciidocLink matches `link:target[` and `xref:target[`.
	asciidocLink = regexp.MustCompile(`\b(?:link|xref):([^\[\s]+)\[`)
)

// mentionsEnabled reports whether a document's format carries mentions: only
// Markdown and AsciiDoc mark text as code. A plain-text document gives none.
func mentionsEnabled(mimeType string) bool {
	return mimeType == "text/markdown" || mimeType == "text/asciidoc"
}

// documentMentions returns every mention in content, in document order: each
// inline code span outside fenced and listing blocks whose text is an
// identifier form or a path, and each relative link target, resolved from the
// directory of logicalPath. A target that leaves the indexed root is dropped.
func documentMentions(content []byte, logicalPath string, f docFormat) []mention {
	docDir := path.Dir(logicalPath)
	var out []mention
	for _, ln := range proseLines(content, f) {
		out = append(out, lineMentions(ln, docDir, f)...)
	}
	return out
}

// passageMentions returns the first maxMentions distinct mentions whose offset
// falls in the passage's byte range, in document order.
func passageMentions(all []mention, p passage) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range all {
		if m.offset < p.Start || m.offset >= p.End || seen[m.text] {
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

// proseLines returns the lines outside leading front matter and fenced,
// listing, literal, passthrough and comment blocks. Blocks are tracked over the
// whole document rather than per passage, because an oversized block can be cut
// across passages and its later half would otherwise read as prose.
func proseLines(content []byte, f docFormat) []line {
	var out []line
	closer := "" // the delimiter that ends the open block, or "" outside one
	for i, ln := range scanLines(content) {
		trimmed := strings.TrimSpace(ln.text)
		if i == 0 && trimmed == "---" {
			closer = "---" // front matter
			continue
		}
		if closer != "" {
			if blockCloses(trimmed, closer) {
				closer = ""
			}
			continue
		}
		if c, ok := blockOpener(trimmed, f); ok {
			closer = c
			continue
		}
		out = append(out, ln)
	}
	return out
}

// blockOpener reports whether a trimmed line opens a code block and returns the
// delimiter that closes it. Markdown fences are three or more backticks or
// tildes; AsciiDoc also accepts them, plus four or more of '-', '.', '+' or '/'.
func blockOpener(trimmed string, f docFormat) (string, bool) {
	for _, c := range []byte{'`', '~'} {
		if n := leadingRun(trimmed, c); n >= 3 {
			return trimmed[:n], true
		}
	}
	if f != formatASCIIDoc {
		return "", false
	}
	for _, c := range []byte{'-', '.', '+', '/'} {
		if n := leadingRun(trimmed, c); n >= 4 && n == len(trimmed) {
			return trimmed, true
		}
	}
	return "", false
}

// blockCloses reports whether a trimmed line closes the block opened by closer.
// A fence closes on a run at least as long of its own character with nothing
// after it; an AsciiDoc delimiter and front matter close on the same line
// exactly.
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

// lineMentions returns one prose line's mentions in order of their offset.
//
// shortcut: code spans and links are read within one line; a span or link
// broken across lines is missed. Upgrade if a measured corpus shows such spans.
func lineMentions(ln line, docDir string, f docFormat) []mention {
	var out []mention
	text := ln.text
	// masked is the line with every code span blanked, so a link written inside
	// a span is not read as a link.
	masked := []byte(text)
	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		n := leadingRun(text[i:], '`')
		end := closingRun(text, i+n, n)
		if end < 0 {
			i += n // an unmatched run is literal text
			continue
		}
		if s, ok := spanMention(text[i+n:end], f); ok {
			out = append(out, mention{offset: ln.start + i, text: s})
		}
		for j := i; j < end+n; j++ {
			masked[j] = '_'
		}
		i = end + n
	}

	re, group := markdownLink, 2
	if f == formatASCIIDoc {
		re, group = asciidocLink, 1
	}
	for _, m := range re.FindAllSubmatchIndex(masked, -1) {
		if f != formatASCIIDoc && m[3] > m[2] {
			continue // an image
		}
		if target, ok := relativeTarget(text[m[2*group]:m[2*group+1]], docDir); ok {
			out = append(out, mention{offset: ln.start + m[2*group], text: target})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].offset < out[b].offset })
	return out
}

// closingRun returns the index of the next run of exactly n backticks at or
// after from, or -1.
func closingRun(text string, from, n int) int {
	for i := from; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		run := leadingRun(text[i:], '`')
		if run == n {
			return i
		}
		i += run
	}
	return -1
}

// spanMention returns a code span's text when it is an identifier form or a
// path. Markdown strips one space each side of a span; an AsciiDoc `+x+`
// passthrough is unwrapped.
func spanMention(s string, f docFormat) (string, bool) {
	s = strings.TrimSpace(s)
	if f == formatASCIIDoc && len(s) > 2 && s[0] == '+' && s[len(s)-1] == '+' {
		s = s[1 : len(s)-1]
	}
	if identifierForm.MatchString(s) {
		return s, true
	}
	if pathForm.MatchString(s) {
		return strings.TrimSuffix(s, "/"), true
	}
	return "", false
}

// relativeTarget resolves a link target against the linking document's
// directory and reports it when it is a relative path that stays inside the
// indexed root. URLs, absolute paths and in-page anchors are not relative.
func relativeTarget(target, docDir string) (string, bool) {
	target = strings.Trim(target, "<>")
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	if target == "" || strings.HasPrefix(target, "/") || strings.Contains(target, ":") {
		return "", false
	}
	if unescaped, err := url.PathUnescape(target); err == nil {
		target = unescaped
	}
	resolved := path.Join(docDir, target)
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") {
		return "", false
	}
	return resolved, true
}
