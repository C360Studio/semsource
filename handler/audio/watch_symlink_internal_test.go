package audio

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/testutil"
)

// TestEnrichEvent_ReadsNoLinkThatLeavesTheRoot: the watch path re-reads a
// changed file. A path that has become a link out of the root by then is
// treated as gone, a delete carrying no content; a link that stays inside is
// still read.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestEnrichEvent_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, _ := testutil.SymlinkTree(t, "clip.mp3", "alias.mp3", "leak.mp3",
		[]byte("regular audio bytes"), []byte(testutil.OutsideMarker))
	h := New(WithAuthority(entityid.Authority{Org: "acme", Platform: "test-a1b2c3"}))
	enrich := func(name string) handler.ChangeEvent {
		path := filepath.Join(root, name)
		return h.enrichEvent(context.Background(), handler.ChangeEvent{Path: path, Operation: handler.OperationCreate}, root)
	}

	leaked := enrich("leak.mp3")
	if leaked.Operation != handler.OperationDelete || len(leaked.Entities) != 0 || len(leaked.EntityStates) != 0 {
		t.Errorf("outward link event = %s with %d entities and %d states, want delete with none",
			leaked.Operation, len(leaked.Entities), len(leaked.EntityStates))
	}
	if inside := enrich("alias.mp3"); inside.Operation != handler.OperationCreate || len(inside.EntityStates) == 0 {
		t.Errorf("inward link event = %s with %d states, want create with entity states", inside.Operation, len(inside.EntityStates))
	}
}
