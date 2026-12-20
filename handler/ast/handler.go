// Package ast implements the SourceHandler for AST-based code entity extraction.
// It delegates parsing to the semsource ast package and its registered language parsers.
//
// Language parsers register themselves via init() through blank imports.
package ast

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
	// Register Go and TypeScript/JavaScript language parsers.
	_ "github.com/c360studio/semsource/source/ast/c"
	_ "github.com/c360studio/semsource/source/ast/cpp"
	_ "github.com/c360studio/semsource/source/ast/golang"
	_ "github.com/c360studio/semsource/source/ast/java"
	_ "github.com/c360studio/semsource/source/ast/python"
	_ "github.com/c360studio/semsource/source/ast/rust"
	_ "github.com/c360studio/semsource/source/ast/svelte"
	_ "github.com/c360studio/semsource/source/ast/ts"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
)

// Config is an optional extended interface that SourceConfig implementations
// may satisfy to provide AST-specific configuration. When not implemented,
// sensible defaults are used.
type Config interface {
	handler.SourceConfig
	// GetLanguage returns the source language (e.g. "go", "ts"). Defaults to "go".
	GetLanguage() string
	// GetOrg optionally confirms the deployment org; a mismatch is refused.
	GetOrg() string
	// GetProject returns the project slug for entity IDs.
	// Defaults to a slug derived from the path.
	GetProject() string
}

// Handler implements handler.SourceHandler for AST-based code indexing.
// It is safe for concurrent use.
type Handler struct {
	logger    *slog.Logger
	authority entityid.Authority
}

// New creates an ASTHandler.
func New(logger *slog.Logger, authority entityid.Authority) *Handler {
	return &Handler{logger: logger, authority: authority}
}

// SourceType returns "ast".
func (h *Handler) SourceType() string { return handler.SourceTypeAST }

// Supports returns true only for sources with type "ast".
func (h *Handler) Supports(cfg handler.SourceConfig) bool {
	return cfg.GetType() == handler.SourceTypeAST
}

// Ingest parses the directory at cfg.GetPath() using the configured language
// parser and returns all extracted code entities as RawEntity values.
// Respects context cancellation.
func (h *Handler) Ingest(ctx context.Context, cfg handler.SourceConfig) ([]handler.RawEntity, error) {
	lang, org, project, root := resolveConfig(cfg)
	if err := validateLanguage(lang); err != nil {
		return nil, err
	}

	if err := h.authority.Validate(); err != nil {
		return nil, err
	}
	if org != "" && org != h.authority.Org {
		return nil, fmt.Errorf("source org %q differs from deployment org %q", org, h.authority.Org)
	}
	parser, err := semsourceast.DefaultRegistry.CreateParser(lang, h.authority, project, root)
	if err != nil {
		return nil, fmt.Errorf("asthandler: create %s parser: %w", lang, err)
	}

	results, err := parseDirectory(ctx, parser, lang, root)
	if err != nil {
		return nil, fmt.Errorf("asthandler: parse %s: %w", root, err)
	}

	system := pathToSystemSlug(root)
	var entities []handler.RawEntity
	for _, result := range results {
		entities = append(entities, mapParseResult(result, lang, system)...)
	}
	return entities, nil
}

// Watch starts an fsnotify-based watcher on cfg.GetPath() and translates
// ast.WatchEvent values into handler.ChangeEvent values on the returned channel.
// Returns nil, nil if cfg.IsWatchEnabled() is false.
func (h *Handler) Watch(ctx context.Context, cfg handler.SourceConfig) (<-chan handler.ChangeEvent, error) {
	if !cfg.IsWatchEnabled() {
		return nil, nil
	}

	lang, org, project, root := resolveConfig(cfg)
	if err := validateLanguage(lang); err != nil {
		return nil, err
	}

	if err := h.authority.Validate(); err != nil {
		return nil, err
	}
	if org != "" && org != h.authority.Org {
		return nil, fmt.Errorf("source org %q differs from deployment org %q", org, h.authority.Org)
	}
	parser, err := semsourceast.DefaultRegistry.CreateParser(lang, h.authority, project, root)
	if err != nil {
		return nil, fmt.Errorf("asthandler: create %s parser for watch: %w", lang, err)
	}

	// Validated above, so the language is mappable.
	exts, _ := langToExtensions(lang)

	wcfg := semsourceast.WatcherConfig{
		RepoRoot:       root,
		Authority:      h.authority,
		Project:        project,
		DebounceDelay:  100 * time.Millisecond,
		Logger:         h.logger,
		FileExtensions: exts,
		ExcludeDirs:    []string{"vendor", "node_modules", ".git"},
	}

	watcher, err := semsourceast.NewWatcherWithParser(wcfg, parser)
	if err != nil {
		return nil, fmt.Errorf("asthandler: create watcher: %w", err)
	}
	// A watch event's lookups follow the watch's own exclusions, so a caller
	// never targets a package under a directory the watch skips.
	if a, ok := parser.(interface{ SetDirAdmission(func(string) bool) }); ok {
		a.SetDirAdmission(watcher.AdmitsDir)
	}

	if err := watcher.Start(ctx); err != nil {
		return nil, fmt.Errorf("asthandler: start watcher: %w", err)
	}

	system := pathToSystemSlug(root)
	out := make(chan handler.ChangeEvent, 64)

	go func() {
		defer close(out)
		// Output closure acknowledges the child join. Preserve this cleanup
		// owner after the caller cancels; parsing already sees cancellation.
		defer func() { _ = watcher.Stop(context.WithoutCancel(ctx)) }()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-watcher.Events():
				if !ok {
					return
				}
				ce := translateWatchEvent(ev, lang, system)
				select {
				case out <- ce:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	return out, nil
}

// parseDirectory walks root and calls ParseFile on every file the parser handles.
func parseDirectory(ctx context.Context, parser semsourceast.FileParser, lang, root string) ([]*semsourceast.ParseResult, error) {
	// Prefer the optional ParseDirectory method if available (Go parser supports it).
	type directoryParser interface {
		ParseDirectory(ctx context.Context, dirPath string) ([]*semsourceast.ParseResult, error)
	}
	if dp, ok := parser.(directoryParser); ok {
		return dp.ParseDirectory(ctx, root)
	}

	// Fall back to walking the directory and calling ParseFile on each file.
	exts, _ := langToExtensions(lang)
	skips := func(dir string) bool {
		base := filepath.Base(dir)
		return strings.HasPrefix(base, ".") || base == "vendor" || base == "node_modules" ||
			gitboundary.IsBoundary(dir) || buildoutput.IsCargoTarget(dir)
	}
	// The parser's lookups follow this walk, so a link never targets a file it
	// skips.
	if a, ok := parser.(interface{ SetDirAdmission(func(string) bool) }); ok {
		a.SetDirAdmission(func(dir string) bool {
			for dir = filepath.Clean(dir); dir != "."; dir = filepath.Dir(dir) {
				if skips(filepath.Join(root, dir)) {
					return false
				}
			}
			return true
		})
	}
	var results []*semsourceast.ParseResult
	skipped, err := inroot.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if info.IsDir() {
			if path != root && skips(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains(exts, filepath.Ext(path)) {
			return nil
		}
		result, parseErr := parser.ParseFile(ctx, path)
		if parseErr != nil {
			// Log and continue — a single bad file must not abort the whole ingest.
			return nil
		}
		if result != nil {
			results = append(results, result)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	inroot.Report(slog.Default(), root, skipped)
	return results, nil
}

// resolveConfig extracts language, org, project, and root path from a SourceConfig,
// applying defaults when the optional Config interface is not implemented.
func resolveConfig(cfg handler.SourceConfig) (lang, org, project, root string) {
	root = cfg.GetPath()
	lang = "go"
	org = ""
	project = pathToSystemSlug(root)

	if ac, ok := cfg.(Config); ok {
		if l := ac.GetLanguage(); l != "" {
			lang = l
		}
		if o := ac.GetOrg(); o != "" {
			org = o
		}
		if p := ac.GetProject(); p != "" {
			project = p
		}
	}
	return
}

// pathToSystemSlug converts a filesystem path to a NATS-safe system slug.
// Absolute paths are reduced to their base name to avoid encoding deep
// directory hierarchies (temp dirs, home dirs) into entity IDs.
//
//	"/tmp/workspace/github-com-acme-gcs" → "github-com-acme-gcs"
//	"./src"                               → "src"
func pathToSystemSlug(path string) string {
	// Delegate to entityid.SystemSlug for consistent base-name extraction
	// and length capping, then replace dots (which are entity-ID segment
	// separators) with hyphens.
	slug := entityid.SystemSlug(path)
	slug = strings.ReplaceAll(slug, ".", "-")
	return slug
}
