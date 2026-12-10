package videosource

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
)

// requireFFmpeg skips without ffmpeg, except when SEMSOURCE_REQUIRE_FFMPEG is
// set, as CI's test-media job sets it.
func requireFFmpeg(t *testing.T) {
	t.Helper()
	_, errMpeg := exec.LookPath("ffmpeg")
	_, errProbe := exec.LookPath("ffprobe")
	if errMpeg == nil && errProbe == nil {
		return
	}
	if os.Getenv("SEMSOURCE_REQUIRE_FFMPEG") != "" {
		t.Fatal("SEMSOURCE_REQUIRE_FFMPEG is set and ffmpeg or ffprobe is missing; the keyframe tests would otherwise not run")
	}
	t.Skip("ffmpeg/ffprobe not available in PATH")
}

// clipBytes generates a 5 fps clip of the given length in seconds. At the
// fixture's 1s interval it yields one keyframe per second of length.
func clipBytes(t *testing.T, seconds string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=64x48:r=5:d="+seconds,
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-y", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// video-source triggers the pass for the root when a successful extraction's
// keyframe set differs from the listing the graph holds for that video. The
// seed of a video the graph has never held has nothing to judge, an equal set
// is no change, and a failed extraction lists nothing, so it does not
// trigger. The graph then holds no listing, so the next successful
// extraction triggers even with the set from before the failure.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestVideoSourceTriggersThePassWhenTheKeyframeSetChanges(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	three, two := clipBytes(t, "3"), clipBytes(t, "2")
	want := []graph.LifecycleRunRequest{{
		Org: "acme", Systems: []string{filepath.Base(f.dir)}, RootPath: f.dir,
		Reason: graph.LifecycleReasonKeyframeRemoved, Owner: graph.LifecycleOwner("video-source", f.dir),
	}}
	path := filepath.Join(f.dir, "a.mp4")
	triggered := func(step string) []graph.LifecycleRunRequest {
		t.Helper()
		ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
		defer cancel()
		if err := f.c.workers.Wait(ctx); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		return f.triggers.take()
	}

	f.video = three
	f.writeVideo("a.mp4")
	f.seed()
	if got := triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	for _, step := range []struct {
		name  string
		video []byte
		want  []graph.LifecycleRunRequest
	}{
		{"shorter: a keyframe dropped", two, want},
		{"unchanged set", two, nil},
		{"extraction fails", []byte("not a video"), nil},
		{"the set before the failure", two, want},
		{"longer: a keyframe returns", three, want},
	} {
		f.video = step.video
		f.writeVideo("a.mp4")
		states, err := f.c.handler.IngestEntityStates(f.ctx, f.c.sourceCfg, f.c.authority)
		if err != nil {
			t.Fatal(err)
		}
		f.c.handleChangeEvent(f.ctx, handler.ChangeEvent{Path: path, Operation: handler.OperationModify, EntityStates: states})
		f.settle()
		if got := triggered(step.name); !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: triggered %+v, want %+v", step.name, got, step.want)
		}
	}
}
