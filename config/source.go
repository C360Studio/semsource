package config

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/c360studio/semsource/storage/s3store"
)

// validSourceTypes lists all supported source handler types.
//
// Read through SourceTypes rather than copied: the list appeared in three
// places before — this map, the error message below, and the type switch in
// internal/sourcespawn — and nothing checked that they agreed.
var validSourceTypes = map[string]bool{
	"git":    true,
	"repo":   true,
	"ast":    true,
	"docs":   true,
	"config": true,
	"url":    true,
	"image":  true,
	"video":  true,
	"audio":  true,
	"s3":     true,
}

// SourceTypes returns the source types configuration accepts, sorted.
//
// Exported because the invariant that matters spans a package boundary: every
// type accepted here must be constructible by internal/sourcespawn, and while
// the set was unexported that agreement could only be maintained by hand. A
// type accepted here and missing there passes `semsource validate` and then
// fails at `semsource run` — loudly, with a typed error, so not silent
// degradation — but validate has still made a promise it had no way to check.
// internal/sourcespawn tests against this list so the promise is checkable.
func SourceTypes() []string {
	out := make([]string, 0, len(validSourceTypes))
	for sourceType := range validSourceTypes {
		out = append(out, sourceType)
	}
	sort.Strings(out)
	return out
}

// SourceEntry represents a single source to be ingested.
// Fields are selectively populated based on the source Type.
type SourceEntry struct {
	// Type identifies the handler: git, ast, docs, config, url.
	Type string `json:"type"`

	// URL is the remote endpoint for git and url source types.
	URL string `json:"url,omitempty"`

	// Branch specifies the git branch to track.
	Branch string `json:"branch,omitempty"`

	// Path is the local filesystem path for ast sources.
	Path string `json:"path,omitempty"`

	// Paths is a list of filesystem paths for docs and config sources.
	Paths []string `json:"paths,omitempty"`

	// Language specifies the programming language for ast sources (e.g., "go").
	// Superseded by Languages when both are set; kept for back-compat.
	Language string `json:"language,omitempty"`

	// Languages lists the programming languages for ast (and expanded repo)
	// sources — registered parser names: go, typescript, javascript, java,
	// python, svelte. When set it wins over the singular Language, whose value
	// (if also set) must appear in the list (compose-packaging-hardening D4: a
	// polyglot workspace must not get a silently partial graph).
	Languages []string `json:"languages,omitempty"`

	// Version is an optional explicit version for ast (and expanded repo)
	// sources. Non-empty, it flows to the ast component's version-scoped entity
	// IDs and code.artifact.version triples — the input the supersession pass
	// and code_changes relate (version-registration-surface D1). Empty keeps
	// version-independent IDs byte-for-byte. Never defaulted from a ref: branch
	// identity already scopes IDs, and an implicit version would re-key
	// existing multi-branch deployments.
	Version string `json:"version,omitempty"`

	// Project optionally overrides the path-derived project identity for ast
	// (and expanded repo) sources. Supersession corresponds entities BY
	// project, so registering two versions of one dependency at two paths
	// requires declaring the shared project explicitly — path slugs differ per
	// version directory (D1 amendment). Slugified for ID-safety; empty keeps
	// the path-derived project byte-for-byte.
	Project string `json:"project,omitempty"`

	// URLs is a list of HTTP/S URLs for url sources.
	URLs []string `json:"urls,omitempty"`

	// Bucket is the object store bucket for s3 sources. Required for that
	// type; it is also what the entity-ID system slug derives from when
	// Project is empty.
	Bucket string `json:"bucket,omitempty"`

	// Prefix scopes an s3 source to part of its bucket. Empty means the whole
	// bucket, which only suits a bucket that holds documents and nothing else.
	Prefix string `json:"prefix,omitempty"`

	// Endpoint is the S3-compatible endpoint URL for s3 sources, scheme
	// included. Empty means AWS. There is deliberately no credential field
	// here or anywhere else on this struct: this document is watched and
	// replicated through KV, so a key placed on it would be distributed well
	// beyond the process that needs it. Credentials come from the process
	// environment.
	Endpoint string `json:"endpoint,omitempty"`

	// Region is forwarded to an s3 source's store for request signing.
	// Self-hosted stores generally ignore it; AWS does not.
	Region string `json:"region,omitempty"`

	// PathStyle selects path-style bucket addressing for s3 sources, which
	// self-hosted stores reached by IP, or by a name with no wildcard DNS
	// record, require.
	PathStyle bool `json:"path_style,omitempty"`

	// PollInterval controls how often poll-based sources check their origin
	// for changes. Must be parseable as a Go time.Duration.
	// Applies to: git (default "60s"), url (default "300s").
	// Ignored by fsnotify-based sources (docs, config, ast).
	PollInterval string `json:"poll_interval,omitempty"`

	// IndexInterval controls how often ast sources perform a full reindex
	// sweep on top of fsnotify. Must be parseable as a Go time.Duration.
	// Default "60s" when Watch is true; empty when Watch is false (a true
	// freeze — no watcher AND no periodic reindex, matching the documented
	// one-shot snapshot semantics). An explicit value is always honored
	// regardless of Watch — that is the opt-back-in to periodic tracking for
	// an otherwise-frozen source. "0s" also disables periodic reindex.
	// Only applicable to "ast" source type.
	IndexInterval string `json:"index_interval,omitempty"`

	// IndexVendoredJS opts an ast source back into extracting symbols from an
	// unminified JS file that sits beside its minified twin (jquery.js next to
	// jquery.min.js). By default such a twin is indexed as its file entity only,
	// like the minified file itself (asset-ingestion-guards, #334).
	// Only applicable to "ast" source type.
	IndexVendoredJS bool `json:"index_vendored_js,omitempty"`

	// Branches is a list of branch name patterns to track in multi-branch mode.
	// Supports glob patterns: ["*"], ["main", "scenario/*"].
	// When empty, single-branch mode is used (tracks Branch field only).
	// Only applicable to "repo" and "git" source types.
	Branches []string `json:"branches,omitempty"`

	// BranchPollInterval is how often the runtime check looks for branch
	// changes. Must be parseable as a Go time.Duration (e.g., "15s").
	// Default: "15s" for a local source; "5m" for a remote (url) source, whose
	// check reaches the remote.
	// Only used when Branches is set.
	BranchPollInterval string `json:"branch_poll_interval,omitempty"`

	// MaxBranches is the safety cap on concurrent branch tracking.
	// Default: 50. Only used when Branches is set.
	MaxBranches int `json:"max_branches,omitempty"`

	// BranchSlug is set internally by multi-branch expansion to scope
	// entity IDs per branch. Not user-configurable.
	BranchSlug string `json:"-"`

	// InstanceSuffix is set internally by submodule expansion to keep
	// component INSTANCE names unique per parent repo while entity identity
	// (project/version) stays canonical. Two parents linking the same
	// submodule at the same SHA must publish byte-identical entity IDs from
	// two separate instances — a shared instance name would make one
	// parent's registration overwrite the other's, and removing one parent
	// would tear down the survivor's instance. Not user-configurable.
	InstanceSuffix string `json:"-"`

	// Watch enables continuous file-system or network watching for this source.
	Watch bool `json:"watch,omitempty"`

	// Submodules controls git submodule materialization for git and repo
	// sources. Default (nil) is ON — a clone that silently omits submodule
	// trees is missing code, which is the failure mode submodule support
	// exists to prevent. Explicit false opts out; declared-but-skipped
	// submodule paths are still reported on source status as excluded by
	// configuration.
	Submodules *bool `json:"submodules,omitempty"`

	// Extensions filters which file extensions to scan (e.g., ["png", "jpg"]).
	// Used by image and video sources. Empty means use handler defaults.
	Extensions []string `json:"extensions,omitempty"`

	// MaxFileSize is the maximum file size to ingest (e.g., "50MB").
	// Used by image and video sources. Empty means use handler default.
	MaxFileSize string `json:"max_file_size,omitempty"`

	// GenerateThumbnails controls whether thumbnails are generated for large images.
	// Used by image sources.
	GenerateThumbnails *bool `json:"generate_thumbnails,omitempty"`

	// ThumbnailMaxDim is the maximum dimension (width or height) for generated thumbnails.
	// Used by image sources. Default: 512.
	ThumbnailMaxDim int `json:"thumbnail_max_dim,omitempty"`

	// KeyframeMode controls how keyframes are extracted from video sources.
	// Valid values: "interval", "scene", "iframes". Default: "interval".
	KeyframeMode string `json:"keyframe_mode,omitempty"`

	// KeyframeInterval is the time between keyframe extractions for interval mode.
	// Must be parseable as a Go time.Duration (e.g., "30s"). Used by video sources.
	KeyframeInterval string `json:"keyframe_interval,omitempty"`

	// SceneThreshold is the scene-change sensitivity for scene-based keyframe extraction.
	// Range: 0.0 (detect every frame) to 1.0 (detect only major scene changes).
	// Used by video sources in scene mode.
	SceneThreshold float64 `json:"scene_threshold,omitempty"`
}

// EffectiveLanguages resolves the plural/singular language fields into the
// language list a spawned ast component should parse: Languages when set,
// else the singular Language, else nil (the spawner applies its own default).
func (s SourceEntry) EffectiveLanguages() []string {
	if len(s.Languages) > 0 {
		return s.Languages
	}
	if s.Language != "" {
		return []string{s.Language}
	}
	return nil
}

// validateLanguages enforces plural/singular consistency: entries must be
// non-empty, and a singular Language set alongside Languages must appear in
// the list (a contradiction would silently drop the singular's intent).
func (s SourceEntry) validateLanguages() error {
	for _, lang := range s.Languages {
		if lang == "" {
			return fmt.Errorf("source type %q: languages must not contain empty strings", s.Type)
		}
	}
	if s.Language == "" || len(s.Languages) == 0 {
		return nil
	}
	for _, lang := range s.Languages {
		if lang == s.Language {
			return nil
		}
	}
	return fmt.Errorf("source type %q: language %q is not in languages %v (set one or make them consistent)", s.Type, s.Language, s.Languages)
}

// validatePositiveDuration checks that an optional duration-string field is
// either empty (use default) or a positive Go duration. Zero-valued durations
// would disable the associated ticker entirely, which is almost never what a
// user intends when they set the field.
func validatePositiveDuration(field, value string) error {
	if value == "" {
		return nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("source: invalid %s %q: %w", field, value, err)
	}
	if d <= 0 {
		return fmt.Errorf("source: %s must be positive, got %q", field, value)
	}
	return nil
}

// validateGitURL refuses a git or repo url that is not an accepted remote
// form, before any route can hand it to git. A local repository is
// registered with path, which source_roots governs.
func (s SourceEntry) validateGitURL() error {
	if s.URL == "" {
		return nil
	}
	if err := ValidateGitURL(s.URL); err != nil {
		return fmt.Errorf("source type %q: %w", s.Type, err)
	}
	return nil
}

// Validate checks that the SourceEntry has the required fields for its type.
func (s SourceEntry) Validate() error {
	if !validSourceTypes[s.Type] {
		return fmt.Errorf("source: unknown type %q (valid: %s)", s.Type, strings.Join(SourceTypes(), ", "))
	}

	if err := validatePositiveDuration("poll_interval", s.PollInterval); err != nil {
		return err
	}
	if err := validatePositiveDuration("index_interval", s.IndexInterval); err != nil {
		return err
	}

	switch s.Type {
	case "git":
		// Accept a remote url OR a local path. A path-only git source is read in
		// place (handler resolveRepoPath prefers Path; sourcespawn passes it as
		// repo_path) — required to index a mounted/agent worktree without cloning
		// (issue #1 / ADR-0007 sidecar). Mirrors the "repo" rule below.
		if s.URL == "" && s.Path == "" {
			return fmt.Errorf("source type %q: url or path is required", s.Type)
		}
		if err := s.validateGitURL(); err != nil {
			return err
		}
	case "repo":
		if s.URL == "" && s.Path == "" {
			return fmt.Errorf("source type %q: url or path is required", s.Type)
		}
		if err := s.validateGitURL(); err != nil {
			return err
		}
		if len(s.Branches) > 0 && s.Branch != "" {
			return fmt.Errorf("source type %q: cannot set both branch and branches", s.Type)
		}
		if err := s.validateLanguages(); err != nil {
			return err
		}
	case "ast":
		if s.Path == "" {
			return fmt.Errorf("source type %q: path is required", s.Type)
		}
		if err := s.validateLanguages(); err != nil {
			return err
		}
	case "docs", "config":
		if len(s.Paths) == 0 {
			return fmt.Errorf("source type %q: at least one path is required", s.Type)
		}
	case "url":
		if len(s.URLs) == 0 {
			return fmt.Errorf("source type %q: at least one url is required", s.Type)
		}
	case "s3":
		// The store owns what a well-formed endpoint is, so there is one
		// definition rather than two that can disagree. Its Validate covers
		// the missing bucket too, but the message here names the source entry
		// the operator is looking at.
		if s.Bucket == "" {
			return fmt.Errorf("source type %q: bucket is required", s.Type)
		}
		store := s3store.Config{
			Bucket:    s.Bucket,
			Endpoint:  s.Endpoint,
			Region:    s.Region,
			PathStyle: s.PathStyle,
		}
		if err := store.Validate(); err != nil {
			return fmt.Errorf("source type %q: %w", s.Type, err)
		}
	case "image":
		if len(s.Paths) == 0 {
			return fmt.Errorf("source type %q: at least one path is required", s.Type)
		}
		for _, ext := range s.Extensions {
			if ext == "" {
				return fmt.Errorf("source type %q: extensions must not contain empty strings", s.Type)
			}
		}
	case "video":
		if len(s.Paths) == 0 {
			return fmt.Errorf("source type %q: at least one path is required", s.Type)
		}
		if s.KeyframeMode != "" && s.KeyframeMode != "interval" && s.KeyframeMode != "scene" && s.KeyframeMode != "iframes" {
			return fmt.Errorf("source type %q: keyframe_mode must be interval, scene, or iframes", s.Type)
		}
		if math.IsNaN(s.SceneThreshold) || math.IsInf(s.SceneThreshold, 0) {
			return fmt.Errorf("source type %q: scene_threshold must be a finite number", s.Type)
		}
		if s.SceneThreshold < 0 || s.SceneThreshold > 1 {
			return fmt.Errorf("source type %q: scene_threshold must be between 0 and 1", s.Type)
		}
	case "audio":
		if len(s.Paths) == 0 {
			return fmt.Errorf("source type %q: at least one path is required", s.Type)
		}
	}

	return nil
}

// ReadPaths is the local paths a source of this type reads, as its builder
// takes them (internal/sourcespawn, ExpandRepoSources). Validate accepts an
// entry that also carries a path field its type ignores, so a decision about
// what a source reads uses this, never Path and Paths together. A url, s3, or
// URL-only git or repo source reads no path its entry names.
func (s SourceEntry) ReadPaths() []string {
	switch s.Type {
	case "git", "repo", "ast":
		if s.Path != "" {
			return []string{s.Path}
		}
	case "docs", "config", "image", "video", "audio":
		return s.Paths
	}
	return nil
}
