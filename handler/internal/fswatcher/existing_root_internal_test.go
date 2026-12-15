package fswatcher

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// With ExistingRootOnly a missing root is an error and stays missing, also
// when it vanishes after the walk saw it and only its watch fails. Without
// the option the root is created, as before.
//
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestStart_ExistingRootOnly(t *testing.T) {
	start := func(t *testing.T, root string, existingOnly bool, addWatch func(string) error) error {
		t.Helper()
		w, err := New(WatchConfig{Enabled: true, ExistingRootOnly: existingOnly}, root)
		if err != nil {
			t.Fatal(err)
		}
		if addWatch != nil {
			w.addWatch = addWatch
		}
		t.Cleanup(func() { _ = w.Stop() })
		return w.Start(context.Background())
	}
	t.Run("missing root", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "docs")
		if err := start(t, root, true, nil); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Start = %v, want a not-exist error", err)
		}
		if _, err := os.Lstat(root); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the missing root was created (%v)", err)
		}
	})
	t.Run("root gone when its watch is added", func(t *testing.T) {
		gone := func(string) error { return syscall.ENOENT }
		if err := start(t, t.TempDir(), true, gone); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Start = %v, want a not-exist error", err)
		}
	})
	t.Run("another watch failure is only logged", func(t *testing.T) {
		full := func(string) error { return syscall.ENOSPC }
		if err := start(t, t.TempDir(), true, full); err != nil {
			t.Errorf("Start = %v, want none", err)
		}
	})
	t.Run("without the option the root is created", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "img")
		if err := start(t, root, false, nil); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			t.Errorf("root = %v, %v, want a directory", info, err)
		}
	})
}
