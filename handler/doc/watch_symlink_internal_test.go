package doc

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/testutil"
)

// TestEnrichEvent_ReadsNoLinkThatLeavesTheRoot: the watch path re-reads a
// changed document. A path that has become a link out of the root by then is
// treated as gone, a delete carrying no content; a link that stays inside is
// still read.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestEnrichEvent_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, _ := testutil.SymlinkTree(t, "guide.md", "alias.md", "leak.md",
		[]byte("# Guide\n\nguide body\n"), []byte(testutil.OutsideMarker))
	authority := entityid.Authority{Org: "acme", Platform: "test-a1b2c3"}
	h := New(WithBodyStore(nopStore{}, "objectstore"))
	enrich := func(name string) handler.ChangeEvent {
		ev := handler.ChangeEvent{Path: filepath.Join(root, name), Operation: handler.OperationCreate}
		return h.enrichEvent(context.Background(), ev, root, authority)
	}

	leaked := enrich("leak.md")
	if leaked.Operation != handler.OperationDelete || len(leaked.EntityStates) != 0 {
		t.Errorf("outward link event = %s with %d states, want delete with none", leaked.Operation, len(leaked.EntityStates))
	}
	if inside := enrich("alias.md"); inside.Operation != handler.OperationCreate || len(inside.EntityStates) == 0 {
		t.Errorf("inward link event = %s with %d states, want create with entity states", inside.Operation, len(inside.EntityStates))
	}
}
