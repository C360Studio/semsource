package fswatcher_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/testutil"
)

// A single-file root is reported under its configured spelling: a relative
// path, as the setup wizard offers, and a link whose target is edited.
//
// spec: typed-source-change-events / Doc and URL watch changes publish typed entity state
func TestFSWatcher_SingleFileRootKeepsItsSpelling(t *testing.T) {
	for _, tt := range []struct{ name, root, edited string }{
		{"relative", "README.md", "README.md"},
		{"relative with a dot", "./README.md", "README.md"},
		{"link to another directory", "LINK.md", "sub/target.md"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir("sub", 0o755); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"README.md", "sub/target.md"} {
				if err := os.WriteFile(file, []byte("before"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(filepath.Join("sub", "target.md"), "LINK.md"); err != nil {
				t.Fatal(err)
			}
			w := startMarkdownWatcher(t, tt.root)
			if err := os.WriteFile(tt.edited, []byte("after"), 0o644); err != nil {
				t.Fatal(err)
			}
			if ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second); !ok || ev.Path != tt.root {
				t.Errorf("event = %+v, %v, want one for %s", ev, ok, tt.root)
			}
		})
	}
}
