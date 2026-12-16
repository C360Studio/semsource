package fswatcher_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/cfgfile"
	"github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/image"
	"github.com/c360studio/semsource/internal/testutil"
)

// bodies is a body store that takes everything.
type bodies struct{}

func (bodies) Put(context.Context, string, []byte) error      { return nil }
func (bodies) Get(context.Context, string) ([]byte, error)    { return nil, errors.New("not read here") }
func (bodies) List(context.Context, string) ([]string, error) { return nil, nil }
func (bodies) Delete(context.Context, string) error           { return nil }

// watchedRoot is a watched source on one directory.
type watchedRoot struct{ typ, path string }

func (s watchedRoot) GetType() string             { return s.typ }
func (s watchedRoot) GetPath() string             { return s.path }
func (s watchedRoot) GetPaths() []string          { return nil }
func (s watchedRoot) GetURL() string              { return "" }
func (s watchedRoot) GetBranch() string           { return "" }
func (s watchedRoot) IsWatchEnabled() bool        { return true }
func (s watchedRoot) GetKeyframeMode() string     { return "" }
func (s watchedRoot) GetKeyframeInterval() string { return "" }
func (s watchedRoot) GetSceneThreshold() float64  { return 0 }
func (s watchedRoot) GetCoalesceMs() int          { return 20 }

type seeder interface {
	Watch(context.Context, handler.SourceConfig) (<-chan handler.ChangeEvent, error)
	IngestEntityStates(context.Context, handler.SourceConfig, entityid.Authority) ([]*handler.EntityState, error)
}

// TestWatch_FollowsTheDirectoriesSeedingReads seeds a tree through each real
// handler, edits every file in it, and compares both sets of files with a
// literal one: what is seeded is refreshed, but for the media gap (#757), and
// what is not seeded stays out.
//
// spec: typed-source-change-events / A source watches the directories it seeds
func TestWatch_FollowsTheDirectoriesSeedingReads(t *testing.T) {
	authority := entityid.Authority{Org: "acme", Platform: "test-a1b2c3"}
	sources := map[string]struct {
		h              seeder
		file           string
		content        string
		seedsMore      []string // seeded and, as the spec states, not watched
		hasOpenSpecDir bool
	}{
		"docs":   {h: doc.New(doc.WithBodyStore(bodies{}, "objectstore")), file: "a.md", content: "# %s\n", hasOpenSpecDir: true},
		"config": {h: cfgfile.New(nil), file: "go.mod", content: "module example.com/%s\n"},
		"image": {h: image.New(), file: "a.png", content: "%s",
			seedsMore: []string{"node_modules", "nested"}},
	}
	for typ, src := range sources {
		// A source's own directory may have any name.
		for _, name := range []string{"plain", ".hidden", "vendor"} {
			t.Run(typ+"/"+name, func(t *testing.T) {
				root := filepath.Join(t.TempDir(), name)
				read := []string{".", "sub", "vendor/dep", ".github", "sub/.config/deep", "myvendor", "old.git", "my_node_modules"}
				skipped := []string{"node_modules", "nested"}
				if src.hasOpenSpecDir {
					skipped = append(skipped, "openspec/changes/x")
				} else {
					read = append(read, "openspec/changes/x")
				}
				write := func(dir, text string) {
					t.Helper()
					p := filepath.Join(root, filepath.FromSlash(dir), src.file)
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, fmt.Appendf(nil, src.content, text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				all := append(slices.Clone(skipped), read...)
				for i, dir := range all {
					write(dir, fmt.Sprintf("before%d", i))
				}
				if err := os.WriteFile(filepath.Join(root, "nested", ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
					t.Fatal(err)
				}

				cfg := watchedRoot{typ: typ, path: root}
				states, err := src.h.IngestEntityStates(t.Context(), cfg, authority)
				if err != nil {
					t.Fatal(err)
				}
				var seeded []string
				for _, dir := range all {
					rel := filepath.Join(filepath.FromSlash(dir), src.file)
					if slices.ContainsFunc(states, func(s *handler.EntityState) bool {
						for _, tr := range s.Triples {
							if tr.Object == rel || tr.Object == filepath.Join(root, rel) {
								return true
							}
						}
						return false
					}) {
						seeded = append(seeded, dir)
					}
				}
				slices.Sort(seeded)
				want := append(slices.Clone(read), src.seedsMore...)
				slices.Sort(want)
				if !slices.Equal(seeded, want) {
					t.Errorf("seeded %q\nwant   %q", seeded, want)
				}

				events, err := src.h.Watch(t.Context(), cfg)
				if err != nil {
					t.Fatal(err)
				}
				await := func(pending []string) {
					t.Helper()
					for len(pending) > 0 {
						ev, ok := testutil.ReceiveWithin(t, events, 3*time.Second)
						if !ok {
							t.Fatalf("seeded and never refreshed: %q", pending)
						}
						rel, err := filepath.Rel(root, filepath.Dir(ev.Path))
						if err != nil {
							t.Fatal(err)
						}
						dir := filepath.ToSlash(rel)
						if slices.Contains(skipped, dir) {
							t.Errorf("reported %s, which is not watched", ev.Path)
						}
						pending = slices.DeleteFunc(pending, func(p string) bool { return p == dir })
					}
				}
				for i, dir := range all {
					write(dir, fmt.Sprintf("after%d", i))
				}
				await(slices.Clone(read))
				// An event for a skipped file would precede this one.
				write(".", "last")
				await([]string{"."})
			})
		}
	}
}
