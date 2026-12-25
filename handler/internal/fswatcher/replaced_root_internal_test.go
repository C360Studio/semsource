package fswatcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/testutil"
)

// A deploy that replaces the checkout holding a watched root, by two renames,
// by removing it and moving a clone into place, or by pointing a link at a
// new release, leaves the watches on the old directory. The root check
// watches the new one: its file is read once, and a later edit is reported.
// Without the check neither event comes (#881).
//
// spec: typed-source-change-events / A source watches the directories it seeds
func TestFSWatcher_FollowsAReplacedCheckout(t *testing.T) {
	try := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(t *testing.T, path, content string) {
		t.Helper()
		try(t, os.MkdirAll(filepath.Dir(path), 0o755))
		try(t, os.WriteFile(path, []byte(content), 0o644))
	}
	replacements := []struct {
		name string
		// setup creates the first checkout and returns the watched
		// directory's path; replace swaps in next as the second.
		setup   func(t *testing.T, dir string) string
		replace func(t *testing.T, dir, next string)
	}{
		{
			"swap by two renames",
			func(_ *testing.T, dir string) string { return filepath.Join(dir, "checkout") },
			func(t *testing.T, dir, next string) {
				try(t, os.Rename(filepath.Join(dir, "checkout"), filepath.Join(dir, "old")))
				try(t, os.Rename(next, filepath.Join(dir, "checkout")))
			},
		},
		{
			"remove, then move a clone into place",
			func(_ *testing.T, dir string) string { return filepath.Join(dir, "checkout") },
			func(t *testing.T, dir, next string) {
				try(t, os.RemoveAll(filepath.Join(dir, "checkout")))
				try(t, os.Rename(next, filepath.Join(dir, "checkout")))
			},
		},
	}
	// A link spelled current, current/ or current/. names the same root.
	for _, spelling := range []string{"current", "current/", "current/."} {
		replacements = append(replacements, struct {
			name    string
			setup   func(t *testing.T, dir string) string
			replace func(t *testing.T, dir, next string)
		}{
			"link " + spelling + " pointed at a new release",
			func(t *testing.T, dir string) string {
				try(t, os.Mkdir(filepath.Join(dir, "release1"), 0o755))
				try(t, os.Symlink("release1", filepath.Join(dir, "current")))
				return dir + string(filepath.Separator) + spelling
			},
			func(t *testing.T, dir, next string) {
				try(t, os.Symlink(filepath.Base(next), filepath.Join(dir, "current.new")))
				try(t, os.Rename(filepath.Join(dir, "current.new"), filepath.Join(dir, "current")))
			},
		})
	}
	for _, shape := range []string{"directory root", "file root"} {
		for _, r := range replacements {
			t.Run(shape+"/"+r.name, func(t *testing.T) {
				dir := t.TempDir()
				checkout := r.setup(t, dir)
				file := filepath.Join(checkout, "go.mod")
				write(t, file, "module seed")
				root := checkout
				if shape == "file root" {
					root = file
				}
				w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".mod"}, ExistingRootOnly: true}, root)
				try(t, err)
				w.rootEvery = 20 * time.Millisecond
				t.Cleanup(func() { _ = w.Stop() })
				try(t, w.Start(t.Context()))

				// awaitContent receives events until one for file leaves
				// content recorded as its hash.
				awaitContent := func(what, content string) {
					t.Helper()
					want := ContentHash([]byte(content))
					for {
						ev, ok := testutil.ReceiveWithin(t, w.Events(), 5*time.Second)
						if !ok {
							t.Fatalf("%s: no event for %s", what, file)
						}
						if got, _ := w.GetHash(file); ev.Path == file && got == want {
							return
						}
					}
				}

				// Events name the file under the root as configured.
				write(t, file, "module before")
				awaitContent("an edit before the replacement", "module before")

				next := filepath.Join(dir, "next")
				write(t, filepath.Join(next, "go.mod"), "module next")
				r.replace(t, dir, next)
				awaitContent("the replaced checkout", "module next")
				write(t, file, "module edited")
				awaitContent("an edit in the replaced checkout", "module edited")
			})
		}
	}
}

// A directory removed and recreated can keep its identity (ext4 may reuse the
// inode), but its watch ended with it. The root check then finds the root
// unwatched and watches it again, so a later edit is reported, however the
// root is spelled: the system names its watch by the cleaned path.
//
// spec: typed-source-change-events / A source watches the directories it seeds
func TestFSWatcher_WatchesAnUnwatchedRootAgain(t *testing.T) {
	for _, spelling := range []string{"absolute", "checkout", "./checkout", "checkout/"} {
		t.Run(spelling, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir("checkout", 0o755); err != nil {
				t.Fatal(err)
			}
			root := spelling
			if spelling == "absolute" {
				wd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				root = filepath.Join(wd, "checkout")
			}
			file := filepath.Join(root, "go.mod")
			if err := os.WriteFile(file, []byte("module seed"), 0o644); err != nil {
				t.Fatal(err)
			}
			w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".mod"}, ExistingRootOnly: true}, root)
			if err != nil {
				t.Fatal(err)
			}
			w.rootEvery = 20 * time.Millisecond
			t.Cleanup(func() { _ = w.Stop() })
			if err := w.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			// What the system does when the watched directory is removed.
			if err := w.watcher.Remove(filepath.Clean(root)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("module edited"), 0o644); err != nil {
				t.Fatal(err)
			}
			want := ContentHash([]byte("module edited"))
			for {
				ev, ok := testutil.ReceiveWithin(t, w.Events(), 5*time.Second)
				if !ok {
					t.Fatalf("no event for %s after its root's watch ended", file)
				}
				if got, _ := w.GetHash(file); ev.Path == file && got == want {
					return
				}
			}
		})
	}
}

// A rollback swaps in a release that lacks a file the old checkout had, and
// the file is then restored. Its later edits are reported: no watch of the
// old directory's file takes the restored one for a file already seen.
//
// spec: typed-source-change-events / A source watches the directories it seeds
func TestFSWatcher_ReportsAFileRestoredAfterASwap(t *testing.T) {
	try := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, shape := range []string{"directory root", "file root"} {
		t.Run(shape, func(t *testing.T) {
			dir := t.TempDir()
			checkout := filepath.Join(dir, "checkout")
			try(t, os.Mkdir(checkout, 0o755))
			mod, docker := filepath.Join(checkout, "go.mod"), filepath.Join(checkout, "Dockerfile")
			try(t, os.WriteFile(mod, []byte("module seed"), 0o644))
			try(t, os.WriteFile(docker, []byte("FROM seed"), 0o644))
			root := checkout
			if shape == "file root" {
				root = docker
			}
			w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".mod"}, FileNames: []string{"Dockerfile"}, ExistingRootOnly: true}, root)
			try(t, err)
			w.rootEvery = 20 * time.Millisecond
			t.Cleanup(func() { _ = w.Stop() })
			try(t, w.Start(t.Context()))

			// await receives events until one for path matches: deleted,
			// or recorded with content.
			await := func(what, path, content string) {
				t.Helper()
				for {
					ev, ok := testutil.ReceiveWithin(t, w.Events(), 5*time.Second)
					if !ok {
						t.Fatalf("%s: no event for %s", what, path)
					}
					if ev.Path != path {
						continue
					}
					got, seen := w.GetHash(path)
					if content == "" && !seen || content != "" && got == ContentHash([]byte(content)) {
						return
					}
				}
			}

			release := filepath.Join(dir, "release")
			try(t, os.Mkdir(release, 0o755))
			try(t, os.WriteFile(filepath.Join(release, "go.mod"), []byte("module release"), 0o644))
			try(t, os.Rename(checkout, filepath.Join(dir, "old")))
			try(t, os.Rename(release, checkout))
			if shape == "file root" {
				await("the release lacks it", docker, "")
			} else {
				await("the release", mod, "module release")
			}
			try(t, os.WriteFile(docker, []byte("FROM restored"), 0o644))
			await("restored", docker, "FROM restored")
			try(t, os.WriteFile(docker, []byte("FROM edited"), 0o644))
			await("an edit of the restored file", docker, "FROM edited")
		})
	}
}
