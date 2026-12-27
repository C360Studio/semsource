//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/c360studio/semsource/internal/testutil"
)

// gitSource is one git source in a discovery status, found by the end of its
// instance name: "-feature-b", "-main", or the parent clone (neither).
func (s discoveryStatus) gitSource(suffix string) (head string, fetched bool, ok bool) {
	for _, src := range s.Sources {
		name := src.InstanceName
		if !strings.HasPrefix(name, "git-source-") {
			continue
		}
		branch := strings.HasSuffix(name, "-feature-b") || strings.HasSuffix(name, "-main")
		if (suffix == "" && !branch) || (suffix != "" && strings.HasSuffix(name, suffix)) {
			return src.HeadCommit, src.LastFetchAt != nil, true
		}
	}
	return "", false, false
}

// docHash returns the hex SHA-256 the doc handler records for body.
func docHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// Doc systems in this fixture: feature/b's docs are published under the
// "feature-b" system and main's under the repository's URL slug.
const featureDocs, mainDocs = "feature-b", "acme-widgets"

// docCarries reports whether an entity whose system ends in systemSuffix
// records file (by path suffix) with the given content hash.
func docCarries(entities []entityPayload, systemSuffix, file, hash string) bool {
	for _, e := range entities {
		parts := strings.Split(e.ID, ".")
		if len(parts) < 3 || !strings.HasSuffix(parts[2], systemSuffix) {
			continue
		}
		var path, got string
		for _, tr := range e.Triples {
			switch tr.Predicate {
			case "source.doc.file-path":
				path = fmt.Sprint(tr.Object)
			case "source.doc.file-hash":
				got = fmt.Sprint(tr.Object)
			}
		}
		if strings.HasSuffix(path, file) && got == hash {
			return true
		}
	}
	return false
}

// writeCommit commits body to file on branch in the upstream repository and
// returns the commit's SHA, leaving upstream on main.
func writeCommit(t *testing.T, upstream, branch, file, body string) string {
	t.Helper()
	testutil.Git(t, upstream, "checkout", "-q", branch)
	if err := os.WriteFile(filepath.Join(upstream, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, upstream, "add", ".")
	testutil.Git(t, upstream, "commit", "-q", "-m", "update "+file+" on "+branch)
	sha := testutil.Git(t, upstream, "rev-parse", "HEAD")
	testutil.Git(t, upstream, "checkout", "-q", "main")
	return sha
}

// remoteBranchFixture serves acme/widgets with README.md on main and
// FEATURE.md on feature/b, and returns its URL and upstream path.
func remoteBranchFixture(t *testing.T) (string, string) {
	t.Helper()
	served := t.TempDir()
	upstream := filepath.Join(served, "acme", "widgets")
	testutil.InitGitRepo(t, upstream, "main")
	writeCommit(t, upstream, "main", "README.md", "# Widgets\n\nRevision one.\n")
	testutil.Git(t, upstream, "branch", "feature/b")
	writeCommit(t, upstream, "feature/b", "FEATURE.md", "# Feature B\n\nRevision one.\n")
	return testutil.ServeGitRepos(t, served) + "/acme/widgets", upstream // sets GIT_SSL_CAINFO for the binary
}

func writeE2EConfig(t *testing.T, workDir string, cfg map[string]any) string {
	t.Helper()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(workDir, "semsource.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestE2E_RemoteBranchesFollowTheirRemote (#909): a remote source matching
// main and feature/*, both advancing on the remote. After a restart, each
// branch's git source starts from its new remote tip and each branch's doc
// entity carries the new content. While running, each branch's commit reaches
// its own branch's entities; feature/b's git source reports its own fetches,
// main's (on the clone's checkout) reports none while the clone reports its.
// A force-pushed feature/b then stays admitted and is named in the discovery
// error after the next restart.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestE2E_RemoteBranchesFollowTheirRemote(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)
	url, upstream := remoteBranchFixture(t)
	configPath := writeE2EConfig(t, workDir, map[string]any{
		"namespace":     "e2eremotefollow",
		"http_port":     httpPort,
		"workspace_dir": "repos", // relative to workDir
		"metrics":       map[string]any{"port": freePort(t)},
		"sources": []map[string]any{{
			"type": "repo", "url": url, "branches": []string{"main", "feature/*"},
			"branch_poll_interval": "2s", "poll_interval": "1s", "watch": true,
		}},
	})
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	boot := func() func() {
		stop := upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
		upgradeWaitForReady(t, httpPort, 180*time.Second)
		return stop
	}

	// Boot 1 clones; boot 2 admits main and feature/b.
	stop := boot()
	pollDiscovery(t, httpPort, 60*time.Second, "the clone ingested", func(s discoveryStatus) bool { return s.ingested("widgets") })
	stop()
	stop = boot()
	pollDiscovery(t, httpPort, 90*time.Second, "both branches ingested", func(s discoveryStatus) bool {
		return s.ingested("feature-b") && s.ingested("widgets-main")
	})
	stop()

	// Both branches advance while SemSource is down.
	readme2, feature2 := "# Widgets\n\nRevision two.\n", "# Feature B\n\nRevision two.\n"
	mainTip := writeCommit(t, upstream, "main", "README.md", readme2)
	featureTip := writeCommit(t, upstream, "feature/b", "FEATURE.md", feature2)

	stop = boot()
	defer func() { stop() }()
	s := pollDiscovery(t, httpPort, 60*time.Second, "branch sources seeded", func(s discoveryStatus) bool {
		_, _, f := s.gitSource("-feature-b")
		_, _, m := s.gitSource("-main")
		return f && m
	})
	if head, _, _ := s.gitSource("-feature-b"); head != featureTip {
		t.Errorf("feature/b git source at ready built from %s; want the remote tip %s", head, featureTip)
	}
	if head, _, _ := s.gitSource("-main"); head != mainTip {
		t.Errorf("main git source at ready built from %s; want the remote tip %s", head, mainTip)
	}
	waitForDrained(t, httpPort, nc, 120*time.Second)
	entities := readEntityStates(t, nc)
	if !docCarries(entities, featureDocs, "FEATURE.md", docHash(feature2)) {
		t.Error("feature/b's FEATURE.md entity does not carry revision two after the restart")
	}
	if !docCarries(entities, mainDocs, "README.md", docHash(readme2)) {
		t.Error("main's README.md entity does not carry revision two after the restart")
	}

	// Both advance while running: each reaches its own branch's entities.
	readme3, feature3 := "# Widgets\n\nRevision three.\n", "# Feature B\n\nRevision three.\n"
	mainTip = writeCommit(t, upstream, "main", "README.md", readme3)
	featureTip = writeCommit(t, upstream, "feature/b", "FEATURE.md", feature3)
	s = pollDiscovery(t, httpPort, 90*time.Second, "both branch sources at the new tips", func(s discoveryStatus) bool {
		f, _, _ := s.gitSource("-feature-b")
		m, _, _ := s.gitSource("-main")
		return f == featureTip && m == mainTip
	})
	if _, fetched, _ := s.gitSource("-feature-b"); !fetched {
		t.Error("feature/b's git source reports no last_fetch_at; it fetches its own worktree")
	}
	if _, fetched, _ := s.gitSource("-main"); fetched {
		t.Error("main's git source reports last_fetch_at; the clone is its checkout's only writer")
	}
	if _, fetched, ok := s.gitSource(""); !ok || !fetched {
		t.Error("the parent clone's git source reports no last_fetch_at")
	}
	var featureOK, mainOK bool
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline) && !(featureOK && mainOK); time.Sleep(time.Second) {
		entities = readEntityStates(t, nc)
		featureOK = docCarries(entities, featureDocs, "FEATURE.md", docHash(feature3))
		mainOK = docCarries(entities, mainDocs, "README.md", docHash(readme3))
	}
	if !featureOK || !mainOK {
		t.Errorf("revision three reached feature/b=%v main=%v; want both under their own branch", featureOK, mainOK)
	}
	if docCarries(entities, mainDocs, "FEATURE.md", docHash(feature3)) {
		t.Error("feature/b's content was published under main's entities")
	}

	// feature/b is force-pushed to a commit that does not descend from the
	// worktree's: the next boot keeps it admitted and names it.
	stop()
	testutil.Git(t, upstream, "checkout", "-q", "feature/b")
	testutil.Git(t, upstream, "reset", "-q", "--hard", "HEAD~1")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "force-pushed")
	testutil.Git(t, upstream, "checkout", "-q", "main")
	stop = boot()
	s = pollDiscovery(t, httpPort, 60*time.Second, "feature/b named as not refreshed", func(s discoveryStatus) bool {
		if s.Discovery == nil {
			return false
		}
		for _, d := range s.Discovery.Sources {
			if d.Kind == "branch" && strings.Contains(d.Error, "could not be refreshed: feature/b") {
				return true
			}
		}
		return false
	})
	if head, _, ok := s.gitSource("-feature-b"); !ok || head != featureTip {
		t.Errorf("feature/b git source present=%v at %s; want it kept admitted at %s", ok, head, featureTip)
	}
}

// TestE2E_RemoteBranchOwnCloneFollows (#909): a remote source given an
// existing clone as its path, its URL, branches main and feature/*, and a
// separate workspace: main's checkout is the operator's clone, not the
// parent clone's, so main's git source fetches it, and a commit pushed after
// start reaches main's git source with last_fetch_at.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
// spec: typed-source-change-events / A remote git source follows its remote on every poll
func TestE2E_RemoteBranchOwnCloneFollows(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)
	url, upstream := remoteBranchFixture(t)
	own := filepath.Join(t.TempDir(), "widgets")
	testutil.Git(t, filepath.Dir(own), "clone", "-q", url, own)
	configPath := writeE2EConfig(t, workDir, map[string]any{
		"namespace":     "e2eremoteownclone",
		"http_port":     httpPort,
		"workspace_dir": filepath.Join(workDir, "repos"),
		"metrics":       map[string]any{"port": freePort(t)},
		"sources": []map[string]any{{
			"type": "repo", "path": own, "url": url, "branches": []string{"main", "feature/*"},
			"branch_poll_interval": "2s", "poll_interval": "1s", "watch": true,
		}},
	})
	stop := upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	defer stop()
	upgradeWaitForReady(t, httpPort, 180*time.Second)
	pollDiscovery(t, httpPort, 90*time.Second, "main's branch source seeded", func(s discoveryStatus) bool {
		_, _, ok := s.gitSource("-main")
		return ok
	})

	tip := writeCommit(t, upstream, "main", "README.md", "# Widgets\n\nPushed after start.\n")
	s := pollDiscovery(t, httpPort, 60*time.Second, "main's branch source at the pushed commit", func(s discoveryStatus) bool {
		head, _, _ := s.gitSource("-main")
		return head == tip
	})
	if _, fetched, _ := s.gitSource("-main"); !fetched {
		t.Error("main's git source on the operator's clone reports no last_fetch_at")
	}
	if got := testutil.Git(t, own, "rev-parse", "HEAD"); got != tip {
		t.Errorf("operator's clone at %s; want the pushed commit %s", got, tip)
	}
}
