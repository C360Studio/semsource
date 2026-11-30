package objectstore_test

import (
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	doc "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/objectstore"
)

// TestIngest_PunctuationKeysAreDistinctDocuments: two keys that differ only in
// punctuation are two documents, on ingest and on removal.
//
// spec: entity-identity-safety / Name-derived instance segments use a reversible encoding
func TestIngest_PunctuationKeysAreDistinctDocuments(t *testing.T) {
	const prefix = "acme.test-platform.artifacts.web.doc."
	want := map[string]string{
		"2024.01/r.md": prefix + "2024_2e01_2fr_2emd",
		"2024-01/r.md": prefix + "2024-01_2fr_2emd",
	}
	store := newCorpus(t, map[string]string{
		"2024.01/r.md": "# R\n\nDotted.\n",
		"2024-01/r.md": "# R\n\nDashed.\n",
	})
	h := newHandler(t, store)
	cfg := cfgFor("artifacts", "")

	result, err := h.IngestEntityStates(t.Context(), cfg)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	if len(result.Ingested) != len(want) {
		t.Fatalf("ingested %d objects, want %d", len(result.Ingested), len(want))
	}
	for _, ing := range result.Ingested {
		if got := ing.States[0].ID; got != want[ing.Key] {
			t.Errorf("document %q ID = %q, want %q", ing.Key, got, want[ing.Key])
		}
	}

	store.remove("2024.01/r.md")
	second, err := h.IngestEntityStates(t.Context(), cfg)
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if len(second.Removed) != 1 || second.Removed[0].EntityID != want["2024.01/r.md"] {
		t.Errorf("Removed = %+v, want one removal of %q", second.Removed, want["2024.01/r.md"])
	}
}

// TestIngest_LongKeyUnderTheWidestAuthorityIsHashedNotRefused: under the
// widest authority Validate accepts and an 80-byte bucket system, an object
// key too long to encode is ingested under its hashed ID beside its
// neighbour, its body is written, and nothing is skipped as id_too_long.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngest_LongKeyUnderTheWidestAuthorityIsHashedNotRefused(t *testing.T) {
	// 83 bytes of authority and an 80-byte bucket system leave 82 bytes for
	// the doc instance: "ok.md" fits encoded, the long key's 98-byte encoding
	// does not, and its 66-byte hashed form does.
	authority := entityid.Authority{Org: strings.Repeat("o", entityid.MaxOrgLen), Platform: strings.Repeat("p", entityid.MaxAuthorityPairLen-entityid.MaxOrgLen)}
	bucket := strings.Repeat("b", 80)
	long := "reports/" + strings.Repeat("x", 80) + ".md"
	store := newCorpus(t, map[string]string{
		"ok.md": "# Ok\n\nKept.\n",
		long:    "# Long\n\nHashed.\n",
	})
	bodies := bodyStore(t)
	h := objectstore.New(store, doc.New(doc.WithBodyStore(bodies, "test-bodies")), authority)

	result, err := h.IngestEntityStates(t.Context(), cfgFor(bucket, ""))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	docPrefix := authority.Org + "." + authority.Platform + "." + bucket + ".web.doc."
	ids := map[string]string{}
	for _, ing := range result.Ingested {
		ids[ing.Key] = ing.States[0].ID
		for _, s := range ing.States {
			if len(s.ID) > 256 {
				t.Errorf("ID %q is %d bytes, over the limit", s.ID, len(s.ID))
			}
		}
	}
	if len(ids) != 2 || ids["ok.md"] != docPrefix+"ok_2emd" || !strings.HasPrefix(ids[long], docPrefix+"0h") {
		t.Errorf("ingested %v, want ok.md encoded and %s hashed", ids, long)
	}
	if counts := result.SkipCounts(); counts["id_too_long"] != 0 {
		t.Errorf("SkipCounts = %v, want no id_too_long", counts)
	}
	keys, err := bodies.List(t.Context(), "")
	if err != nil {
		t.Fatalf("List bodies: %v", err)
	}
	var hashedBody bool
	for _, key := range keys {
		if body, _ := bodies.Get(t.Context(), key); strings.Contains(string(body), "Hashed.") {
			hashedBody = true
		}
	}
	if !hashedBody {
		t.Error("the long key's passage body was not written")
	}
}
