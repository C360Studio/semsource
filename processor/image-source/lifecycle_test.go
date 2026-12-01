package imagesource

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Every published image, from the seed and from a watch change, names its
// root's lifecycle owner, so a pass over that root can judge it.
// spec: entity-staleness / Media entities go stale with their file
func TestImageSourceEveryPublishedEntityCarriesTheOwner(t *testing.T) {
	f := newReconcileFixture(t)
	f.writeImage("a.png")
	f.seed()
	f.watch()
	f.watchWrite("b.png")

	owner := source.EntityLifecycleOwner + "=" + graph.LifecycleOwner("image-source", f.dir)
	published := f.stream.groupStatements(t)
	if len(published) != 2 {
		t.Fatalf("published %d subjects, want a.png and b.png", len(published))
	}
	for subject, stmts := range published {
		if !slices.Contains(stmts, owner) {
			t.Errorf("%s carries no %s", subject, owner)
		}
	}
}

// A watch delete or create triggers a pass for the root holding the file; a
// plain modify does not, since the file is still there.
// spec: entity-staleness / Media entities go stale with their file
func TestImageSourceTriggersThePassOnDeleteAndCreate(t *testing.T) {
	f := newReconcileFixture(t)
	want := graph.LifecycleRunRequest{
		Org: "acme", Systems: []string{filepath.Base(f.dir)}, RootPath: f.dir,
		Reason: graph.LifecycleReasonFileDeleted, Owner: graph.LifecycleOwner("image-source", f.dir),
	}
	path := filepath.Join(f.dir, "img", "a.png")
	for _, tc := range []struct {
		op   handler.ChangeOperation
		want []graph.LifecycleRunRequest
	}{
		{handler.OperationDelete, []graph.LifecycleRunRequest{want}},
		{handler.OperationCreate, []graph.LifecycleRunRequest{want}},
		{handler.OperationModify, nil},
	} {
		f.c.handleChangeEvent(f.ctx, handler.ChangeEvent{Path: path, Operation: tc.op})
		ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
		err := f.c.workers.Wait(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if got := f.triggers.take(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: triggered %+v, want %+v", tc.op, got, tc.want)
		}
	}
}
