package doc

import (
	"reflect"
	"strings"
	"testing"
)

// titlesOf returns the title each passage of content would carry under
// parentTitle, in ordinal order.
func titlesOf(parentTitle, content string) []string {
	var out []string
	for _, p := range splitPassages([]byte(content), formatMarkdown) {
		out = append(out, passageTitle(parentTitle, p.headingPath(), p.mergedHeadings(parentTitle), p.Ordinal))
	}
	return out
}

// TestPassageTitle_NamesMergedHeadings is #707's case: in the v0.3 spec,
// "## 10. Milestones", "### M1 — Repo & Scaffold" and "### M2 — Core Handlers"
// are each below the floor and merge into one passage. Before the change its
// title stopped at "10. Milestones", so nothing listing it showed that M1 was
// inside. The expected titles are hand-written literals.
//
// spec: doc-passage-chunking / Passages are named and citable
func TestPassageTitle_NamesMergedHeadings(t *testing.T) {
	doc := "## 10. Milestones\n\n" +
		"### M1 — Repo & Scaffold\n\nImplement the SourceHandler interface including Watch().\n\n" +
		"### M2 — Core Handlers\n\nGit, AST and doc handlers.\n"

	got := titlesOf("Spec", doc)
	want := []string{"Spec § 10. Milestones · M1 — Repo & Scaffold · M2 — Core Handlers"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("titles = %q, want %q", got, want)
	}

	// The anchor and the ancestry stay the first section's alone.
	p := splitPassages([]byte(doc), formatMarkdown)[0]
	if p.Heading != "10. Milestones" || !reflect.DeepEqual(p.HeadingPath, []string{"10. Milestones"}) {
		t.Errorf("heading = %q, path = %q; want the first section's", p.Heading, p.HeadingPath)
	}
}

// TestPassageTitle_SubdividedMergeNamesOnlyItsOwnHeadings pins that a merged
// section later divided (here by fence isolation: enough prose surrounds the
// block) names a merged heading only in the piece holding that heading's line.
// The wrong behaviour this kills is stamping every piece with every merged
// heading, which would credit the fence passage with section B.
//
// spec: doc-passage-chunking / Passages are named and citable
func TestPassageTitle_SubdividedMergeNamesOnlyItsOwnHeadings(t *testing.T) {
	prose := strings.Repeat("Section B explains the handler in plain words. ", 10) // 470 bytes
	doc := "## A\n\nIntro.\n\n```go\nfunc main() {}\n```\n\n" +
		"### B\n\n" + prose + "\n"

	ps := splitPassages([]byte(doc), formatMarkdown)
	var got []string
	for _, p := range ps {
		got = append(got, passageTitle("Doc", p.headingPath(), p.mergedHeadings("Doc"), p.Ordinal))
	}
	want := []string{"Doc § A", "Doc § A", "Doc § A · B"}
	if !reflect.DeepEqual(got, want) {
		var bodies []string
		for _, p := range ps {
			bodies = append(bodies, p.Body)
		}
		t.Fatalf("titles = %q, want %q (bodies %q)", got, want, bodies)
	}
}

// TestPassageTitle_UnmergedTitlesUnchanged guards the other passages: a
// document whose sections are each above the floor gets exactly today's
// titles, with no separator added.
//
// spec: doc-passage-chunking / Passages are named and citable
func TestPassageTitle_UnmergedTitlesUnchanged(t *testing.T) {
	body := strings.Repeat("Enough words to clear the merge floor here. ", 10) // 440 bytes
	doc := "## Install\n\n" + body + "\n\n## Usage\n\n" + body + "\n"

	got := titlesOf("Guide", doc)
	want := []string{"Guide § Install", "Guide § Usage"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("titles = %q, want %q", got, want)
	}
}

// titleThrough builds each passage's title the way production does: the parent
// title from extractTitle, then splitPassages, then the passage's own title.
func titleThrough(content, filename string, f docFormat) []string {
	parent := extractTitle([]byte(content), filename, f)
	var out []string
	for _, p := range splitPassages([]byte(content), f) {
		out = append(out, passageTitle(parent, p.headingPath(), p.mergedHeadings(parent), p.Ordinal))
	}
	return out
}

// TestPassageTitle_PreambleDoesNotRepeatTheDocumentTitle is round 1's
// blocker on PR #721. A preamble (a blank line, frontmatter, a short intro)
// before the first heading makes a headingless first section, so after the
// merge the document's own H1 is a MERGED heading, not the ancestry the
// collapse trims: the title read "Guide § passage 1 · Guide · Install". The
// H1 is the document's lead heading and collapses when it repeats the title;
// the expected title is a hand-written literal for each input.
//
// spec: doc-passage-chunking / Passages are named and citable
func TestPassageTitle_PreambleDoesNotRepeatTheDocumentTitle(t *testing.T) {
	cases := []struct {
		name, content, filename string
		f                       docFormat
	}{
		{"markdown blank line", "\n# Guide\n## Install\n", "guide.md", formatMarkdown},
		{"markdown frontmatter", "---\ntitle: Guide\n---\n# Guide\n## Install\n", "guide.md", formatMarkdown},
		{"asciidoc blank line", "\n= Guide\n== Install\n", "guide.adoc", formatASCIIDoc},
	}
	for _, c := range cases {
		got := titleThrough(c.content, c.filename, c.f)
		want := []string{"Guide § passage 1 · Install"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: titles = %q, want %q", c.name, got, want)
		}
	}
}

// TestPassageTitle_LaterSectionRepeatingTheTitleIsKept guards the other
// side: only the document's lead heading collapses. A LATER section that
// happens to share the document's name is a genuine section of its own, and a
// merged passage holding it still names it.
//
// spec: doc-passage-chunking / Passages are named and citable
func TestPassageTitle_LaterSectionRepeatingTheTitleIsKept(t *testing.T) {
	got := titleThrough("\n# Guide\n## Install\n## Guide\n", "guide.md", formatMarkdown)
	want := []string{"Guide § passage 1 · Install · Guide"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("titles = %q, want %q", got, want)
	}

	// The same holds without a preamble: the H1 is the passage's own
	// (collapsed) heading and the later "Guide" is merged and named.
	got = titleThrough("# Guide\n## Install\n## Guide\n", "guide.md", formatMarkdown)
	want = []string{"Guide · Install · Guide"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("no preamble: titles = %q, want %q", got, want)
	}

	// A non-lead "Guide" as the FIRST merged heading: the H1's section is
	// above the floor and stands alone, "## Setup" absorbs "## Guide".
	body := strings.Repeat("Enough words to clear the merge floor here. ", 10) // 440 bytes
	got = titleThrough("# Guide\n\n"+body+"\n\n## Setup\n\nshort\n\n## Guide\n\nshort\n", "guide.md", formatMarkdown)
	want = []string{"Guide", "Guide § Setup · Guide"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("non-lead first merged: titles = %q, want %q", got, want)
	}
}

// TestPassageTitle_LeadHeadingCollapsesInALaterPiece pins that the lead
// heading keeps its identity across subdivision: the preamble's fenced block
// is isolated (enough prose follows), so "# Guide" begins the third piece,
// not the first, and still collapses there.
//
// spec: doc-passage-chunking / Passages are named and citable
func TestPassageTitle_LeadHeadingCollapsesInALaterPiece(t *testing.T) {
	prose := strings.Repeat("The guide explains the handler in plain words. ", 10) // 470 bytes
	doc := "Intro.\n\n```go\nfunc main() {}\n```\n\n# Guide\n\n" + prose + "\n"

	got := titleThrough(doc, "guide.md", formatMarkdown)
	want := []string{"Guide § passage 1", "Guide § passage 2", "Guide § passage 3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("titles = %q, want %q", got, want)
	}
}
