package doc

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// maxBody is the passage limit the spec states, written out rather than read
// from defaultBounds: 4,000 embedded characters less the title's room.
const maxBody = 3500

// target is the size prose is divided at.
const target = 1500

func boundedPassages(t *testing.T, content string) []passage {
	t.Helper()
	assertTiles(t, []byte(content))
	ps := splitPassages([]byte(content), formatMarkdown)
	for _, p := range ps {
		if len(p.Body) > maxBody {
			t.Errorf("passage %d is %d bytes, over %d", p.Ordinal, len(p.Body), maxBody)
		}
		if !utf8.ValidString(p.Body) {
			t.Errorf("passage %d cuts a multi-byte character", p.Ordinal)
		}
	}
	return ps
}

// Prose beside a fenced block is divided at the target size, as it is in a
// section with no block. Only a passage holding a fence may be larger. The
// blank line ending a block stays with its last sentence rather than becoming a
// passage of its own, so it is not counted: 9,000 bytes of 30-byte sentences
// end exactly on a 1,500-byte cut and leave " \n\n" on the last one.
//
// spec: doc-passage-chunking / Every byte of an ingested document is retrievable
func TestProseBesideAFenceIsBounded(t *testing.T) {
	prose := strings.Repeat("A sentence of ordinary prose. ", 300) // 9,000 bytes, one paragraph
	paragraphs := strings.Repeat(strings.Repeat("A short paragraph. ", 10)+"\n\n", 48)
	sh := "```sh\nsemsource init\nsemsource run\n```\n"
	kv := "```sh\nNATS_URL=a\nLOG_LEVEL=b\nC360_PORT=c\n```\n"
	for name, body := range map[string]string{
		"prose before a fence":         prose + "\n\n" + sh,
		"prose after a fence":          sh + "\n" + prose + "\n",
		"prose around key/value lines": prose + "\n\n" + kv + "\n" + prose + "\n",
		"paragraphs around a fence":    paragraphs + sh + "\n" + paragraphs,
	} {
		t.Run(name, func(t *testing.T) {
			for _, p := range boundedPassages(t, "# Section\n\n"+body) {
				if n := len(strings.TrimRight(p.Body, " \n")); n > target {
					t.Errorf("passage %d is %d bytes, over the %d target", p.Ordinal, n, target)
				}
			}
		})
	}
}

// A fence over the maximum is cut on the same lines with and without prose
// beside it, and one under it stays whole both ways.
//
// spec: doc-passage-chunking / Splitting is deterministic and respects document structure
func TestOversizedFenceIsCutTheSameBesideProse(t *testing.T) {
	prose := strings.Repeat("Surrounding prose above the floor. ", 20) + "\n\n"
	for _, tc := range []struct {
		name   string
		lines  int // of 20 bytes
		pieces []int
	}{
		// 6 + 148*20 + 4 = 2,970 bytes.
		{"under the maximum", 148, []int{2970}},
		// 6 + 174*20 = 3,486, and one line more is 3,506. Then 175 lines are
		// 3,500 exactly. 400 - 174 - 175 = 51 lines and the closing fence.
		{"over the maximum", 400, []int{3486, 3500, 1024}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("```go\n")
			for i := range tc.lines {
				fmt.Fprintf(&b, "line %04d 123456789\n", i)
			}
			b.WriteString("```\n")
			for where, content := range map[string]string{
				"alone":        b.String(),
				"beside prose": "# Section\n\n" + prose + b.String(),
			} {
				var got []int
				for _, p := range boundedPassages(t, content) {
					if strings.Contains(p.Body, "line ") {
						got = append(got, len(p.Body))
					}
				}
				if fmt.Sprint(got) != fmt.Sprint(tc.pieces) {
					t.Errorf("%s: fence pieces = %v bytes, want %v", where, got, tc.pieces)
				}
			}
		})
	}
}

// Prose may touch a fence with no blank line between them. The prose is still
// cut on sentences, and a fence that fits the maximum is still whole.
//
// spec: doc-passage-chunking / Every byte of an ingested document is retrievable
// spec: doc-passage-chunking / Splitting is deterministic and respects document structure
func TestProseTouchingAFence(t *testing.T) {
	// 2,561 bytes. The last sentence end at or under 1,500 is 92*16 + 15 =
	// 1,487, so alone it is cut into 1,487 and 1,074.
	p := strings.Repeat("Ordinary prose. ", 160) + "\n"
	f := "```go\n" + strings.Repeat("x := 1\n", 400) + "```\n" // 2,810 bytes
	kv := "```sh\nA_X=1\nB_X=1\nC_X=1\n```\n"                  // 6, then 6 a group, then 4
	for _, tc := range []struct {
		name, content string
		want          []int
	}{
		{"prose alone", p, []int{1487, 1074}},
		{"prose then fence", p + f, []int{1487, 1074, 2810}},
		{"fence then prose", f + p, []int{2810, 1487, 1074}},
		{"prose on both sides", p + f + p, []int{1487, 1074, 2810, 1487, 1074}},
		{"prose then settings", p + kv, []int{1487, 1074, 6, 6, 6, 6, 4}},
		{"settings then prose", kv + p, []int{6, 6, 6, 6, 4, 1487, 1074}},
		{"fence then fence", f + f, []int{2810, 2810}},
		// A lead-in under the 400-byte floor stays with its fence while both
		// fit: 10 + 2,810. With a 3,499-byte fence they do not: 6 + 3,489 + 4.
		{"short lead-in", "Run this:\n" + f, []int{2820}},
		{"short lead-in that does not fit", "Run this:\n```go\n" + strings.Repeat("x", 3488) + "\n```\n", []int{10, 3499}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []int
			for _, p := range boundedPassages(t, tc.content) {
				got = append(got, len(p.Body))
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("passages = %v bytes, want %v", got, tc.want)
			}
		})
	}
}

// A fence may show another fence. Its marker's character, length and what
// follows it say whether a line closes the block, so a block that fits stays
// whole and the headings it shows are not sections.
//
// spec: doc-passage-chunking / Splitting is deterministic and respects document structure
func TestFenceShowingAFenceIsOneBlock(t *testing.T) {
	code := strings.Repeat("x := 1\n", 400) // 2,800 bytes
	for name, fence := range map[string]string{
		"tildes around backticks":       "~~~~markdown\n```go\n# Shown\n" + code + "```\n~~~~\n",
		"longer backticks":              "````markdown\n```go\n# Shown\n" + code + "```\n````\n",
		"same marker with text after":   "```text\n```go\n# Shown\n" + code + "```\n",
		"marker indented past the open": "```text\n    ```\n# Shown\n" + code + "```\n",
		"backticks around tildes":       "```text\n~~~\n# Shown\n" + code + "```\n",
		"closed by a longer marker":     "```text\n# Shown\n" + code + "`````\n",
		"closing marker with blanks":    "```text\n# Shown\n" + code + "```  \t\n",
		"indented in a list":            "  ```text\n# Shown\n" + code + "    ```\n",
	} {
		t.Run(name, func(t *testing.T) {
			content := fence + "# After\n\nText.\n"
			for _, f := range []docFormat{formatMarkdown, formatASCIIDoc} {
				if f == formatASCIIDoc {
					content = strings.ReplaceAll(content, "# ", "= ")
				}
				ps := splitPassages([]byte(content), f)
				if len(ps) != 2 || len(ps[0].Body) != len(fence) || ps[0].Heading != "" || ps[1].Heading != "After" {
					var got []string
					for _, p := range ps {
						got = append(got, fmt.Sprintf("%q %d bytes", p.Heading, len(p.Body)))
					}
					t.Errorf("format %d: passages = %v, want the %d-byte fence, then After", f, got, len(fence))
				}
			}
		})
	}
}

// Lines that look like a fence marker and are not one, and a fence never
// closed, against the sections that follow.
//
// spec: doc-passage-chunking / Heading recognition covers every ingested markup format
func TestFenceMarkersAndHeadings(t *testing.T) {
	pad := strings.Repeat("Plain prose here. ", 30) // over the floor, so sections do not merge
	for _, tc := range []struct {
		name, content string
		want          []string
	}{
		{"inline code span at the line start", "# A\n\n```run``` starts it. " + pad + "\n\n# B\n\n" + pad, []string{"A", "B"}},
		{"two markers are not a fence", "# A\n\n``\n" + pad + "\n\n# B\n\n" + pad, []string{"A", "B"}},
		{"unclosed fence runs to the end", "# A\n\n" + pad + "\n\n```\n# B\n\n" + pad, []string{"A"}},
		{"a shorter marker does not close", "# A\n\n" + pad + "\n\n````\n```\n# B\n\n" + pad, []string{"A"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, p := range boundedPassages(t, tc.content) {
				if len(got) == 0 || got[len(got)-1] != p.Heading {
					got = append(got, p.Heading)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("headings = %q, want %q", got, tc.want)
			}
		})
	}
}

// Whether a fenced block is a list of settings depends on its own lines, not on
// the prose touching it: five lines of prose and three settings are 3 of 8
// lines, under the 60% share, but the block itself is all settings.
//
// spec: doc-passage-chunking / Splitting is deterministic and respects document structure
func TestSettingsTouchedByProseAreDivided(t *testing.T) {
	// A marker shown inside the block is one of its lines: three settings of
	// six lines are under the share.
	shown := "~~~~\n```sh\nA_X=1\nB_X=1\nC_X=1\n```\necho\n~~~~\n"
	if ps := boundedPassages(t, shown); len(ps) != 1 {
		t.Errorf("a block showing settings in a fence = %d passages, want 1", len(ps))
	}

	prose := strings.Repeat("A wrapped line of prose\n", 5)
	var got []string
	for _, p := range boundedPassages(t, prose+"```sh\nA_X=1\nB_X=1\nC_X=1\n```\n") {
		got = append(got, p.Body)
	}
	want := []string{prose + "```sh\n", "A_X=1\n", "B_X=1\n", "C_X=1\n", "```\n"}
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Errorf("passages = %q\nwant %q", got, want)
	}
}

// One line longer than the maximum is cut, never inside a character: "語" is
// three bytes and 3,500 is not a multiple of three.
//
// spec: doc-passage-chunking / Every byte of an ingested document is retrievable
func TestOverlongFencedLineIsCut(t *testing.T) {
	line := strings.Repeat("語", 3000)
	ps := boundedPassages(t, "```\nshort\n"+line+"\nlast\n```\n")
	// "```\nshort\n" | 3,498 | 3,498 | the remaining 2,004, "\nlast\n```\n".
	var got []int
	for _, p := range ps {
		got = append(got, len(p.Body))
	}
	if want := []int{10, 3498, 3498, 2014}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("pieces = %v bytes, want %v", got, want)
	}
}

// A comment or blank line between two key groups goes with the group after it.
//
// spec: doc-passage-chunking / Splitting is deterministic and respects document structure
func TestCommentBetweenKeyGroupsIsKept(t *testing.T) {
	var got []string
	for _, p := range boundedPassages(t, "```sh\nNATS_URL=a\n# verbosity\nLOG_LEVEL=b\n\nC360_PORT=c\n# end\n```\n") {
		got = append(got, p.Body)
	}
	want := []string{"```sh\n", "NATS_URL=a\n", "# verbosity\nLOG_LEVEL=b\n", "\nC360_PORT=c\n", "# end\n```\n"}
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Errorf("passages = %q\nwant %q", got, want)
	}
}

// FuzzSplitIsBounded: for any document, the passages tile it and none is over
// the maximum, and a fenced block that fits the maximum is in one passage unless
// it holds settings. Small bounds put short inputs on both sides of every limit. Each
// byte of plan adds one piece of a document, so inputs mix headings, prose,
// fences, settings and over-long lines; raw adds arbitrary bytes.
//
// spec: doc-passage-chunking / Every byte of an ingested document is retrievable
// spec: doc-passage-chunking / Splitting is deterministic and respects document structure
func FuzzSplitIsBounded(f *testing.F) {
	pieces := []string{
		"# Heading\n", "\n", "Short prose. ", "word word word word word word word word word word word\n",
		"```\n", "A_X=1\n", "B_X=2\n", "C_X=3\n", "# comment\n", strings.Repeat("語", 40) + "\n", "code line\n", "   \n",
	}
	// Whole fenced blocks, each showing marker lines that do not close it.
	blocks := []string{
		"~~~~md\n```go\ncode line\n```\n~~~~\n",
		"````\n```\ncode line\n\n```\n````\n",
		"```\n```go\n# Shown\n```\n",
		"~~~\n```\n~~~~~\n",
		"```\n    ```\ncode line code line code line code line code line\n``` \n",
		"  ```\n~~~\n   ```\n",
	}
	f.Add([]byte{3, 3, 12, 3, 13, 14, 15, 1, 16, 17, 0, 12}, "")
	f.Add([]byte{0, 1, 3, 3, 3, 1, 4, 10, 4, 1, 3, 3, 3}, "")
	f.Add([]byte{0, 1, 3, 3, 1, 4, 5, 8, 6, 1, 7, 9, 4, 1, 3, 3}, "")
	f.Add([]byte{3, 3, 4, 10, 10, 4, 3, 3}, "")
	f.Add([]byte{4, 10, 10, 10, 10, 10, 4, 4, 10, 10, 10, 10, 10, 4}, "")
	f.Add([]byte{4, 9, 9, 4}, "\x80\x80\x80")
	f.Add([]byte{3}, strings.Repeat("\x80", 200))
	f.Fuzz(func(t *testing.T, plan []byte, raw string) {
		var b strings.Builder
		// whole holds the span of each closed fenced block that must not be
		// cut, taken from the plan and not from the splitter.
		var whole [][2]int
		open, settings := -1, false
		lineStart := true
		for _, i := range plan {
			n := int(i) % (len(pieces) + len(blocks))
			if n >= len(pieces) {
				// Inside an open block these lines could close it, so none is added.
				if block := blocks[n-len(pieces)]; open < 0 && lineStart {
					whole = append(whole, [2]int{b.Len(), b.Len() + len(block)})
					b.WriteString(block)
				}
				continue
			}
			piece := pieces[n]
			if piece == "```\n" && lineStart {
				if open < 0 {
					open, settings = b.Len(), false
				} else {
					if end := b.Len() + len(piece); !settings && end-open <= 100 {
						whole = append(whole, [2]int{open, end})
					}
					open = -1
				}
			}
			settings = settings || strings.Contains(piece, "=")
			b.WriteString(piece)
			lineStart = strings.HasSuffix(piece, "\n")
		}
		b.WriteString(raw)
		content := b.String()
		for _, format := range []docFormat{formatMarkdown, formatASCIIDoc} {
			end := 0
			uncut := 0
			for _, p := range splitPassagesBounded([]byte(content), passageBounds{ceiling: 60, floor: 20, hardMax: 100}, format) {
				if p.Start != end || p.End <= p.Start || p.Body != content[p.Start:p.End] {
					t.Fatalf("passage %d spans [%d,%d) after %d in %q", p.Ordinal, p.Start, p.End, end, content)
				}
				if p.End-p.Start > 100 {
					t.Fatalf("passage %d is %d bytes in %q", p.Ordinal, p.End-p.Start, content)
				}
				end = p.End
				for _, w := range whole {
					if p.Start <= w[0] && w[1] <= p.End {
						uncut++
					}
				}
			}
			if uncut != len(whole) {
				t.Fatalf("%d of %d fenced blocks that fit are whole in %q", uncut, len(whole), content)
			}
			if end != len(content) {
				t.Fatalf("passages end at %d of %d in %q", end, len(content), content)
			}
		}
	})
}
