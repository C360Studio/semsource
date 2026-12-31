//go:build e2e

// Package e2e runs black-box tests against the compiled semsource binary.
// The binary is built from source, pointed at its own repository, and run as
// a subprocess. NATS is started via Docker for the v2 runner. Assertions are
// made against JSON log output (stdout) and NATS messages — no internal
// imports from semsource are used.
package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// logEntry is the subset of slog JSON fields we inspect.
type logEntry struct {
	Level   string `json:"level"`
	Msg     string `json:"msg"`
	Version string `json:"version"`
	Sources int    `json:"sources"`
}

// manifestPayload mirrors the source-manifest response structure.
type manifestPayload struct {
	Namespace string           `json:"namespace"`
	Sources   []manifestSource `json:"sources"`
	Timestamp string           `json:"timestamp"`
}

type manifestSource struct {
	Type         string   `json:"type"`
	Path         string   `json:"path,omitempty"`
	Paths        []string `json:"paths,omitempty"`
	URL          string   `json:"url,omitempty"`
	URLs         []string `json:"urls,omitempty"`
	Language     string   `json:"language,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	Watch        bool     `json:"watch"`
	PollInterval string   `json:"poll_interval,omitempty"`
}

// statusPayload mirrors the source-manifest status response structure.
type statusPayload struct {
	Namespace     string         `json:"namespace"`
	Phase         string         `json:"phase"`
	Sources       []sourceStatus `json:"sources"`
	TotalEntities int64          `json:"total_entities"`
	Timestamp     string         `json:"timestamp"`
}

type sourceStatus struct {
	InstanceName string `json:"instance_name"`
	SourceType   string `json:"source_type"`
	Phase        string `json:"phase"`
	EntityCount  int64  `json:"entity_count"`
	// Delivery figures. Offering is not arrival: these reconcile as
	// offered = delivered + lost + in-flight, and SeedLost is what readiness
	// keys on (lifetime loss is monotonic and could never clear).
	OfferedTotal   int64            `json:"offered_total"`
	DeliveredTotal int64            `json:"delivered_total"`
	LostTotal      int64            `json:"lost_total"`
	SeedLost       int64            `json:"seed_lost"`
	ErrorCount     int64            `json:"error_count"`
	TypeCounts     map[string]int64 `json:"type_counts,omitempty"`
}

// summaryPayload mirrors the source-manifest summary response structure.
type summaryPayload struct {
	Namespace      string          `json:"namespace"`
	Phase          string          `json:"phase"`
	EntityIDFormat string          `json:"entity_id_format"`
	TotalEntities  int64           `json:"total_entities"`
	Domains        []domainSummary `json:"domains"`
	Timestamp      string          `json:"timestamp"`
}

type domainSummary struct {
	Domain      string      `json:"domain"`
	EntityCount int64       `json:"entity_count"`
	Types       []typeCount `json:"types"`
	Sources     []string    `json:"sources"`
}

type typeCount struct {
	Type  string `json:"type"`
	Count int64  `json:"count"`
}

// queryManifestHTTP GETs the source manifest from the ServiceManager HTTP API.
// Retries for up to 15 seconds to allow the HTTP server and component to start.
func queryManifestHTTP(t *testing.T, httpPort int) manifestPayload {
	t.Helper()
	return queryManifestHTTPWithin(t, httpPort, 15*time.Second)
}

func queryManifestHTTPWithin(t *testing.T, httpPort int, timeout time.Duration) manifestPayload {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/source-manifest/sources", httpPort)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			time.Sleep(500 * time.Millisecond)
			continue
		}
		var m manifestPayload
		if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
			resp.Body.Close()
			t.Fatalf("decode manifest response: %v", err)
		}
		resp.Body.Close()
		return m
	}
	t.Fatalf("GET %s did not return 200 within %s", url, timeout)
	return manifestPayload{}
}

// queryStatusHTTP GETs the ingestion status from the ServiceManager HTTP API.
// Retries for up to 15 seconds to allow startup.
func queryStatusHTTP(t *testing.T, httpPort int) statusPayload {
	t.Helper()
	return queryStatusHTTPWithin(t, httpPort, 15*time.Second)
}

func queryStatusHTTPWithin(t *testing.T, httpPort int, timeout time.Duration) statusPayload {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/source-manifest/status", httpPort)
	deadline := time.Now().Add(timeout)
	var lastErr string
	var lastStatus int
	var lastBody string
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err != nil {
			lastErr = err.Error()
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastStatus = resp.StatusCode
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			lastBody = strings.TrimSpace(string(body))
			resp.Body.Close()
			time.Sleep(500 * time.Millisecond)
			continue
		}
		var s statusPayload
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			resp.Body.Close()
			t.Fatalf("decode status response: %v", err)
		}
		resp.Body.Close()
		return s
	}
	t.Fatalf("GET %s did not return 200 within %s; last_error=%q last_status=%d last_body=%q",
		url, timeout, lastErr, lastStatus, lastBody)
	return statusPayload{}
}

// waitForReady polls the status endpoint until Phase is "ready" or "degraded",
// or the deadline expires. Returns the final status.
func waitForReady(t *testing.T, httpPort int, timeout time.Duration) statusPayload {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/source-manifest/status", httpPort)
	deadline := time.Now().Add(timeout)
	var last statusPayload
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err != nil {
			time.Sleep(1 * time.Second)
			continue
		}
		json.NewDecoder(resp.Body).Decode(&last)
		resp.Body.Close()
		if last.Phase == "ready" || last.Phase == "degraded" {
			return last
		}
		time.Sleep(2 * time.Second)
	}
	return last
}

func waitForNonEmptyStatus(t *testing.T, httpPort int, timeout time.Duration) statusPayload {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/source-manifest/status", httpPort)
	deadline := time.Now().Add(timeout)
	var last statusPayload
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if err := json.NewDecoder(resp.Body).Decode(&last); err != nil {
			resp.Body.Close()
			time.Sleep(500 * time.Millisecond)
			continue
		}
		resp.Body.Close()
		if last.Namespace != "" && last.Phase != "" && last.TotalEntities > 0 && len(last.Sources) > 0 {
			return last
		}
		time.Sleep(1 * time.Second)
	}
	return last
}

// querySummaryHTTP GETs the graph summary from the ServiceManager HTTP API.
func querySummaryHTTP(t *testing.T, httpPort int) summaryPayload {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/source-manifest/summary", httpPort)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			time.Sleep(500 * time.Millisecond)
			continue
		}
		var s summaryPayload
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			resp.Body.Close()
			t.Fatalf("decode summary response: %v", err)
		}
		resp.Body.Close()
		return s
	}
	t.Fatalf("GET %s did not return 200 within 15s", url)
	return summaryPayload{}
}

// entityMessage is the envelope published to graph.ingest.entity.
type entityMessage struct {
	Type    string          `json:"type"`
	Source  string          `json:"source"`
	Payload json.RawMessage `json:"payload"`
}

// entityPayload is the payload inside the entity message.
type entityPayload struct {
	ID      string `json:"id"`
	Triples []struct {
		Predicate string `json:"predicate"`
		Object    any    `json:"object"`
	} `json:"triples"`
}

// repoRoot walks up from the current directory to find go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find repo root (go.mod)")
		}
		dir = parent
	}
}

// buildBinary compiles the semsource binary into a temp directory and returns
// the path to the executable.
func buildBinary(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "semsource")

	root := repoRoot(t)
	cmd := exec.Command("go", "build", "-o", binPath, "./cmd/semsource")
	cmd.Dir = root
	cmd.Stderr = os.Stderr
	if out, err := cmd.Output(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	return binPath
}

// Ports handed to the binary come from below the ephemeral ranges (Linux
// 32768+, macOS 49152+), so an outbound socket opened between freePort's probe
// and the binary's bind cannot be assigned the same port (#530). The start
// is offset by PID so concurrent test processes rarely probe the same ports.
const portLow, portHigh = 20000, 32000

var testPorts = newPortAllocator(portLow, portHigh, os.Getpid(), bindable)

// freePort returns a TCP port that is free on 127.0.0.1, below the ephemeral
// range, and never handed out before in this process.
func freePort(t *testing.T) int {
	t.Helper()
	port, err := testPorts.take()
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	return port
}

// portAllocator hands out each port in [low, high) at most once per process.
type portAllocator struct {
	mu        sync.Mutex
	low, high int
	next      int
	used      map[int]bool
	probe     func(port int) bool
}

func newPortAllocator(low, high, seed int, probe func(int) bool) *portAllocator {
	return &portAllocator{low: low, high: high, next: low + seed%(high-low), used: map[int]bool{}, probe: probe}
}

// take returns the next port that was never handed out and passes probe,
// trying each port in the range at most once per call.
func (a *portAllocator) take() (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for range a.high - a.low {
		port := a.next
		a.next++
		if a.next == a.high {
			a.next = a.low
		}
		if a.used[port] || !a.probe(port) {
			continue
		}
		a.used[port] = true
		return port, nil
	}
	return 0, fmt.Errorf("no port left in %d-%d (%d handed out)", a.low, a.high, len(a.used))
}

// bindable reports whether 127.0.0.1:port can be bound right now.
func bindable(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// startNATS starts a NATS container on a random port and returns the URL and
// a cleanup function. Requires Docker.
func startNATS(t *testing.T) (natsURL string, cleanup func()) {
	t.Helper()
	port := freePort(t)
	containerName := fmt.Sprintf("semsource-e2e-nats-%d", port)

	cmd := exec.Command("docker", "run", "-d",
		"--name", containerName,
		"-p", fmt.Sprintf("%d:4222", port),
		// Exact version, matching docker-compose.yml and the server line
		// SemStreams tests against. The e2e harness must not exercise a
		// different NATS server than the one the product ships on.
		"nats:2.12-alpine", "-js",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("start NATS container: %v\n%s", err, out)
	}
	natsURL = fmt.Sprintf("nats://127.0.0.1:%d", port)

	cleanup = func() {
		// Docker may include pull progress on stderr in CombinedOutput; the
		// assigned name remains the exact container owned by this test.
		if output, err := exec.Command("docker", "rm", "-f", containerName).CombinedOutput(); err != nil {
			t.Errorf("remove NATS container %s: %v\n%s", containerName, err, output)
		}
	}

	// Wait for NATS to accept connections.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		nc, err := nats.Connect(natsURL, nats.Timeout(500*time.Millisecond))
		if err == nil {
			nc.Close()
			return natsURL, cleanup
		}
		time.Sleep(200 * time.Millisecond)
	}
	cleanup()
	t.Fatalf("NATS did not become ready at %s within 15s", natsURL)
	return "", nil
}

// writeConfig writes a semsource.json targeting the repo itself with the given
// NATS URL for entity store connectivity.
func writeConfig(t *testing.T, dir string, httpPort int) string {
	t.Helper()
	root := repoRoot(t)
	cfg := map[string]any{
		"namespace": "e2etest",
		"http_port": httpPort,
		// beta.160 metric servers bind synchronously and fail loudly on a
		// collision; the fixed 9091 default cannot be shared across tests or
		// with a developer\'s local stack.
		"metrics": map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{"type": "ast", "path": root, "language": "go", "watch": false},
			{"type": "docs", "paths": []string{filepath.Join(root, "docs")}, "watch": false},
			{"type": "config", "paths": []string{root}, "watch": false},
		},
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}

	configPath := filepath.Join(dir, "semsource.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return configPath
}

func writeQuickStartFixture(t *testing.T, parent string) string {
	t.Helper()
	dir := filepath.Join(parent, "quickstart")
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatalf("create quickstart fixture: %v", err)
	}
	files := map[string]string{
		"go.mod":        "module example.com/quickstart\n\ngo 1.23\n",
		"main.go":       "package main\n\nfunc main() {}\n",
		"README.md":     "# Quickstart\n\nFixture docs.\n",
		"docs/guide.md": "# Guide\n\nMore fixture docs.\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write fixture file %s: %v", name, err)
		}
	}
	// A real git repo with one commit: the default install must ingest git
	// history (audit 2026-07-19, init-config-validation — the wizard's old
	// git URL "." produced an empty source identity and zero git entities
	// while status looked healthy).
	for _, args := range [][]string{
		{"init", "--initial-branch=main"},
		{"config", "user.email", "quickstart@example.com"},
		{"config", "user.name", "Quickstart Fixture"},
		{"add", "."},
		{"commit", "-m", "fixture commit"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func assertQuickStartConfig(t *testing.T, configPath string) {
	t.Helper()
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	var cfg struct {
		Namespace string           `json:"namespace"`
		Sources   []manifestSource `json:"sources"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode generated config: %v\n%s", err, data)
	}
	if cfg.Namespace != "quickstart" {
		t.Fatalf("generated namespace = %q, want quickstart", cfg.Namespace)
	}
	sourceTypes := map[string]bool{}
	for _, source := range cfg.Sources {
		sourceTypes[source.Type] = true
	}
	for _, want := range []string{"ast", "docs", "config"} {
		if !sourceTypes[want] {
			t.Fatalf("generated config missing source type %q: %+v", want, cfg.Sources)
		}
	}
}

func logPipe(t *testing.T, label string, r io.Reader) {
	t.Helper()
	go func() {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			t.Logf("[%s] %s", label, scanner.Text())
		}
	}()
}

// --- Tests ---

// spec: compose-deployment / Shipped images are pinned and identifiable
func TestE2E_Version(t *testing.T) {
	binPath := buildBinary(t)
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = repoRoot(t)
	commit, err := head.Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}

	out, err := exec.Command(binPath, "version").Output()
	if err != nil {
		t.Fatalf("version command: %v", err)
	}

	output := strings.TrimSpace(string(out))
	if !strings.HasPrefix(output, "semsource v") || !strings.HasSuffix(output, " ("+strings.TrimSpace(string(commit))+")") {
		t.Errorf("version output = %q, want 'semsource v<version> (%s)'", output, strings.TrimSpace(string(commit)))
	}
	t.Logf("version: %s", output)
}

func TestE2E_Validate(t *testing.T) {
	binPath := buildBinary(t)
	workDir := t.TempDir()
	configPath := writeConfig(t, workDir, 0)

	cmd := exec.Command(binPath, "validate", "--config", configPath)
	cmd.Dir = workDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("validate failed: %v\n%s", err, out)
	}
	t.Logf("validate output: %s", strings.TrimSpace(string(out)))
}

// TestE2E_NativeQuickStart: init --quick in a repository without a remote
// writes a configuration that validates, boots and ingests git history.
//
// spec: cli-onboarding / Default init produces sources that actually ingest
func TestE2E_NativeQuickStart(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()

	binPath := buildBinary(t)
	workDir := t.TempDir()
	fixtureDir := writeQuickStartFixture(t, workDir)
	configPath := filepath.Join(fixtureDir, "semsource.json")

	initCmd := exec.Command(binPath, "init", "--quick", "--config", configPath)
	initCmd.Dir = fixtureDir
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("init --quick failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), "Config written") {
		t.Fatalf("init --quick output missing success message:\n%s", out)
	}
	assertQuickStartConfig(t, configPath)

	validateCmd := exec.Command(binPath, "validate", "--config", configPath)
	validateCmd.Dir = fixtureDir
	if out, err := validateCmd.CombinedOutput(); err != nil {
		t.Fatalf("validate failed: %v\n%s", err, out)
	}

	httpPort := freePort(t)
	wsPort := freePort(t)
	runCtx, runCancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer runCancel()

	runCmd := exec.CommandContext(runCtx, binPath, "run",
		"--config", configPath,
		"--log-level", "info",
		"--nats-url", natsURL,
	)
	runCmd.Dir = fixtureDir
	runCmd.Env = append(os.Environ(),
		fmt.Sprintf("SEMSOURCE_HTTP_PORT=%d", httpPort),
		fmt.Sprintf("SEMSOURCE_WS_BIND=127.0.0.1:%d", wsPort),
	)
	stdout, err := runCmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr, err := runCmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	if err := runCmd.Start(); err != nil {
		t.Fatalf("start semsource run: %v", err)
	}

	logPipe(t, "quickstart stdout", stdout)
	logPipe(t, "quickstart stderr", stderr)
	waitDone := make(chan error, 1)
	go func() { waitDone <- runCmd.Wait() }()

	stopRun := func() {
		if runCmd.ProcessState != nil {
			return
		}
		_ = runCmd.Process.Signal(os.Interrupt)
		select {
		case <-waitDone:
		case <-time.After(10 * time.Second):
			runCancel()
			<-waitDone
		}
	}
	defer stopRun()

	manifest := queryManifestHTTP(t, httpPort)
	if manifest.Namespace != "quickstart" {
		t.Fatalf("manifest namespace = %q, want quickstart", manifest.Namespace)
	}
	if len(manifest.Sources) < 3 {
		t.Fatalf("manifest sources count = %d, want at least 3", len(manifest.Sources))
	}
	manifestTypes := map[string]bool{}
	var gitSource manifestSource
	for _, source := range manifest.Sources {
		manifestTypes[source.Type] = true
		if source.Type == "git" {
			gitSource = source
		}
	}
	for _, want := range []string{"ast", "docs", "config", "git"} {
		if !manifestTypes[want] {
			t.Fatalf("manifest missing source type %q: %+v", want, manifest.Sources)
		}
	}
	// The fixture repository has no remote, so init records it by its
	// absolute path (a url names only a remote), which gives the system slug
	// "quickstart" — never one derived from ".".
	gotPath, _ := filepath.EvalSymlinks(gitSource.Path)
	wantPath, _ := filepath.EvalSymlinks(fixtureDir)
	if gitSource.URL != "" || gitSource.Path == "" || gotPath != wantPath {
		t.Fatalf("git source url = %q, path = %q; init must record a repository without a remote by its path %q",
			gitSource.URL, gitSource.Path, fixtureDir)
	}

	status := waitForNonEmptyStatus(t, httpPort, 90*time.Second)
	if status.Namespace != "quickstart" {
		t.Fatalf("status namespace = %q, want quickstart", status.Namespace)
	}
	if status.Phase == "" {
		t.Fatalf("status phase is empty; status=%+v", status)
	}
	if len(status.Sources) == 0 {
		t.Fatalf("status sources are empty; status=%+v", status)
	}
	if status.TotalEntities == 0 {
		t.Fatalf("status total_entities = 0; status=%+v", status)
	}

	// A healthy install must report no loss on the real HTTP surface, and must
	// not be degraded. Deliberately NOT asserted: any arithmetic relating
	// offered to delivered. Status is a sample of a live asynchronous system —
	// publishing continues after a source finishes walking files, so entities
	// legitimately sit between the two figures at any instant. Loss is the
	// signal that matters; the rest are diagnostics.
	for _, src := range status.Sources {
		if src.LostTotal != 0 {
			t.Errorf("source %q: lost_total = %d, want 0 on a clean install",
				src.InstanceName, src.LostTotal)
		}
		if src.SeedLost != 0 {
			t.Errorf("source %q: seed_lost = %d, want 0 on a clean install",
				src.InstanceName, src.SeedLost)
		}
	}
	if status.Phase == "degraded" {
		t.Errorf("phase = degraded on a clean install; per-source figures: %+v", status.Sources)
	}

	// The default install must actually ingest git history: commit entities
	// land (entity_count > 0) with zero errors. Before the fix the git URL
	// "." produced an empty source identity — every commit entity was
	// rejected while the aggregate status looked healthy.
	deadline := time.Now().Add(60 * time.Second)
	for {
		var gitStatus *sourceStatus
		for i := range status.Sources {
			if status.Sources[i].SourceType == "git" {
				gitStatus = &status.Sources[i]
				break
			}
		}
		if gitStatus != nil && gitStatus.EntityCount > 0 && gitStatus.ErrorCount == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("git source never ingested cleanly; status=%+v", status.Sources)
		}
		time.Sleep(2 * time.Second)
		status = waitForNonEmptyStatus(t, httpPort, 30*time.Second)
	}
}

// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: The ingest transport stream refuses rather than evicts
// spec: openspec/specs/semstreams-governance/spec.md#Requirement: Source entities declare indexing intent
func TestE2E_RunStartsAndPublishesEntities(t *testing.T) {
	// Start NATS via Docker.
	natsURL, cleanup := startNATS(t)
	defer cleanup()

	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort := freePort(t)
	configPath := writeConfig(t, workDir, httpPort)

	// Entities are read from ENTITY_STATES after ready, never from the GRAPH
	// transport stream: graph-ingest is GRAPH's only consumer (#160).
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatalf("connect to NATS: %v", err)
	}
	defer nc.Close()

	ctx := context.Background()

	// Start semsource as a subprocess. Generous so a slow CI runner can finish
	// the full seed (a few thousand entities) before the process is killed.
	runCtx, runCancel := context.WithTimeout(ctx, 180*time.Second)
	defer runCancel()

	cmd := exec.CommandContext(runCtx, binPath, "run",
		"--config", configPath,
		"--log-level", "debug",
		"--nats-url", natsURL,
	)
	cmd.Dir = workDir

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start semsource: %v", err)
	}

	// Capture stderr in background.
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			t.Logf("[stderr] %s", scanner.Text())
		}
	}()

	// Collect log lines in a goroutine.
	var logs []logEntry
	logsDone := make(chan struct{})
	go func() {
		defer close(logsDone)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			t.Logf("[stdout] %s", line)
			var entry logEntry
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				continue
			}
			logs = append(logs, entry)
		}
	}()

	// Query the source manifest via HTTP while semsource is still running.
	manifest := queryManifestHTTP(t, httpPort)
	t.Logf("manifest: namespace=%s, sources=%d", manifest.Namespace, len(manifest.Sources))

	// Query ingestion status — should reach "ready" since all sources are no-watch.
	status := waitForReady(t, httpPort, 120*time.Second)
	t.Logf("status: phase=%s, total_entities=%d, sources=%d", status.Phase, status.TotalEntities, len(status.Sources))

	// Read applied entities from the graph while semsource is still running,
	// once every offered entity has been delivered and applied.
	waitForDrained(t, httpPort, nc, 120*time.Second)
	entities := readEntityStates(t, nc)
	t.Logf("read %d entities from ENTITY_STATES", len(entities))

	// Query graph summary — agent bootstrap endpoint.
	summary := querySummaryHTTP(t, httpPort)
	t.Logf("summary: domains=%d, total_entities=%d", len(summary.Domains), summary.TotalEntities)
	for _, d := range summary.Domains {
		t.Logf("  domain %q: %d entities, %d types", d.Domain, d.EntityCount, len(d.Types))
		for _, tc := range d.Types {
			t.Logf("    %s: %d", tc.Type, tc.Count)
		}
	}

	// Stop semsource gracefully.
	cmd.Process.Signal(os.Interrupt)
	cmd.Wait()
	<-logsDone

	// --- Assertions ---

	// 0. Source manifest is correct.
	if manifest.Namespace != "e2etest" {
		t.Errorf("manifest namespace = %q, want %q", manifest.Namespace, "e2etest")
	}
	if len(manifest.Sources) != 3 {
		t.Errorf("manifest sources count = %d, want 3 (ast, docs, config)", len(manifest.Sources))
	}
	manifestTypes := map[string]bool{}
	for _, s := range manifest.Sources {
		manifestTypes[s.Type] = true
	}
	for _, want := range []string{"ast", "docs", "config"} {
		if !manifestTypes[want] {
			t.Errorf("manifest missing source type %q", want)
		}
	}

	// --- Status assertions ---
	if status.Phase != "ready" {
		t.Errorf("status phase = %q, want 'ready'", status.Phase)
	}
	if status.Namespace != "e2etest" {
		t.Errorf("status namespace = %q, want %q", status.Namespace, "e2etest")
	}
	// 3 source components: ast, docs, config → 3 instance-level status entries.
	if len(status.Sources) != 3 {
		t.Errorf("status sources count = %d, want 3", len(status.Sources))
	}
	// Every source must have a non-empty instance_name.
	for _, src := range status.Sources {
		if src.InstanceName == "" {
			t.Errorf("status source %q has empty instance_name", src.SourceType)
		}
		if src.Phase != "watching" && src.Phase != "idle" {
			t.Errorf("status source %q: phase = %q, want 'watching' or 'idle'", src.InstanceName, src.Phase)
		}
	}
	// Total entities should match what we received (approximately — status may lag slightly).
	if status.TotalEntities == 0 {
		t.Error("status total_entities = 0, expected entities to be counted")
	}

	// --- Summary assertions ---
	if summary.Namespace != "e2etest" {
		t.Errorf("summary namespace = %q, want %q", summary.Namespace, "e2etest")
	}
	if summary.Phase != "ready" {
		t.Errorf("summary phase = %q, want 'ready'", summary.Phase)
	}
	if summary.EntityIDFormat == "" {
		t.Error("summary entity_id_format is empty")
	}
	if len(summary.Domains) == 0 {
		t.Error("summary has no domains — type counting not working")
	}
	if summary.TotalEntities == 0 {
		t.Error("summary total_entities = 0")
	}
	// Should have at least golang domain (we're indexing Go code).
	foundGolang := false
	for _, d := range summary.Domains {
		if d.Domain == "golang" {
			foundGolang = true
			if len(d.Types) == 0 {
				t.Error("golang domain has no type breakdown")
			}
		}
	}
	if !foundGolang {
		t.Error("summary missing 'golang' domain")
	}

	// 1. Binary started and produced log output.
	if len(logs) == 0 {
		t.Fatal("no log output from semsource")
	}

	// 2. Startup log message present.
	foundStartup := false
	for _, l := range logs {
		if l.Msg == "semsource starting" {
			foundStartup = true
			break
		}
	}
	if !foundStartup {
		t.Error("missing 'semsource starting' log entry")
		for i, l := range logs {
			if i < 10 {
				t.Logf("  log[%d]: %s", i, l.Msg)
			}
		}
	}

	// 3. Component factories registered.
	foundFactories := false
	for _, l := range logs {
		if l.Msg == "component factories registered" {
			foundFactories = true
			break
		}
	}
	if !foundFactories {
		t.Error("missing 'component factories registered' log entry")
	}

	// 4. Entities were published to NATS.
	if len(entities) == 0 {
		t.Fatal("no entities applied to ENTITY_STATES")
	}

	// 5. All entities use the exact persisted deployment authority.
	platformID := effectivePlatform(t, nc, "e2etest")
	for _, e := range entities {
		parts := strings.Split(e.ID, ".")
		if len(parts) != 6 {
			t.Errorf("entity ID %q has %d parts, want 6", e.ID, len(parts))
			continue
		}
		if parts[0] != "e2etest" {
			t.Errorf("entity ID %q: org = %q, want 'e2etest'", e.ID, parts[0])
		}
		if parts[1] != platformID {
			t.Errorf("entity ID %q: platform = %q, want %q", e.ID, parts[1], platformID)
		}
	}

	// 6. Entities have triples with vocabulary predicates.
	hasTriples := false
	for _, e := range entities {
		if len(e.Triples) > 0 {
			hasTriples = true
			break
		}
	}
	if !hasTriples {
		t.Error("no entities have triples — vocabulary predicates not being emitted")
	}

	// 6b. Every stored entity carries the indexing profile its role calls for.
	assertIndexingProfiles(t, entities)

	// 7. Log some entity details for visibility.
	seen := map[string]bool{}
	for _, e := range entities {
		parts := strings.Split(e.ID, ".")
		if len(parts) >= 5 {
			key := parts[3] + "." + parts[4] // domain.type
			if !seen[key] {
				seen[key] = true
				t.Logf("  entity type: %s (example: %s, triples: %d)", key, e.ID, len(e.Triples))
			}
		}
	}
}

// wantIndexingProfile is the profile each domain.type this suite's sources
// (Go AST, docs, config) emit must carry, written from the governance spec's
// roles rather than from the handlers: human-authored text and code symbols
// are retrievable content; files, packages, folders and config facts are
// structural control. Any other domain.type still needs one valid profile.
var wantIndexingProfile = map[string]string{
	"web.doc":          "content",
	"web.chunk":        "content",
	"golang.function":  "content",
	"golang.method":    "content",
	"golang.struct":    "content",
	"golang.interface": "content",
	"golang.const":     "content",
	"golang.var":       "content",
	"golang.type":      "content",
	"golang.field":     "content",
	"golang.file":      "control",
	"code.folder":      "control",
	"code.repo":        "control",
}

// assertIndexingProfiles checks the profile graph-ingest stored for every
// entity as its entity.indexing.profile triple. The payload type's registered
// floor is control, so a dropped profile would surface only on content
// entities: the test therefore also requires content in both the code and the
// document taxonomies, and control in config.
func assertIndexingProfiles(t *testing.T, entities []entityPayload) {
	t.Helper()
	valid := map[string]bool{"content": true, "control": true, "signal": true, "trace": true}
	seen := map[string]bool{} // "<domain>:<profile>"
	for _, e := range entities {
		parts := strings.Split(e.ID, ".")
		if len(parts) != 6 {
			continue // reported by the ID-shape assertion
		}
		var profiles []string
		for _, tr := range e.Triples {
			if tr.Predicate == "entity.indexing.profile" {
				p, _ := tr.Object.(string)
				profiles = append(profiles, p)
			}
		}
		if len(profiles) != 1 {
			t.Errorf("entity %s has indexing profiles %q, want exactly one", e.ID, profiles)
			continue
		}
		got := profiles[0]
		if !valid[got] {
			t.Errorf("entity %s has indexing profile %q, not a SemEngine profile", e.ID, got)
			continue
		}
		key := parts[3] + "." + parts[4]
		want, ok := wantIndexingProfile[key]
		if parts[3] == "config" {
			want, ok = "control", true
		}
		if ok && got != want {
			t.Errorf("entity %s (%s) has indexing profile %q, want %q", e.ID, key, got, want)
		}
		seen[parts[3]+":"+got] = true
	}
	for _, need := range []string{"golang:content", "golang:control", "code:control", "web:content", "config:control"} {
		if !seen[need] {
			t.Errorf("no stored entity with %s indexing profile; seen %v", need, seen)
		}
	}
}

// writeOSHConfig writes a semsource.json that uses a "repo" meta-source
// pointing at the Open Sensor Hub osh-core repository.
func writeOSHConfig(t *testing.T, dir, workspaceDir string, httpPort int) string {
	t.Helper()
	cfg := map[string]any{
		"namespace":     "oshtest",
		"workspace_dir": workspaceDir,
		"http_port":     httpPort,
		"metrics":       map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{
				"type":     "repo",
				"url":      "https://github.com/opensensorhub/osh-core",
				"language": "java",
				"branch":   "master",
				"watch":    false,
			},
		},
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}

	configPath := filepath.Join(dir, "semsource.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return configPath
}

// parseEntityID splits a 6-part entity ID and returns org, platform, domain, system, entityType, instance.
func parseEntityID(id string) (org, platform, domain, system, entityType, instance string, ok bool) {
	parts := strings.Split(id, ".")
	if len(parts) != 6 {
		return "", "", "", "", "", "", false
	}
	return parts[0], parts[1], parts[3], parts[2], parts[4], parts[5], true
}

// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: The ingest transport stream refuses rather than evicts
func TestE2E_OSH_JavaMavenIngest(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping OSH integration test in short mode")
	}

	// Start NATS via Docker.
	natsURL, cleanup := startNATS(t)
	defer cleanup()

	binPath := buildBinary(t)
	workDir := t.TempDir()
	workspaceDir := t.TempDir()
	httpPort := freePort(t)
	configPath := writeOSHConfig(t, workDir, workspaceDir, httpPort)

	// Entities are read from ENTITY_STATES after ready, never from the GRAPH
	// transport stream: graph-ingest is GRAPH's only consumer (#160).
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatalf("connect to NATS: %v", err)
	}
	defer nc.Close()

	ctx := context.Background()
	// Start semsource — the "repo" meta-source expands into git+ast+docs+config.
	// Clones osh-core (shallow), so give it a generous timeout.
	runCtx, runCancel := context.WithTimeout(ctx, 240*time.Second)
	defer runCancel()

	cmd := exec.CommandContext(runCtx, binPath, "run",
		"--config", configPath,
		"--log-level", "debug",
		"--nats-url", natsURL,
	)
	cmd.Dir = workDir

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start semsource: %v", err)
	}

	// Capture stderr in background.
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			t.Logf("[stderr] %s", scanner.Text())
		}
	}()

	// Collect log lines in a goroutine.
	logsDone := make(chan struct{})
	go func() {
		defer close(logsDone)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			t.Logf("[stdout] %s", scanner.Text())
		}
	}()

	// Query the source manifest via HTTP while semsource is still running.
	// The "repo" meta-source expands to git+ast+docs+config.
	manifest := queryManifestHTTP(t, httpPort)
	t.Logf("OSH manifest: namespace=%s, sources=%d", manifest.Namespace, len(manifest.Sources))

	// Query ingestion status — "repo" expands to 4 instances.
	// Use a generous timeout since git clone + Java parsing can be slow.
	oshStatus := waitForReady(t, httpPort, 120*time.Second)
	t.Logf("OSH status: phase=%s, total_entities=%d, sources=%d",
		oshStatus.Phase, oshStatus.TotalEntities, len(oshStatus.Sources))

	// Read applied entities from the graph, organized by domain, while
	// semsource is still running.
	type domainEntities struct {
		entities []entityPayload
	}
	domains := make(map[string]*domainEntities) // git, config, web, java
	wantDomains := map[string]bool{"git": true, "config": true, "web": true, "java": true}
	waitForDrained(t, httpPort, nc, 120*time.Second)
	allEntities := readEntityStates(t, nc)
	for _, payload := range allEntities {
		_, _, domain, _, _, _, idOK := parseEntityID(payload.ID)
		if !idOK {
			continue
		}
		if domains[domain] == nil {
			domains[domain] = &domainEntities{}
		}
		domains[domain].entities = append(domains[domain].entities, payload)
	}
	t.Logf("read %d entities from ENTITY_STATES", len(allEntities))

	// Stop semsource gracefully.
	cmd.Process.Signal(os.Interrupt)
	cmd.Wait()
	<-logsDone

	// =====================================================================
	// Assertions
	// =====================================================================

	// Source manifest reflects expanded repo sources.
	if manifest.Namespace != "oshtest" {
		t.Errorf("manifest namespace = %q, want %q", manifest.Namespace, "oshtest")
	}
	// "repo" expands to 4 sources: git, ast, docs, config.
	if len(manifest.Sources) != 4 {
		t.Errorf("manifest sources count = %d, want 4 (git+ast+docs+config from repo expansion)", len(manifest.Sources))
		for i, s := range manifest.Sources {
			t.Logf("  manifest source[%d]: type=%s", i, s.Type)
		}
	}
	oshManifestTypes := map[string]bool{}
	for _, s := range manifest.Sources {
		oshManifestTypes[s.Type] = true
	}
	for _, want := range []string{"git", "ast", "docs", "config"} {
		if !oshManifestTypes[want] {
			t.Errorf("OSH manifest missing source type %q", want)
		}
	}

	// --- Status assertions ---
	if oshStatus.Phase != "ready" && oshStatus.Phase != "degraded" {
		t.Errorf("OSH status phase = %q, want 'ready' or 'degraded'", oshStatus.Phase)
	}
	if oshStatus.Namespace != "oshtest" {
		t.Errorf("OSH status namespace = %q, want %q", oshStatus.Namespace, "oshtest")
	}
	// 4 component instances from repo expansion: git, ast, docs, config.
	if len(oshStatus.Sources) < 4 {
		t.Errorf("OSH status sources = %d, want >= 4 (git+ast+docs+config instances)", len(oshStatus.Sources))
	}
	// Every status source must have instance_name and source_type.
	oshStatusTypes := map[string]bool{}
	for _, src := range oshStatus.Sources {
		if src.InstanceName == "" {
			t.Errorf("OSH status source has empty instance_name (type=%s)", src.SourceType)
		}
		oshStatusTypes[src.SourceType] = true
		t.Logf("  status source: instance=%s type=%s phase=%s entities=%d errors=%d",
			src.InstanceName, src.SourceType, src.Phase, src.EntityCount, src.ErrorCount)
	}
	// All 4 source types should appear in status.
	for _, want := range []string{"git", "ast", "docs", "config"} {
		if !oshStatusTypes[want] {
			t.Errorf("OSH status missing source type %q", want)
		}
	}
	if oshStatus.TotalEntities == 0 {
		t.Error("OSH status total_entities = 0")
	}

	if len(allEntities) == 0 {
		t.Fatal("no entities applied to ENTITY_STATES for OSH repo")
	}

	// --- Structural: every entity has canonical identity and persisted authority. ---
	platformID := effectivePlatform(t, nc, "oshtest")
	for _, e := range allEntities {
		org, platform, _, _, _, _, ok := parseEntityID(e.ID)
		if !ok {
			t.Errorf("entity ID %q is not a valid 6-part ID", e.ID)
			continue
		}
		if org != "oshtest" {
			t.Errorf("entity ID %q: org = %q, want 'oshtest'", e.ID, org)
		}
		if platform != platformID {
			t.Errorf("entity ID %q: platform = %q, want %q", e.ID, platform, platformID)
		}
	}

	// --- Domain presence: all 4 domains should have produced entities ---
	for d := range wantDomains {
		de := domains[d]
		if de == nil || len(de.entities) == 0 {
			t.Errorf("domain %q produced 0 entities", d)
		} else {
			t.Logf("domain %q: %d entities", d, len(de.entities))
		}
	}

	// =====================================================================
	// Git assertions — we know exactly what to expect
	// =====================================================================
	if gitDomain := domains["git"]; gitDomain != nil {
		gitSystem := "github-com-opensensorhub-osh-core"

		// Index by entity type.
		gitByType := map[string][]entityPayload{}
		for _, e := range gitDomain.entities {
			_, _, _, _, eType, _, _ := parseEntityID(e.ID)
			gitByType[eType] = append(gitByType[eType], e)
		}

		// Must have commit, author, branch entity types.
		for _, expectedType := range []string{"commit", "author", "branch"} {
			if len(gitByType[expectedType]) == 0 {
				t.Errorf("git: no %q entities", expectedType)
			}
		}

		// Branch entity must be "master" (we cloned branch=master).
		expectedBranchID := "oshtest." + platformID + "." + gitSystem + ".git.branch.master"
		foundBranch := false
		for _, e := range gitByType["branch"] {
			if e.ID == expectedBranchID {
				foundBranch = true
				// Verify branch triples.
				assertTriplePredicate(t, e, "source.git.branch-name", "master")
				break
			}
		}
		if !foundBranch {
			t.Errorf("git: missing expected branch entity %q", expectedBranchID)
			for _, e := range gitByType["branch"] {
				t.Logf("  got branch: %s", e.ID)
			}
		}

		// Commit entity: verify system slug and required predicates.
		for _, e := range gitByType["commit"] {
			_, _, _, sys, _, _, _ := parseEntityID(e.ID)
			if sys != gitSystem {
				t.Errorf("git commit system = %q, want %q", sys, gitSystem)
			}
			// Every commit must have SHA, author, subject predicates.
			assertHasPredicate(t, e, "source.git.commit-sha")
			assertHasPredicate(t, e, "source.git.commit-author")
			assertHasPredicate(t, e, "source.git.commit-subject")
			assertHasPredicate(t, e, "source.git.commit-authored-by")
			break // One commit is enough to validate structure.
		}

		// Author entity: must have name and email predicates.
		for _, e := range gitByType["author"] {
			assertHasPredicate(t, e, "source.git.author-name")
			assertHasPredicate(t, e, "source.git.author-email")
			break
		}
	}

	// =====================================================================
	// Config assertions — Maven pom.xml and/or Gradle build.gradle entities
	// =====================================================================
	if cfgDomain := domains["config"]; cfgDomain != nil {
		cfgByType := map[string][]entityPayload{}
		for _, e := range cfgDomain.entities {
			_, _, _, _, eType, _, _ := parseEntityID(e.ID)
			cfgByType[eType] = append(cfgByType[eType], e)
		}

		// osh-core has pom.xml and build.gradle → should produce "project" entities.
		if len(cfgByType["project"]) == 0 {
			t.Error("config: no 'project' entities")
		} else {
			t.Logf("config: %d project entities, %d dependency entities",
				len(cfgByType["project"]), len(cfgByType["dependency"]))

			// Every project entity must have a file_path predicate.
			for _, proj := range cfgByType["project"] {
				assertHasPredicate(t, proj, "source.config.file-path")
			}

			// At least one project should have an artifact_id predicate
			// (Maven uses project.artifact_id, Gradle uses project.artifact_id).
			foundArtifact := false
			for _, e := range cfgByType["project"] {
				if hasPredicateValue(e, "source.config.project-artifact-id") {
					foundArtifact = true
					break
				}
			}
			if !foundArtifact {
				t.Error("config: no project entity has source.config.project-artifact-id predicate")
			}
		}

		// Should have dependency entities (Maven or Gradle).
		if len(cfgByType["dependency"]) == 0 {
			t.Error("config: no 'dependency' entities")
		} else {
			dep := cfgByType["dependency"][0]
			assertHasPredicate(t, dep, "source.config.dependency-name")
			assertHasPredicate(t, dep, "source.config.dependency-kind")
			// Dependency kind should be "maven" or "gradle".
			kindOK := false
			for _, tr := range dep.Triples {
				if tr.Predicate == "source.config.dependency-kind" {
					if s, ok := tr.Object.(string); ok && (s == "maven" || s == "gradle") {
						kindOK = true
						t.Logf("config: dependency kind=%s (id=%s)", s, dep.ID)
					}
				}
			}
			if !kindOK {
				t.Error("config: dependency entity has no valid kind (expected 'maven' or 'gradle')")
			}
		}
	}

	// =====================================================================
	// Doc assertions — markdown/text files
	// =====================================================================
	//
	// Since doc-passage-chunking a document is TWO entity types under domain=web:
	// a `doc` PARENT (one per file — identity, provenance, DocChunkCount, no body)
	// plus one `chunk` PASSAGE per structural section (its own body handle, a
	// DocChunkIndex, and a link back to the parent). The pre-chunking test asserted
	// every web entity was type `doc` and then demanded file-hash off whichever
	// entity happened to sort first — both wrong now: passages are `chunk`, and a
	// passage carries no file-hash. Validate the real two-type model instead.
	if docDomain := domains["web"]; docDomain != nil {
		if len(docDomain.entities) == 0 {
			t.Error("web: no doc entities")
		} else {
			var parents, passages []entityPayload
			for _, e := range docDomain.entities {
				_, _, domain, _, eType, _, _ := parseEntityID(e.ID)
				if domain != "web" {
					t.Errorf("doc entity domain = %q, want 'web'", domain)
				}
				switch eType {
				case "doc":
					parents = append(parents, e)
				case "chunk":
					passages = append(passages, e)
				default:
					t.Errorf("web entity type = %q, want 'doc' (parent) or 'chunk' (passage)", eType)
				}
			}
			t.Logf("web: %d doc parents, %d chunk passages", len(parents), len(passages))

			// A parent must exist and carry file-level provenance (no body).
			if len(parents) == 0 {
				t.Error("web: no doc PARENT entities (type=doc)")
			} else {
				doc := parents[0]
				assertHasPredicate(t, doc, "source.doc.file-path")
				assertHasPredicate(t, doc, "source.doc.mime-type")
				assertHasPredicate(t, doc, "source.doc.file-hash")
				assertHasPredicate(t, doc, "source.doc.chunk-count")
			}

			// A passage carries its own ordinal and links back to its parent. It
			// is the unit that holds a body, so its absence would mean chunking
			// silently produced parents with nothing readable underneath.
			if len(passages) == 0 {
				t.Error("web: no chunk PASSAGE entities (type=chunk) — parents with no readable body")
			} else {
				p := passages[0]
				assertHasPredicate(t, p, "source.doc.file-path")
				assertHasPredicate(t, p, "source.doc.chunk-index")
				assertHasPredicate(t, p, "code.structure.belongs")
			}
		}
	}

	// =====================================================================
	// Java AST assertions — classes, methods, files from osh-core
	// =====================================================================
	if javaDomain := domains["java"]; javaDomain != nil {
		javaByType := map[string][]entityPayload{}
		for _, e := range javaDomain.entities {
			_, _, _, _, eType, _, _ := parseEntityID(e.ID)
			javaByType[eType] = append(javaByType[eType], e)
		}

		t.Logf("java entity types: files=%d, classes=%d, methods=%d, interfaces=%d, vars=%d",
			len(javaByType["file"]), len(javaByType["class"]),
			len(javaByType["method"]), len(javaByType["interface"]),
			len(javaByType["var"]))

		// osh-core is a Java project — must have file entities.
		if len(javaByType["file"]) == 0 {
			t.Error("java: no 'file' entities")
		}

		// Must have class or interface entities (osh-core has plenty of both).
		classCount := len(javaByType["class"]) + len(javaByType["interface"])
		if classCount == 0 {
			t.Error("java: no class or interface entities — AST parser did not extract types")
		}

		// Verify a Java type entity (class or interface) has expected structure.
		var sampleType entityPayload
		if len(javaByType["class"]) > 0 {
			sampleType = javaByType["class"][0]
		} else if len(javaByType["interface"]) > 0 {
			sampleType = javaByType["interface"][0]
		}
		if sampleType.ID != "" {
			_, _, domain, _, _, _, _ := parseEntityID(sampleType.ID)
			if domain != "java" {
				t.Errorf("java type entity domain = %q, want 'java'", domain)
			}
			if len(sampleType.Triples) == 0 {
				t.Error("java type entity has no triples")
			}
		}
	}

	// --- Summary ---
	typeCounts := map[string]int{}
	for _, e := range allEntities {
		_, _, domain, _, eType, _, ok := parseEntityID(e.ID)
		if ok {
			typeCounts[domain+"."+eType]++
		}
	}
	t.Logf("entity type counts: %v", typeCounts)
}

// hasPredicateValue returns true if the entity has a triple with the given predicate.
func hasPredicateValue(e entityPayload, predicate string) bool {
	for _, tr := range e.Triples {
		if tr.Predicate == predicate {
			return true
		}
	}
	return false
}

// assertHasPredicate fails if the entity has no triple with the given predicate.
func assertHasPredicate(t *testing.T, e entityPayload, predicate string) {
	t.Helper()
	for _, tr := range e.Triples {
		if tr.Predicate == predicate {
			return
		}
	}
	t.Errorf("entity %s: missing predicate %q (has %d triples)", e.ID, predicate, len(e.Triples))
}

// assertTriplePredicate fails if no triple matches predicate+object.
func assertTriplePredicate(t *testing.T, e entityPayload, predicate string, wantObject any) {
	t.Helper()
	for _, tr := range e.Triples {
		if tr.Predicate == predicate {
			// Compare as strings for flexibility (JSON numbers vs strings).
			if fmt.Sprint(tr.Object) == fmt.Sprint(wantObject) {
				return
			}
		}
	}
	t.Errorf("entity %s: no triple with predicate=%q object=%v", e.ID, predicate, wantObject)
}

func TestE2E_RunFailsGracefullyWithoutNATS(t *testing.T) {
	binPath := buildBinary(t)
	workDir := t.TempDir()
	configPath := writeConfig(t, workDir, 0)

	// Point at a port where nothing is listening.
	cmd := exec.Command(binPath, "run",
		"--config", configPath,
		"--nats-url", "nats://127.0.0.1:14222",
	)
	cmd.Dir = workDir

	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit when NATS is unavailable")
	}

	output := string(out)
	if !strings.Contains(output, "NATS") && !strings.Contains(output, "connection") {
		t.Errorf("error output should mention NATS connection failure, got: %s", output)
	}
	t.Logf("graceful failure output: %s", strings.TrimSpace(output))
}

// writeRuntimeAddConfig writes a semsource.json with a single baseline source
// so the source-manifest can reach the "ready" phase at boot. The test then
// persists a second source at runtime via graph.ingest.add for the next boot.
func writeRuntimeAddConfig(t *testing.T, dir, namespace string, httpPort, wsPort int, baselineDocs string) string {
	t.Helper()
	cfg := map[string]any{
		"namespace": namespace,
		"http_port": httpPort,
		"metrics":   map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{"type": "docs", "paths": []string{baselineDocs}, "watch": false},
		},
	}
	if wsPort > 0 {
		cfg["websocket_bind"] = fmt.Sprintf("0.0.0.0:%d", wsPort)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	p := filepath.Join(dir, "semsource.json")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return p
}

// addReplyEnvelope mirrors processor/source-manifest.AddReply for decoding.
// Duplicated here to keep the e2e package free of semsource imports.
type addReplyEnvelope struct {
	DesiredChanged  bool `json:"desired_changed"`
	RuntimeChanged  bool `json:"runtime_changed"`
	RestartRequired bool `json:"restart_required"`
	Components      []struct {
		InstanceName string `json:"instance_name"`
		FactoryName  string `json:"factory_name"`
		SourceType   string `json:"source_type"`
		Created      bool   `json:"created"`
	} `json:"components"`
	StatusSubject string `json:"status_subject"`
	ReadyWhen     string `json:"ready_when"`
	Error         *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// TestE2E_RuntimeSourceAdd proves desired configuration is persisted while the
// admitted runtime remains stable, and each next boot materializes that intent.
func TestE2E_RuntimeSourceAdd(t *testing.T) {
	runRuntimeSourceAddTest(t, "runtimeadd")
}

func runRuntimeSourceAddTest(t *testing.T, namespace string) {
	t.Helper()
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)
	baselineDocs := filepath.Join(workDir, "baseline")
	if err := os.MkdirAll(baselineDocs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baselineDocs, "base.md"), []byte("# Baseline\n\nStable initial source.\n\n"+runtimeContextControl+".\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runtimeDocs := filepath.Join(workDir, "runtime")
	if err := os.MkdirAll(runtimeDocs, 0o755); err != nil {
		t.Fatal(err)
	}
	const answer = "Runtime quasar admission known answer"
	if err := os.WriteFile(filepath.Join(runtimeDocs, "added.md"), []byte("# Runtime quasar\n\n"+answer+".\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := writeRuntimeAddConfig(t, workDir, namespace, httpPort, wsPort, baselineDocs)
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	stop := upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	defer func() { stop() }()
	baseline := waitForReady(t, httpPort, 90*time.Second)
	if baseline.Phase != "ready" || len(baseline.Sources) != 1 {
		t.Fatalf("baseline sources=%+v", baseline.Sources)
	}
	authority := effectivePlatform(t, nc, namespace)
	req, _ := json.Marshal(map[string]any{"source": map[string]any{"type": "docs", "paths": []string{runtimeDocs}, "watch": false}, "provenance": map[string]any{"actor": "e2e-test"}})
	msg, err := nc.Request("graph.ingest.add."+namespace, req, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var reply addReplyEnvelope
	if err := json.Unmarshal(msg.Data, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Error != nil || len(reply.Components) != 1 || !reply.DesiredChanged || reply.RuntimeChanged || !reply.RestartRequired {
		t.Fatalf("add must report desired-only commit: %s", msg.Data)
	}
	added := reply.Components[0].InstanceName
	if got := queryStatusHTTP(t, httpPort); len(got.Sources) != 1 || got.Sources[0].InstanceName != baseline.Sources[0].InstanceName {
		t.Fatalf("add changed admitted runtime: %+v", got)
	}
	if got := queryManifestHTTP(t, httpPort); len(got.Sources) != 1 {
		t.Fatalf("add changed live manifest: %+v", got)
	}
	stop()
	stop = upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	admitted := waitForReady(t, httpPort, 90*time.Second)
	if admitted.Phase != "ready" || len(admitted.Sources) != 2 || !hasSourceInstance(admitted, added) {
		t.Fatalf("next boot did not admit added source: %+v", admitted)
	}
	if effectivePlatform(t, nc, namespace) != authority {
		t.Fatal("application restart changed persisted authority")
	}
	if got := queryManifestHTTP(t, httpPort); len(got.Sources) != 2 {
		t.Fatalf("next boot manifest=%+v", got)
	}
	// This goes through the default NL lens scope, so a source absent from the
	// original JSON must be included from the effective persisted boot snapshot.
	runtimeHandles := waitForRuntimeContext(t, nc, answer, true, nil)
	removeReq, _ := json.Marshal(map[string]string{"instance_name": added})
	removed, err := nc.Request("graph.ingest.remove."+namespace, removeReq, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Removed         bool `json:"removed"`
		DesiredChanged  bool `json:"desired_changed"`
		RuntimeChanged  bool `json:"runtime_changed"`
		RestartRequired bool `json:"restart_required"`
		Error           any  `json:"error"`
	}
	if err := json.Unmarshal(removed.Data, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Error != nil || !receipt.Removed || !receipt.DesiredChanged || receipt.RuntimeChanged || !receipt.RestartRequired {
		t.Fatalf("remove must report desired-only commit: %s", removed.Data)
	}
	if got := queryStatusHTTP(t, httpPort); len(got.Sources) != 2 || !hasSourceInstance(got, added) {
		t.Fatalf("remove changed admitted runtime: %+v", got)
	}
	if got := queryManifestHTTP(t, httpPort); len(got.Sources) != 2 {
		t.Fatalf("remove changed live manifest: %+v", got)
	}
	stop()
	stop = upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	final := waitForReady(t, httpPort, 90*time.Second)
	if final.Phase != "ready" || len(final.Sources) != 1 || hasSourceInstance(final, added) {
		t.Fatalf("next boot retained removed source: %+v", final)
	}
	if got := queryManifestHTTP(t, httpPort); len(got.Sources) != 1 {
		t.Fatalf("removed next boot manifest=%+v", got)
	}
	if effectivePlatform(t, nc, namespace) != authority {
		t.Fatal("removal restart changed authority")
	}
	waitForRuntimeContext(t, nc, answer, false, runtimeHandles)
}

func hasSourceInstance(status statusPayload, instance string) bool {
	for _, source := range status.Sources {
		if source.InstanceName == instance {
			return true
		}
	}
	return false
}

// runtimeContextControl is baseline text the runtime context query also
// matches. waitForRuntimeContext accepts only a reply that carries it, so an
// answer missing from a reply is evidence of scope, not of an index that is not
// serving the baseline yet.
const runtimeContextControl = "Baseline quasar control passage"

// waitForRuntimeContext waits until the default document scope does (want) or
// does not (!want) answer with the runtime passage, and returns the handles of
// the nodes carrying it (want only). The !want check rejects those handles
// even with an empty body.
func waitForRuntimeContext(t *testing.T, nc *nats.Conn, answer string, want bool, runtimeHandles []string) []string {
	t.Helper()
	return pollRuntimeContext(t, func() ([]byte, error) {
		reply, err := nc.Request("docs.v1.context", []byte(`{"query":"quasar","want":["body"]}`), 5*time.Second)
		if err != nil {
			return nil, err
		}
		return reply.Data, nil
	}, answer, want, runtimeHandles, 90*time.Second, 100*time.Millisecond)
}

// runtimeContextReply is the part of a docs.v1.context reply the runtime
// scope check reads, including every field that marks the answer incomplete.
type runtimeContextReply struct {
	ContractVersion string `json:"contract_version"`
	Error           *struct {
		Code string `json:"code"`
	} `json:"error"`
	Nodes []struct {
		Handle     string `json:"handle"`
		Body       string `json:"body"`
		BodyReason string `json:"body_reason"`
	} `json:"nodes"`
	Unhydrated       []json.RawMessage `json:"unhydrated"`
	Deferred         bool              `json:"deferred"`
	Truncated        bool              `json:"truncated"`
	DamagedEntities  int               `json:"damaged_entities"`
	BodiesNotIndexed int               `json:"bodies_not_indexed"`
}

// incomplete reports whether the reply may have left a node out or failed to
// read one: such a reply proves nothing about what is absent.
func (r runtimeContextReply) incomplete() bool {
	if len(r.Unhydrated) > 0 || r.Deferred || r.Truncated || r.DamagedEntities > 0 || r.BodiesNotIndexed > 0 {
		return true
	}
	for _, n := range r.Nodes {
		if n.BodyReason != "" {
			return true
		}
	}
	return false
}

func pollRuntimeContext(t *testing.T, request func() ([]byte, error), answer string, want bool,
	runtimeHandles []string, timeout, interval time.Duration) []string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		data, err := request()
		if err != nil {
			last = err.Error()
		} else {
			last = string(data)
			var r runtimeContextReply
			if json.Unmarshal(data, &r) == nil && r.Error == nil && r.ContractVersion == "2" {
				if handles, ok := decideRuntimeContext(r, answer, want, runtimeHandles); ok {
					return handles
				}
			}
		}
		time.Sleep(interval)
	}
	t.Fatalf("default document scope contains runtime answer=%t (with the baseline control) not achieved: %s", want, last)
	return nil
}

// decideRuntimeContext reports whether one complete-enough reply settles the
// check. want needs the runtime passage and the control, both read; !want
// needs a complete reply with the control and neither the passage nor any
// runtime handle.
func decideRuntimeContext(r runtimeContextReply, answer string, want bool, runtimeHandles []string) ([]string, bool) {
	var found []string
	control, rejected := false, false
	for _, node := range r.Nodes {
		if strings.Contains(node.Body, answer) {
			found = append(found, node.Handle)
		}
		if strings.Contains(node.Body, runtimeContextControl) {
			control = true
		}
		if node.Handle != "" && slices.Contains(runtimeHandles, node.Handle) {
			rejected = true
		}
	}
	if !control {
		return nil, false
	}
	if want {
		// The !want check needs a handle to reject, so want waits for one.
		return found, len(found) > 0 && !slices.Contains(found, "")
	}
	return nil, !r.incomplete() && len(found) == 0 && !rejected
}

// waitForDrained polls until status is past seeding, every source has settled
// every entity it offered (offered = delivered + lost), and graph-ingest's
// GRAPH consumer has nothing pending or unacknowledged. "ready" alone is not
// enough: a source reports it while its publisher is still delivering.
func waitForDrained(t *testing.T, httpPort int, nc *nats.Conn, timeout time.Duration) statusPayload {
	t.Helper()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("create jetstream context: %v", err)
	}
	deadline := time.Now().Add(timeout)
	var last statusPayload
	var lastWhy string
	for time.Now().Before(deadline) {
		last = queryStatusHTTPWithin(t, httpPort, time.Until(deadline))
		lastWhy = drainedWhyNot(js, last)
		if lastWhy == "" {
			return last
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("not drained within %s: %s; status=%+v", timeout, lastWhy, last)
	return last
}

// drainedWhyNot returns why the status and GRAPH consumer are not yet drained,
// or "" when they are.
func drainedWhyNot(js jetstream.JetStream, status statusPayload) string {
	if status.Phase != "ready" && status.Phase != "degraded" {
		return "phase " + status.Phase
	}
	if len(status.Sources) == 0 {
		return "no sources"
	}
	for _, src := range status.Sources {
		if src.OfferedTotal != src.DeliveredTotal+src.LostTotal {
			return fmt.Sprintf("source %s offered=%d delivered=%d lost=%d",
				src.InstanceName, src.OfferedTotal, src.DeliveredTotal, src.LostTotal)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	consumer, err := js.Consumer(ctx, "GRAPH", "graph-ingest-graph-ingest-entity")
	if err != nil {
		return "graph-ingest consumer: " + err.Error()
	}
	info, err := consumer.Info(ctx)
	if err != nil {
		return "graph-ingest consumer info: " + err.Error()
	}
	if info.NumPending != 0 || info.NumAckPending != 0 {
		return fmt.Sprintf("graph-ingest pending=%d ack_pending=%d", info.NumPending, info.NumAckPending)
	}
	return ""
}

// readEntityStates returns every entity graph-ingest has applied to
// ENTITY_STATES. The watch delivers each current value, then a nil marker once
// it is caught up, so the read is a snapshot rather than a timed collection.
func readEntityStates(t *testing.T, nc *nats.Conn) []entityPayload {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("create jetstream context: %v", err)
	}
	kv, err := js.KeyValue(ctx, "ENTITY_STATES")
	if err != nil {
		t.Fatalf("open ENTITY_STATES: %v", err)
	}
	watcher, err := kv.WatchAll(ctx, jetstream.IgnoreDeletes())
	if err != nil {
		t.Fatalf("watch ENTITY_STATES: %v", err)
	}
	defer func() {
		if err := watcher.Stop(); err != nil {
			t.Errorf("stop ENTITY_STATES watch: %v", err)
		}
	}()
	var entities []entityPayload
	for {
		select {
		case entry := <-watcher.Updates():
			if entry == nil {
				return entities
			}
			var e entityPayload
			if err := json.Unmarshal(entry.Value(), &e); err != nil {
				t.Fatalf("decode ENTITY_STATES %s: %v", entry.Key(), err)
			}
			entities = append(entities, e)
		case <-ctx.Done():
			t.Fatalf("ENTITY_STATES watch did not catch up: %v (read %d)", ctx.Err(), len(entities))
		}
	}
}

func effectivePlatform(t *testing.T, nc *nats.Conn, org string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	bucket, err := semconfig.BucketName(org, "semsource")
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.KeyValue(ctx, bucket)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := kv.Get(ctx, "platform_identity")
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Org  string `json:"org"`
		Stem string `json:"stem"`
		ID   string `json:"id"`
	}
	if err := json.Unmarshal(entry.Value(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Org != org || record.Stem != "semsource" || !strings.HasPrefix(record.ID, "semsource-") || len(record.ID) != len("semsource-")+6 {
		t.Fatalf("invalid persisted authority: %s", entry.Value())
	}
	return record.ID
}
