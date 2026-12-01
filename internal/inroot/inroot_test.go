package inroot

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// fixture builds, under one temp directory:
//
//	outside/secret.txt      a file outside the root
//	root/a.txt              a regular file
//	root/sub/b.txt          a regular file one level down
//	root/out.txt            -> ../outside/secret.txt   (escapes)
//	root/dangling.txt       -> missing                 (does not resolve)
//	root/in.txt             -> a.txt                   (stays inside)
//	root/sub/up.txt         -> ../a.txt                (stays inside)
//	root/outdir             -> ../outside              (escapes; a directory)
//	via                     -> root                    (the root reached through a link)
//
// t.TempDir lives under a linked system directory on macOS, so every case
// also runs with a linked ancestor.
func fixture(t *testing.T) (base string) {
	t.Helper()
	base = t.TempDir()
	mustWrite(t, filepath.Join(base, "outside", "secret.txt"), "OUTSIDE-MARKER")
	mustWrite(t, filepath.Join(base, "root", "a.txt"), "a")
	mustWrite(t, filepath.Join(base, "root", "sub", "b.txt"), "b")
	mustLink(t, filepath.Join("..", "outside", "secret.txt"), filepath.Join(base, "root", "out.txt"))
	mustLink(t, "missing", filepath.Join(base, "root", "dangling.txt"))
	mustLink(t, "a.txt", filepath.Join(base, "root", "in.txt"))
	mustLink(t, filepath.Join("..", "a.txt"), filepath.Join(base, "root", "sub", "up.txt"))
	mustLink(t, filepath.Join("..", "outside"), filepath.Join(base, "root", "outdir"))
	mustLink(t, "root", filepath.Join(base, "via"))
	return base
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// walked returns, relative to root, every non-directory path Walk hands fn,
// and the skip count.
func walked(t *testing.T, root string) ([]string, int) {
	t.Helper()
	var got []string
	skipped, err := Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !strings.HasPrefix(path, root) {
			t.Errorf("path %q is not reported under root %q", path, root)
		}
		if !info.IsDir() {
			rel, _ := filepath.Rel(root, path)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	sort.Strings(got)
	return got, skipped
}

// TestWalk: links that resolve outside the root or not at all are skipped and
// counted; links that stay inside are handed on under their own path; a root
// reached through a link is descended and reported under its own name.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWalk(t *testing.T) {
	base := fixture(t)
	want := []string{"a.txt", "in.txt", "sub/b.txt", "sub/up.txt"}

	for _, root := range []string{filepath.Join(base, "root"), filepath.Join(base, "via")} {
		got, skipped := walked(t, root)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Walk(%s) files = %q, want %q", filepath.Base(root), got, want)
		}
		if skipped != 3 {
			t.Errorf("Walk(%s) skipped = %d, want 3 (out.txt, dangling.txt, outdir)", filepath.Base(root), skipped)
		}
	}
}

// TestWalk_RootCallbackKeepsTheRootSpelling: callers compare the first
// callback's path with the root they passed, so it is reported verbatim.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWalk_RootCallbackKeepsTheRootSpelling(t *testing.T) {
	base := fixture(t)
	for _, root := range []string{filepath.Join(base, "root") + "/", filepath.Join(base, "via")} {
		var first string
		if _, err := Walk(root, func(path string, _ os.FileInfo, err error) error {
			if first == "" {
				first = path
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if first != root {
			t.Errorf("first callback path = %q, want the root as passed, %q", first, root)
		}
	}
}

// TestWalk_MissingRoot keeps filepath.Walk's error for a root that does not
// exist.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWalk_MissingRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	var calls int
	_, err := Walk(root, func(_ string, _ os.FileInfo, err error) error {
		calls++
		return err
	})
	if !os.IsNotExist(err) || calls != 1 {
		t.Fatalf("Walk(missing) = %v after %d callbacks, want a not-exist error after 1", err, calls)
	}
}

// TestEscapes: a link that leaves the root or does not resolve escapes, and so
// does a regular file reached through a linked directory that leaves the
// root; a path that stays inside, or no longer exists, does not.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestEscapes(t *testing.T) {
	base := fixture(t)
	root := filepath.Join(base, "root")
	cases := map[string]bool{
		"a.txt":             false,
		"in.txt":            false,
		"sub/up.txt":        false,
		"out.txt":           true,
		"dangling.txt":      true,
		"outdir":            true,
		"outdir/secret.txt": true,
		"never-existed":     false,
	}
	for name, want := range cases {
		for _, r := range []string{root, filepath.Join(base, "via")} {
			if got := Escapes(r, filepath.Join(r, name)); got != want {
				t.Errorf("Escapes(%s, %s) = %v, want %v", filepath.Base(r), name, got, want)
			}
		}
	}
	if !Escapes(filepath.Join(base, "absent-root"), filepath.Join(root, "in.txt")) {
		t.Error("a link under a root that does not resolve must be treated as escaping")
	}
}

// TestReport writes one summary line, and nothing when no link was skipped.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestReport(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	Report(logger, "/srv/docs", 0)
	Report(logger, "/srv/docs", 2)
	const want = `level=WARN msg="skipped symbolic links that do not resolve inside the source root" root=/srv/docs skipped=2` + "\n"
	if buf.String() != want {
		t.Fatalf("Report output\n got: %q\nwant: %q", buf.String(), want)
	}
}

// TestResolve_FollowsALinkBeforeAParentSegment: a parent segment after a link
// is taken from the link's target, as the operating system takes it when a
// process opens the path, not removed textually first. The directory Resolve
// reports is the directory a git process given the same path would open.
//
// spec: source-lifecycle / A path-based registration is confined to the resolved source roots
func TestResolve_FollowsALinkBeforeAParentSegment(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	inner := filepath.Join(base, "outside", "inner")
	for _, dir := range []string{root, inner} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(inner, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	// Built by concatenation: filepath.Join would clean the parent segment away.
	path := root + string(os.PathSeparator) + "escape" + string(os.PathSeparator) + ".."

	resolved, err := Resolve(path)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	opened, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := os.Stat(resolved)
	if err != nil {
		t.Fatal(err)
	}
	outside, err := os.Stat(filepath.Join(base, "outside"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(checked, opened) || !os.SameFile(checked, outside) {
		t.Errorf("Resolve(%q) = %q, which is not the directory the path opens (%s/outside)", path, resolved, base)
	}
	resolvedRoot, err := Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	if Inside(resolvedRoot, path) {
		t.Errorf("Inside(root, %q) = true, want false: the path opens a directory outside the root", path)
	}
}

// TestWalk_LinkedRootReportsItsOwnName: the root callback of a root that is a
// link describes the target's directory but under the root's own name, so a
// callback that judges names (exclusions, hidden directories) judges the name
// the root was configured by, as the watchers do.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWalk_LinkedRootReportsItsOwnName(t *testing.T) {
	base := fixture(t)
	via := filepath.Join(base, "via")
	var name string
	var isDir bool
	if _, err := Walk(via, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == via {
			name, isDir = info.Name(), info.IsDir()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if name != "via" || !isDir {
		t.Errorf("root callback info = name %q, dir %v; want name \"via\", a directory", name, isDir)
	}
}
