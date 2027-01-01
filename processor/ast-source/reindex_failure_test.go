package astsource

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	folderGone   = "code folder ./service cannot be reindexed: it, or something in it, does not exist any more"
	folderDenied = "code folder ./service cannot be reindexed: permission denied while reading it"
)

// newReindexFixture is a seeded code source whose folder is configured as
// ./service and holds the fold fixture's files.
func newReindexFixture(t *testing.T) *foldFixture {
	t.Helper()
	f := newFoldFixture(t)
	f.pw.config.Path = "./service"
	f.seed()
	return f
}

// move renames a folder, as a user who moves a checkout does.
func move(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

// assertLastError checks the source's status report; an empty message means no
// last_error. The report never carries a path the operator did not configure.
func (f *foldFixture) assertLastError(step, message string) {
	f.t.Helper()
	report := f.c.buildStatusReport("watching")
	code, got := "", ""
	if report.LastError != nil {
		code, got = report.LastError.Code, report.LastError.Message
	}
	if got != message || (message != "" && code != "WATCH_FAILED") {
		f.t.Errorf("%s: last_error = %q %q, want WATCH_FAILED %q", step, code, got, message)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		f.t.Fatal(err)
	}
	if strings.Contains(string(raw), filepath.Dir(f.root)) {
		f.t.Errorf("%s: status names a path that was not configured: %s", step, raw)
	}
}

// spec: ingestion-readiness / A code source reports that a folder cannot be reindexed
func TestReindexFailure_MovedFolderIsReportedUntilItIsBack(t *testing.T) {
	f := newReindexFixture(t)
	f.reindex()
	f.assertLastError("folder in place", "")
	away := filepath.Join(t.TempDir(), "away")
	move(t, f.root, away)
	f.reindex()
	f.assertLastError("folder moved", folderGone)
	move(t, away, f.root)
	f.reindex()
	f.assertLastError("folder back", "")
}

// spec: ingestion-readiness / A code source reports that a folder cannot be reindexed
func TestReindexFailure_OneOfTwoFoldersIsNamed(t *testing.T) {
	f := newReindexFixture(t)
	other := newFoldFixture(t).pw // a second folder, reindexed after the first
	other.config.Path = "./other"
	f.c.watchers = append(f.c.watchers, other)
	move(t, f.root, filepath.Join(t.TempDir(), "away"))
	f.reindex()
	f.assertLastError("first of two folders moved", folderGone)
}

// spec: ingestion-readiness / A code source reports that a folder cannot be reindexed
func TestReindexFailure_UnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	f := newReindexFixture(t)
	private := filepath.Join(f.root, "a")
	if err := os.Chmod(private, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(private, 0o755) })
	f.reindex()
	f.assertLastError("a folder inside is unreadable", folderDenied)
}

// spec: ingestion-readiness / A code source reports that a folder cannot be reindexed
func TestReindexFailure_StoppedPassChangesNothing(t *testing.T) {
	f := newReindexFixture(t)
	stopped, cancel := context.WithCancel(f.ctx)
	cancel()
	away := filepath.Join(t.TempDir(), "away")
	move(t, f.root, away)
	f.c.performFullIndex(stopped)
	f.assertLastError("stopped before a failure", "")
	f.reindex()
	move(t, away, f.root)
	f.c.performFullIndex(stopped)
	f.assertLastError("stopped after a failure", folderGone)
}

// spec: ingestion-readiness / A code source reports that a folder cannot be reindexed
func TestReindexFailure_SkippedFileIsOnlyCounted(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	f := newReindexFixture(t)
	before := f.c.buildStatusReport("watching").ErrorCount
	// A file the walk lists and the parser cannot open.
	f.write("bad.ts", "export function bad() {}\n")
	if err := os.Chmod(filepath.Join(f.root, "bad.ts"), 0); err != nil {
		t.Fatal(err)
	}
	f.reindex()
	f.assertLastError("one unreadable file", "")
	if after := f.c.buildStatusReport("watching").ErrorCount; after <= before {
		t.Errorf("error_count = %d after the skipped file, want more than %d", after, before)
	}
}

// heldStore holds every Put until its context ends, as a slow body store does
// when the source is stopped.
type heldStore struct {
	*fakeStore
	entered chan struct{}
}

func (s heldStore) Put(ctx context.Context, _ string, _ []byte) error {
	s.entered <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

// A stop during the last file's publish ends the pass without an error: it is
// still no pass in which every folder succeeded.
//
// spec: ingestion-readiness / A code source reports that a folder cannot be reindexed
func TestReindexFailure_StopDuringTheLastFileChangesNothing(t *testing.T) {
	f := newReindexFixture(t)
	away := filepath.Join(t.TempDir(), "away")
	move(t, f.root, away)
	f.reindex()
	move(t, away, f.root)
	f.write("z.ts", "export function last() {}\n") // walked last, the only change

	store := heldStore{fakeStore: newFakeStore(), entered: make(chan struct{})}
	f.c.bodyStore = store
	ctx, stop := context.WithCancel(f.ctx)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.c.performFullIndex(ctx)
	}()
	select {
	case <-store.entered:
	case <-f.ctx.Done():
		t.Fatal("the pass never stored the changed file's body")
	}
	stop()
	select {
	case <-done:
	case <-f.ctx.Done():
		t.Fatal("the pass did not end after the stop")
	}
	f.assertLastError("stopped during the last file", folderGone)
}
