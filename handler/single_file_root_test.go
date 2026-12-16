package handler_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/audio"
	"github.com/c360studio/semsource/handler/cfgfile"
	"github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/image"
	"github.com/c360studio/semsource/handler/video"
	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/storage/filestore"
)

// rootsConfig is a watched source over the given roots.
type rootsConfig struct{ paths []string }

func (c rootsConfig) GetType() string             { return "" }
func (c rootsConfig) GetPath() string             { return "" }
func (c rootsConfig) GetPaths() []string          { return c.paths }
func (c rootsConfig) GetURL() string              { return "" }
func (c rootsConfig) GetBranch() string           { return "" }
func (c rootsConfig) IsWatchEnabled() bool        { return true }
func (c rootsConfig) GetCoalesceMs() int          { return 20 }
func (c rootsConfig) GetKeyframeMode() string     { return "" }
func (c rootsConfig) GetKeyframeInterval() string { return "" }
func (c rootsConfig) GetSceneThreshold() float64  { return 0 }

// Every handler that watches files takes a root that is one file, as the setup
// wizard offers (docs/ and README.md; go.mod and Dockerfile), next to a
// directory root: an edit, an editor's save by rename, a delete and a return
// of the file are reported, the directory stays watched, and a file beside the
// root is not read.
//
// spec: typed-source-change-events / Doc and URL watch changes publish typed entity state
// spec: entity-staleness / Config-file entities go stale with their manifest
// spec: entity-staleness / Media entities go stale with their file
func TestWatch_RootThatIsASingleFile(t *testing.T) {
	authority := entityid.Authority{Org: "acme", Platform: "test-a1b2c3"}
	bodies, err := filestore.New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	text := func(prefix string) func(string) string { return func(v string) string { return prefix + v + "\n" } }
	for _, tt := range []struct {
		name, file, sibling, inDir string
		h                          interface {
			Watch(context.Context, handler.SourceConfig) (<-chan handler.ChangeEvent, error)
		}
		content func(version string) string
	}{
		{"docs", "README.md", "OTHER.md", "a.md", doc.NewWithAuthority(authority, doc.WithBodyStore(bodies, "bodies")), text("# Title\n\nversion ")},
		{"config", "go.mod", "package.json", "go.mod", cfgfile.New(&cfgfile.Config{Authority: authority}), text("module example.com/v")},
		{"config by name", "Dockerfile", "go.mod", "Dockerfile", cfgfile.New(&cfgfile.Config{Authority: authority}), text("FROM alpine:")},
		{"image", "logo.png", "other.png", "a.png", image.New(image.WithAuthority(authority)), text("png ")},
		{"audio", "talk.mp3", "other.mp3", "a.mp3", audio.New(audio.WithAuthority(authority)), text("mp3 ")},
		{"video", "demo.mp4", "other.mp4", "a.mp4", video.New(video.WithAuthority(authority)), text("mp4 ")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			file, dir := filepath.Join(base, tt.file), filepath.Join(base, "dir")
			write := func(path, version string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(tt.content(version)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			write(file, "1")
			events, err := tt.h.Watch(t.Context(), rootsConfig{paths: []string{file, dir}})
			if err != nil {
				t.Fatalf("Watch: %v", err)
			}
			// expect waits for path's next event and fails on any other path.
			expect := func(what, path string, deleted bool) {
				t.Helper()
				for {
					ev, ok := testutil.ReceiveWithin(t, events, 10*time.Second)
					if !ok {
						t.Fatalf("%s: no event for %s", what, path)
					}
					if ev.Path != path {
						t.Fatalf("%s: event for %s, want only %s", what, ev.Path, path)
					}
					if (ev.Operation == handler.OperationDelete) != deleted {
						continue // the file was briefly away during a rename
					}
					if !deleted && len(ev.EntityStates) == 0 {
						t.Fatalf("%s: the event carries no entity state", what)
					}
					return
				}
			}

			write(filepath.Join(base, tt.sibling), "1") // no event: expect would see it
			write(file, "2")
			expect("edit", file, false)

			for _, version := range []string{"3", "4"} { // the second save finds the watch intact
				tmp := filepath.Join(base, tt.file+".tmp")
				write(tmp, version)
				if err := os.Rename(tmp, file); err != nil {
					t.Fatal(err)
				}
				expect("save by rename "+version, file, false)
			}

			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			expect("delete", file, true)
			write(file, "5")
			expect("return", file, false)

			write(filepath.Join(dir, tt.inDir), "6")
			expect("new file in the sibling root", filepath.Join(dir, tt.inDir), false)
		})
	}
}
