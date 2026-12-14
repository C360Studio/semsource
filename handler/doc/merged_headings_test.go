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
		out = append(out, passageTitle(parentTitle, p.headingPath(), p.Merged, p.Ordinal))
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
		got = append(got, passageTitle("Doc", p.headingPath(), p.Merged, p.Ordinal))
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
