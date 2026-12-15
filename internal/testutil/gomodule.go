package testutil

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
	modzip "golang.org/x/mod/zip"
)

// ServeGoModule makes version v1.0.0 of module mod, holding files
// (module-relative path to source), the only module the go command can
// download for the rest of the test: from a file proxy, with no network and an
// empty module cache. A consumer requires it, needs no replace directive, and
// writes the returned go.sum beside its go.mod. It uses t.Setenv, so the
// calling test must not be parallel.
func ServeGoModule(t *testing.T, mod string, files map[string]string) (goSum string) {
	t.Helper()
	const version = "v1.0.0"
	proxy := t.TempDir()
	dir := filepath.Join(proxy, filepath.FromSlash(mod), "@v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	for rel, text := range files {
		full := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{
		"list":            version + "\n",
		version + ".info": `{"Version":"` + version + `"}`,
		version + ".mod":  files["go.mod"],
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	z, err := os.Create(filepath.Join(dir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := modzip.CreateFromDir(z, module.Version{Path: mod, Version: version}, src); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	zipSum, err := dirhash.HashZip(z.Name(), dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	modSum, err := dirhash.Hash1([]string{"go.mod"}, func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(files["go.mod"])), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A file URL is absolute and slash-separated, with a leading slash on
	// every platform.
	t.Setenv("GOPROXY", "file://"+path.Join("/", strings.TrimPrefix(filepath.ToSlash(proxy), "/")))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	// Not GOWORK: the type checker sets it for every load.
	return fmt.Sprintf("%s %s %s\n%s %s/go.mod %s\n", mod, version, zipSum, mod, version, modSum)
}
