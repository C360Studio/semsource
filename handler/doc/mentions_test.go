package doc_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// The mention strings are the doc source's own facts (D1): a registered string
// predicate, reconciled in the source group by every passage publish, so an
// edit that removes a mention removes its triple.
//
// spec: doc-code-links / A passage records the code it names
func TestDocMentionPredicateIsOwnedBySource(t *testing.T) {
	if source.DocMention != "source.doc.mention" {
		t.Errorf("DocMention = %q, want source.doc.mention", source.DocMention)
	}
	meta := vocabulary.GetPredicateMetadata(source.DocMention)
	if meta == nil || meta.DataType != "string" {
		t.Fatalf("source.doc.mention metadata = %+v, want a registered string predicate", meta)
	}
	if !slices.Contains(graph.OwnedPredicates(), source.DocMention) {
		t.Errorf("graph.OwnedPredicates() lacks source.doc.mention; a passage republish would not reconcile it")
	}
}

// passageMentionLists ingests content at logicalPath through the content seam
// and returns each passage's source.doc.mention values in triple order.
func passageMentionLists(t *testing.T, logicalPath, content string) [][]string {
	t.Helper()
	states, err := seamHandler(t).IngestContentEntityStates(context.Background(),
		[]byte(content), logicalPath, seamProject, testAuthority("acme"), time.Unix(0, 0).UTC())
	if err != nil {
		t.Fatalf("IngestContentEntityStates(%q) error: %v", logicalPath, err)
	}
	var out [][]string
	for _, state := range states[1:] { // states[0] is the parent document
		mentions := []string{}
		for _, triple := range state.Triples {
			if triple.Predicate == source.DocMention {
				if triple.IsRelationship() {
					t.Errorf("mention %q reads as an entity reference; it must stay a literal", triple.Object)
				}
				mentions = append(mentions, triple.Object.(string))
			}
		}
		out = append(out, mentions)
	}
	return out
}

// Every expected list is written out by hand from the D2 rules: a code span in
// identifier or path form, or a relative link target resolved from the
// document's directory within the root, in document order, distinct, at most 64.
//
// spec: doc-code-links / A passage records the code it names
func TestPassageMentions(t *testing.T) {
	var spans70 []string
	for i := 0; i < 70; i++ {
		spans70 = append(spans70, fmt.Sprintf("`f%02d`", i))
	}
	var first64 []string
	for i := 0; i < 64; i++ {
		first64 = append(first64, fmt.Sprintf("f%02d", i))
	}

	cases := []struct {
		name, path, content string
		want                [][]string
	}{
		{
			name:    "backticked name recorded, prose and fenced block not",
			path:    "README.md",
			content: "Call `natsclient.Client` to start.\n\n```go\nctx := x\n`InFence`\n```\n",
			want:    [][]string{{"natsclient.Client"}},
		},
		{
			name: "identifier forms and paths, other spans dropped",
			path: "README.md",
			content: "Use `Name`, `Name()`, `a.b.Name`, `T.M`, `(*T).M`, `processor/supersession/`" +
				" and `handler/doc/entities.go`, not `go test ./...`, `{x}`, `/usr/bin` or `a b`.\n",
			want: [][]string{{"Name", "Name()", "a.b.Name", "T.M", "(*T).M", "processor/supersession", "handler/doc/entities.go"}},
		},
		{
			name: "relative links resolve within the root; others dropped",
			path: "docs/adr/0001.md",
			content: "See [x](../../pkg/x.go), [y](./y.md#top \"Y\"), [out](../../../etc/passwd), " +
				"[web](https://x.io/a.go), [abs](/pkg/z.go), [anchor](#top) and ![img](../../img/a.png).\n",
			want: [][]string{{"pkg/x.go", "docs/adr/y.md"}},
		},
		{
			name:    "a code span in link text comes before its target; a link in a span is not a link",
			path:    "README.md",
			content: "[`Foo`](x.go) then `[a](b.go)`.\n",
			want:    [][]string{{"Foo", "x.go"}},
		},
		{
			name:    "the first 64 distinct mentions are kept",
			path:    "README.md",
			content: "`f00` `f00` " + strings.Join(spans70, " ") + "\n",
			want:    [][]string{first64},
		},
		{
			name: "asciidoc spans and links outside listing blocks",
			path: "docs/guide.adoc",
			content: "= Guide\n\nUse `natsclient.Client`, `+Raw+`, link:../pkg/y.go[y] and xref:other.adoc[o].\n\n" +
				"----\n`Listing`\n----\n\n....\n`Literal`\n....\n",
			want: [][]string{{"natsclient.Client", "Raw", "pkg/y.go", "docs/other.adoc"}},
		},
		{
			name:    "a six-segment dotted name stays a literal mention",
			path:    "README.md",
			content: "Call `org.apache.commons.lang3.StringUtils.isBlank`.\n",
			want:    [][]string{{"org.apache.commons.lang3.StringUtils.isBlank"}},
		},
		{
			name:    "plain text gives none",
			path:    "notes.txt",
			content: "Call `natsclient.Client` and see [x](pkg/x.go).\n",
			want:    [][]string{{}},
		},
		{
			name:    "prose gives none",
			path:    "README.md",
			content: "Start the server and call Client.\n",
			want:    [][]string{{}},
		},
		{
			name:    "front matter gives none",
			path:    "README.md",
			content: "---\ntitle: `Front`\n---\n\nCall `Body`.\n",
			want:    [][]string{{"Body"}},
		},
		{
			name: "each passage owns the mentions in its own range",
			path: "README.md",
			content: "# One\n\nCall `Alpha`. " + strings.Repeat("Prose fills the first section. ", 20) +
				"\n\n# Two\n\nCall `Beta`. " + strings.Repeat("Prose fills the second section. ", 20) + "\n",
			want: [][]string{{"Alpha"}, {"Beta"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := passageMentionLists(t, tc.path, tc.content)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("mentions = %q, want %q", got, tc.want)
			}
		})
	}
}

// A fenced block too large for one passage is cut across passages; the later
// passages hold the block's tail without its opening fence, and that tail is
// still code.
//
// spec: doc-code-links / A passage records the code it names
func TestPassageMentionsSplitFence(t *testing.T) {
	content := "Call `Before`.\n\n```go\n" + strings.Repeat("`Hidden` code line inside the block\n", 400) +
		"```\n\nCall `After`.\n"
	lists := passageMentionLists(t, "README.md", content)
	if len(lists) < 3 {
		t.Fatalf("got %d passages, want the fence cut across at least two", len(lists))
	}
	var all []string
	for _, l := range lists {
		all = append(all, l...)
	}
	if want := []string{"Before", "After"}; !reflect.DeepEqual(all, want) {
		t.Errorf("mentions across passages = %q, want %q", all, want)
	}
}
