package buildoutput

import (
	"os"
	"path/filepath"
	"testing"
)

// spec: rust-symbol-extraction / Cargo build output is not source
func TestIsCargoTarget(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"target/CACHEDIR.TAG", "src/target/mod.rs", "cache/CACHEDIR.TAG", "target/debug/x.rs"} {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]bool{"target": true, "src/target": false, "cache": false, "target/debug": false} {
		if got := IsCargoTarget(filepath.Join(root, dir)); got != want {
			t.Errorf("IsCargoTarget(%s) = %v, want %v", dir, got, want)
		}
	}
	for path, want := range map[string]bool{"target/debug/x.rs": true, "src/target/mod.rs": false, "target": false} {
		if got := Under(root, filepath.Join(root, path)); got != want {
			t.Errorf("Under(%s) = %v, want %v", path, got, want)
		}
	}
	if Under(filepath.Join(root, "target"), filepath.Join(root, "target/debug/x.rs")) {
		t.Error("a source rooted inside the directory skips nothing")
	}
}
