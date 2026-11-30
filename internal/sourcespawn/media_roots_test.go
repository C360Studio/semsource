package sourcespawn

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// One media source whose two paths share a directory name would mint both
// roots' files under one system, so cover.png in each would share an ID. It is
// refused at validate (CheckSourceCollisions) and at runtime add, naming both
// roots, and a refused add registers nothing.
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestOneMediaSourceWithTwoSameNamedRootsIsRefused(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"image", "audio", "video"} {
		entry := config.SourceEntry{Type: kind, Paths: []string{"/a/photos", "/b/photos"}}
		t.Run(kind+" validate", func(t *testing.T) {
			t.Parallel()
			err := CheckSourceCollisions(context.Background(), []config.SourceEntry{entry}, collisionOpts)
			if err == nil {
				t.Fatal("accepted two roots with one system")
			}
			for _, w := range []string{"(root /a/photos)", "(root /b/photos)", `system "photos"`} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("refusal %q does not name %q", err, w)
				}
			}
		})
		t.Run(kind+" runtime add", func(t *testing.T) {
			t.Parallel()
			store := newFakeStore()
			_, err := AddWithChecker(context.Background(), entry, store, nil, collisionOpts)
			var serr *Error
			if !errors.As(err, &serr) || serr.Code != CodeValidationFailed {
				t.Fatalf("err = %v, want %s", err, CodeValidationFailed)
			}
			for _, w := range []string{"(root /a/photos)", "(root /b/photos)"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("refusal %q does not name %q", err, w)
				}
			}
			if len(store.puts) != 0 {
				t.Errorf("a refused add wrote %d components", len(store.puts))
			}
		})
	}
}
