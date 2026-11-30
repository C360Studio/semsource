package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/config"
)

const validJSON = `{
  "namespace": "acme",
  "sources": [
    {
      "type": "git",
      "url": "https://github.com/acme/gcs",
      "branch": "main",
      "watch": true
    },
    {
      "type": "ast",
      "path": "./",
      "language": "go",
      "watch": true
    },
    {
      "type": "docs",
      "paths": ["README.md", "docs/"],
      "watch": true
    },
    {
      "type": "config",
      "paths": ["go.mod", "Dockerfile"],
      "watch": true
    },
    {
      "type": "url",
      "urls": ["https://docs.acme.io/gcs"],
      "poll_interval": "300s"
    }
  ]
}`

// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfigFromReader_ValidJSON(t *testing.T) {
	cfg, err := config.LoadConfigFromReader(strings.NewReader(validJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Namespace != "acme" {
		t.Errorf("namespace: got %q, want %q", cfg.Namespace, "acme")
	}

	// Sources assertions
	if len(cfg.Sources) != 5 {
		t.Fatalf("sources count: got %d, want 5", len(cfg.Sources))
	}

	git := cfg.Sources[0]
	if git.Type != "git" {
		t.Errorf("source[0] type: got %q, want %q", git.Type, "git")
	}
	if git.URL != "https://github.com/acme/gcs" {
		t.Errorf("source[0] url: got %q, want %q", git.URL, "https://github.com/acme/gcs")
	}
	if git.Branch != "main" {
		t.Errorf("source[0] branch: got %q, want %q", git.Branch, "main")
	}
	if !git.Watch {
		t.Error("source[0] watch: got false, want true")
	}

	ast := cfg.Sources[1]
	if ast.Type != "ast" {
		t.Errorf("source[1] type: got %q, want %q", ast.Type, "ast")
	}
	if ast.Path != "./" {
		t.Errorf("source[1] path: got %q, want %q", ast.Path, "./")
	}
	if ast.Language != "go" {
		t.Errorf("source[1] language: got %q, want %q", ast.Language, "go")
	}

	docs := cfg.Sources[2]
	if docs.Type != "docs" {
		t.Errorf("source[2] type: got %q, want %q", docs.Type, "docs")
	}
	if len(docs.Paths) != 2 {
		t.Errorf("source[2] paths count: got %d, want 2", len(docs.Paths))
	}

	cfgSrc := cfg.Sources[3]
	if cfgSrc.Type != "config" {
		t.Errorf("source[3] type: got %q, want %q", cfgSrc.Type, "config")
	}
	if len(cfgSrc.Paths) != 2 {
		t.Errorf("source[3] paths count: got %d, want 2", len(cfgSrc.Paths))
	}

	url := cfg.Sources[4]
	if url.Type != "url" {
		t.Errorf("source[4] type: got %q, want %q", url.Type, "url")
	}
	if len(url.URLs) != 1 || url.URLs[0] != "https://docs.acme.io/gcs" {
		t.Errorf("source[4] urls: got %v, want [https://docs.acme.io/gcs]", url.URLs)
	}
	if url.PollInterval != "300s" {
		t.Errorf("source[4] poll_interval: got %q, want %q", url.PollInterval, "300s")
	}
}

// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfigFromReader_WorkspaceDirDefault(t *testing.T) {
	// When workspace_dir is absent, applyDefaults should set it to
	// ~/.semsource/repos derived from os.UserHomeDir().
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://github.com/myorg/repo"}
  ]
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("os.UserHomeDir: %v", err)
	}
	want := filepath.Join(home, ".semsource", "repos")
	if cfg.WorkspaceDir != want {
		t.Errorf("WorkspaceDir default: got %q, want %q", cfg.WorkspaceDir, want)
	}
}

// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfigFromReader_WorkspaceDirExplicit(t *testing.T) {
	// When workspace_dir is provided, it must not be overridden by the default.
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://github.com/myorg/repo"}
  ],
  "workspace_dir": "/custom/workspace"
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.WorkspaceDir != "/custom/workspace" {
		t.Errorf("WorkspaceDir: got %q, want %q", cfg.WorkspaceDir, "/custom/workspace")
	}
}

// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfigFromReader_WebSocketDefaults(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://github.com/myorg/repo"}
  ]
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.WebSocketBind != "0.0.0.0:7890" {
		t.Errorf("WebSocketBind default: got %q, want %q", cfg.WebSocketBind, "0.0.0.0:7890")
	}
	if cfg.WebSocketPath != "/ws" {
		t.Errorf("WebSocketPath default: got %q, want %q", cfg.WebSocketPath, "/ws")
	}
}

// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfigFromReader_WebSocketExplicit(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://github.com/myorg/repo"}
  ],
  "websocket_bind": "0.0.0.0:9999",
  "websocket_path": "/ws"
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.WebSocketBind != "0.0.0.0:9999" {
		t.Errorf("WebSocketBind: got %q, want %q", cfg.WebSocketBind, "0.0.0.0:9999")
	}
	if cfg.WebSocketPath != "/ws" {
		t.Errorf("WebSocketPath: got %q, want %q", cfg.WebSocketPath, "/ws")
	}
}

// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfigFromReader_WebSocketEnvOverride(t *testing.T) {
	// Both bind and path are freely overridable (the beta.160-era "/ws" pin
	// ended when semstreams beta.161 restored path configurability); this
	// test restates the default, so precedence is pinned separately by
	// TestLoadConfigFromReader_SEMSOURCEWSPATHBeatsFile.
	t.Setenv("SEMSOURCE_WS_BIND", "0.0.0.0:8888")
	t.Setenv("SEMSOURCE_WS_PATH", "/ws")

	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://github.com/myorg/repo"}
  ],
  "websocket_bind": "0.0.0.0:9999"
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.WebSocketBind != "0.0.0.0:8888" {
		t.Errorf("WebSocketBind env override: got %q, want %q", cfg.WebSocketBind, "0.0.0.0:8888")
	}
	if cfg.WebSocketPath != "/ws" {
		t.Errorf("WebSocketPath: got %q, want %q", cfg.WebSocketPath, "/ws")
	}
}

// spec: runtime-configuration / ID-shaped configuration is validated at load
func TestLoadConfigFromReader_MissingNamespace(t *testing.T) {
	input := `{
  "sources": [
    {"type": "git", "url": "https://github.com/myorg/repo", "branch": "main"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for missing namespace, got nil")
	}
}

func TestLoadConfigFromReader_NoSources(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": []
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for empty sources, got nil")
	}
}

func TestLoadConfigFromReader_InvalidSourceType(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "database", "url": "postgres://localhost/mydb"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for invalid source type, got nil")
	}
}

func TestLoadConfigFromReader_GitMissingURL(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "branch": "main"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for git source missing url, got nil")
	}
}

func TestLoadConfigFromReader_ASTMissingPath(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "ast", "language": "go"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for ast source missing path, got nil")
	}
}

func TestLoadConfigFromReader_URLMissingURLs(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "url", "poll_interval": "60s"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for url source missing urls, got nil")
	}
}

func TestLoadConfigFromReader_InvalidPollInterval(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://example.com/r.git", "poll_interval": "fifteen-seconds"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for malformed poll_interval, got nil")
	}
}

func TestLoadConfigFromReader_NonPositivePollInterval(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "git", "url": "https://example.com/r.git", "poll_interval": "0s"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for zero poll_interval, got nil")
	}
}

func TestLoadConfigFromReader_InvalidIndexInterval(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "ast", "path": "./src", "index_interval": "not-a-duration"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for malformed index_interval, got nil")
	}
}

func TestLoadConfigFromReader_IndexIntervalParsed(t *testing.T) {
	input := `{
  "namespace": "myorg",
  "sources": [
    {"type": "ast", "path": "./src", "language": "go", "index_interval": "30s"}
  ]
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := cfg.Sources[0].IndexInterval; got != "30s" {
		t.Errorf("IndexInterval: got %q, want %q", got, "30s")
	}
}

func TestLoadConfigFromReader_InvalidJSON(t *testing.T) {
	_, err := config.LoadConfigFromReader(strings.NewReader("{invalid json"))
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

func TestLoadConfig_FileNotFound(t *testing.T) {
	_, err := config.LoadConfig("/nonexistent/path/semsource.json")
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

// TestPollIntervalDuration verifies url source poll_interval can be parsed as a Go duration.
func TestPollIntervalDuration(t *testing.T) {
	cfg, err := config.LoadConfigFromReader(strings.NewReader(validJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	url := cfg.Sources[4]
	d, err := time.ParseDuration(url.PollInterval)
	if err != nil {
		t.Fatalf("PollInterval %q is not a valid Go duration: %v", url.PollInterval, err)
	}
	if d != 300*time.Second {
		t.Errorf("PollInterval duration: got %v, want 300s", d)
	}
}

func TestLoadConfigFromReader_ImageSource(t *testing.T) {
	trueVal := true
	_ = trueVal // used only to confirm the bool pointer round-trips correctly

	input := `{
  "namespace": "acme",
  "sources": [
    {
      "type": "image",
      "paths": ["assets/images/"],
      "extensions": ["png", "jpg"],
      "max_file_size": "50MB",
      "generate_thumbnails": true,
      "thumbnail_max_dim": 512,
      "watch": true
    }
  ]
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	src := cfg.Sources[0]
	if src.Type != "image" {
		t.Errorf("type: got %q, want %q", src.Type, "image")
	}
	if len(src.Paths) != 1 || src.Paths[0] != "assets/images/" {
		t.Errorf("paths: got %v, want [assets/images/]", src.Paths)
	}
	if len(src.Extensions) != 2 || src.Extensions[0] != "png" || src.Extensions[1] != "jpg" {
		t.Errorf("extensions: got %v, want [png jpg]", src.Extensions)
	}
	if src.MaxFileSize != "50MB" {
		t.Errorf("max_file_size: got %q, want %q", src.MaxFileSize, "50MB")
	}
	if src.GenerateThumbnails == nil || !*src.GenerateThumbnails {
		t.Errorf("generate_thumbnails: got %v, want true", src.GenerateThumbnails)
	}
	if src.ThumbnailMaxDim != 512 {
		t.Errorf("thumbnail_max_dim: got %d, want 512", src.ThumbnailMaxDim)
	}
	if !src.Watch {
		t.Error("watch: got false, want true")
	}
}

func TestLoadConfigFromReader_ImageMissingPaths(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [
    {"type": "image"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for image source missing paths, got nil")
	}
}

func TestLoadConfigFromReader_ImageWithoutObjectStore(t *testing.T) {
	// Image sources work in metadata-only mode without an ObjectStore.
	input := `{
  "namespace": "acme",
  "sources": [
    {"type": "image", "paths": ["assets/"]}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("image sources should work without object_store (metadata-only mode): %v", err)
	}
}

func TestLoadConfigFromReader_ImageEmptyExtension(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [
    {"type": "image", "paths": ["assets/"], "extensions": ["png", ""]}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for image source with empty extension string, got nil")
	}
}

func TestLoadConfigFromReader_VideoSource(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [
    {
      "type": "video",
      "paths": ["recordings/", "training/"],
      "keyframe_mode": "interval",
      "keyframe_interval": "30s",
      "max_file_size": "2GB",
      "watch": true
    }
  ]
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	src := cfg.Sources[0]
	if src.Type != "video" {
		t.Errorf("type: got %q, want %q", src.Type, "video")
	}
	if len(src.Paths) != 2 || src.Paths[0] != "recordings/" || src.Paths[1] != "training/" {
		t.Errorf("paths: got %v, want [recordings/ training/]", src.Paths)
	}
	if src.KeyframeMode != "interval" {
		t.Errorf("keyframe_mode: got %q, want %q", src.KeyframeMode, "interval")
	}
	if src.KeyframeInterval != "30s" {
		t.Errorf("keyframe_interval: got %q, want %q", src.KeyframeInterval, "30s")
	}
	if src.MaxFileSize != "2GB" {
		t.Errorf("max_file_size: got %q, want %q", src.MaxFileSize, "2GB")
	}
	if !src.Watch {
		t.Error("watch: got false, want true")
	}

	// Verify keyframe_interval is a valid Go duration.
	d, err := time.ParseDuration(src.KeyframeInterval)
	if err != nil {
		t.Fatalf("keyframe_interval %q is not a valid Go duration: %v", src.KeyframeInterval, err)
	}
	if d != 30*time.Second {
		t.Errorf("keyframe_interval duration: got %v, want 30s", d)
	}
}

func TestLoadConfigFromReader_VideoMissingPaths(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [
    {"type": "video"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for video source missing paths, got nil")
	}
}

func TestLoadConfigFromReader_VideoWithoutMediaStoreDir_MetadataOnlyIsValid(t *testing.T) {
	// Video sources no longer require an objectstore or media_store_dir.
	// Omitting both causes the handler to run in metadata-only mode, which is
	// explicitly supported after the migration from objectstore to filestore.
	input := `{
  "namespace": "acme",
  "sources": [
    {"type": "video", "paths": ["recordings/"]}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("expected valid config for video source in metadata-only mode, got: %v", err)
	}
}

func TestLoadConfigFromReader_VideoInvalidKeyframeMode(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [
    {"type": "video", "paths": ["recordings/"], "keyframe_mode": "magic"}
  ]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected validation error for video source with invalid keyframe_mode, got nil")
	}
}

func TestLoadConfigFromReader_WithoutMode(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadConfigFromReader_ModeIsUnknownField(t *testing.T) {
	input := `{
  "namespace": "acme",
  "mode": "standalone",
  "sources": [{"type": "ast", "path": "./", "language": "go"}]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("expected mode to be rejected as an unknown field")
	}
	if !strings.Contains(err.Error(), `unknown field "mode"`) {
		t.Errorf("error should use ordinary unknown-field classification, got: %v", err)
	}
}

func TestLoadConfigFromReader_SEMSOURCEMODEIsInert(t *testing.T) {
	t.Setenv("SEMSOURCE_MODE", "headless")
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("SEMSOURCE_MODE must not affect configuration: %v", err)
	}
}

// A non-default websocket_path is honored again: semstreams beta.161 restored
// the websocket output's path configuration (semsource#147, semstreams#945),
// ending the beta.160-era "/ws" pin.
func TestLoadConfigFromReader_WebSocketPathConfigurable(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "websocket_path": "/graph"
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("websocket_path \"/graph\" must be honored since semstreams beta.161: %v", err)
	}
	if cfg.WebSocketPath != "/graph" {
		t.Errorf("WebSocketPath: got %q, want %q", cfg.WebSocketPath, "/graph")
	}
}

// A path the server could never bind must still FAIL at load time, never be
// deferred to a component-start crash: the removed "mode" field above is the
// precedent — accepting an unservable value is a lie.
func TestLoadConfigFromReader_WebSocketPathUnservable(t *testing.T) {
	for _, bad := range []string{"graph", "/gr aph"} {
		input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "websocket_path": "` + bad + `"
}`
		_, err := config.LoadConfigFromReader(strings.NewReader(input))
		if err == nil {
			t.Errorf("websocket_path %q must be rejected as unservable", bad)
			continue
		}
		if !strings.Contains(err.Error(), "websocket_path") {
			t.Errorf("rejection must name websocket_path, got: %v", err)
		}
	}
}

func TestLoadConfigFromReader_WebSocketPathExplicitDefault(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "websocket_path": "/ws"
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("explicit \"/ws\" is the servable value and must pass: %v", err)
	}
	if cfg.WebSocketPath != "/ws" {
		t.Errorf("WebSocketPath: got %q, want %q", cfg.WebSocketPath, "/ws")
	}
}

// The env override is subject to the same shape rule as the file field.
func TestLoadConfigFromReader_SEMSOURCEWSPATHUnservable(t *testing.T) {
	t.Setenv("SEMSOURCE_WS_PATH", "no-leading-slash")
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}]
}`
	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil {
		t.Fatal("SEMSOURCE_WS_PATH \"no-leading-slash\" must be rejected the same as the config field")
	}
}

// Env beats file for websocket_path. Pinned with two distinct honorable
// values so the precedence is observable (the WebSocketEnvOverride test
// restates the default and cannot distinguish env from fallback).
func TestLoadConfigFromReader_SEMSOURCEWSPATHBeatsFile(t *testing.T) {
	t.Setenv("SEMSOURCE_WS_PATH", "/ws")
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "websocket_path": "/graph"
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("both values are honorable; env must simply win: %v", err)
	}
	if cfg.WebSocketPath != "/ws" {
		t.Errorf("WebSocketPath: got %q, want %q (env must beat file)", cfg.WebSocketPath, "/ws")
	}
}

func TestLoadConfigFromReader_GraphConfig(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "graph": {
    "lexical_search": false,
    "coalesce_ms": 500,
    "index_workers": 4,
    "enable_clustering": true
  }
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Graph == nil {
		t.Fatal("graph config is nil")
	}
	if cfg.Graph.LexicalSearchEnabled() {
		t.Error("lexical_search: want false")
	}
	if cfg.Graph.CoalesceMs != 500 {
		t.Errorf("coalesce_ms: got %d, want 500", cfg.Graph.CoalesceMs)
	}
	if cfg.Graph.IndexWorkers != 4 {
		t.Errorf("index_workers: got %d, want 4", cfg.Graph.IndexWorkers)
	}
	if !cfg.Graph.EnableClustering {
		t.Error("enable_clustering: want true")
	}
}

// spec: openspec/specs/tier0-consumer-qualification/spec.md#Requirement: Tier 0 qualifies an exclusive no-embedder composition
func TestLoadConfigFromReader_RetiredGraphKeysRejected(t *testing.T) {
	cases := []struct {
		name      string
		graphJSON string
		wantField string
	}{
		{
			name:      "gateway_bind",
			graphJSON: `{"gateway_bind": "127.0.0.1:9000"}`,
			wantField: "graph.gateway_bind",
		},
		{
			name:      "enable_playground",
			graphJSON: `{"enable_playground": false}`,
			wantField: "graph.enable_playground",
		},
		{
			name:      "embedding_batch_size",
			graphJSON: `{"embedding_batch_size": 100}`,
			wantField: "graph.embedding_batch_size",
		},
		{
			name:      "clustering_llm",
			graphJSON: `{"clustering_llm": true}`,
			wantField: "graph.clustering_llm",
		},
		{
			name:      "entity_id_edges",
			graphJSON: `{"entity_id_edges": {"include_system_peers": false}}`,
			wantField: "graph.entity_id_edges",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"namespace": "acme", "sources": [{"type": "ast", "path": "./", "language": "go"}], "graph": ` + tc.graphJSON + `}`
			_, err := config.LoadConfigFromReader(strings.NewReader(input))
			if err == nil {
				t.Fatalf("expected retired key %s to fail validation", tc.wantField)
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Fatalf("expected error to mention %q, got: %v", tc.wantField, err)
			}
		})
	}
}

func TestLoadConfigFromReader_MetricsConfig(t *testing.T) {
	input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "metrics": {
    "port": 9999,
    "path": "/prom"
  }
}`
	cfg, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Metrics == nil {
		t.Fatal("metrics config is nil")
	}
	if cfg.Metrics.Port != 9999 {
		t.Errorf("port: got %d, want 9999", cfg.Metrics.Port)
	}
	if cfg.Metrics.Path != "/prom" {
		t.Errorf("path: got %q, want %q", cfg.Metrics.Path, "/prom")
	}
}

// TestLoadConfigFromReader_GraphStream: graph_stream carries only the
// posture and the byte bound (#395). An unknown posture or a non-positive
// bound fails to load naming the field, and the retired raw streams
// overrides fail to load naming streams.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: The ingest transport stream refuses rather than evicts
func TestLoadConfigFromReader_GraphStream(t *testing.T) {
	load := func(extra string) (*config.Config, error) {
		input := `{"namespace": "acme", "sources": [{"type": "ast", "path": "./", "language": "go"}]` + extra + `}`
		return config.LoadConfigFromReader(strings.NewReader(input))
	}
	maxBytes := int64(1 << 30)
	tests := []struct {
		name         string
		extra        string
		wantPosture  string
		wantMaxBytes *int64
		wantErr      string
	}{
		{name: "omitted", wantPosture: ""},
		{name: "durable", extra: `, "graph_stream": {"posture": "durable"}`, wantPosture: config.GraphStreamDurable},
		{name: "ephemeral", extra: `, "graph_stream": {"posture": "ephemeral"}`, wantPosture: config.GraphStreamEphemeral},
		{name: "max_bytes only", extra: `, "graph_stream": {"max_bytes": 1073741824}`, wantMaxBytes: &maxBytes},
		{name: "posture and max_bytes", extra: `, "graph_stream": {"posture": "durable", "max_bytes": 1073741824}`, wantPosture: config.GraphStreamDurable, wantMaxBytes: &maxBytes},
		{name: "unknown posture", extra: `, "graph_stream": {"posture": "memory"}`, wantErr: `"memory"`},
		{name: "zero max_bytes", extra: `, "graph_stream": {"max_bytes": 0}`, wantErr: "graph_stream.max_bytes"},
		{name: "negative max_bytes", extra: `, "graph_stream": {"max_bytes": -1}`, wantErr: "graph_stream.max_bytes"},
		{name: "unknown field", extra: `, "graph_stream": {"storage": "file"}`, wantErr: `unknown field "storage"`},
		{name: "retired streams", extra: `, "streams": {"GRAPH": {"max_bytes": 1073741824}}`, wantErr: `"streams"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := load(tt.extra)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("loaded, want an error naming %s", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %q does not name %s", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.GraphStream.Posture != tt.wantPosture {
				t.Errorf("posture = %q, want %q", cfg.GraphStream.Posture, tt.wantPosture)
			}
			if !reflect.DeepEqual(cfg.GraphStream.MaxBytes, tt.wantMaxBytes) {
				t.Errorf("max_bytes = %v, want %v", cfg.GraphStream.MaxBytes, tt.wantMaxBytes)
			}
		})
	}
}

// TestLoadConfig_RejectsGitTokenInFile: the token is environment-only; a file
// that still carries it fails with the variable named (#272).
//
// spec: openspec/specs/runtime-configuration/spec.md#Requirement: The git token is resolved from the environment, never persisted into configuration
func TestLoadConfig_RejectsGitTokenInFile(t *testing.T) {
	_, err := config.LoadConfigFromReader(strings.NewReader(`{"namespace":"acme","git_token":"secret","sources":[{"type":"docs","paths":["README.md"]}]}`))
	if err == nil {
		t.Fatal("a file with git_token loaded")
	}
	if !strings.Contains(err.Error(), config.EnvGitToken) {
		t.Fatalf("error does not name %s: %v", config.EnvGitToken, err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error echoes the token value: %v", err)
	}
}

// TestWriteSources_ReplacesCaseVariantKeys: strict decoding accepts "Sources"
// for sources, so the write must replace it rather than add a twin.
//
// spec: openspec/specs/runtime-configuration/spec.md#Requirement: Source commands write back only the file's own content
func TestWriteSources_ReplacesCaseVariantKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "semsource.json")
	if err := os.WriteFile(path, []byte(`{"namespace":"acme","Sources":[{"type":"docs","paths":["old"]}],"Config_Revision":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteSources(path, []config.SourceEntry{{Type: "docs", Paths: []string{"new"}}}, 2); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Sources") || strings.Contains(string(data), "Config_Revision") || strings.Contains(string(data), "old") {
		t.Fatalf("a case-variant key survived the write:\n%s", data)
	}
}

// TestLoadConfigFromReader_GraphRetentionRefused: the GRAPH stream's retention
// is fixed (workqueue, #160), so an override naming it fails to load, and the
// error names the field, whatever value it carries.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: The ingest transport stream refuses rather than evicts
func TestLoadConfigFromReader_GraphRetentionRefused(t *testing.T) {
	for _, retention := range []string{"limits", "interest", "workqueue"} {
		t.Run(retention, func(t *testing.T) {
			input := `{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "graph_stream": {"retention": "` + retention + `"}
}`
			_, err := config.LoadConfigFromReader(strings.NewReader(input))
			if err == nil {
				t.Fatal("expected graph_stream.retention to be refused, got nil")
			}
			if !strings.Contains(err.Error(), `unknown field "retention"`) {
				t.Fatalf("error %q does not name the retention field", err)
			}
		})
	}
}
