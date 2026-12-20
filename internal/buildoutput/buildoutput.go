// Package buildoutput recognises Cargo's output directory, which holds
// generated and copied source that is not the repository's own (rust-parser D7).
package buildoutput

import (
	"os"
	"path/filepath"
)

// IsCargoTarget reports whether dir is a `target` directory holding the
// CACHEDIR.TAG Cargo writes into it. The name alone is not enough: a crate can
// have a module directory called target.
func IsCargoTarget(dir string) bool {
	if filepath.Base(dir) != "target" {
		return false
	}
	_, err := os.Lstat(filepath.Join(dir, "CACHEDIR.TAG"))
	return err == nil
}

// Under reports whether path lies inside a Cargo target strictly below root.
// Watchers ask when they emit an event, because a first build creates the
// directory before its tag.
func Under(root, path string) bool {
	for dir := filepath.Dir(path); len(dir) > len(root); dir = filepath.Dir(dir) {
		if IsCargoTarget(dir) {
			return true
		}
	}
	return false
}
