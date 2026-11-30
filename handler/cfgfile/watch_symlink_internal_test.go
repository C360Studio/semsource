package cfgfile

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/testutil"
)

// TestFanOut_ReadsNoLinkThatLeavesTheRoot: the watch path re-reads a changed
// manifest. A path that has become a link out of the root by then is treated
// as gone, a delete carrying no content; a link that stays inside is still
// read.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestFanOut_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, _ := testutil.SymlinkTree(t, "go.mod", "sub/go.mod", "leak/go.mod",
		[]byte("module example.com/app\n\ngo 1.21\n"),
		[]byte("module example.com/"+testutil.OutsideMarker+"\n\ngo 1.21\n"))
	h := New(&Config{Authority: entityid.Authority{Org: "acme", Platform: "test-a1b2c3"}})

	in := make(chan handler.ChangeEvent, 2)
	out := make(chan handler.ChangeEvent, 2)
	in <- handler.ChangeEvent{Path: filepath.Join(root, "leak", "go.mod"), Operation: handler.OperationModify}
	in <- handler.ChangeEvent{Path: filepath.Join(root, "sub", "go.mod"), Operation: handler.OperationModify}
	close(in)
	h.fanOut(context.Background(), root, in, out)
	close(out)

	leaked, inside := <-out, <-out
	if leaked.Operation != handler.OperationDelete || len(leaked.Entities) != 0 || len(leaked.EntityStates) != 0 {
		t.Errorf("outward link event = %s with %d entities and %d states, want delete with none",
			leaked.Operation, len(leaked.Entities), len(leaked.EntityStates))
	}
	if inside.Operation != handler.OperationModify || len(inside.EntityStates) == 0 {
		t.Errorf("inward link event = %s with %d states, want modify with entity states", inside.Operation, len(inside.EntityStates))
	}
}
