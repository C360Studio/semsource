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
const target = 2000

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
// section with no block. Only a passage holding a fence may be larger.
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
				if len(p.Body) > target {
					t.Errorf("passage %d is %d bytes, over the %d target", p.Ordinal, len(p.Body), target)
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
// the maximum. Small bounds put short inputs on both sides of every limit. Each
// byte of plan adds one piece of a document, so inputs mix headings, prose,
// fences, settings and over-long lines; raw adds arbitrary bytes.
//
// spec: doc-passage-chunking / Every byte of an ingested document is retrievable
func FuzzSplitIsBounded(f *testing.F) {
	pieces := []string{
		"# Heading\n", "\n", "Short prose. ", "word word word word word word word word word word word\n",
		"```\n", "A_X=1\n", "B_X=2\n", "C_X=3\n", "# comment\n", strings.Repeat("語", 40) + "\n", "code line\n", "   \n",
	}
	f.Add([]byte{0, 1, 3, 3, 3, 1, 4, 10, 4, 1, 3, 3, 3}, "")
	f.Add([]byte{0, 1, 3, 3, 1, 4, 5, 8, 6, 1, 7, 9, 4, 1, 3, 3}, "")
	f.Add([]byte{4, 9, 9, 4}, "\x80\x80\x80")
	f.Add([]byte{3}, strings.Repeat("\x80", 200))
	f.Fuzz(func(t *testing.T, plan []byte, raw string) {
		var b strings.Builder
		for _, i := range plan {
			b.WriteString(pieces[int(i)%len(pieces)])
		}
		b.WriteString(raw)
		content := b.String()
		for _, format := range []docFormat{formatMarkdown, formatASCIIDoc} {
			end := 0
			for _, p := range splitPassagesBounded([]byte(content), passageBounds{ceiling: 60, floor: 20, hardMax: 100}, format) {
				if p.Start != end || p.End <= p.Start || p.Body != content[p.Start:p.End] {
					t.Fatalf("passage %d spans [%d,%d) after %d in %q", p.Ordinal, p.Start, p.End, end, content)
				}
				if p.End-p.Start > 100 {
					t.Fatalf("passage %d is %d bytes in %q", p.Ordinal, p.End-p.Start, content)
				}
				end = p.End
			}
			if end != len(content) {
				t.Fatalf("passages end at %d of %d in %q", end, len(content), content)
			}
		}
	})
}
