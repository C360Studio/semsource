//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const e2eAPIToken = "probe-token"

// TestE2E_APITokenGuardsEveryRoute: with SEMSOURCE_API_TOKEN set, the read
// routes answer 401 without the bearer header and 200 with it; the liveness
// probe stays open (#504).
//
// spec: runtime-configuration / The API token guards every route on the shared HTTP server
func TestE2E_APITokenGuardsEveryRoute(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	t.Cleanup(cleanup) // registered first, so it runs after the child's stop
	bin := buildBinary(t)
	httpPort, wsPort := freePort(t), freePort(t)
	configPath := writeAPITokenConfig(t, httpPort)

	startWithToken(t, bin, configPath, natsURL, httpPort, wsPort, e2eAPIToken)
	waitForReadyWithToken(t, httpPort, 180*time.Second)

	for _, path := range []string{"/source-manifest/sources", "/source-manifest/status"} {
		if got := getStatus(t, httpPort, path, ""); got != 401 {
			t.Errorf("GET %s without the header: %d, want 401", path, got)
		}
		if got := getStatus(t, httpPort, path, e2eAPIToken); got != 200 {
			t.Errorf("GET %s with the header: %d, want 200", path, got)
		}
	}
	if got := getStatus(t, httpPort, "/healthz", ""); got != 200 {
		t.Errorf("GET /healthz without the header: %d, want 200", got)
	}
}

// TestE2E_APITokenTurnsOffTheRetainedWebSocketExport: three boots over one
// store and one configuration file, so the configuration version never moves
// and the retained configuration still carries websocket-output. Without the
// token the export listens; with it the service runs behind the token and
// nothing listens; with it unset again the export is back (#504, D2).
//
// spec: runtime-configuration / The entity WebSocket export does not run unguarded
func TestE2E_APITokenTurnsOffTheRetainedWebSocketExport(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	t.Cleanup(cleanup) // registered first, so it runs after the child's stop
	bin := buildBinary(t)
	httpPort, wsPort := freePort(t), freePort(t)
	configPath := writeAPITokenConfig(t, httpPort)

	boot := func(token string) func() {
		stop := startWithToken(t, bin, configPath, natsURL, httpPort, wsPort, token)
		if token == "" {
			waitForReady(t, httpPort, 180*time.Second)
		} else {
			waitForReadyWithToken(t, httpPort, 180*time.Second)
		}
		return stop
	}

	stop := boot("")
	if !dials(wsPort) {
		t.Fatalf("boot 1 (no token): nothing listens on the WebSocket port %d", wsPort)
	}
	stop()

	stop = boot(e2eAPIToken)
	if got := getStatus(t, httpPort, "/source-manifest/status", ""); got != 401 {
		t.Errorf("boot 2 (token): status without the header: %d, want 401", got)
	}
	if got := getStatus(t, httpPort, "/source-manifest/status", e2eAPIToken); got != 200 {
		t.Errorf("boot 2 (token): status with the header: %d, want 200", got)
	}
	if dials(wsPort) {
		t.Errorf("boot 2 (token): the WebSocket port %d accepts connections, want refused", wsPort)
	}
	stop()

	boot("")
	if !dials(wsPort) {
		t.Fatalf("boot 3 (token unset again): nothing listens on the WebSocket port %d", wsPort)
	}
}

// writeAPITokenConfig writes a configuration with one small docs source, so a
// boot reaches ready quickly.
func writeAPITokenConfig(t *testing.T, httpPort int) string {
	t.Helper()
	dir := t.TempDir()
	docs := filepath.Join(dir, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "token.md"), []byte("# Token fixture\n\nGuarded.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(map[string]any{
		"namespace": "e2etoken",
		"http_port": httpPort,
		"metrics":   map[string]any{"port": freePort(t)},
		"sources":   []map[string]any{{"type": "docs", "paths": []string{docs}, "watch": false}},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "semsource.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// startWithToken starts `semsource run` with SEMSOURCE_API_TOKEN set to token
// (empty: unset) and returns a stop that interrupts it and waits; the same
// stop runs at cleanup, so a failed test never leaves the child running.
func startWithToken(t *testing.T, bin, configPath, natsURL string, httpPort, wsPort int, token string) func() {
	t.Helper()
	cmd := exec.Command(bin, "run", "--config", configPath, "--log-level", "info", "--nats-url", natsURL)
	cmd.Dir = filepath.Dir(configPath)
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SEMSOURCE_API_TOKEN=") {
			env = append(env, kv)
		}
	}
	env = append(env, fmt.Sprintf("SEMSOURCE_HTTP_PORT=%d", httpPort), fmt.Sprintf("SEMSOURCE_WS_BIND=127.0.0.1:%d", wsPort))
	if token != "" {
		env = append(env, "SEMSOURCE_API_TOKEN="+token)
	}
	cmd.Env = env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	logPipe(t, "token stdout", stdout)
	logPipe(t, "token stderr", stderr)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("semsource exit: %v", err)
				}
			case <-time.After(45 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				t.Errorf("semsource did not stop within 45s")
			}
		})
	}
	// Registered before any readiness wait, so a Fatal anywhere in the test
	// still stops the child; the explicit stops between boots stay.
	t.Cleanup(stop)
	return stop
}

// waitForReadyWithToken polls status with the bearer header until the phase
// is ready or degraded.
func waitForReadyWithToken(t *testing.T, httpPort int, timeout time.Duration) {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/source-manifest/status", httpPort)
	deadline := time.Now().Add(timeout)
	var last statusPayload
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer "+e2eAPIToken)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&last)
			resp.Body.Close()
			if last.Phase == "ready" || last.Phase == "degraded" {
				return
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("status with the header did not reach ready within %s; last phase %q", timeout, last.Phase)
}

func getStatus(t *testing.T, httpPort int, path, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", httpPort, path), nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

// dials reports whether something accepts TCP connections on the port.
func dials(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
