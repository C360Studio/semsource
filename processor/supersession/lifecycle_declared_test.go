package supersession

import (
	"reflect"
	"slices"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Declaration coverage for decideLifecycleActions (#421). An entity a manifest
// stopped declaring keeps that manifest's path, so stat says "present"; the
// manifest entity's declares edges, from the latest successful parse, are the
// evidence. Expected marks are literal IDs and reasons read off each fixture.

const (
	cfgManifest = "acme.semsource.svc.config.manifest.go-mod-1a2b3c4d"
	cfgModule   = "acme.semsource.svc.config.gomod.example-com-svc-1a2b3c4d"
	cfgDepA     = "acme.semsource.svc.config.dependency.aaaaaaaa-1a2b3c4d"
	cfgDepB     = "acme.semsource.svc.config.dependency.bbbbbbbb-1a2b3c4d"
	cfgPath     = "/repo/svc/go.mod"

	npmManifest = "acme.semsource.web.config.manifest.package-json-5e6f7a8b"
	npmOld      = "acme.semsource.web.config.package.old-app-5e6f7a8b"
	npmNew      = "acme.semsource.web.config.package.new-app-5e6f7a8b"
	npmLeftPad  = "acme.semsource.web.config.dependency.11111111-5e6f7a8b"
	npmChalk    = "acme.semsource.web.config.dependency.22222222-5e6f7a8b"
	npmPath     = "/repo/web/package.json"
)

// cfgNode builds a cfgfile entity as the pass reads it: its manifest path, an
// optional marker reason, and (on a manifest entity) declares edges. lists
// holds a root's own requires edges, which are never evidence.
func cfgNode(id, path, marker string, declares []string, lists ...string) gtypes.EntityState {
	tr := []message.Triple{{Subject: id, Predicate: source.ConfigFilePath, Object: path}}
	for _, d := range declares {
		tr = append(tr, message.Triple{Subject: id, Predicate: source.ConfigDeclares, Object: d, Datatype: message.EntityReferenceDatatype})
	}
	for _, d := range lists {
		tr = append(tr, message.Triple{Subject: id, Predicate: source.ConfigRequires, Object: d})
	}
	if marker != "" {
		tr = append(tr, message.Triple{Subject: id, Predicate: source.EntityLifecycleStale, Object: marker})
	}
	return gtypes.EntityState{ID: id, Triples: tr}
}

// spec: entity-staleness / An entity a live manifest stops declaring goes stale
func TestDecideLifecycleActions_DeclarationRemoved(t *testing.T) {
	removed := graph.LifecycleReasonDeclarationRemoved
	cases := []struct {
		name      string
		entities  []gtypes.EntityState
		stat      func(string) bool
		wantMark  map[string]string
		wantClear []string
	}{{
		name: "a dependency the manifest stopped declaring is marked; a declared one is untouched",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, "", []string{cfgModule, cfgDepA}),
			cfgNode(cfgModule, cfgPath, "", nil, cfgDepA),
			cfgNode(cfgDepA, cfgPath, "", nil),
			cfgNode(cfgDepB, cfgPath, "", nil),
		},
		stat:     statPresent,
		wantMark: map[string]string{cfgDepB: removed},
	}, {
		name: "the last dependency removed: an empty listing marks it",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, "", []string{cfgModule}),
			cfgNode(cfgModule, cfgPath, "", nil),
			cfgNode(cfgDepA, cfgPath, "", nil),
		},
		stat:     statPresent,
		wantMark: map[string]string{cfgDepA: removed},
	}, {
		name: "a declared entity carrying a marker is cleared, whatever the reason",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, "", []string{cfgModule, cfgDepA, cfgDepB}),
			cfgNode(cfgModule, cfgPath, graph.LifecycleReasonFileDeleted, nil),
			cfgNode(cfgDepA, cfgPath, removed, nil),
			cfgNode(cfgDepB, cfgPath, graph.LifecycleReasonPathMissing, nil),
		},
		stat:      statPresent,
		wantClear: []string{cfgDepA, cfgDepB, cfgModule},
	}, {
		name: "without the manifest entity in the pass, nothing changes",
		entities: []gtypes.EntityState{
			cfgNode(cfgModule, cfgPath, "", nil),
			cfgNode(cfgDepA, cfgPath, removed, nil),
			cfgNode(cfgDepB, cfgPath, "", nil),
		},
		stat: statPresent,
	}, {
		name: "an entity already marked declaration_removed is not written again",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, "", []string{cfgModule}),
			cfgNode(cfgModule, cfgPath, "", nil),
			cfgNode(cfgDepA, cfgPath, removed, nil),
		},
		stat: statPresent,
	}, {
		name: "source_removed is kept",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, "", []string{cfgModule}),
			cfgNode(cfgModule, cfgPath, "", nil),
			cfgNode(cfgDepA, cfgPath, graph.LifecycleReasonSourceRemoved, nil),
		},
		stat: statPresent,
	}, {
		name: "the manifest entity keeps the path rule",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, graph.LifecycleReasonFileDeleted, []string{cfgModule}),
			cfgNode(cfgModule, cfgPath, "", nil),
		},
		stat:      statPresent,
		wantClear: []string{cfgManifest},
	}, {
		name: "a missing manifest gives declaration_removed the filesystem reason",
		entities: []gtypes.EntityState{
			cfgNode(cfgManifest, cfgPath, "", []string{cfgModule}),
			cfgNode(cfgModule, cfgPath, "", nil),
			cfgNode(cfgDepA, cfgPath, removed, nil),
		},
		stat: statMissing,
		wantMark: map[string]string{
			cfgManifest: graph.LifecycleReasonPathMissing,
			cfgModule:   graph.LifecycleReasonPathMissing,
			cfgDepA:     graph.LifecycleReasonPathMissing,
		},
	}, {
		// The old package entity still lists left-pad through its own
		// requires-style edges; only the manifest entity is evidence.
		name: "a package rename and a dependency removal in one save",
		entities: []gtypes.EntityState{
			cfgNode(npmManifest, npmPath, "", []string{npmNew, npmChalk}),
			cfgNode(npmOld, npmPath, "", nil, npmLeftPad, npmChalk),
			cfgNode(npmNew, npmPath, "", nil, npmChalk),
			cfgNode(npmLeftPad, npmPath, "", nil),
			cfgNode(npmChalk, npmPath, "", nil),
		},
		stat:     statPresent,
		wantMark: map[string]string{npmOld: removed, npmLeftPad: removed},
	}}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			toMark, toClear, _ := decideLifecycleActions(tt.entities, graph.LifecycleReasonPathMissing, tt.stat)
			got := markedByID(t, toMark)
			want := tt.wantMark
			if want == nil {
				want = map[string]string{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("marked %v, want %v", got, want)
			}
			slices.Sort(toClear)
			wantClear := slices.Clone(tt.wantClear)
			slices.Sort(wantClear)
			if !slices.Equal(toClear, wantClear) {
				t.Errorf("cleared %v, want %v", toClear, wantClear)
			}
		})
	}
}

// The reason follows the manifest through a watched delete and a re-create
// that no longer declares left-pad; each pass reads the previous pass's
// marker writes.
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestDecideLifecycleActions_DeclarationReasonFollowsTheManifest(t *testing.T) {
	g := []gtypes.EntityState{
		cfgNode(npmManifest, npmPath, "", []string{npmNew, npmLeftPad, npmChalk}),
		cfgNode(npmNew, npmPath, "", nil),
		cfgNode(npmLeftPad, npmPath, "", nil),
		cfgNode(npmChalk, npmPath, "", nil),
	}
	toMark, toClear, _ := decideLifecycleActions(g, graph.LifecycleReasonFileDeleted, statMissing)
	if got := markedByID(t, toMark)[npmLeftPad]; got != graph.LifecycleReasonFileDeleted {
		t.Fatalf("after the delete left-pad carries %q, want %q", got, graph.LifecycleReasonFileDeleted)
	}
	g = applyPass(g, toMark, toClear)

	// Re-created declaring only chalk: the parse republishes the manifest
	// entity's listing; left-pad and chalk keep their file_deleted markers.
	g[0] = cfgNode(npmManifest, npmPath, graph.LifecycleReasonFileDeleted, []string{npmNew, npmChalk})
	toMark, toClear, _ = decideLifecycleActions(g, graph.LifecycleReasonPathMissing, statPresent)
	if got := markedByID(t, toMark); !reflect.DeepEqual(got, map[string]string{npmLeftPad: graph.LifecycleReasonDeclarationRemoved}) {
		t.Errorf("after the re-create marked %v, want only left-pad with declaration_removed", got)
	}
	slices.Sort(toClear)
	if want := []string{npmManifest, npmNew, npmChalk}; !slices.Equal(toClear, sortedCopy(want)) {
		t.Errorf("after the re-create cleared %v, want %v", toClear, sortedCopy(want))
	}
}
