package ast

import (
	"fmt"
	"os"

	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/inroot"
)

// FileExists reports whether path names an existing regular file that
// resolves inside root. Shared by the per-language import/module resolvers
// (Java/TS/Python), which probe the source tree to map an imported name to its
// defining file. A file reached through a link out of the root is never a
// definition: the walk never reads it, so an edge to it would aim at an entity
// built from outside the root. The same holds for a file in Cargo's output.
func FileExists(root, path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && !inroot.Escapes(root, path) && !buildoutput.Under(root, path)
}

// ReadInRoot reads path, a file a resolver reaches while resolving another
// file's imports or calls, unless it resolves outside root or is Cargo output.
func ReadInRoot(root, path string) ([]byte, error) {
	if inroot.Escapes(root, path) {
		return nil, fmt.Errorf("%s resolves outside the source root %s", path, root)
	}
	if buildoutput.Under(root, path) {
		return nil, fmt.Errorf("%s is build output", path)
	}
	return os.ReadFile(path)
}
