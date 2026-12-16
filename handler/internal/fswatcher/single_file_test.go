package fswatcher_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/testutil"
)

// Changes of a single-file root are reported under its configured spelling: a
// relative path, as the setup wizard offers, a path through a linked
// directory, and a link, whose target is what changes. A file beside either
// is not reported.
//
// spec: typed-source-change-events / Doc and URL watch changes publish typed entity state
// spec: entity-staleness / Config-file entities go stale with their manifest
// spec: entity-staleness / Media entities go stale with their file
func TestFSWatcher_SingleFileRootKeepsItsSpelling(t *testing.T) {
	for _, tt := range []struct{ name, root, target string }{
		{"relative", "README.md", ""},
		{"relative with a dot", "./README.md", ""},
		{"through a linked directory", "via/target.md", ""},
		{"link to the same directory", "README.md", "README.en.md"},
		{"link to the same directory through a linked one", "via/README.md", "target.md"},
		{"link to another directory", "README.md", "sub/target.md"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			try := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			try(os.Mkdir("sub", 0o755))
			try(os.Symlink("sub", "via"))
			edited := tt.root
			if tt.target != "" {
				try(os.Symlink(tt.target, tt.root))
				edited = filepath.Join(filepath.Dir(tt.root), tt.target)
			}
			write := func(path, content string) {
				t.Helper()
				try(os.WriteFile(path, []byte(content), 0o644))
			}
			write(edited, "1")
			w := startMarkdownWatcher(t, tt.root)
			expect := func(what string, deleted bool) {
				t.Helper()
				for {
					ev, ok := testutil.ReceiveWithin(t, w.Events(), 5*time.Second)
					if !ok {
						t.Fatalf("%s: no event", what)
					}
					if ev.Path != tt.root {
						t.Fatalf("%s: event for %s, want only %s", what, ev.Path, tt.root)
					}
					if (ev.Operation == handler.OperationDelete) == deleted {
						return
					}
				}
			}

			write(filepath.Join(filepath.Dir(edited), "neighbour.md"), "1")
			write(edited, "2")
			expect("edit", false)
			for _, content := range []string{"3", "4"} {
				write(edited+".tmp", content)
				try(os.Rename(edited+".tmp", edited))
				expect("save by rename "+content, false)
			}
			try(os.Remove(edited))
			expect("delete", true)
			write(edited, "4")
			expect("return with the same content", false)
		})
	}
}
