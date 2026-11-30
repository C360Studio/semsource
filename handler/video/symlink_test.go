package video_test

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/c360studio/semsource/handler"
	videohandler "github.com/c360studio/semsource/handler/video"
	"github.com/c360studio/semsource/internal/testutil"
)

// TestVideoIngest_ReadsNoLinkThatLeavesTheRoot: a link to a file outside the
// root is skipped unread and counted once per pass; a link that stays inside
// is read under its own path; a root reached through a link is ingested.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestVideoIngest_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, via := testutil.SymlinkTree(t, "clip.mp4", "alias.mp4", "leak.mp4",
		[]byte("regular video bytes"), []byte(testutil.OutsideMarker))
	logger, logs := testutil.NewLogRecorder()
	h := videohandler.New(videohandler.WithLogger(logger))
	ctx := context.Background()

	states, err := h.IngestEntityStates(ctx, sourceConfig{typ: handler.SourceTypeVideo, path: root}, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	testutil.AssertNothingFromOutside(t, states, "leak.mp4")

	filePaths := func(dir string) []string {
		t.Helper()
		raw, err := h.Ingest(ctx, sourceConfig{typ: handler.SourceTypeVideo, path: dir})
		if err != nil {
			t.Fatalf("Ingest(%s): %v", dir, err)
		}
		testutil.AssertNothingFromOutside(t, raw, "leak.mp4")
		var paths []string
		for _, e := range raw {
			if p, ok := e.Properties["file_path"].(string); ok {
				paths = append(paths, p)
			}
		}
		sort.Strings(paths)
		return paths
	}
	want := []string{"alias.mp4", "clip.mp4"}
	if got := filePaths(root); !reflect.DeepEqual(got, want) {
		t.Errorf("file paths = %q, want %q", got, want)
	}
	if got := filePaths(via); !reflect.DeepEqual(got, want) {
		t.Errorf("file paths through a linked root = %q, want %q", got, want)
	}

	wantReports := []map[string]string{
		{"root": root, "skipped": "1"}, {"root": root, "skipped": "1"}, {"root": via, "skipped": "1"},
	}
	if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, wantReports) {
		t.Errorf("skip reports = %v, want %v", got, wantReports)
	}
}
