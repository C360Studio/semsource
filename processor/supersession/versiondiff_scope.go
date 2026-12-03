package supersession

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semsource/entityid"
)

// versionHint closes every missing-version note: where versions come from.
const versionHint = `versions are the source's "version" setting; git tags and commit IDs have no automatic meaning here`

// versionPattern is the six-position pattern of the entities of project at
// version inside prefix: the prefix's positions stay literal, the system
// position is the version-scoped system ast-source writes
// (entityid.ScopedSystemSlug), and the rest are open. It returns false when
// prefix fixes the system to another, so the version is outside the
// configured scope.
func versionPattern(prefix, project, version string) (string, bool) {
	pos := []string{"*", "*", "*", "*", "*", "*"}
	if boundary := strings.TrimSuffix(prefix, "."); boundary != "" {
		segs := strings.Split(boundary, ".")
		if len(segs) > len(pos) {
			return "", false
		}
		copy(pos, segs)
	}
	system := entityid.ScopedSystemSlug(project, version)
	if system == "" || (pos[2] != "*" && pos[2] != system) {
		return "", false
	}
	pos[2] = system
	return strings.Join(pos, "."), true
}

// listVersions lists the entities of req's two versions: each distinct pattern
// once (two version strings can share a system, as v1.0 and v1-0 do), under
// one shared maxEntities budget. truncated reports that the budget stopped a
// listing short or left one unlisted. Distinct patterns differ in the system
// position, so no entity is listed twice.
func listVersions(ctx context.Context, q prefixQuerier, prefix string, req VersionDiffRequest, maxEntities int) ([]gtypes.EntityState, bool, error) {
	var patterns []string
	for _, v := range []string{req.From, req.To} {
		if p, ok := versionPattern(prefix, req.Project, v); ok && !slices.Contains(patterns, p) {
			patterns = append(patterns, p)
		}
	}
	var out []gtypes.EntityState
	for _, p := range patterns {
		remaining := maxEntities - len(out)
		if remaining <= 0 {
			return out, true, nil
		}
		entities, truncated, err := q.queryPatternAll(ctx, p, remaining)
		if err != nil {
			return out, false, err
		}
		out = append(out, entities...)
		if truncated {
			return out, true, nil
		}
	}
	return out, false, nil
}

// scopedDiff enumerates req's two versions, diffs them (confirming one-sided
// entries by exact read) and, when a version has no entities, closes the note
// with the configured versions to retry with, unless the budget cut the
// listing short. It returns nil pairs for the missing-version answer.
func scopedDiff(ctx context.Context, q prefixQuerier, r exactReader, req VersionDiffRequest, cfg Config, note string) (VersionDiffResponse, map[string]sidePair, error) {
	entities, truncated, err := listVersions(ctx, q, cfg.Prefix, req, cfg.maxEntities())
	if err != nil {
		return VersionDiffResponse{}, nil, fmt.Errorf("enumerate entities: %w", err)
	}
	if truncated {
		note = appendNote(note, "enumeration hit max_entities; result may be incomplete")
	}
	resp, pairs := diffEntities(ctx, r, entities, req, cfg.Prefix, note, maxConfirmReads)
	// A spent budget can leave a requested version unlisted, so the miss is
	// not evidence the version is absent: offering it as a retry would
	// contradict the answer.
	if pairs == nil && !truncated {
		resp.Note = appendNote(resp.Note, retryHint(cfg.ConfiguredVersions, req.Project))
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
