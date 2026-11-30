package doc_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	dochandler "github.com/c360studio/semsource/handler/doc"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// factOf returns the object of the first triple with predicate, or nil.
func factOf(state *handler.EntityState, predicate string) any {
	for _, tr := range state.Triples {
		if tr.Predicate == predicate {
			return tr.Object
		}
	}
	return nil
}

// TestIngest_PunctuationPathsAreDistinctDocuments: four paths that the old
// sanitizer folded onto "docs-a-b-md" give four documents, and no passage ID
// is shared between them.
//
// spec: entity-identity-safety / Name-derived instance segments use a reversible encoding
func TestIngest_PunctuationPathsAreDistinctDocuments(t *testing.T) {
	const prefix = "acme.test-platform.fixtures.web."
	want := map[string]struct{ doc, firstPassage string }{
		"docs/a-b.md": {prefix + "doc.docs_2fa-b_2emd", prefix + "chunk.docs_2fa-b_2emd_230000"},
		"docs/a/b.md": {prefix + "doc.docs_2fa_2fb_2emd", prefix + "chunk.docs_2fa_2fb_2emd_230000"},
		"docs/a.b.md": {prefix + "doc.docs_2fa_2eb_2emd", prefix + "chunk.docs_2fa_2eb_2emd_230000"},
		"docs/a b.md": {prefix + "doc.docs_2fa_20b_2emd", prefix + "chunk.docs_2fa_20b_2emd_230000"},
	}
	dir := t.TempDir()
	for p := range want {
		writeDocAt(t, dir, p, "# Title\n\nFirst passage body.\n")
	}

	states, err := seamHandler(t).IngestEntityStates(context.Background(),
		sourceConfig{typ: "docs", path: dir}, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}

	docs := make(map[string]string)
	passageOwner := make(map[string]string)
	for _, s := range states {
		filePath, _ := factOf(s, source.DocFilePath).(string)
		switch factOf(s, source.DocType) {
		case "document":
			docs[filePath] = s.ID
		case "passage":
			if owner, dup := passageOwner[s.ID]; dup {
				t.Errorf("passage ID %q shared by %q and %q", s.ID, owner, filePath)
			}
			passageOwner[s.ID] = filePath
			if factOf(s, source.DocChunkIndex) == 0 && s.ID != want[filePath].firstPassage {
				t.Errorf("first passage of %q = %q, want %q", filePath, s.ID, want[filePath].firstPassage)
			}
		}
	}
	for p, w := range want {
		if docs[p] != w.doc {
			t.Errorf("document %q ID = %q, want %q", p, docs[p], w.doc)
		}
	}
	if len(docs) != len(want) {
		t.Errorf("got %d documents %v, want %d", len(docs), docs, len(want))
	}
}

// maxAuthority is an org/platform pair at the 141-byte authority budget.
// With an 80-byte system the doc prefix is 232 bytes and the chunk prefix 234,
// so the 66-byte hashed instance can never fit.
var maxAuthority = entityid.Authority{Org: strings.Repeat("o", 70), Platform: strings.Repeat("p", 71)}

// maxSystem is a system at the 80-byte system-slug cap.
var maxSystem = strings.Repeat("f", 80)

// TestIngestContent_RefusesIDsThatCannotFit: a document whose parent or any
// passage ID cannot fit even hashed is refused whole: no state is returned and
// no passage body is written.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngestContent_RefusesIDsThatCannotFit(t *testing.T) {
	tests := []struct{ name, path string }{
		// Encoded doc instance is 52 bytes: 232 + 52 > 256, and 232 + 66 > 256.
		{"neither parent nor passage fits", "docs/" + strings.Repeat("x", 40) + ".md"},
		// "abcdefghijklmnopqrs_2emd" is 24 bytes: the parent ID is exactly 256
		// and fits, but the passage instance adds "_230000" and its hashed form
		// is 300 bytes.
		{"parent fits exactly, passage does not", "abcdefghijklmnopqrs.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newMemStore()
			h := dochandler.New(dochandler.WithBodyStore(store, bodyStoreInstance))
			states, err := h.IngestContentEntityStates(context.Background(),
				[]byte("# Title\n\nA passage body.\n"), tt.path, maxSystem, maxAuthority, time.Now())
			if !errors.Is(err, entityid.ErrInstanceTooLong) {
				t.Errorf("error = %v, want ErrInstanceTooLong", err)
			}
			if len(states) != 0 {
				t.Errorf("returned %d states for a refused document", len(states))
			}
			if keys, _ := store.List(context.Background(), ""); len(keys) != 0 {
				t.Errorf("wrote %d passage bodies for a refused document", len(keys))
			}
		})
	}
}

// TestIngest_RefusedDocumentIsCountedAndSkipped: the walk refuses the one
// document whose ID cannot fit, counts it, and still ingests its neighbour.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngest_RefusedDocumentIsCountedAndSkipped(t *testing.T) {
	long := "docs/" + strings.Repeat("x", 40) + ".md"
	dir := t.TempDir()
	writeDocAt(t, dir, "ok.md", "# Ok\n\nKept body.\n")
	writeDocAt(t, dir, long, "# Long\n\nRefused body.\n")

	store := newMemStore()
	h := dochandler.New(dochandler.WithBodyStore(store, bodyStoreInstance), dochandler.WithProject(maxSystem))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "docs", path: dir}, maxAuthority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}

	wantDoc := maxAuthority.Org + "." + maxAuthority.Platform + "." + maxSystem + ".web.doc.ok_2emd"
	var docs []string
	for _, s := range states {
		if factOf(s, source.DocFilePath) == long {
			t.Errorf("published %q for the refused document", s.ID)
		}
		if factOf(s, source.DocType) == "document" {
			docs = append(docs, s.ID)
		}
	}
	if len(docs) != 1 || docs[0] != wantDoc {
		t.Errorf("documents = %v, want [%s]", docs, wantDoc)
	}
	for _, key := range mustList(t, store) {
		if body, _ := store.Get(context.Background(), key); strings.Contains(string(body), "Refused") {
			t.Errorf("wrote the refused document's body under %q", key)
		}
	}
	if got := h.RefusedCount(); got != 1 {
		t.Errorf("RefusedCount = %d, want 1", got)
	}
}

func mustList(t *testing.T, store *memStore) []string {
	t.Helper()
	keys, err := store.List(context.Background(), "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return keys
}

// TestIngestContent_LongPathsAreHashedNotTruncated: two paths sharing their
// first 300 bytes get the reserved hashed form, distinct and within the limit;
// a path whose encoded ID is exactly the limit keeps the encoded instance.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngestContent_LongPathsAreHashedNotTruncated(t *testing.T) {
	const prefix = "acme.test-platform.fixtures.web.doc."
	shared := strings.Repeat("abcdefghi/", 30)
	// 215 'a' + "_2emd" is a 220-byte instance after the 36-byte prefix.
	exact := strings.Repeat("a", 215) + ".md"
	tests := []struct{ path, wantID string }{
		// SHA-256 of each path, from `shasum -a 256`.
		{shared + "one.md", prefix + "0h9141ee2877875bf6e16d72ed200dec075a0b9f1f8c2f431d11746f7430c171b6"},
		{shared + "two.md", prefix + "0h4977935a094542a258f5f84f611498d3b1cecce4204da2e4b0b4b1f07266f0f3"},
		{exact, prefix + strings.Repeat("a", 215) + "_2emd"},
	}
	h := seamHandler(t)
	for _, tt := range tests {
		states, err := h.IngestContentEntityStates(context.Background(),
			[]byte("# Title\n\nA passage body.\n"), tt.path, seamProject, testAuthority("acme"), time.Now())
		if err != nil {
			t.Fatalf("IngestContentEntityStates(%.20q...): %v", tt.path, err)
		}
		if got := states[0].ID; got != tt.wantID {
			t.Errorf("document ID = %q, want %q", got, tt.wantID)
		}
		for _, s := range states {
			if len(s.ID) > 256 {
				t.Errorf("ID %q is %d bytes, over the limit", s.ID, len(s.ID))
			}
		}
	}
	if len(tests[2].wantID) != 256 {
		t.Fatalf("fixture: exact-limit ID is %d bytes, want 256", len(tests[2].wantID))
	}
}
