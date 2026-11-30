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

// TestIngest_UnfittableKeyIsRefused: an object whose ID cannot fit even
// hashed is skipped as id_too_long, with no state for it, while its neighbour
// is ingested.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIngest_UnfittableKeyIsRefused(t *testing.T) {
	// A 141-byte authority and an 80-byte bucket system leave 24 bytes for
	// the doc instance: "ok.md" fits, and no hashed instance (66 bytes) does.
	authority := entityid.Authority{Org: strings.Repeat("o", 70), Platform: strings.Repeat("p", 71)}
	bucket := strings.Repeat("b", 80)
	long := "reports/" + strings.Repeat("x", 40) + ".md"
	store := newCorpus(t, map[string]string{
		"ok.md": "# Ok\n\nKept.\n",
		long:    "# Long\n\nRefused.\n",
	})
	h := objectstore.New(store, doc.New(doc.WithBodyStore(bodyStore(t), "test-bodies")), authority)

	result, err := h.IngestEntityStates(t.Context(), cfgFor(bucket, ""))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	if len(result.Ingested) != 1 || result.Ingested[0].Key != "ok.md" {
		t.Errorf("ingested %+v, want only ok.md", result.Ingested)
	}
	if counts := result.SkipCounts(); counts["id_too_long"] != 1 {
		t.Errorf("SkipCounts = %v, want one id_too_long", counts)
	}
}
