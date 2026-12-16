package fswatcher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/c360studio/semsource/handler"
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
	f := newDebounceFixture(t, "10ms")
	added := filepath.Join(f.w.root, "guides")
	for _, name := range []string{"a.md", "deep/er/b.md", "c.go", "vendor/d.md", ".hidden/e.md", "repo/.git/HEAD", "repo/f.md"} {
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
	for _, want := range []string{"a.md", "deep/er/b.md"} {
		if len(got[filepath.Join(added, filepath.FromSlash(want))]) != 1 {
			t.Errorf("%s in a new directory was not reported once", want)
		}
	}
	if len(got) > 2 {
		t.Errorf("reported %v, want only a.md and deep/er/b.md: the rest is not indexed", got)
	}
	watched := f.w.watcher.WatchList()
	slices.Sort(watched)
	want := []string{added, filepath.Join(added, "deep"), filepath.Join(added, "deep", "er")}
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

// When the system's own queue overflows, the events are gone; the watcher
// reads its root again and reports what it finds there.
//
// spec: typed-source-change-events / A burst of file changes loses none of them
func TestOverflow_ReadsTheRootAgain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "docs") // a link, whose spelling reports keep
	if err := os.Symlink(t.TempDir(), root); err != nil {
		t.Fatal(err)
	}
	missed := filepath.Join(root, "guides", "missed.md")
	if err := os.MkdirAll(filepath.Dir(missed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(missed, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop() })
	errs := make(chan error, 1)
	w.watcher.Errors = errs // the notifier keeps, and closes, its own
	if err := w.Start(t.Context()); err != nil {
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
}
