package doc_test

import (
	"context"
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

// maxAuthority is the widest org/platform pair Validate accepts. With an
// 80-byte system the doc prefix is 174 bytes and the chunk prefix 176, so the
// 66-byte hashed instance always fits (#516).
var maxAuthority = entityid.Authority{Org: strings.Repeat("o", entityid.MaxOrgLen), Platform: strings.Repeat("p", entityid.MaxAuthorityPairLen-entityid.MaxOrgLen)}

// maxSystem is a system at the 80-byte system-slug cap.
var maxSystem = strings.Repeat("f", 80)

// TestIngestContent_LongNamesUnderTheWidestAuthorityAreHashedNotRefused: under
// the widest authority and system, a document whose parent or passage ID is too
// long to encode is published with that ID hashed, every ID within the limit,
// and every passage body written.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngestContent_LongNamesUnderTheWidestAuthorityAreHashedNotRefused(t *testing.T) {
	docPrefix := maxAuthority.Org + "." + maxAuthority.Platform + "." + maxSystem + ".web.doc."
	chunkPrefix := maxAuthority.Org + "." + maxAuthority.Platform + "." + maxSystem + ".web.chunk."
	exact := strings.Repeat("a", 77) + ".md"
	tests := []struct{ name, path, wantDoc string }{
		// The encoded doc instance is 92 bytes: 174 + 92 > 256, so both the
		// parent and its passage are hashed.
		{"neither parent nor passage fits encoded", "docs/" + strings.Repeat("x", 80) + ".md", docPrefix + "0h"},
		// The encoded instance is 82 bytes, so the parent ID is exactly 256
		// and keeps it; the passage adds "_230000" and is hashed.
		{"parent fits exactly, passage does not", exact, docPrefix + strings.Repeat("a", 77) + "_2emd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newMemStore()
			h := dochandler.New(dochandler.WithBodyStore(store, bodyStoreInstance))
			states, err := h.IngestContentEntityStates(context.Background(),
				[]byte("# Title\n\nA passage body.\n"), tt.path, maxSystem, maxAuthority, time.Now())
			if err != nil {
				t.Fatalf("IngestContentEntityStates: %v", err)
			}
			if len(states) < 2 {
				t.Fatalf("returned %d states, want the document and its passages", len(states))
			}
			if got := states[0].ID; !strings.HasPrefix(got, tt.wantDoc) {
				t.Errorf("document ID = %q, want prefix %q", got, tt.wantDoc)
			}
			for _, s := range states {
				if len(s.ID) > 256 {
					t.Errorf("ID %q is %d bytes, over the limit", s.ID, len(s.ID))
				}
			}
			for _, s := range states[1:] {
				if !strings.HasPrefix(s.ID, chunkPrefix+"0h") {
					t.Errorf("passage ID = %q, want the hashed form", s.ID)
				}
			}
			if keys := mustList(t, store); len(keys) != len(states)-1 {
				t.Errorf("wrote %d passage bodies, want %d", len(keys), len(states)-1)
			}
		})
	}
	if got := len(docPrefix) + len(strings.Repeat("a", 77)+"_2emd"); got != 256 {
		t.Fatalf("fixture: exact-limit ID is %d bytes, want 256", got)
	}
}

// TestIngest_LongDocumentUnderTheWidestAuthorityIsHashedNotRefused: the walk
// publishes a document too long to encode under its hashed ID beside its
// neighbour, writes its body, and counts no refusal.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngest_LongDocumentUnderTheWidestAuthorityIsHashedNotRefused(t *testing.T) {
	long := "docs/" + strings.Repeat("x", 80) + ".md"
	dir := t.TempDir()
	writeDocAt(t, dir, "ok.md", "# Ok\n\nKept body.\n")
	writeDocAt(t, dir, long, "# Long\n\nHashed body.\n")

	store := newMemStore()
	h := dochandler.New(dochandler.WithBodyStore(store, bodyStoreInstance), dochandler.WithProject(maxSystem))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "docs", path: dir}, maxAuthority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}

	docPrefix := maxAuthority.Org + "." + maxAuthority.Platform + "." + maxSystem + ".web.doc."
	docs := map[any]string{}
	for _, s := range states {
		if len(s.ID) > 256 {
			t.Errorf("ID %q is %d bytes, over the limit", s.ID, len(s.ID))
		}
		if factOf(s, source.DocType) == "document" {
			docs[factOf(s, source.DocFilePath)] = s.ID
		}
	}
	if len(docs) != 2 || docs["ok.md"] != docPrefix+"ok_2emd" || !strings.HasPrefix(docs[long], docPrefix+"0h") {
		t.Errorf("documents = %v, want ok.md encoded and %s hashed", docs, long)
	}
	var hashedBody bool
	for _, key := range mustList(t, store) {
		if body, _ := store.Get(context.Background(), key); strings.Contains(string(body), "Hashed body") {
			hashedBody = true
		}
	}
	if !hashedBody {
		t.Error("the long document's passage body was not written")
	}
	if got := h.RefusedCount(); got != 0 {
		t.Errorf("RefusedCount = %d, want 0", got)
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
