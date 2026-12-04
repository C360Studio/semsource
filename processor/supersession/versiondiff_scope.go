package supersession

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	gtypes "github.com/c360studio/semengine/graph"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semsource/entityid"
)

// versionHint closes every missing-version note: where versions come from.
const versionHint = `versions are the source's "version" setting; git tags and commit IDs have no automatic meaning here`

// storedSystem is the system segment ast-source stores for project at
// version: the component passes entityid.ScopedSystemSlug to its parsers as
// their project (processor/ast-source/component.go:350,381), and
// NewScopedCodeEntity slugs that again (source/ast/entities.go:125). The
// second pass is not idempotent at the length cap (a cut landing on a
// hyphen), so the diff must use this spelling, never ScopedSystemSlug alone.
func storedSystem(project, version string) string {
	return entityid.SystemSlug(entityid.ScopedSystemSlug(project, version))
}

// versionPattern is the six-position pattern of the entities of project at
// version inside prefix: the prefix's positions stay literal, the system
// position is the stored system, and the rest are open. A non-empty prefix
// must be a valid literal prefix (SemEngine's prefix validator), so a
// configured wildcard or an overlong prefix is an error, never a wider read.
// It returns false when the prefix fixes the system to another, so the
// version is outside the configured scope, or when no ID within SemEngine's
// byte cap could match.
func versionPattern(prefix, project, version string) (string, bool, error) {
	pos := []string{"*", "*", "*", "*", "*", "*"}
	if boundary := strings.TrimSuffix(prefix, "."); boundary != "" {
		if err := semtypes.ValidateEntityIDPrefix(boundary); err != nil {
			return "", false, fmt.Errorf("configured prefix %q: %w", prefix, err)
		}
		copy(pos, strings.Split(boundary, "."))
	}
	system := storedSystem(project, version)
	if system == "" || (pos[2] != "*" && pos[2] != system) {
		return "", false, nil
	}
	pos[2] = system
	// Each open position stands for at least one byte, so the pattern's length
	// is the shortest ID it can match. Past the ID cap no entity can match, and
	// SemEngine refuses the pattern: the intersection is empty, not an error.
	pattern := strings.Join(pos, ".")
	if len(pattern) > semtypes.MaxEntityIDBytes {
		return "", false, nil
	}
	return pattern, true, nil
}

// versionListing is one distinct pattern and the requested versions it
// stands for (two version strings can share a system, as v1.0 and v1-0 do).
type versionListing struct {
	pattern  string
	versions []string
}

// listVersions lists the entities of req's two versions, each distinct
// pattern once, under one shared maxEntities budget. unchecked names the
// requested versions whose listing the budget cut short or never started.
// Distinct patterns differ in the system position, so no entity is listed
// twice.
func listVersions(ctx context.Context, q prefixQuerier, prefix string, req VersionDiffRequest, maxEntities int) ([]gtypes.EntityState, []string, error) {
	var listings []versionListing
	for _, v := range []string{req.From, req.To} {
		p, ok, err := versionPattern(prefix, req.Project, v)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		if i := slices.IndexFunc(listings, func(l versionListing) bool { return l.pattern == p }); i >= 0 {
			if !slices.Contains(listings[i].versions, v) {
				listings[i].versions = append(listings[i].versions, v)
			}
			continue
		}
		listings = append(listings, versionListing{pattern: p, versions: []string{v}})
	}
	var out []gtypes.EntityState
	var unchecked []string
	for _, l := range listings {
		remaining := maxEntities - len(out)
		if remaining <= 0 {
			unchecked = append(unchecked, l.versions...)
			continue
		}
		entities, truncated, err := q.queryPatternAll(ctx, l.pattern, remaining)
		if err != nil {
			return out, unchecked, err
		}
		out = append(out, entities...)
		if truncated {
			unchecked = append(unchecked, l.versions...)
		}
	}
	return out, unchecked, nil
}

// scopedDiff enumerates req's two versions, diffs them (confirming one-sided
// entries by exact read) and, when a version has no entities, closes the note
// with the versions configured to retry with. A version whose listing the
// budget cut short is named, so its miss reads as unchecked, not absent. It
// returns nil pairs for the missing-version answer.
func scopedDiff(ctx context.Context, q prefixQuerier, r exactReader, req VersionDiffRequest, cfg Config, configured map[string][]string, note string) (VersionDiffResponse, map[string]sidePair, error) {
	entities, unchecked, err := listVersions(ctx, q, cfg.Prefix, req, cfg.maxEntities())
	if err != nil {
		return VersionDiffResponse{}, nil, fmt.Errorf("enumerate entities: %w", err)
	}
	if len(unchecked) > 0 {
		note = appendNote(note, "enumeration hit max_entities; result may be incomplete")
	}
	resp, pairs := diffEntities(ctx, r, entities, req, cfg.Prefix, note, maxConfirmReads)
	if pairs == nil {
		for _, v := range unchecked {
			resp.Note = appendNote(resp.Note, fmt.Sprintf("max_entities stopped the listing of version %q before it completed, so it may hold entities", v))
		}
		resp.Note = appendNote(resp.Note, retryHint(configured, req.Project))
	}
	return resp, pairs, nil
}

// retryHint names what to ask for instead: the project's configured versions,
// or, for a project with none, the projects that have some, or that no source
// declares a version.
func retryHint(configured map[string][]string, project string) string {
	if versions := configured[project]; len(versions) > 0 {
		return fmt.Sprintf("configured versions for project %q: %s; %s", project, strings.Join(versions, ", "), versionHint)
	}
	if len(configured) == 0 {
		return "no source declares a version; " + versionHint
	}
	projects := make([]string, 0, len(configured))
	for p := range configured {
		projects = append(projects, p)
	}
	sort.Strings(projects)
	return fmt.Sprintf("project %q has no configured version; projects with configured versions: %s; %s",
		project, strings.Join(projects, ", "), versionHint)
}
