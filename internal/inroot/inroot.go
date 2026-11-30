// Package inroot keeps filesystem ingestion inside its source root. A symbolic
// link inside a root is read only when its resolved location lies inside the
// root's resolved location; a link that resolves outside, or does not resolve,
// is skipped unread and counted. Without this, a link placed in a registered
// tree would make a file outside it part of the graph. Linked directories are
// never descended, as filepath.Walk already guarantees. Standard library only.
package inroot

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Resolve returns root's absolute location with every symbolic link in it
// resolved. Both sides of a containment check are resolved, because a system
// directory can itself be a link (macOS /var and /tmp). Components are taken
// in order, as the operating system takes them when the path is opened, so a
// parent segment after a link leaves the link's target: the path is never
// cleaned first, which would drop "link/.." before the link is followed.
func Resolve(root string) (string, error) {
	if !filepath.IsAbs(root) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		root = wd + string(os.PathSeparator) + root
	}
	return filepath.EvalSymlinks(root)
}

// Inside reports whether path's resolved location is resolvedRoot or lies
// beneath it. resolvedRoot is a value from Resolve. A path that does not
// resolve is not inside.
func Inside(resolvedRoot, path string) bool {
	resolved, err := Resolve(path)
	if err != nil {
		return false
	}
	return resolved == resolvedRoot ||
		strings.HasPrefix(resolved, strings.TrimSuffix(resolvedRoot, string(os.PathSeparator))+string(os.PathSeparator))
}

// Escapes reports whether path, which exists, resolves outside root: it is a
// link that leaves the root or does not resolve, it is reached through a
// linked directory that leaves the root, or root cannot be resolved. A path
// that no longer exists does not escape. Watch paths call it before reading a
// changed file.
func Escapes(root, path string) bool {
	if _, err := os.Lstat(path); err != nil {
		return false
	}
	resolvedRoot, err := Resolve(root)
	if err != nil {
		return true
	}
	return !Inside(resolvedRoot, path)
}

// Physical returns the directory a walk or watch of root descends: root
// itself, or its resolved location when root is a symbolic link. A notifier
// may follow a linked watch path and name its events by the target (kqueue),
// so a linked root is watched at its target on every platform and Logical
// maps the names back.
func Physical(root string) string {
	if info, err := os.Lstat(root); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if resolved, err := Resolve(root); err == nil {
			return resolved
		}
	}
	return root
}

// Logical maps a path at or beneath physical, a value from Physical, to the
// same place under root's own spelling, so relative paths and entity identity
// do not depend on where a linked root points. Any other path is returned
// unchanged.
func Logical(root, physical, path string) string {
	if physical == "" || physical == root {
		return path
	}
	rel, err := filepath.Rel(physical, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return path
	}
	if rel == "." {
		return root
	}
	return filepath.Join(root, rel)
}

// Walk walks root as filepath.Walk does, except that a symbolic link that
// resolves outside root, or does not resolve, is never handed to fn: it is
// skipped and counted in the returned total. A link that resolves inside is
// handed to fn under its own path, as before. A root that is itself a link to
// a directory is descended, and every path is still reported under root's own
// spelling, so relative paths and entity identity do not depend on where the
// link points.
func Walk(root string, fn filepath.WalkFunc) (skipped int, err error) {
	resolvedRoot, rerr := Resolve(root)
	if rerr != nil {
		// A root that does not resolve yields the error filepath.Walk reports.
		return 0, filepath.Walk(root, fn)
	}
	walkRoot := Physical(root)
	err = filepath.Walk(walkRoot, func(path string, info os.FileInfo, walkErr error) error {
		if path == walkRoot && walkRoot != root && info != nil {
			info = namedInfo{FileInfo: info, name: filepath.Base(root)}
		}
		path = Logical(root, walkRoot, path)
		if walkErr == nil && info.Mode()&os.ModeSymlink != 0 && !Inside(resolvedRoot, path) {
			skipped++
			return nil
		}
		return fn(path, info, walkErr)
	})
	return skipped, err
}

// namedInfo is a linked root's directory under the root's own name, so a
// callback that judges names judges the one the root was configured by.
type namedInfo struct {
	os.FileInfo
	name string
}

// Name returns the root's own name.
func (n namedInfo) Name() string { return n.name }

// Report writes the one summary line a pass emits for a root whose walk
// skipped links, never one line per file. It writes nothing when none were.
func Report(logger *slog.Logger, root string, skipped int) {
	if skipped == 0 {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn("skipped symbolic links that do not resolve inside the source root", "root", root, "skipped", skipped)
}
