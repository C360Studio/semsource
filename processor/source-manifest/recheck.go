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

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/internal/sourceallow"
	"github.com/c360studio/semsource/internal/sourcespawn"
)

// FileSources is what the configuration file defines: its source entries, as
// declared and as expanded, and the components they generate.
type FileSources struct {
	Entries    []config.SourceEntry
	Components semconfig.ComponentConfigs
}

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
// in the file or in an entry without a route. An external add may widen a file
// source in place, under its instance name; leaving that add out puts back the
// source the file defines.
func RecheckAdmitted(ctx context.Context, effective *semconfig.SafeConfig, file FileSources, roots []string, opts sourcespawn.Options, logger *slog.Logger) error {
	envelope, ok := effective.Get().Components["source-manifest"]
	if !ok {
		return nil
	}
	manifest := DefaultConfig()
	if err := json.Unmarshal(envelope.Config, &manifest); err != nil {
		return fmt.Errorf("decode source-manifest to check admitted sources: %w", err)
	}

	trusted := map[string]bool{}
	for _, src := range file.Entries {
		for _, p := range entryPaths(src) {
			trusted[pathKey(p)] = true
		}
	}
	for _, m := range manifest.Sources {
		if m.AdmittedOver == "" {
			for _, p := range entryPaths(manifestSourceToSourceEntry(m)) {
				trusted[pathKey(p)] = true
			}
		}
	}

	leftOut := map[string]struct{}{}
	var kept []ManifestSource
	for _, m := range manifest.Sources {
		src := manifestSourceToSourceEntry(m)
		untrusted := func(p string) bool { return !trusted[pathKey(p)] }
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
		maps.Copy(leftOut, names)
		logger.Warn(LeftOutMessage, "instances", slices.Sorted(maps.Keys(names)),
			"admitted_over", string(m.AdmittedOver), "reason", reason)
	}
	if len(leftOut) == 0 {
		return nil
	}

	for _, src := range file.Entries {
		entry := ManifestSourceFromEntry(src)
		names, err := sourcespawn.InstanceNames(src, opts)
		if err != nil {
			continue // a multi-branch parent, which is not an entry of the manifest
		}
		replaced := true
		for name := range names {
			_, out := leftOut[name]
			replaced = replaced && out
		}
		if replaced && !slices.ContainsFunc(kept, func(m ManifestSource) bool { return manifestSourcesEqual(m, entry, opts) }) {
			kept = append(kept, entry)
		}
	}

	return effective.Mutate(func(draft *semconfig.Config) error {
		for name := range leftOut {
			cc, ok := draft.Components[name]
			if !ok || !cc.Enabled {
				continue
			}
			if own, ok := file.Components[name]; ok {
				draft.Components[name] = own
				continue
			}
			cc.Enabled = false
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
