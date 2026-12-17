package sourcemanifest

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/internal/sourceallow"
	"github.com/c360studio/semsource/internal/sourcespawn"
)

// LeftOutMessage is the warning RecheckAdmitted logs for each source it leaves out.
const LeftOutMessage = "source left out of this start: source_roots does not admit it; " +
	"it stays registered and is checked again at the next start, or remove it by instance name"

// RecheckAdmitted applies the source_roots check again to every retained
// source an external route admitted, and leaves the ones that fail out of this
// boot: their components are disabled and their entries and count leave the
// manifest the boot serves. It changes effective in memory only, so the bucket
// keeps each source for the next boot to check, and remove requests, which
// read the bucket, still find it. Call it before the service manager snapshots
// the configuration, and after the last boot-time manifest write, which would
// otherwise persist the omission.
//
// An entry is not checked when the operator also registered each of its paths:
// in the file (declared), in an entry without a route, or before an external
// add widened the source in place. A widened source that fails keeps running
// over the operator's paths alone.
//
// Handles are reused, so a component belongs to a source by the directories it
// reads, not by its name: one that an entry still admitted builds from the same
// directories is left running.
func RecheckAdmitted(ctx context.Context, effective *semconfig.SafeConfig, declared []config.SourceEntry, roots []string, opts sourcespawn.Options, logger *slog.Logger) error {
	envelope, ok := effective.Get().Components["source-manifest"]
	if !ok {
		return nil
	}
	manifest := DefaultConfig()
	if err := json.Unmarshal(envelope.Config, &manifest); err != nil {
		return fmt.Errorf("decode source-manifest to check admitted sources: %w", err)
	}

	trusted := map[string]bool{}
	for _, src := range declared {
		for _, p := range entryPaths(src) {
			trusted[pathKey(p)] = true
		}
	}
	for _, m := range manifest.Sources {
		for _, p := range operatorPaths(m) {
			trusted[pathKey(p)] = true
		}
	}
	untrusted := func(p string) bool { return !trusted[pathKey(p)] }

	// leftOut holds each component name a refused entry builds, with the
	// operator's paths that keep running under it, if any.
	leftOut := map[string][]string{}
	var kept []ManifestSource
	for _, m := range manifest.Sources {
		src := manifestSourceToSourceEntry(m)
		if m.AdmittedOver == "" || !slices.ContainsFunc(entryPaths(src), untrusted) {
			kept = append(kept, m)
			continue
		}
		reason := sourceallow.Enforce(ctx, src, roots)
		if reason == nil {
			kept = append(kept, m)
			continue
		}
		names, err := sourcespawn.InstanceNames(src, opts)
		if err != nil {
			return fmt.Errorf("name the components of a source source_roots refuses (%w): %w", reason, err)
		}
		// Only a source that lists several paths can hold both kinds.
		still := slices.DeleteFunc(slices.Clone(src.Paths), untrusted)
		for name := range names {
			leftOut[name] = still
		}
		route := string(m.AdmittedOver)
		if len(still) > 0 {
			m.Paths, m.AdmittedOver, m.OperatorPaths = still, "", nil
			kept = append(kept, m)
		}
		logger.Warn(LeftOutMessage, "instances", slices.Sorted(maps.Keys(names)), "paths", entryPaths(src),
			"still_running_paths", still, "admitted_over", route, "reason", reason)
	}
	if len(leftOut) == 0 {
		return nil
	}

	return effective.Mutate(func(draft *semconfig.Config) error {
		for name, still := range leftOut {
			cc, ok := draft.Components[name]
			if !ok || !cc.Enabled {
				continue
			}
			admitted, err := builtByAny(kept, name, cc, opts)
			if err != nil {
				return err
			}
			switch {
			case admitted:
				continue
			case len(still) > 0:
				if cc.Config, err = withPaths(cc.Config, still); err != nil {
					return fmt.Errorf("keep the operator's paths of %s: %w", name, err)
				}
			default:
				cc.Enabled = false
			}
			draft.Components[name] = cc
		}
		manifest.Sources = kept
		manifest.ExpectedSourceCount = enabledSourceComponentCount(draft.Components)
		raw, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("encode source-manifest without the sources left out: %w", err)
		}
		envelope.Config = raw
		draft.Components["source-manifest"] = envelope
		return nil
	})
}

// builtByAny reports whether one of entries builds the component name from
// exactly the directories cc reads.
func builtByAny(entries []ManifestSource, name string, cc types.ComponentConfig, opts sourcespawn.Options) (bool, error) {
	have, err := sourcespawn.ComponentRoots(name, cc)
	if err != nil {
		return false, err
	}
	for _, m := range entries {
		built, err := sourcespawn.InstanceRoots(manifestSourceToSourceEntry(m), opts)
		if err != nil {
			continue // an entry that builds nothing does not vouch for a component
		}
		if want, ok := built[name]; ok && slices.Equal(have, want) {
			return true, nil
		}
	}
	return false, nil
}

// withPaths is a multi-path source component's config reading paths instead.
func withPaths(raw json.RawMessage, paths []string) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, err
	}
	fields["paths"] = encoded
	return json.Marshal(fields)
}

// operatorPaths is the paths of m the operator registered: all of them, or
// those an external add found registered when it widened the source.
func operatorPaths(m ManifestSource) []string {
	if m.AdmittedOver == "" {
		return entryPaths(manifestSourceToSourceEntry(m))
	}
	return m.OperatorPaths
}

func entryPaths(src config.SourceEntry) []string {
	if src.Path == "" {
		return src.Paths
	}
	return append([]string{src.Path}, src.Paths...)
}

// pathKey is the directory p names, links followed, or its absolute spelling
// when it does not resolve.
func pathKey(p string) string {
	if resolved, err := inroot.Resolve(p); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
