//go:build integration

package cfgfile_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	cfgfile "github.com/c360studio/semsource/handler/cfgfile"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// ---------------------------------------------------------------------------
// Watch — requires real fsnotify
// ---------------------------------------------------------------------------

func TestConfigHandler_Watch_EmitsOnFileCreate(t *testing.T) {
	dir := t.TempDir()
	h := cfgfile.New(nil)
	cfg := &stubSourceConfig{sourceType: "config", path: dir, watch: true}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ch, err := h.Watch(ctx, cfg)
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	if ch == nil {
		t.Fatal("Watch returned nil channel with watch enabled")
	}

	// Give watcher time to register directory
	time.Sleep(100 * time.Millisecond)

	// Write a go.mod file
	gomod := "module github.com/example/watched\n\ngo 1.21\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("Watch channel closed unexpectedly")
		}
		if ev.Path == "" {
			t.Error("ChangeEvent.Path must not be empty")
		}
		if ev.Operation == "" {
			t.Error("ChangeEvent.Operation must not be empty")
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for watch event")
	}
}

// A Dockerfile has no extension, so the watcher must know it by name: an edit
// carries the new port, and a delete is reported (#466).
//
// spec: runtime-configuration / Component configuration changes explicitly require restart
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestConfigHandler_Watch_DockerfileEditAndDelete(t *testing.T) {
	dir := t.TempDir()
	dockerfile := filepath.Join(dir, "Dockerfile")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(dockerfile, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("FROM alpine:3.20\nEXPOSE 8080\n")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h := cfgfile.New(&cfgfile.Config{Authority: entityid.Authority{Org: "acme", Platform: "test-a1b2c3"}})
	ch, err := h.Watch(ctx, &stubSourceConfig{sourceType: "config", path: dir, watch: true})
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	next := func() handler.ChangeEvent {
		t.Helper()
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("watch channel closed before the Dockerfile event")
			}
			if ev.Path != dockerfile {
				t.Fatalf("event path = %q, want %q", ev.Path, dockerfile)
			}
			return ev
		case <-ctx.Done():
			t.Fatal("no watch event for the Dockerfile")
		}
		return handler.ChangeEvent{}
	}

	write("FROM alpine:3.20\nEXPOSE 9090\n")
	edit := next()
	// The image, then the Dockerfile's manifest entity (#421 D1).
	if edit.Operation == handler.OperationDelete || len(edit.EntityStates) != 2 ||
		!strings.Contains(edit.EntityStates[0].ID, ".config.image.") ||
		!strings.Contains(edit.EntityStates[1].ID, ".config.manifest.") {
		t.Fatalf("edit = %s with %d entity states, want a create or modify with the image and the manifest entity", edit.Operation, len(edit.EntityStates))
	}
	var ports []any
	for _, tr := range edit.EntityStates[0].Triples {
		if tr.Predicate == source.ConfigImagePorts {
			ports = append(ports, tr.Object)
		}
	}
	if got := fmt.Sprint(ports); !strings.Contains(got, "9090") || strings.Contains(got, "8080") {
		t.Errorf("ports after the edit = %s, want 9090 only", got)
	}

	if err := os.Remove(dockerfile); err != nil {
		t.Fatal(err)
	}
	if ev := next(); ev.Operation != handler.OperationDelete {
		t.Errorf("after the delete, operation = %s, want %s", ev.Operation, handler.OperationDelete)
	}
}

func TestConfigHandler_Watch_ChannelClosedOnContextCancel(t *testing.T) {
	dir := t.TempDir()
	h := cfgfile.New(nil)
	cfg := &stubSourceConfig{sourceType: "config", path: dir, watch: true}

	ctx, cancel := context.WithCancel(context.Background())

	ch, err := h.Watch(ctx, cfg)
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	if ch == nil {
		t.Fatal("Watch returned nil channel with watch enabled")
	}

	cancel()

	// Channel should close within a reasonable time
	timeout := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return // channel closed as expected
			}
		case <-timeout:
			t.Fatal("Watch channel not closed after context cancellation")
		}
	}
}

// spec: entity-identity-safety / Config-file entities are keyed by their declaring file
// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
func TestConfigHandler_Watch_MintsTheSeedIDs(t *testing.T) {
	// A watch republish must mint the seed walk's IDs, or one manifest
	// forks into two entities (#348). A relative root is the configured
	// shape in semsource.json.
	const script = "subprojects {\n  dependencies {\n    testImplementation 'junit:junit:4.13'\n"
	for _, tc := range []struct {
		file, before, after string
		added               string // the title of the entity the save adds
	}{
		{"go.mod", "", "module example.com/w\n\ngo 1.23\n\nrequire golang.org/x/text v0.14.0\n", "golang.org/x/text"},
		{"common.gradle", script + "  }\n}\n", script + "    testImplementation 'xmlunit:xmlunit:1.6'\n  }\n}\n", "xmlunit:xmlunit"},
	} {
		t.Run(tc.file, func(t *testing.T) { watchMintsTheSeedIDs(t, tc.file, tc.before, tc.after, tc.added) })
	}
}

// watchMintsTheSeedIDs saves file while it is watched, over before when that
// is not empty, and compares the event's IDs with a fresh seed's.
func watchMintsTheSeedIDs(t *testing.T, file, before, after, added string) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("repo", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join("repo", file)
	if before != "" {
		if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
	}
	authority := testAuthority("acme")
	h := cfgfile.New(&cfgfile.Config{Authority: authority})
	cfg := &stubSourceConfig{sourceType: "config", path: "repo", watch: true}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, cfg)
	if err != nil || ch == nil {
		t.Fatalf("Watch: ch=%v err=%v", ch, err)
	}
	// FSWatcher.Start registers every directory before Watch returns.

	if err := os.WriteFile(path, []byte(after), 0o644); err != nil {
		t.Fatalf("write %s: %v", file, err)
	}

	// An event that caught the file mid-save does not hold the added entity yet.
	var watched []string
	for seen := false; !seen; {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("Watch channel closed")
			}
			for _, s := range ev.EntityStates {
				watched = append(watched, s.ID)
				seen = seen || tripleObject(s, source.DcTitle) == added
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting for a watch event carrying the added entity")
		}
	}

	seeded, err := h.IngestEntityStates(context.Background(), cfg, authority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	want := map[string]bool{}
	for _, s := range seeded {
		want[s.ID] = true
	}
	for _, id := range watched {
		if !want[id] {
			t.Errorf("watch minted %s, which the seed walk does not", id)
		}
	}
}
