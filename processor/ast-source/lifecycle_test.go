package astsource

import (
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

func TestDeleteTriggersLifecycleRun(t *testing.T) {
	watching := &Component{config: Config{WatchEnabled: true}}
	if !watching.deleteTriggersLifecycleRun() {
		t.Error("a watching component should trigger the lifecycle pass on delete")
	}

	frozen := &Component{config: Config{WatchEnabled: false}}
	if frozen.deleteTriggersLifecycleRun() {
		t.Error("a frozen (watch:false) component must never trigger the lifecycle pass on delete (D5 coherence)")
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: A staleness sweep judges only the entities its own root produced
func TestLifecycleRunRequestFor(t *testing.T) {
	pw := &pathWatcher{
		root:         "/workspace/github-com-acme-repo",
		owner:        "ast-source-repo/0123456789ab",
		scopedSystem: "github-com-acme-repo",
		config:       WatchPathConfig{Org: "acme", Project: "github-com-acme-repo"},
	}

	req := lifecycleRunRequestFor(pw, graph.LifecycleReasonFileDeleted)

	if req.Org != "acme" {
		t.Errorf("Org = %q, want %q", req.Org, "acme")
	}
	if len(req.Systems) != 1 || req.Systems[0] != "github-com-acme-repo" {
		t.Errorf("Systems = %v, want [github-com-acme-repo]", req.Systems)
	}
	if req.RootPath != "/workspace/github-com-acme-repo" {
		t.Errorf("RootPath = %q, want %q", req.RootPath, "/workspace/github-com-acme-repo")
	}
	if req.Reason != graph.LifecycleReasonFileDeleted {
		t.Errorf("Reason = %q, want %q", req.Reason, graph.LifecycleReasonFileDeleted)
	}
	// Only this root's own entities answer to its stat (#286).
	if req.Owner != pw.owner {
		t.Errorf("Owner = %q, want the watch path's owner %q", req.Owner, pw.owner)
	}
}

func TestLifecycleRunRequestFor_SweepReason(t *testing.T) {
	pw := &pathWatcher{root: "/repo", scopedSystem: "sys", config: WatchPathConfig{Org: "acme"}}
	req := lifecycleRunRequestFor(pw, graph.LifecycleReasonPathMissing)
	if req.Reason != graph.LifecycleReasonPathMissing {
		t.Errorf("Reason = %q, want %q", req.Reason, graph.LifecycleReasonPathMissing)
	}
}

// The lifecycle scope must name the system the watch path's entities are
// published under. At the length cap ScopedSystemSlug and the published
// segment differ when the cut lands on a hyphen (#645); this walks the cut
// across every byte of a hyphenated project so that case is reached, with and
// without a version: unversioned, a project over the cap drifts the same way
// (#565). Unversioned, the cut lands on a hyphen at pads 64, 66, ... 72, where
// the 82- to 90-byte project has '-' at byte 72.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: A staleness sweep judges only the entities its own root produced
func TestLifecycleRunRequestForMatchesPublishedSystemAtTheCap(t *testing.T) {
	authority := entityid.Authority{Org: "acme", Platform: "semsource"}
	for _, version := range []string{"v1.2.3", ""} {
		differed := 0
		for pad := 60; pad <= 90; pad++ {
			project := strings.Repeat("a", pad) + "-b-c-d-e-f-g-h-i-j"
			pw := &pathWatcher{
				root:         "/repo",
				scopedSystem: entityid.ScopedSystemSlug(project, version),
				config:       WatchPathConfig{Org: "acme", Project: project, Version: version},
			}
			file := semsourceast.NewCodeEntity(authority, "golang", pw.scopedSystem, semsourceast.TypeFile, "main.go", "main.go")
			published := strings.Split(file.ID, ".")[2]
			if published != pw.scopedSystem {
				differed++
			}

			req := lifecycleRunRequestFor(pw, graph.LifecycleReasonFileDeleted)
			if len(req.Systems) != 1 || req.Systems[0] != published {
				t.Errorf("version %q pad %d: Systems = %v, want the published system [%s]", version, pad, req.Systems, published)
			}
		}
		if differed == 0 {
			t.Fatalf("version %q: no cut landed on a hyphen; the test no longer reaches the #645/#565 case", version)
		}
	}
}
