package sourceallow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/config"
)

// TestEnforce: links in the requested path and in each root are resolved
// before the containment check, so a path that is or passes through a link to
// somewhere outside every root is refused, a root that is itself a link admits
// its contents by either name, and a path that does not exist or is relative is
// refused.
//
// spec: source-lifecycle / A path-based registration is confined to the resolved source roots
func TestEnforce(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	second := filepath.Join(base, "second")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(root, "repo"), second, filepath.Join(outside, "x"), filepath.Join(base, "root-evil")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, name string) string {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
		return name
	}
	// A git source is admitted only at a repository's top level (#507).
	newRepo(t, filepath.Join(root, "repo"))
	escape := link(outside, filepath.Join(root, "escape"))
	linkedRoot := link(root, filepath.Join(base, "linked-root"))

	roots := []string{root, second}
	outsideErr := func(p string) string { return `path "` + p + `" is outside the allowlisted source_roots` }
	parentErr := func(p string) string {
		return `path "` + p + `" contains a ".." segment; source_roots admits only a path without one, ` +
			`so the directory checked is the directory the source opens`
	}
	cases := []struct {
		name    string
		src     config.SourceEntry
		roots   []string
		wantErr string
	}{
		{"url source ignores allowlist", config.SourceEntry{Type: "git", URL: "https://x/y.git"}, roots, ""},
		{"path under root", config.SourceEntry{Type: "git", Path: filepath.Join(root, "repo")}, roots, ""},
		{"path equal to root", config.SourceEntry{Type: "ast", Path: root}, roots, ""},
		{"path under second root", config.SourceEntry{Type: "docs", Paths: []string{second}}, roots, ""},
		{"path outside roots", config.SourceEntry{Type: "git", Path: outside}, roots, outsideErr(outside)},
		{"traversal escapes root", config.SourceEntry{Type: "git", Path: root + "/../outside"}, roots, parentErr(root + "/../outside")},
		{"sibling-prefix is not under root", config.SourceEntry{Type: "git", Path: filepath.Join(base, "root-evil")}, roots,
			outsideErr(filepath.Join(base, "root-evil"))},
		{"path is a link out of every root", config.SourceEntry{Type: "git", Path: escape}, roots, outsideErr(escape)},
		{"path passes through a link out of every root", config.SourceEntry{Type: "docs", Paths: []string{filepath.Join(escape, "x")}}, roots,
			outsideErr(filepath.Join(escape, "x"))},
		{"link followed by a parent segment opens outside every root", config.SourceEntry{Type: "git", Path: escape + "/.."}, roots,
			parentErr(escape + "/..")},
		{"root that is a link, path by the link's name", config.SourceEntry{Type: "ast", Path: filepath.Join(linkedRoot, "repo")},
			[]string{linkedRoot}, ""},
		{"root that is a link, path by the target's name", config.SourceEntry{Type: "ast", Path: filepath.Join(root, "repo")},
			[]string{linkedRoot}, ""},
		{"path does not exist", config.SourceEntry{Type: "git", Path: filepath.Join(root, "missing")}, roots,
			`path "` + filepath.Join(root, "missing") + `" does not exist or cannot be resolved; source_roots admits only existing paths`},
		{"path but no roots configured", config.SourceEntry{Type: "git", Path: filepath.Join(root, "repo")}, nil,
			"path-based source registration requires configured source_roots (none set)"},
	}
	t.Chdir(root)
	cases = append(cases, struct {
		name    string
		src     config.SourceEntry
		roots   []string
		wantErr string
	}{"relative path that resolves under a root", config.SourceEntry{Type: "ast", Path: "repo"}, roots,
		`path "repo" is relative; source_roots admits only an absolute path, since a relative one is read from the server's working directory`})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Enforce(t.Context(), tc.src, tc.roots)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("Enforce = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || err.Error() != tc.wantErr):
				t.Fatalf("Enforce = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
