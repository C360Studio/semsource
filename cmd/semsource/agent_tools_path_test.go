package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"

	"github.com/c360studio/semsource/config"
	mcpgateway "github.com/c360studio/semsource/processor/mcp-gateway"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// TestAgentToolsPathIsTheMountedEndpoint: the path the capability document
// advertises is where the composed gateway answers MCP.
//
// spec: source-workbench / The capability document names the agent tool endpoint
func TestAgentToolsPathIsTheMountedEndpoint(t *testing.T) {
	cc, err := mcpGatewayComponentConfig(&config.Config{Namespace: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	built, err := mcpgateway.NewComponent(json.RawMessage(cc.Config), component.Dependencies{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	// SemEngine's ServiceManager mounts a component under "/" + its instance name.
	built.(*mcpgateway.Component).RegisterHTTPHandlers("/"+cc.Name, mux)

	req := httptest.NewRequest(http.MethodPost, sourcemanifest.AgentToolsPath, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},`+
			`"clientInfo":{"name":"t","version":"1"}}}`))
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"serverInfo":{"name":"semsource"`) {
		t.Fatalf("initialize at %s: status %d, body %q", sourcemanifest.AgentToolsPath, rec.Code, rec.Body.String())
	}
}
