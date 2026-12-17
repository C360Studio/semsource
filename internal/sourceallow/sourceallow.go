// Package sourceallow enforces the filesystem-root allowlist for path-based
// source registration arriving over an external boundary (the HTTP façade and
// the MCP gateway — ADR-0007 §3), at admission and again at every boot for the
// sources so admitted (sourcemanifest.RecheckAdmitted, #506). URL-only sources are unaffected; the in-mesh
// NATS path and config-file sources are operator-trusted and do not go through
// this guard.
package sourceallow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/workspace"
)

// globChars are the characters a glob reads as pattern syntax rather than as
// part of a name: processor/ast-source/paths.go (containsGlob, then
// doublestar) and source/ast/java/imports.go (filepath.Glob).
const globChars = `*?[\`

// Enforce rejects a path-based source whose path is not under an allowlisted
// root. An empty allowlist refuses all path-based registrations (no arbitrary
// host paths). The path and every root are resolved, symbolic links included,
// before the containment check: comparing text alone would admit a path that
// lies beneath a root by name but is, or passes through, a link to somewhere
// outside it. A path that does not resolve is refused; a root that does not
// resolve admits nothing. A path with a ".." element is refused: the
// operating system applies it after following the links before it, while the
// sources clean it away textually (filepath.Abs, filepath.Join), so the two
// can name different directories. A path holding a glob character is refused
// too: the AST source, which ast and repo registrations spawn, expands a path
// holding *, ? or [ as a pattern at startup, and Java import resolution globs
// beneath that root, where \ escapes; either can select a directory other
// than the one checked. Glob paths stay available to the configuration file.
// A relative path is refused: each process start resolves it against its own
// working directory, which is not the caller's (#506).
// Every other path names the same directory at every stage, and is passed on
// unchanged.
// A git or repo source is admitted only at a repository's top level whose
// git directory and common directory also lie under a root (enforceGitData).
func Enforce(ctx context.Context, src config.SourceEntry, roots []string) error {
	paths := sourcePaths(src)
	if len(paths) == 0 {
		return nil // url-only source — allowlist not applicable
	}
	if len(roots) == 0 {
		return errors.New("path-based source registration requires configured source_roots (none set)")
	}
	resolvedRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		if resolved, err := inroot.Resolve(root); err == nil {
			resolvedRoots = append(resolvedRoots, resolved)
		}
	}
	for _, p := range paths {
		if hasParentElement(p) {
			return fmt.Errorf("path %q contains a \"..\" segment; source_roots admits only a path without one, "+
				"so the directory checked is the directory the source opens", p)
		}
		if strings.ContainsAny(p, globChars) {
			return fmt.Errorf("path %q contains a glob character (*, ?, [ or \\); source_roots admits only a path "+
				"without one, so the directory checked is the directory the source opens", p)
		}
		if !filepath.IsAbs(p) {
			return fmt.Errorf("path %q is relative; source_roots admits only an absolute path, "+
				"since a relative one is read from the server's working directory", p)
		}
		if _, err := inroot.Resolve(p); err != nil {
			return fmt.Errorf("path %q does not exist or cannot be resolved; source_roots admits only existing paths", p)
		}
		if !underAnyRoot(p, resolvedRoots) {
			return fmt.Errorf("path %q is outside the allowlisted source_roots", p)
		}
	}
	if (src.Type == "git" || src.Type == "repo") && src.Path != "" {
		return enforceGitData(ctx, src.Path, resolvedRoots)
	}
	return nil
}

// enforceGitData admits a git or repo source only at a repository's top
// level whose git directory and common directory, links followed, both lie
// under a root. Git searches parents for a repository and follows a .git
// file, a linked .git directory and a commondir file, so the registered
// directory alone does not say where history is read from (#507).
//
// shortcut: checked at admission and at every boot; git data rewritten between
// them (a .git file, commondir) is trusted, and objects/info/alternates is
// never read. Re-check at every
// ingest if untrusted callers gain write access to the roots.
func enforceGitData(ctx context.Context, path string, resolvedRoots []string) error {
	if err := workspace.RequireRepoRoot(ctx, path); err != nil {
		return fmt.Errorf("path %q is refused: %w; source_roots admits a git source only at a repository's top level", path, err)
	}
	gitDir, commonDir, err := workspace.GitDirs(ctx, path)
	if err != nil {
		return fmt.Errorf("path %q is refused: %w; source_roots admits a git source only when its git data can be resolved", path, err)
	}
	for _, dir := range []string{gitDir, commonDir} {
		if !underAnyRoot(dir, resolvedRoots) {
			return fmt.Errorf("path %q keeps its git data at %s, outside the allowlisted source_roots", path, dir)
		}
	}
	return nil
}

// hasParentElement reports whether path has a ".." element.
func hasParentElement(path string) bool {
	for _, elem := range strings.Split(filepath.ToSlash(path), "/") {
		if elem == ".." {
			return true
		}
	}
	return false
}

func sourcePaths(src config.SourceEntry) []string {
	out := make([]string, 0, 1+len(src.Paths))
	if src.Path != "" {
		out = append(out, src.Path)
	}
	out = append(out, src.Paths...)
	return out
}

func underAnyRoot(path string, resolvedRoots []string) bool {
	for _, root := range resolvedRoots {
		if inroot.Inside(root, path) {
			return true
		}
	}
	return false
}
