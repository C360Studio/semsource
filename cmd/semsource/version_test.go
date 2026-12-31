package main

import (
	"runtime/debug"
	"testing"
)

// spec: compose-deployment / Shipped images are pinned and identifiable
func TestVersionLine(t *testing.T) {
	const sha = "2ad2d687a0fc5dde091d0908f451224e459f7021"
	stamped := func(version, revision string) *debug.BuildInfo {
		info := &debug.BuildInfo{Main: debug.Module{Version: version}}
		if revision != "" {
			info.Settings = []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: revision}}
		}
		return info
	}
	for name, tc := range map[string]struct {
		info *debug.BuildInfo
		want string
	}{
		"tagged checkout": {stamped("v1.0.0-beta.20", sha), "semsource v1.0.0-beta.20 (" + sha + ")"},
		"go install @tag": {stamped("v1.0.0-beta.20", ""), "semsource v1.0.0-beta.20"},
		"no git metadata": {stamped("(devel)", ""), "semsource dev"},
		"empty version":   {stamped("", ""), "semsource dev"},
		"no build info":   {nil, "semsource dev"},
	} {
		if got := versionLine(tc.info); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
