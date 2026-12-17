//go:build integration

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semengine/component"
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

			addHTTP, addMCP := addRoutes(ctx, t, broker.URL, path)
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

// addRoutes boots the composition the way runCmd does, up to source-manifest
// and the MCP gateway, and returns one call per add route. Each registers a
// docs source and reports whether the allowlist admitted it.
func addRoutes(ctx context.Context, t *testing.T, natsURL, path string) (addHTTP, addMCP func(dir string) (bool, string)) {
	t.Helper()
	logger := slog.New(&recordedLogs{})
	cfg := mustLoad(ctx, t, path)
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
	addHTTP = func(dir string) (bool, string) {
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
	addMCP = func(dir string) (bool, string) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "add_source", Arguments: map[string]any{"type": "docs", "path": dir}})
		if err != nil {
			t.Fatal(err)
		}
		return verdict(res.IsError, res.Content[0].(*mcp.TextContent).Text)
	}
	return addHTTP, addMCP
}
