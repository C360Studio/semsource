package supersession

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// mediaEntity builds an enumerated media EntityState carrying the
// root-relative media path, optionally already marked stale.
func mediaEntity(id, path string, marked bool) gtypes.EntityState {
	tr := []message.Triple{{Subject: id, Predicate: source.MediaFilePath, Object: path}}
	if marked {
		tr = append(tr, message.Triple{Subject: id, Predicate: source.EntityLifecycleStale, Object: graph.LifecycleReasonFileDeleted})
	}
	return gtypes.EntityState{ID: id, Triples: tr}
}

// spec: entity-staleness / Media entities go stale with their file
func TestPathOfReadsTheMediaFilePath(t *testing.T) {
	if p, ok := pathOf(mediaEntity("x", "img/a.png", false).Triples); !ok || p != "img/a.png" {
		t.Errorf("pathOf(media) = (%q,%v), want (img/a.png,true)", p, ok)
	}
}

// A media path is root-relative, so the pass joins it to the request's root:
// deleting img/a.png marks its entity, and re-creating it clears the mark.
// spec: entity-staleness / Media entities go stale with their file
func TestLifecyclePassMarksADeletedMediaFileAndClearsARecreatedOne(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "img", "a.png")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	stat, err := livenessOracle(graph.LifecycleRunRequest{RootPath: root, Owner: "image-source/abc"})
	if err != nil {
		t.Fatal(err)
	}
	const id = "acme.p.photos.media.image.img_2fa_2epng"

	// Deleted (never written here): the live entity is marked.
	toMark, toClear, _ := decideLifecycleActions([]gtypes.EntityState{mediaEntity(id, "img/a.png", false)},
		graph.LifecycleReasonFileDeleted, stat)
	if len(toMark) != 1 || toMark[0].Subject != id || len(toClear) != 0 {
		t.Fatalf("after delete: marked %v, cleared %v; want %s marked", toMark, toClear, id)
	}

	// Re-created: the marked entity is cleared.
	if err := os.WriteFile(file, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	toMark, toClear, _ = decideLifecycleActions([]gtypes.EntityState{mediaEntity(id, "img/a.png", true)},
		graph.LifecycleReasonFileDeleted, stat)
	if len(toMark) != 0 || !reflect.DeepEqual(toClear, []string{id}) {
		t.Errorf("after re-create: marked %v, cleared %v; want %s cleared", toMark, toClear, id)
	}
}
