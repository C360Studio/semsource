package testutil

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// MediaTestsEnv selects whether tests that drive real media tools (ffmpeg,
// ffprobe) run:
//
//   - unset: they run when the tools are in PATH and skip otherwise, so a
//     local run uses what the machine has.
//   - "off": they skip even when the tools are in PATH. CI's required jobs
//     set this, so a runner image that ships a tool cannot make a media test
//     part of the Required check (#665).
//   - "required": a missing tool fails the test instead of skipping it. CI's
//     test-media job sets this, so it cannot pass without running them.
const MediaTestsEnv = "SEMSOURCE_MEDIA_TESTS"

// mediaDecision is what a media test does for a MediaTestsEnv value and for
// whether every tool it needs is in PATH.
func mediaDecision(mode string, have bool) (run bool, fatal string) {
	switch mode {
	case "off":
		return false, ""
	case "required":
		if !have {
			return false, MediaTestsEnv + "=required and a media tool is missing from PATH; the test would otherwise not run"
		}
		return true, ""
	case "":
		return have, ""
	default:
		return false, fmt.Sprintf("%s=%q is not a known value; use off, required, or leave it unset", MediaTestsEnv, mode)
	}
}

func haveTools(tools []string) bool {
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			return false
		}
	}
	return true
}

// MediaTools reports whether a test may drive the named real media tools. It
// is for tests that branch or skip themselves; it panics on an unknown
// MediaTestsEnv value and, under "required", on a missing tool, so neither is
// read as "not available".
func MediaTools(tools ...string) bool {
	run, fatal := mediaDecision(os.Getenv(MediaTestsEnv), haveTools(tools))
	if fatal != "" {
		panic(fatal)
	}
	return run
}

// RequireMediaTools skips the test unless it may drive the named real media
// tools, and fails it where MediaTestsEnv says a skip would be wrong.
func RequireMediaTools(t testing.TB, tools ...string) {
	t.Helper()
	run, fatal := mediaDecision(os.Getenv(MediaTestsEnv), haveTools(tools))
	if fatal != "" {
		t.Fatal(fatal)
	}
	if !run {
		t.Skipf("media tools %v not used: missing from PATH or %s=off", tools, MediaTestsEnv)
	}
}
