//go:build integration

package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semengine/component"
	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/internal/natstest"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// Both add routes answer by the file's source_roots after an edit that leaves
// config_revision alone, on a store that retains the earlier composition (#505).
// spec: openspec/specs/source-lifecycle/spec.md#Requirement: A path-based registration is confined to the resolved source roots
func TestIntegrationAddRoutesShareTheFilesSourceRoots(t *testing.T) {
	// The handlers read the token from the environment; the clients send none.
	t.Setenv(apiTokenEnv, "")
	root := t.TempDir()
	inner := filepath.Join(root, "public")
	mkdir := func(elem ...string) string {
		dir := filepath.Join(elem...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	mkdir(inner)
	for _, tc := range []struct {
		name          string
		before, after string // the one source root at each boot
		wantOutside   bool   // whether the second boot admits a path under root but not under inner
	}{
		{name: "narrowed", before: root, after: inner, wantOutside: false},
		{name: "widened", before: inner, after: root, wantOutside: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker := natstest.New(t, natstest.WithJetStream())
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "semsource.json")
			rootsFile := func(dir string) string {
				return revisionFile(`"source_roots": ["`+dir+`"],`, guideSource)
			}
			writeFile(t, path, rootsFile(tc.before))
			bootConfigFile(ctx, t, broker.URL, path)
			writeFile(t, path, rootsFile(tc.after))
			if drift := bootConfigFile(ctx, t, broker.URL, path).drift(); len(drift) != 0 {
				t.Errorf("the source_roots edit is reported as not applied: %v", recordAttr(drift[0], "entries"))
			}

			routes := addRoutes(ctx, t, broker.URL, path)
			addHTTP, addMCP := routes.addHTTP, routes.addMCP
			// Both routes are asked about the literal same path. Where the first
			// add registered it, the second passes the allowlist and is refused
			// as already existing.
			for _, at := range []struct {
				where, under, dir string
				want              bool
			}{
				{"inside both lists", inner, tc.name + "-in", true},
				{"inside the wider list only", root, tc.name + "-out", tc.wantOutside},
			} {
				dir := mkdir(at.under, at.dir)
				if got, detail := addHTTP(dir); got != at.want {
					t.Errorf("HTTP, path %s: admitted = %t, want %t: %s", at.where, got, at.want, detail)
				}
				if got, detail := addMCP(dir); got != at.want {
					t.Errorf("MCP, path %s: admitted = %t, want %t: %s", at.where, got, at.want, detail)
				}
			}
		})
	}
}

// routedBoot is one boot of source-manifest and the MCP gateway.
type routedBoot struct {
	// addHTTP and addMCP register a docs source at dir and report whether the
	// allowlist admitted it.
	addHTTP, addMCP func(dir string) (bool, string)
	url             string
	nc              *natsclient.Client
	// components is the set the service manager would start.
	components semconfig.ComponentConfigs
	logs       *recordedLogs
}

// enabledDocs is the sorted instance names of the document sources this boot runs.
func (b routedBoot) enabledDocs() []string {
	return b.enabled(func(factory string) bool { return factory == "doc-source" })
}

// enabled is the sorted names of the components this boot runs whose factory matches.
func (b routedBoot) enabled(match func(factory string) bool) []string {
	var out []string
	for name, cc := range b.components {
		if cc.Enabled && match(cc.Name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// must sends a source-manifest request that has to succeed and returns its body.
func (b routedBoot) must(ctx context.Context, t *testing.T, method, path, body string) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, b.url+"/source-manifest"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s answered %d: %s, %v", method, path, resp.StatusCode, raw, err)
	}
	return raw
}

// addRoutes boots the composition the way runCmd does, up to source-manifest
// and the MCP gateway.
func addRoutes(ctx context.Context, t *testing.T, natsURL, path string) routedBoot {
	t.Helper()
	logs := &recordedLogs{}
	logger := slog.New(logs)
	cfg, expand, err := loadAndExpandConfig(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	nc, ssCfg, err := setupNATS(ctx, natsURL, cfg, logger, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = nc.Close(context.Background()) })
	configMgr, err := startConfigManager(ctx, ssCfg, nc, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configMgr.Stop(context.Background()) })
	if _, err := settleSources(ctx, cfg, expand, ssCfg.Components, configMgr, logger); err != nil {
		t.Fatal(err)
	}
	registry, err := prepareComponentRegistry(ctx, cfg, configMgr, nc)
	if err != nil {
		t.Fatal(err)
	}
	payloads, err := buildPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	effective := configMgr.GetConfig().Get()
	deps := component.Dependencies{NATSClient: nc, Logger: logger, PayloadRegistry: payloads, Platform: types.PlatformMeta{
		Org: effective.Platform.Org, Platform: effective.Platform.ID}}
	mux := http.NewServeMux()
	for _, name := range []string{"source-manifest", "mcp-gateway"} {
		built, err := registry.CreateComponent(name, effective.Components[name], deps, nil)
		if err != nil {
			t.Fatal(err)
		}
		running := built.(component.LifecycleComponent)
		if err := running.Initialize(); err != nil {
			t.Fatal(err)
		}
		if err := running.Start(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = running.Stop(context.Background()) })
		built.(interface {
			RegisterHTTPHandlers(string, *http.ServeMux)
		}).RegisterHTTPHandlers("/"+name, mux)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0.0.1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp-gateway/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// verdict separates the allowlist's refusal from any other failure. A
	// path already registered got past the allowlist.
	verdict := func(failed bool, detail string) (bool, string) {
		if strings.Contains(detail, string(sourcemanifest.CodeInstanceExists)) {
			return true, detail
		}
		if failed && !strings.Contains(detail, "source_roots") {
			t.Fatalf("the add failed for a reason other than source_roots: %s", detail)
		}
		return !failed, detail
	}
	addHTTP := func(dir string) (bool, string) {
		body, err := json.Marshal(map[string]any{"source": map[string]any{"type": "docs", "paths": []string{dir}}})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(server.URL+"/source-manifest/sources", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var reply json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
			t.Fatal(err)
		}
		return verdict(resp.StatusCode != http.StatusOK, string(reply))
	}
	addMCP := func(dir string) (bool, string) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "add_source", Arguments: map[string]any{"type": "docs", "path": dir}})
		if err != nil {
			t.Fatal(err)
		}
		return verdict(res.IsError, res.Content[0].(*mcp.TextContent).Text)
	}
	return routedBoot{addHTTP: addHTTP, addMCP: addMCP, url: server.URL, nc: nc, components: effective.Components, logs: logs}
}

// A source admitted over HTTP or MCP is checked against source_roots at every
// boot of one retained store: it is left out while it fails, returns once it
// passes, and can be removed meanwhile. The file's source and an in-mesh one,
// both outside every root, always run (#506).
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
func TestIntegrationAdmittedSourcesAreCheckedAtEveryBoot(t *testing.T) {
	t.Setenv(apiTokenEnv, "")
	base := t.TempDir()
	root, inner := filepath.Join(base, "root"), filepath.Join(base, "root", "inner")
	narrowed, swapped, missing := filepath.Join(root, "narrowed"), filepath.Join(inner, "swapped"), filepath.Join(inner, "missing")
	guide, inmesh, secret := filepath.Join(base, "guide"), filepath.Join(base, "inmesh"), filepath.Join(base, "secret")
	for _, dir := range []string{narrowed, swapped, missing, guide, inmesh, secret} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	broker := natstest.New(t, natstest.WithJetStream())
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "semsource.json")
	// Each boot is a subtest, so it has stopped before the next one starts.
	boot := func(name, sourceRoot string, check func(*testing.T, routedBoot)) {
		writeFile(t, path, revisionFile(`"source_roots": ["`+sourceRoot+`"],`, `[{"type": "docs", "paths": ["`+guide+`"]}]`))
		if !t.Run(name, func(t *testing.T) { check(t, addRoutes(ctx, t, broker.URL, path)) }) {
			t.FailNow()
		}
	}
	expectRun := func(t *testing.T, b routedBoot, want ...string) {
		t.Helper()
		if got := b.enabledDocs(); !slices.Equal(got, want) {
			t.Errorf("the boot runs %v, want %v", got, want)
		}
		var count int
		componentField(t, &semconfig.Config{Components: b.components}, "source-manifest", "expected_source_count", &count)
		if count != len(want) {
			t.Errorf("readiness waits for %d sources, want %d", count, len(want))
		}
	}

	boot("admitted", root, func(t *testing.T, b routedBoot) {
		for dir, add := range map[string]func(string) (bool, string){narrowed: b.addHTTP, swapped: b.addMCP, missing: b.addHTTP} {
			if ok, detail := add(dir); !ok {
				t.Fatalf("add %s refused: %s", dir, detail)
			}
		}
		req, err := json.Marshal(map[string]any{"source": map[string]any{"type": "docs", "paths": []string{inmesh}}})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := b.nc.RequestClassified(ctx, "graph.ingest.add.acme", req, 10*time.Second)
		var reply sourcemanifest.AddReply
		if err != nil || json.Unmarshal(raw, &reply) != nil || reply.Error != nil {
			t.Fatalf("in-mesh add: %s, %v", raw, err)
		}
	})

	if err := os.Remove(swapped); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, swapped); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	boot("narrowed", inner, func(t *testing.T, b routedBoot) {
		expectRun(t, b, "doc-source-guide", "doc-source-inmesh")
		reasons := map[string]string{}
		for _, rec := range b.logs.withMessage(sourcemanifest.LeftOutMessage) {
			reasons[strings.Join(recordAttr(rec, "instances").([]string), ",")] =
				recordAttr(rec, "admitted_over").(string) + ": " + recordAttr(rec, "reason").(error).Error()
		}
		want := map[string]string{
			"doc-source-narrowed": `http: path "` + narrowed + `" is outside the allowlisted source_roots`,
			"doc-source-swapped":  `mcp: path "` + swapped + `" is outside the allowlisted source_roots`,
			"doc-source-missing":  `http: path "` + missing + `" does not exist or cannot be resolved; source_roots admits only existing paths`,
		}
		if !maps.Equal(reasons, want) {
			t.Errorf("warnings = %v, want %v", reasons, want)
		}
		b.must(ctx, t, http.MethodDelete, "/sources/doc-source-swapped", "")
	})

	if err := os.Mkdir(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	boot("restored", root, func(t *testing.T, b routedBoot) {
		expectRun(t, b, "doc-source-guide", "doc-source-inmesh", "doc-source-missing", "doc-source-narrowed")
		if left := b.logs.withMessage(sourcemanifest.LeftOutMessage); len(left) != 0 {
			t.Errorf("%d sources left out, want none", len(left))
		}
	})
}

// What a left-out source leaves behind, over two boots of one store: the file
// is not raised to a new revision, so its edits stay unapplied (#506, PR #784
// review).
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
// spec: runtime-configuration / A retained configuration that differs from the file is reported
func TestIntegrationWhatALeftOutSourceLeavesRunning(t *testing.T) {
	t.Setenv(apiTokenEnv, "")
	base := t.TempDir()
	dir := func(elem ...string) string {
		d := filepath.Join(append([]string{base}, elem...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	docs := func(paths ...string) string {
		return `{"type": "docs", "paths": ["` + strings.Join(paths, `", "`) + `"]}`
	}
	guide, manual, replaced := dir("guide"), dir("root", "manual"), dir("root", "b", "manual")
	extra, unapplied := dir("root", "extra"), dir("unapplied", "manual")
	repo := dir("root", "a", "manual")
	gitIn(t, repo, "init", "-b", "main")
	writeFile(t, filepath.Join(repo, "README.md"), "# fixture\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-m", "init")

	// A type that reads path accepts paths too, and ignores it.
	decoy := func(kind string) string {
		return `{"source": {"type": "` + kind + `", "path": "` + repo + `", "paths": ["` + guide + `"], "language": "go"}}`
	}
	for _, tc := range []struct {
		name      string
		first     func(ctx context.Context, t *testing.T, b routedBoot)
		after     string   // the file's sources at the second boot
		root      string   // its one source root; empty for none
		wantPaths []string // what each running document source reads, in name order
	}{
		{
			name: "an unapplied file source of the same name stays unapplied",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", `{"source": `+docs(manual)+`}`)
			},
			after: docs(guide) + ", " + docs(unapplied), root: guide, wantPaths: []string{guide},
		},
		{
			name: "a widened file source reads what it read before, not the file's edit",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", `{"source": `+docs(guide, extra)+`}`)
			},
			after: docs(dir("other", "guide")), root: manual, wantPaths: []string{guide},
		},
		{
			name: "an allowed replacement of a repo's removed child",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", `{"source": {"type": "repo", "path": "`+repo+`", "language": "go"}}`)
				b.must(ctx, t, http.MethodDelete, "/sources/doc-source-manual", "")
				b.must(ctx, t, http.MethodPost, "/sources", `{"source": `+docs(replaced)+`}`)
			},
			after: docs(guide), root: replaced, wantPaths: []string{guide, replaced},
		},
		{
			name: "an ast source with an allowed directory in the field it ignores",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", decoy("ast"))
			},
			after: docs(guide), root: guide, wantPaths: []string{guide},
		},
		{
			name: "a git source with an allowed directory in the field it ignores",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", decoy("git"))
			},
			after: docs(guide), root: guide, wantPaths: []string{guide},
		},
		{
			name: "a repo source with an allowed directory in the field it ignores",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", decoy("repo"))
			},
			after: docs(guide), root: guide, wantPaths: []string{guide},
		},
		{
			name: "no source at all, with the list cleared",
			first: func(ctx context.Context, t *testing.T, b routedBoot) {
				b.must(ctx, t, http.MethodPost, "/sources", `{"source": `+docs(manual)+`}`)
				b.must(ctx, t, http.MethodDelete, "/sources/doc-source-guide", "")
			},
			after: docs(guide),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker := natstest.New(t, natstest.WithJetStream())
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "semsource.json")
			writeFile(t, path, revisionFile(`"source_roots": ["`+filepath.Join(base, "root")+`", "`+guide+`"],`, "["+docs(guide)+"]"))
			if !t.Run("add", func(t *testing.T) { tc.first(ctx, t, addRoutes(ctx, t, broker.URL, path)) }) {
				t.FailNow()
			}
			members := ""
			if tc.root != "" {
				members = `"source_roots": ["` + tc.root + `"],`
			}
			writeFile(t, path, revisionFile(members, "["+tc.after+"]"))
			b := addRoutes(ctx, t, broker.URL, path)

			var reads []string
			for _, name := range b.enabledDocs() {
				var paths []string
				componentField(t, &semconfig.Config{Components: b.components}, name, "paths", &paths)
				reads = append(reads, paths...)
			}
			if !slices.Equal(reads, tc.wantPaths) {
				t.Errorf("the boot reads %v, want %v", reads, tc.wantPaths)
			}
			if all := b.enabled(func(f string) bool {
				return strings.HasSuffix(f, "-source")
			}); len(all) != len(tc.wantPaths) {
				t.Errorf("the boot runs %v, want only sources reading %v", all, tc.wantPaths)
			}
			var served struct {
				Sources []sourcemanifest.ManifestSource `json:"sources"`
			}
			if err := json.Unmarshal(b.must(ctx, t, http.MethodGet, "/sources", ""), &served); err != nil {
				t.Fatal(err)
			}
			var listed []string
			for _, src := range served.Sources {
				listed = append(listed, src.Paths...)
			}
			slices.Sort(listed)
			if !slices.Equal(listed, tc.wantPaths) {
				t.Errorf("the served manifest lists %v, want %v", listed, tc.wantPaths)
			}
			var count int
			componentField(t, &semconfig.Config{Components: b.components}, "source-manifest", "expected_source_count", &count)
			if count != len(tc.wantPaths) {
				t.Errorf("readiness waits for %d sources, want %d", count, len(tc.wantPaths))
			}
			if len(b.logs.withMessage(sourcemanifest.LeftOutMessage)) != 1 {
				t.Error("want one warning for the one refused source")
			}
			if len(tc.wantPaths) > 0 {
				return
			}
			var status struct {
				Phase string `json:"phase"`
			}
			if err := json.Unmarshal(b.must(ctx, t, http.MethodGet, "/status", ""), &status); err != nil {
				t.Fatal(err)
			}
			if status.Phase != "ready" {
				t.Errorf("phase = %q, want ready: no source is left to report", status.Phase)
			}
			if got := recordAttr(b.logs.withMessage(sourcemanifest.LeftOutMessage)[0], "paths"); !slices.Equal(got.([]string), []string{manual}) {
				t.Errorf("the warning names paths %v, want %s", got, manual)
			}
		})
	}
}
