package sourcemanifest

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	// Two directories that build the same instance names as outside.
	reused, elsewhere := filepath.Join(listed, "outside"), filepath.Join(extra, "outside")
	for _, dir := range []string{reused, elsewhere} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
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
	repo := func(path string) config.SourceEntry {
		return config.SourceEntry{Type: "repo", Path: path, Language: "go"}
	}
	widened := func(src config.SourceEntry, operator ...string) ManifestSource {
		m := over(RouteHTTP, src)
		m.OperatorPaths = operator
		return m
	}
	decoy := func(kind string) config.SourceEntry {
		return config.SourceEntry{Type: kind, Path: outside, Paths: []string{extra}, Language: "go"}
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
			[]ManifestSource{over(RouteMCP, repo(outside))}, nil, nil},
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
		{"a widened source keeps the operator's path", nil, []ManifestSource{widened(docs(outside, extra), outside)},
			[]string{"doc-source-outside"}, [][]string{{outside}}},
		{"a widened child of a trusted repo keeps the repo's path", nil,
			[]ManifestSource{over("", repo(outside)), widened(docs(outside, extra), outside)},
			[]string{"ast-source-outside", "cfgfile-source-outside", "doc-source-outside", "git-source-outside"},
			[][]string{nil, {outside}}},
		{"a file entry of the same name is not started", []config.SourceEntry{docs(filepath.Join(base, "unapplied", "outside"))},
			[]ManifestSource{over(RouteHTTP, docs(outside))}, nil, nil},
		{"a source that also lists an operator's path is left out whole",
			[]config.SourceEntry{{Type: "ast", Path: extra, Language: "go"}},
			[]ManifestSource{over(RouteHTTP, docs(outside, extra))}, nil, nil},
		{"an ast source's ignored paths field", []config.SourceEntry{docs(extra)},
			[]ManifestSource{widened(decoy("ast"), extra)}, nil, nil},
		{"a git source's ignored paths field", []config.SourceEntry{docs(extra)},
			[]ManifestSource{widened(decoy("git"), extra)}, nil, nil},
		{"a repo source's ignored paths field", []config.SourceEntry{docs(extra)},
			[]ManifestSource{widened(decoy("repo"), extra)}, nil, nil},
		{"a docs source's ignored path field", []config.SourceEntry{docs(extra)},
			[]ManifestSource{over(RouteHTTP, config.SourceEntry{Type: "docs", Path: extra, Paths: []string{outside}})}, nil, nil},
		{"the operator's ignored path field grants nothing",
			[]config.SourceEntry{{Type: "docs", Path: outside, Paths: []string{extra}}},
			[]ManifestSource{over(RouteHTTP, docs(outside))}, nil, nil},
		{"a repo's removed child was replaced over HTTP", nil,
			[]ManifestSource{over(RouteHTTP, repo(outside)), over(RouteHTTP, docs(reused))}, []string{"doc-source-outside"}, [][]string{{reused}}},
		{"a repo's removed child was replaced over MCP", nil,
			[]ManifestSource{over(RouteMCP, repo(outside)), over(RouteMCP, docs(reused))}, []string{"doc-source-outside"}, [][]string{{reused}}},
		{"a repo's removed child was replaced in-mesh", nil,
			[]ManifestSource{over(RouteHTTP, repo(outside)), over("", docs(elsewhere))}, []string{"doc-source-outside"}, [][]string{{elsewhere}}},
		{"a refused replacement is not kept by the repo it left", nil,
			[]ManifestSource{over("", repo(outside)), over(RouteHTTP, docs(elsewhere))},
			[]string{"ast-source-outside", "cfgfile-source-outside", "git-source-outside"}, [][]string{nil}},
		{"a repo is refused for its git data, its docs also stand alone", nil,
			[]ManifestSource{over(RouteHTTP, repo(listed)), over(RouteHTTP, docs(listed))}, []string{"doc-source-listed"}, [][]string{{listed}}},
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
			retained := semconfig.ComponentConfigs{}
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

			if err := RecheckAdmitted(t.Context(), effective, tc.file, []string{listed}, opts,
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
			for _, name := range got {
				if !strings.HasPrefix(name, "doc-source-") {
					continue
				}
				reads, err := sourcespawn.ComponentRoots(name, after[name])
				if err != nil {
					t.Fatal(err)
				}
				if !slices.ContainsFunc(tc.served, func(paths []string) bool { return slices.Equal(paths, reads) }) {
					t.Errorf("%s reads %v, which the served manifest %v does not list", name, reads, tc.served)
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

// TestWideningRecordsTheOperatorsPaths: an external add that widens a source
// the operator registered records the operator's paths, through a second
// widening too, and records none over another external add.
//
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
func TestWideningRecordsTheOperatorsPaths(t *testing.T) {
	root := t.TempDir()
	var dirs []string
	for _, name := range []string{"guide", "more", "most"} {
		dirs = append(dirs, filepath.Join(root, name))
		if err := os.Mkdir(dirs[len(dirs)-1], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	docs := config.SourceEntry{Type: "docs", Paths: dirs[:1]}
	for _, tc := range []struct {
		name  string
		first config.SourceEntry
		route Route
		want  []string
	}{
		{"operator's source", docs, "", dirs[:1]},
		{"operator's repo", config.SourceEntry{Type: "repo", Path: dirs[0], Language: "go"}, "", dirs[:1]},
		{"external source", docs, RouteMCP, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newDesiredStore(t)
			cfg := stubIngestCfg()
			cfg.Store = store
			addInMesh(t, cfg, AddRequest{Source: tc.first, Provenance: Provenance{Route: tc.route}})
			for n := 2; n <= 3; n++ {
				addInMesh(t, cfg, AddRequest{Source: config.SourceEntry{Type: "docs", Paths: dirs[:n]}, Provenance: Provenance{Route: RouteMCP}})
			}
			var desired Config
			if err := json.Unmarshal(store.components["source-manifest"].Config, &desired); err != nil {
				t.Fatal(err)
			}
			if last := desired.Sources[len(desired.Sources)-1]; last.AdmittedOver != RouteMCP || !slices.Equal(last.OperatorPaths, tc.want) {
				t.Fatalf("retained sources = %+v, want the last with operator paths %v", desired.Sources, tc.want)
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
