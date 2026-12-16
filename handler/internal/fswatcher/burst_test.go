package fswatcher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/testutil"
)

// drain flushes and empties the channel until a flush emits nothing, as a
// consumer slower than the burst would, and returns each path's operations.
func drain(w *FSWatcher) map[string][]handler.ChangeOperation {
	got := map[string][]handler.ChangeOperation{}
	for {
		w.flushPending(context.Background())
		if len(w.events) == 0 {
			return got
		}
		for len(w.events) > 0 {
			ev := <-w.events
			got[ev.Path] = append(got[ev.Path], ev.Operation)
		}
	}
}

// A burst of more changes than the channel holds reports every one of them,
// once, when the consumer catches up: created, then changed, then deleted.
//
// spec: typed-source-change-events / A burst of file changes loses none of them
func TestBurst_LargerThanTheChannelLosesNoChange(t *testing.T) {
	const files = 2*eventChannelBuffer + 1
	f := newDebounceFixture(t, "10ms")
	path := func(i int) string { return filepath.Join(f.w.root, fmt.Sprintf("f%d.md", i)) }
	write := func(content string) func(string) error {
		return func(p string) error { return os.WriteFile(p, []byte(content), 0o644) }
	}
	for _, step := range []struct {
		op   fsnotify.Op
		do   func(string) error
		want handler.ChangeOperation
	}{
		{fsnotify.Create, write("one"), handler.OperationCreate},
		{fsnotify.Write, write("two"), handler.OperationModify},
		{fsnotify.Remove, os.Remove, handler.OperationDelete},
	} {
		for i := range files {
			if err := step.do(path(i)); err != nil {
				t.Fatal(err)
			}
			f.w.handleFSEvent(fsnotify.Event{Name: path(i), Op: step.op})
		}
		f.now = f.now.Add(time.Second)
		got := drain(f.w)
		lost := 0
		for i := range files {
			if ops := got[path(i)]; len(ops) != 1 || ops[0] != step.want {
				lost++
			}
		}
		if lost > 0 {
			t.Errorf("%s: %d of %d files did not report exactly one %s", step.op, lost, files, step.want)
		}
	}
}

// A checkout fills a new directory before its watch exists, so no event ever
// comes for the files already in it, or for the directories below it.
//
// spec: typed-source-change-events / Files already in a new directory are reported
func TestNewDirectory_ReportsTheFilesAlreadyThere(t *testing.T) {
	// The second is named like a document.
	for _, name := range []string{"guides", "obsidian.md"} {
		t.Run(name, func(t *testing.T) { reportsTheFilesAlreadyIn(t, name) })
	}
}

func reportsTheFilesAlreadyIn(t *testing.T, dir string) {
	f := newDebounceFixture(t, "10ms")
	added := filepath.Join(f.w.root, dir)
	for _, name := range []string{"a.md", "deep/er/b.md", "c.go", "vendor/d.md", ".hidden/e.md", "node_modules/g.md", "repo/.git/HEAD", "repo/f.md"} {
		p := filepath.Join(added, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.w.handleFSEvent(fsnotify.Event{Name: added, Op: fsnotify.Create})
	f.now = f.now.Add(time.Second)
	got := drain(f.w)
	for _, want := range []string{"a.md", "deep/er/b.md", "vendor/d.md", ".hidden/e.md"} {
		if len(got[filepath.Join(added, filepath.FromSlash(want))]) != 1 {
			t.Errorf("%s in a new directory was not reported once", want)
		}
	}
	if len(got) > 4 {
		t.Errorf("reported %v, want only the four that are indexed", got)
	}
	watched := f.w.watcher.WatchList()
	slices.Sort(watched)
	want := []string{added, filepath.Join(added, ".hidden"), filepath.Join(added, "deep"), filepath.Join(added, "deep", "er"), filepath.Join(added, "vendor")}
	if !slices.Equal(watched, want) {
		t.Errorf("watched directories = %q, want %q", watched, want)
	}
}

// A folder moved into a linked root arrives whole, with no event for anything
// in it. Its files are reported under the root's own spelling, and files
// written there later are seen too, so its directories are watched.
//
// spec: typed-source-change-events / Files already in a new directory are reported
func TestNewDirectory_MovedIntoALinkedRoot(t *testing.T) {
	base := t.TempDir()
	target, root, staged := filepath.Join(base, "target"), filepath.Join(base, "docs"), filepath.Join(base, "staged")
	for _, dir := range []string{target, filepath.Join(staged, "deep")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(staged, "deep", "a.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, root); err != nil {
		t.Fatal(err)
	}
	w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop() })
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	expect := func(want string) {
		t.Helper()
		select {
		case ev := <-w.Events():
			if ev.Path != want {
				t.Errorf("reported %s, want %s", ev.Path, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s was never reported", want)
		}
	}
	if err := os.Rename(staged, filepath.Join(target, "guides")); err != nil {
		t.Fatal(err)
	}
	expect(filepath.Join(root, "guides", "deep", "a.md"))
	if err := os.WriteFile(filepath.Join(target, "guides", "deep", "b.md"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect(filepath.Join(root, "guides", "deep", "b.md"))
}

// A watched folder renamed within the root is watched under its new path only,
// at every level, and reported again each time it comes back to a path it had.
// A sibling whose name starts with the folder's keeps its watch.
//
// spec: typed-source-change-events / Files already in a new directory are reported
func TestRenamedDirectory_IsWatchedUnderItsNewPath(t *testing.T) {
	if runtime.GOOS != "linux" {
		// fsnotify's macOS backend registers new directories from two
		// goroutines at once, and under load can lose one of the watches.
		t.Skip("the rename events under test are Linux's")
	}
	for _, linked := range []bool{false, true} {
		t.Run(fmt.Sprintf("linked root %v", linked), func(t *testing.T) {
			target := t.TempDir()
			root := target
			if linked {
				root = filepath.Join(t.TempDir(), "docs")
				if err := os.Symlink(target, root); err != nil {
					t.Fatal(err)
				}
			}
			write := func(name string) {
				t.Helper()
				p := filepath.Join(target, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("old/deep/a.md")
			write("old-sibling/s.md")
			w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = w.Stop() })
			if err := w.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			expect := func(name string, deleted bool) {
				t.Helper()
				want := filepath.Join(root, filepath.FromSlash(name))
				select {
				case ev := <-w.Events():
					if ev.Path != want || (ev.Operation == handler.OperationDelete) != deleted {
						t.Fatalf("reported %s of %s, want %s, deleted %v", ev.Operation, ev.Path, want, deleted)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("%s was never reported", want)
				}
			}
			for _, move := range [][2]string{{"old", "new"}, {"new", "old"}, {"old", "new"}} {
				if err := os.Rename(filepath.Join(target, move[0]), filepath.Join(target, move[1])); err != nil {
					t.Fatal(err)
				}
				expect(move[1]+"/deep/a.md", false)
				for _, name := range []string{"/deep/b.md", "/c.md"} {
					write(move[1] + name)
					expect(move[1]+name, false)
					if err := os.Remove(filepath.Join(target, move[1]+name)); err != nil {
						t.Fatal(err)
					}
					expect(move[1]+name, true)
				}
			}
			write("old-sibling/t.md")
			expect("old-sibling/t.md", false)
		})
	}
}

// The rename is handled after another folder has taken the old name: that one
// is watched and read, and the renamed folder's watches are still retired.
//
// spec: typed-source-change-events / Files already in a new directory are reported
func TestRenamedDirectory_WhoseNameIsTakenAgain(t *testing.T) {
	f := newDebounceFixture(t, "10ms")
	old := filepath.Join(f.w.root, "guides")
	if err := os.MkdirAll(filepath.Join(old, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.w.rescan(old)
	if err := os.Rename(old, filepath.Join(f.w.root, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "a.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.w.handleFSEvent(fsnotify.Event{Name: old, Op: fsnotify.Rename})
	f.now = f.now.Add(time.Second)
	if got := drain(f.w); len(got) != 1 || len(got[filepath.Join(old, "a.md")]) != 1 {
		t.Errorf("reported %v, want guides/a.md once", got)
	}
	if watched := f.w.watcher.WatchList(); !slices.Equal(watched, []string{old}) {
		t.Errorf("watched directories = %q, want only %q", watched, old)
	}
}

// When the system's own queue overflows, the events are gone; the watcher
// reads its root again and reports what it finds there. Here the lost events
// include the rename of a watched folder, which must not stay watched under
// its old path.
//
// spec: typed-source-change-events / A burst of file changes loses none of them
func TestOverflow_ReadsTheRootAgain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "docs") // a link, whose spelling reports keep
	if err := os.Symlink(t.TempDir(), root); err != nil {
		t.Fatal(err)
	}
	missed := filepath.Join(root, "guides", "deep", "missed.md")
	if err := os.MkdirAll(filepath.Join(root, "old", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "old", "deep", "missed.md"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop() })
	errs := make(chan error, 1)
	// The notifier keeps, and closes, its own channels: no event arrives.
	w.watcher.Errors, w.watcher.Events = errs, make(chan fsnotify.Event)
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "old"), filepath.Join(root, "guides")); err != nil {
		t.Fatal(err)
	}
	errs <- fsnotify.ErrEventOverflow
	select {
	case ev := <-w.Events():
		if ev.Path != missed {
			t.Errorf("reported %s, want %s", ev.Path, missed)
		}
	case <-time.After(5 * time.Second):
		t.Error("a change whose event overflowed was never reported")
	}
	for _, watched := range w.watcher.WatchList() {
		if within(filepath.Join(w.physical, "old"), watched) {
			t.Errorf("%s is still watched", watched)
		}
	}
}

// A root nothing could be watched on must not pass for a quiet one.
//
// spec: typed-source-change-events / A source watches the directories it seeds
func TestStart_ReportsARootWithNoWatch(t *testing.T) {
	for name, want := range map[string]int{"docs": 0, "node_modules": 1} {
		root := filepath.Join(t.TempDir(), name)
		logger, rec := testutil.NewLogRecorder()
		w, err := New(WatchConfig{Enabled: true}, root)
		if err != nil {
			t.Fatal(err)
		}
		w.logger = logger
		t.Cleanup(func() { _ = w.Stop() })
		if err := w.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := len(rec.Attrs("FSWatcher: no directory is watched, changes will not be seen until a restart")); got != want {
			t.Errorf("root %s: %d warnings, want %d", name, got, want)
		}
	}
}
