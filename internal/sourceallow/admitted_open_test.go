package sourceallow_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/internal/sourceallow"
	"github.com/c360studio/semsource/internal/sourcespawn"
	astsource "github.com/c360studio/semsource/processor/ast-source"
)

// configuredPaths returns every filesystem path a component configuration
// names: a git repo_path, a paths list, or an AST watch path.
func configuredPaths(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var cfg struct {
		RepoPath   string   `json:"repo_path"`
		Paths      []string `json:"paths"`
		WatchPaths []struct {
			Path string `json:"path"`
		} `json:"watch_paths"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("decode component config: %v", err)
	}
	out := append([]string(nil), cfg.Paths...)
	if cfg.RepoPath != "" {
		out = append(out, cfg.RepoPath)
	}
	for _, wp := range cfg.WatchPaths {
		out = append(out, wp.Path)
	}
	return out
}

// sameDir fails the test unless path, read the way the named stage reads it,
// is the same directory as want.
func sameDir(t *testing.T, stage, path string, want os.FileInfo) {
	t.Helper()
	got, err := os.Stat(path)
	if err != nil {
		t.Errorf("%s: stat %q: %v", stage, path, err)
		return
	}
	if !os.SameFile(got, want) {
		t.Errorf("%s opens %q, which is not the directory admission checked", stage, path)
	}
}

// TestAdmittedPathOpensTheDirectoryAdmissionChecked: for every path-based
// source kind the add routes register, a path that source_roots admission
// accepts names the same directory, by file identity, at every later stage:
// in the component configuration spawn writes, read lexically (as
// filepath.Abs and filepath.Join read it) and physically (as the operating
// system opens it), and, for code, after the AST source's own startup
// resolution. A path whose parent segment follows a link is the one input
// where those readings differ, so admission refuses it.
//
// spec: source-lifecycle / A path-based registration is confined to the resolved source roots
func TestAdmittedPathOpensTheDirectoryAdmissionChecked(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	sub := filepath.Join(root, "sub")
	other := filepath.Join(base, "other")
	for _, dir := range []string{sub, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A link outside the root that points into it. Through it, "link/.."
	// is the root itself to the operating system but other/ to a lexical
	// clean.
	if err := os.Symlink(sub, filepath.Join(other, "link")); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(base, "via")
	if err := os.Symlink(sub, via); err != nil {
		t.Fatal(err)
	}
	ambiguous := other + string(os.PathSeparator) + "link" + string(os.PathSeparator) + ".."

	cases := []struct {
		name, path, wantErr string
	}{
		{name: "ordinary path", path: sub},
		{name: "path through a link into the root", path: via},
		{
			name: "link followed by a parent segment", path: ambiguous,
			wantErr: `path "` + ambiguous + `" contains a ".." segment; source_roots admits only a path without one, ` +
				`so the directory checked is the directory the source opens`,
		},
	}
	kinds := []string{"ast", "docs", "config", "git", "repo", "image", "video", "audio"}
	opts := sourcespawn.Options{Org: "acme", WorkspaceDir: t.TempDir(), MediaStoreDir: t.TempDir()}
	for _, tc := range cases {
		for _, kind := range kinds {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				src := config.SourceEntry{Type: kind, Path: tc.path, Language: "go"}
				switch kind {
				case "docs", "config", "image", "video", "audio":
					src = config.SourceEntry{Type: kind, Paths: []string{tc.path}}
				}
				err := sourceallow.Enforce(src, []string{root})
				if err != nil {
					if err.Error() != tc.wantErr {
						t.Fatalf("Enforce = %v, want %q", err, tc.wantErr)
					}
					return
				}
				if tc.wantErr != "" {
					// Accepted when it should not be: the checks below show
					// which stage opens a different directory.
					t.Errorf("Enforce accepted %q, want %q", tc.path, tc.wantErr)
				}
				checked, err := inroot.Resolve(tc.path)
				if err != nil {
					t.Fatal(err)
				}
				admitted, err := os.Stat(checked)
				if err != nil {
					t.Fatal(err)
				}

				components, err := sourcespawn.Build(src, opts)
				if err != nil {
					t.Fatalf("Build: %v", err)
				}
				for name, comp := range components {
					for _, p := range configuredPaths(t, comp.Config) {
						abs, err := filepath.Abs(p)
						if err != nil {
							t.Fatal(err)
						}
						sameDir(t, name+" read lexically", abs, admitted)
						sameDir(t, name+" read physically", p, admitted)
						if comp.Name == "ast-source" {
							dirs, err := astsource.ResolvePaths([]string{p})
							if err != nil || len(dirs) != 1 {
								t.Fatalf("ResolvePaths(%q) = %q, %v", p, dirs, err)
							}
							sameDir(t, name+" after AST startup resolution", dirs[0], admitted)
						}
					}
				}
			})
		}
	}
}
