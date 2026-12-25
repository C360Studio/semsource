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
// predicate in contract group source, so a passage republished after a known
// content change converges to the mentions it carries now, and an edit that
// removes a mention removes its triple (entity-publish-integrity).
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
	return passageMentionListsUnder(t, logicalPath, "", content)
}

// passageMentionListsUnder is passageMentionLists for a document whose indexed
// root is the key prefix rootPrefix, as an object-store source's is.
func passageMentionListsUnder(t *testing.T, logicalPath, rootPrefix, content string) [][]string {
	t.Helper()
	states, err := seamHandler(t).IngestContentEntityStatesUnder(context.Background(),
		[]byte(content), logicalPath, rootPrefix, seamProject, testAuthority("acme"), time.Unix(0, 0).UTC())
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
	// Five 105-byte folders and a file name: a valid path well past 512 bytes.
	longPath := strings.Repeat(strings.Repeat("c", 105)+"/", 5) + "f.go"
	var first64 []string
	for i := 0; i < 64; i++ {
		first64 = append(first64, fmt.Sprintf("id//f%02d", i))
	}

	cases := []struct {
		name, path, content string
		want                [][]string
	}{
		{
			name:    "backticked name recorded, prose and fenced block not",
			path:    "README.md",
			content: "Call `natsclient.Client` to start.\n\n```go\nctx := x\n`InFence`\n```\n",
			want:    [][]string{{"id//natsclient.Client"}},
		},
		{
			name: "identifier forms and paths, other spans dropped",
			path: "README.md",
			content: "Use `Name`, `Name()`, `a.b.Name`, `T.M`, `(*T).M`, `processor/supersession/`" +
				" and `handler/doc/entities.go`, not `go test ./...`, `{x}`, `/usr/bin` or `a b`.\n",
			want: [][]string{{"id//Name", "id//Name()", "id//a.b.Name", "id//T.M", "id//(*T).M", "processor/supersession", "handler/doc/entities.go"}},
		},
		{
			// #626: a spaced path is kept; a command with a slash is not.
			name: "a code-span path with a space, commands dropped",
			path: "README.md",
			content: "Open `internal/my file.go`, `docs/Design Notes/a.md`, `pkg/my\nfile.go` and `docs/a b.md`," +
				" not `go run cmd/main.go`, `git worktree add -b x/y`, `./bin/semsource run`, `scripts/gen.sh api.yaml`," +
				" `scripts/build.sh -o out.go`, `bin/tool -c cfg.json`, `pkg/my  file.go` or `docs/a b/`.\n",
			want: [][]string{{"internal/my file.go", "docs/Design Notes/a.md", "pkg/my file.go", "docs/a b.md"}},
		},
		{
			name:    "an asciidoc code-span path with a space",
			path:    "guide.adoc",
			content: "Open `internal/my file.go`, not `go run cmd/main.go`.\n",
			want:    [][]string{{"internal/my file.go"}},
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
			want:    [][]string{{"id//Foo", "./x.go"}},
		},
		{
			// D2 as amended on PR #631: an identifier form records its origin, a
			// link target with ./ and a code span as id//; a path is bare.
			name:    "a root-level link of identifier form is spelled as a path",
			path:    "README.md",
			content: "[f](./Start/), [m](./main.go), [d](docker-compose.yml), [p](pkg/x.go), `main.go`, `Start` and `pkg/y.go`.\n",
			want:    [][]string{{"./Start", "./main.go", "docker-compose.yml", "pkg/x.go", "id//main.go", "id//Start", "pkg/y.go"}},
		},
		{
			name:    "an AsciiDoc link to a root-level name is spelled as a path",
			path:    "guide.adoc",
			content: "See link:./Start/[f], link:main.go[m] and `Start`.\n",
			want:    [][]string{{"./Start", "./main.go", "id//Start"}},
		},
		{
			// A file named with backticks is a path; the span is an identifier.
			name:    "a link to a backticked file name and an identifier span stay apart",
			path:    "README.md",
			content: "[file](./%60Start%60) and `Start`.\n",
			want:    [][]string{{"`Start`", "id//Start"}},
		},
		{
			name:    "a link to a backticked file name alone",
			path:    "README.md",
			content: "[file](./%60Start%60).\n",
			want:    [][]string{{"`Start`"}},
		},
		{
			name:    "a link up to a root-level name is spelled as a path",
			path:    "docs/guide.md",
			content: "See [main](../main.go) and [cmd](../cmd/).\n",
			want:    [][]string{{"./main.go", "./cmd"}},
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
			want: [][]string{{"id//natsclient.Client", "id//Raw", "pkg/y.go", "docs/other.adoc"}},
		},
		{
			name:    "a six-segment dotted name stays a literal mention",
			path:    "README.md",
			content: "Call `org.apache.commons.lang3.StringUtils.isBlank`.\n",
			want:    [][]string{{"id//org.apache.commons.lang3.StringUtils.isBlank"}},
		},
		// Literal content gives none, and a visible mention after it is kept.
		{
			name:    "markdown indented code block",
			path:    "README.md",
			content: "Intro `Before`.\n\n    `Indented` code\n\nAfter `Visible`.\n",
			want:    [][]string{{"id//Before", "id//Visible"}},
		},
		{
			name:    "markdown list continuation is prose, not indented code",
			path:    "README.md",
			content: "1. Item\n\n    Continued `InList`.\n",
			want:    [][]string{{"id//InList"}},
		},
		{
			name:    "markdown fenced block inside a blockquote",
			path:    "README.md",
			content: "> ```\n> `Quoted`\n> ```\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "markdown leading thematic break is not front matter",
			path:    "README.md",
			content: "---\n\nCall `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc listing-styled paragraph",
			path:    "guide.adoc",
			content: "[listing]\n`Example` here\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc source-styled delimited block",
			path:    "guide.adoc",
			content: "[source,go]\n----\n`Example`\n----\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc single-line comment",
			path:    "guide.adoc",
			content: "// `Commented` link:x.go[x]\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		// Each token is read as the format writes it.
		{
			name:    "parenthesised destination",
			path:    "docs/guide.md",
			content: "[file](pkg/x(v2).go)\n",
			want:    [][]string{{"docs/pkg/x(v2).go"}},
		},
		{
			name:    "angle destination with a space",
			path:    "docs/guide.md",
			content: "[file](<pkg/my file.go>)\n",
			want:    [][]string{{"docs/pkg/my file.go"}},
		},
		{
			name:    "escaped bracket is not a link",
			path:    "docs/guide.md",
			content: "\\[not](a.go) but `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "reference-style link resolves at its use site",
			path:    "docs/guide.md",
			content: "See [the guide][g] and [x].\n\n[g]: ../pkg/r.go\n[x]: <sub/s.md>\n",
			want:    [][]string{{"pkg/r.go", "docs/sub/s.md"}},
		},
		{
			name:    "destination on the next line",
			path:    "docs/guide.md",
			content: "[file](\n  pkg/m.go)\n",
			want:    [][]string{{"docs/pkg/m.go"}},
		},
		{
			name:    "a reference destination longer than a passage is dropped",
			path:    "README.md",
			content: "[x][r] and `Visible`.\n\n[r]: pkg/" + strings.Repeat("a", 6100) + ".go\n",
			// The 6100-byte definition line is itself cut into two passages.
			want: [][]string{{"id//Visible"}, {}, {}},
		},
		{
			name:    "a long path inside one passage is kept",
			path:    "README.md",
			content: "[p](" + longPath + ") and `Visible`.\n",
			want:    [][]string{{longPath, "id//Visible"}},
		},
		{
			name:    "a label-less link",
			path:    "README.md",
			content: "[](pkg/x.go) and `Visible`.\n",
			want:    [][]string{{"pkg/x.go", "id//Visible"}},
		},
		{
			name:    "a badge-wrapped link keeps its target, not the image source",
			path:    "README.md",
			content: "[![](badge.png)](pkg/x.go) and `Visible`.\n",
			want:    [][]string{{"pkg/x.go", "id//Visible"}},
		},
		{
			name:    "entity references in a destination are decoded",
			path:    "README.md",
			content: "[source](pkg/a&amp;b.go) and [n](pkg/&#99;.go)\n",
			want:    [][]string{{"pkg/a&b.go", "pkg/c.go"}},
		},
		{
			name:    "single file names with an extension; versions are not files",
			path:    "README.md",
			content: "Edit `docker-compose.yml`, not `v1.0.0-beta.15` or `gate-change-approved`.\n",
			want:    [][]string{{"docker-compose.yml"}},
		},
		{
			// #627: a build file stem with a variant is a file; other
			// extensionless hyphenated words are not.
			name: "an extensionless build file variant; labels are not files",
			path: "README.md",
			content: "Build with `Dockerfile-dev`, `Containerfile-ubi9` or `Makefile-linux`," +
				" not `docker-compose`, `Dockerfile-`, `Dockerfiles-dev`, `my-Dockerfile-dev` or `run-tests`.\n",
			want: [][]string{{"Dockerfile-dev", "Containerfile-ubi9", "Makefile-linux"}},
		},
		{
			name:    "an asciidoc build file variant",
			path:    "guide.adoc",
			content: "Build with `Dockerfile-dev`, not `gate-change-approved`.\n",
			want:    [][]string{{"Dockerfile-dev"}},
		},
		{
			name:    "asciidoc escaped and unfinished macros give none",
			path:    "guide.adoc",
			content: "\\link:fake.go[fake] then link:real.go[real] and link:open.go[\n",
			want:    [][]string{{"./real.go"}},
		},
		{
			name:    "asciidoc indented literal paragraph",
			path:    "guide.adoc",
			content: "Intro.\n\n  `Example` link:fake.go[fake]\n  more\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc indented list item is prose",
			path:    "guide.adoc",
			content: "Intro.\n\n  * `InList` item\n",
			want:    [][]string{{"id//InList"}},
		},
		{
			name:    "asciidoc source-styled open block across a blank line",
			path:    "guide.adoc",
			content: "[source]\n--\n`Example`\n\n`Example2`\n--\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "a fence opened inside front matter does not reach the body",
			path:    "README.md",
			content: "---\ndesc: |\n  ```\n---\n\nCall `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "an indented --- inside a YAML block scalar does not end the front matter",
			path:    "README.md",
			content: "---\ndescription: |\n  ---\ntitle: \"Use `Hidden`\"\n---\n\nCall `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc indented literal paragraph showing a fence ends at its blank line",
			path:    "guide.adoc",
			content: "Intro.\n\n  Example:\n  ----\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		// An indented delimiter is never a boundary (Asciidoctor 2.0.23 agrees
		// on the first fixture: the listing holds the indented dashes).
		{
			name:    "asciidoc indented delimiter inside a listing does not close it",
			path:    "guide.adoc",
			content: "----\n    ----\n`Hidden`\n----\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc literal paragraph whose first line is an indented delimiter",
			path:    "guide.adoc",
			content: "Intro.\n\n  ----\n  `Hidden`\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc listing-styled paragraph whose first line is an indented delimiter",
			path:    "guide.adoc",
			content: "[listing]\n  ----\n`Hidden`\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc source-styled paragraph whose first line is an indented delimiter",
			path:    "guide.adoc",
			content: "[source,go]\n  ----\n`Hidden`\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc source-styled open block holding an indented --",
			path:    "guide.adoc",
			content: "[source]\n--\n  --\n`Hidden`\n--\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc source-styled paragraph whose first line is an indented --",
			path:    "guide.adoc",
			content: "[source]\n  --\n`Hidden`\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "asciidoc standalone indented delimiter then a blank line",
			path:    "guide.adoc",
			content: "Intro.\n\n    ----\n\nThen `Visible`.\n",
			want:    [][]string{{"id//Visible"}},
		},
		{
			name:    "a link definition inside front matter does not define the body's",
			path:    "README.md",
			content: "---\nref: |\n\n  [r]: wrong.go\n---\n\nSee [x][r].\n\n[r]: right.go\n",
			want:    [][]string{{"./right.go"}},
		},
		{
			name:    "non-ASCII path span",
			path:    "README.md",
			content: "Open `pkg/café.go` and `Größe`.\n",
			want:    [][]string{{"pkg/café.go", "id//Größe"}},
		},
		{
			name: "asciidoc local anchors give none, other documents do",
			path: "docs/guide.adoc",
			content: "[[setup]]\n== Setup\n\nSee xref:setup[Setup], <<setup>>, xref:other.adoc#sec[O], " +
				"<<more.adoc#s,M>> and xref:plain.adoc[P].\n",
			want: [][]string{{"docs/other.adoc", "docs/more.adoc", "docs/plain.adoc"}},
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
			want:    [][]string{{"id//Body"}},
		},
		{
			name: "each passage owns the mentions in its own range",
			path: "README.md",
			content: "# One\n\nCall `Alpha`. " + strings.Repeat("Prose fills the first section. ", 20) +
				"\n\n# Two\n\nCall `Beta`. " + strings.Repeat("Prose fills the second section. ", 20) + "\n",
			want: [][]string{{"id//Alpha"}, {"id//Beta"}},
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

// An object-store source's indexed root is its key prefix: a relative link
// resolving to a sibling prefix leaves the root and is dropped, in both formats.
// The object key, prefix included, stays the identity path.
//
// spec: doc-code-links / A passage records the code it names
func TestPassageMentionsUnderKeyPrefix(t *testing.T) {
	cases := []struct {
		name, key, content string
		want               [][]string
	}{
		{"markdown", "team/guide.md", "[out](../other/x.go) [in](pkg/y.go)\n", [][]string{{"team/pkg/y.go"}}},
		{"asciidoc", "team/guide.adoc", "link:../other/x.go[out] link:pkg/y.go[in]\n", [][]string{{"team/pkg/y.go"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := passageMentionListsUnder(t, tc.key, "team/", tc.content); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("mentions = %q, want %q", got, tc.want)
			}
		})
	}
}

// A token cut by a hard passage cut belongs to neither passage, so no passage
// records text it does not hold. Each fixture is one paragraph with no
// sentence end, so the splitter cuts it at byte 3500 (the hard max). The token
// is the whole construct: a span with its backticks, a link through its ')',
// a macro through its ']'. The ordinary tokens on either side are kept.
//
// spec: doc-code-links / A passage records the code it names
func TestPassageMentionsAtHardCut(t *testing.T) {
	// "`Before` " is 9 bytes; 3485 filler bytes and a space reach 3495.
	filler := "`Before` " + strings.Repeat("w", 3485) + " "
	// 3476 filler bytes and a space reach 3486.
	adocFiller := "`Before` " + strings.Repeat("w", 3476) + " "
	// 3465 filler bytes and a space reach 3475.
	early := "`Before` " + strings.Repeat("w", 3465) + " "
	crossing := "[" + strings.Repeat("t", 200) + "](pkg/b.go)"
	cases := []struct {
		name, path, content string
		want                [][]string
	}{
		// [a](pkg/a.go) ends at 3488, wholly before the cut; the next link
		// crosses it. The first link's range stops at its own ')'.
		{"a whole link before a crossing one", "README.md", early + "[a](pkg/a.go) " + crossing + " `After`\n",
			[][]string{{"id//Before", "pkg/a.go"}, {"id//After"}}},
		// The crossing link comes first; [c](pkg/c.go) lies wholly after the
		// cut. Its range starts at its own '['.
		{"a whole link after a crossing one", "README.md", filler + crossing + " [c](pkg/c.go) `After`\n",
			[][]string{{"id//Before"}, {"pkg/c.go", "id//After"}}},
		{"code span text crossing", "README.md", filler + "`" + strings.Repeat("a", 200) + "` `After`\n", nil},
		// The text ends at 3500; only the closing backtick is past the cut.
		{"code span closing backtick", "README.md", filler + "`aaaa` `After`\n", nil},
		{"link label crossing", "README.md", filler + "[" + strings.Repeat("t", 200) + "](pkg/cut.go) `After`\n", nil},
		// The label [x] ends at 3498; the destination crosses the cut.
		{"link destination crossing", "README.md", filler + "[x](pkg/cut.go) `After`\n", nil},
		// link:a.go[ ends at 3496; its text and ']' cross the cut.
		{"asciidoc macro text crossing", "guide.adoc", adocFiller + "link:a.go[descriptive] `After`\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := passageMentionLists(t, tc.path, tc.content)
			want := tc.want
			if want == nil {
				want = [][]string{{"id//Before"}, {"id//After"}}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("mentions = %q, want %q", got, want)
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
	if want := []string{"id//Before", "id//After"}; !reflect.DeepEqual(all, want) {
		t.Errorf("mentions across passages = %q, want %q", all, want)
	}
}
