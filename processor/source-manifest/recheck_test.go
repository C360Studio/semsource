package sourcemanifest

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/sourcespawn"
)

// TestRecheckAdmitted covers which entries a boot checks and what is left of a
// source it leaves out. Every directory is outside the one listed root.
//
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
func TestRecheckAdmitted(t *testing.T) {
	base := t.TempDir()
	mkdir := func(name string) string {
		dir := filepath.Join(base, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	listed, outside, extra := mkdir("listed"), mkdir("outside"), mkdir("extra")
	linked := filepath.Join(base, "linked")
	if err := os.Symlink(outside, linked); err != nil {
		t.Fatal(err)
	}
	docs := func(paths ...string) config.SourceEntry { return config.SourceEntry{Type: "docs", Paths: paths} }
	over := func(route Route, src config.SourceEntry) ManifestSource {
		m := ManifestSourceFromEntry(src)
		m.AdmittedOver = route
		return m
	}
	for _, tc := range []struct {
		name     string
		file     []config.SourceEntry
		retained []ManifestSource
		want     []string   // enabled source instances
		served   [][]string // the served manifest's paths, entry by entry
	}{
		{"admitted over HTTP", nil, []ManifestSource{over(RouteHTTP, docs(outside))}, nil, nil},
		{"admitted and still allowed", nil, []ManifestSource{over(RouteMCP, docs(listed))},
			[]string{"doc-source-listed"}, [][]string{{listed}}},
		{"one path of two is not allowed", nil, []ManifestSource{over(RouteMCP, docs(listed, outside))}, nil, nil},
		{"no route", nil, []ManifestSource{over("", docs(outside))}, []string{"doc-source-outside"}, [][]string{{outside}}},
		{"a repo leaves out every component", nil,
			[]ManifestSource{over(RouteMCP, config.SourceEntry{Type: "repo", Path: outside, Language: "go"})}, nil, nil},
		{"a URL source has no path to check", nil,
			[]ManifestSource{over(RouteHTTP, config.SourceEntry{Type: "url", URLs: []string{"https://example.com/a"}})},
			[]string{"url-source-example-com-a"}, [][]string{nil}},
		{"added again over HTTP, the file lists it", []config.SourceEntry{docs(outside)},
			[]ManifestSource{over(RouteHTTP, docs(outside))}, []string{"doc-source-outside"}, [][]string{{outside}}},
		{"the file lists it through a link", []config.SourceEntry{docs(linked)},
			[]ManifestSource{over("", docs(linked)), over(RouteHTTP, docs(outside))},
			[]string{"doc-source-linked", "doc-source-outside"}, [][]string{{linked}, {outside}}},
		{"the file lists the path in another, not yet applied, source", []config.SourceEntry{{Type: "ast", Path: outside, Language: "go"}},
			[]ManifestSource{over(RouteHTTP, docs(outside))}, []string{"doc-source-outside"}, [][]string{{outside}}},
		{"a file source widened over HTTP goes back to the file's", []config.SourceEntry{docs(outside)},
			[]ManifestSource{over(RouteHTTP, docs(outside, extra))}, []string{"doc-source-outside"}, [][]string{{outside}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := sourcespawn.Options{Org: "acme", WorkspaceDir: t.TempDir()}
			build := func(into semconfig.ComponentConfigs, src config.SourceEntry) {
				built, err := sourcespawn.Build(src, opts)
				if err != nil {
					t.Fatal(err)
				}
				maps.Copy(into, built)
			}
			file, retained := semconfig.ComponentConfigs{}, semconfig.ComponentConfigs{}
			for _, src := range tc.file {
				build(file, src)
			}
			for _, m := range tc.retained {
				build(retained, manifestSourceToSourceEntry(m))
			}
			raw, err := json.Marshal(Config{Namespace: "acme", Sources: tc.retained, ExpectedSourceCount: enabledSourceComponentCount(retained)})
			if err != nil {
				t.Fatal(err)
			}
			retained["source-manifest"] = types.ComponentConfig{Name: "source-manifest", Type: types.ComponentTypeProcessor, Enabled: true, Config: raw}
			effective := semconfig.NewSafeConfig(&semconfig.Config{
				Platform: semconfig.PlatformConfig{Org: "acme", ID: "test"}, Components: retained,
				Streams: semconfig.StreamConfigs{"GRAPH": {Subjects: []string{"graph.ingest.entity"}, MaxAge: "1h", MaxBytes: 1 << 20, Discard: semconfig.StreamDiscardNew}}})

			if err := RecheckAdmitted(t.Context(), effective, FileSources{Entries: tc.file, Components: file}, []string{listed}, opts,
				slog.New(slog.DiscardHandler)); err != nil {
				t.Fatal(err)
			}
			after := effective.Get().Components
			var got []string
			for name, cc := range after {
				if cc.Enabled && isSourceComponent(cc.Name) {
					got = append(got, name)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("enabled = %v, want %v", got, tc.want)
			}
			for name, cc := range file {
				if have, ok := after[name]; ok && string(have.Config) != string(cc.Config) {
					t.Errorf("%s runs with %s, want the file's %s", name, have.Config, cc.Config)
				}
			}
			var served Config
			if err := json.Unmarshal(after["source-manifest"].Config, &served); err != nil {
				t.Fatal(err)
			}
			if served.ExpectedSourceCount != len(tc.want) {
				t.Errorf("expected count = %d, want %d", served.ExpectedSourceCount, len(tc.want))
			}
			var paths [][]string
			for _, m := range served.Sources {
				paths = append(paths, m.Paths)
			}
			if !slices.EqualFunc(paths, tc.served, slices.Equal[[]string]) {
				t.Errorf("served paths = %v, want %v", paths, tc.served)
			}
		})
	}
}

// TestAddRecordsItsRoute: the retained entry names the HTTP route whatever
// the body claims, and an in-mesh add names none.
//
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
func TestAddRecordsItsRoute(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		add  func(t *testing.T, cfg *IngestHandlerConfig, req AddRequest)
		body Route
		want Route
	}{
		{"HTTP, body claims none", addOverHTTP, "", RouteHTTP},
		{"HTTP, body claims another", addOverHTTP, RouteMCP, RouteHTTP},
		{"in-mesh", addInMesh, "", ""},
		{"forwarded by the MCP gateway", addInMesh, RouteMCP, RouteMCP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newDesiredStore(t)
			cfg := stubIngestCfg()
			cfg.Store = store
			cfg.AllowedRoots = []string{root}
			tc.add(t, cfg, AddRequest{Source: config.SourceEntry{Type: "docs", Paths: []string{root}}, Provenance: Provenance{Route: tc.body}})
			var desired Config
			if err := json.Unmarshal(store.components["source-manifest"].Config, &desired); err != nil {
				t.Fatal(err)
			}
			if len(desired.Sources) != 1 || desired.Sources[0].AdmittedOver != tc.want {
				t.Fatalf("retained sources = %+v, want one admitted over %q", desired.Sources, tc.want)
			}
		})
	}
}

func addOverHTTP(t *testing.T, cfg *IngestHandlerConfig, req AddRequest) {
	t.Helper()
	if rec := doJSON(t, newHTTPComponent(t, cfg, nil), http.MethodPost, "/source-manifest/sources", req, nil); rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
}

func addInMesh(t *testing.T, cfg *IngestHandlerConfig, req AddRequest) {
	t.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := (&Component{logger: slog.New(slog.DiscardHandler)}).handleAddRequest(t.Context(), data, *cfg)
	var reply AddReply
	if err != nil || json.Unmarshal(raw, &reply) != nil || reply.Error != nil {
		t.Fatalf("add: %s, %v", raw, err)
	}
}
