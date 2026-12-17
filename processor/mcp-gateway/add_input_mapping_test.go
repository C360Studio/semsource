package mcpgateway

import (
	"slices"
	"testing"
)

// TestSourceEntryFromAddInput pins the tool-boundary mapping: the flat `path`
// argument must land where each source type's validation reads it (docs/config/
// media validate Paths, not Path), and the polyglot languages list must ride
// through (compose-packaging-hardening D4). Every mapped entry must pass
// SourceEntry.Validate — the exact gate that made add_source{type:docs,path}
// and add_source{type:url,url} unconditional VALIDATION_FAILEDs before their
// mappings existed. A git or repo url stays singular: their validation reads URL.
//
// spec: openspec/specs/mcp-gateway-contract/spec.md#Requirement: add_source is a namespaced NATS ingest request
func TestSourceEntryFromAddInput(t *testing.T) {
	cases := []struct {
		name      string
		in        AddSourceInput
		wantPath  string
		wantPaths []string
		wantURL   string
		wantURLs  []string
	}{
		{
			name:     "url maps to plural",
			in:       AddSourceInput{Type: "url", URL: "https://example.com/docs"},
			wantURLs: []string{"https://example.com/docs"},
		},
		{
			name:    "git url stays singular",
			in:      AddSourceInput{Type: "git", URL: "https://example.com/x.git"},
			wantURL: "https://example.com/x.git",
		},
		{
			name:    "repo url stays singular",
			in:      AddSourceInput{Type: "repo", URL: "https://example.com/x.git"},
			wantURL: "https://example.com/x.git",
		},
		{
			name:      "docs path maps to plural",
			in:        AddSourceInput{Type: "docs", Path: "/workspace"},
			wantPaths: []string{"/workspace"},
		},
		{
			name:      "config path maps to plural",
			in:        AddSourceInput{Type: "config", Path: "/workspace"},
			wantPaths: []string{"/workspace"},
		},
		{
			name:     "ast path stays singular",
			in:       AddSourceInput{Type: "ast", Path: "/workspace"},
			wantPath: "/workspace",
		},
		{
			name:     "repo path stays singular with languages",
			in:       AddSourceInput{Type: "repo", Path: "/workspace", Languages: []string{"go", "svelte"}},
			wantPath: "/workspace",
		},
		{
			name:     "version rides through",
			in:       AddSourceInput{Type: "ast", Path: "/workspace", Version: "v2.1.0"},
			wantPath: "/workspace",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := sourceEntryFromAddInput(tc.in)
			if src.Path != tc.wantPath {
				t.Errorf("Path = %q, want %q", src.Path, tc.wantPath)
			}
			if !slices.Equal(src.Paths, tc.wantPaths) {
				t.Errorf("Paths = %v, want %v", src.Paths, tc.wantPaths)
			}
			if src.URL != tc.wantURL {
				t.Errorf("URL = %q, want %q", src.URL, tc.wantURL)
			}
			if !slices.Equal(src.URLs, tc.wantURLs) {
				t.Errorf("URLs = %v, want %v", src.URLs, tc.wantURLs)
			}
			if !slices.Equal(src.Languages, tc.in.Languages) {
				t.Errorf("Languages = %v, want %v", src.Languages, tc.in.Languages)
			}
			if src.Version != tc.in.Version {
				t.Errorf("Version = %q, want %q", src.Version, tc.in.Version)
			}
			if err := src.Validate(); err != nil {
				t.Errorf("mapped entry fails validation: %v", err)
			}
		})
	}
}
