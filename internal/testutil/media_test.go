package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// spec: advertised-surface-coverage / The integration proof chain runs in CI
func TestMediaDecision(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		have      bool
		wantRun   bool
		wantFatal string
	}{
		{mode: "", have: true, wantRun: true},
		{mode: "", have: false, wantRun: false},
		{mode: "off", have: true, wantRun: false},
		{mode: "off", have: false, wantRun: false},
		{mode: "required", have: true, wantRun: true},
		{mode: "required", have: false, wantFatal: "missing from PATH"},
		{mode: "1", have: true, wantFatal: "not a known value"},
	} {
		run, fatal := mediaDecision(tc.mode, tc.have)
		if run != tc.wantRun {
			t.Errorf("mode %q have %v: run = %v, want %v", tc.mode, tc.have, run, tc.wantRun)
		}
		if (tc.wantFatal == "") != (fatal == "") || !strings.Contains(fatal, tc.wantFatal) {
			t.Errorf("mode %q have %v: fatal = %q, want it to contain %q", tc.mode, tc.have, fatal, tc.wantFatal)
		}
	}
}

// A tool that is in PATH is still not used under "off": the required CI jobs
// rely on this when a runner image ships ffmpeg.
//
// spec: advertised-surface-coverage / The integration proof chain runs in CI
func TestMediaToolsOffIgnoresAToolInPath(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "semsource-fake-media-tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	t.Setenv(MediaTestsEnv, "")
	if !MediaTools("semsource-fake-media-tool") {
		t.Fatal("unset: a tool in PATH was not used")
	}
	if MediaTools("semsource-fake-media-tool", "semsource-absent-media-tool") {
		t.Fatal("unset: used although one tool is missing")
	}
	t.Setenv(MediaTestsEnv, "off")
	if MediaTools("semsource-fake-media-tool") {
		t.Fatal("off: a tool in PATH was used")
	}
}
