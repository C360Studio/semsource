//go:build integration

package governance

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/types"
	"github.com/nats-io/nats.go/jetstream"

	semsourcegraph "github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/natstest"
	imagesource "github.com/c360studio/semsource/processor/image-source"
	"github.com/c360studio/semsource/processor/supersession"
	videosource "github.com/c360studio/semsource/processor/video-source"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// The video is clips/v.mp4: the system is the root's base name and the
// instance is EncodeInstance("v.mp4") = v_2emp4. A keyframe's raw name is
// "v.mp4#<µs>", so its instance is v_2emp4_23<µs> ('#' is _23).
const (
	lcVideoID    = "acme.test-a1b2c3.clips.media.video.v_2emp4"
	lcKeyframeID = "acme.test-a1b2c3.clips.media.keyframe.v_2emp4_23"
)

var lcPlatform = types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"}

// startStalenessStack starts graph-ingest, graph-index, graph-query and the
// supersession responder over a fresh JetStream server. The graph outlives
// every source a test starts and stops on it.
func startStalenessStack(t *testing.T, ctx context.Context) *natstest.Server {
	t.Helper()
	tc := natstest.New(t,
		natstest.WithJetStream(),
		natstest.WithStreams(natstest.Stream{Name: "GRAPH", Subjects: []string{"graph.ingest.entity"}}),
	)
	if _, err := BootstrapStandalone(nil); err != nil {
		t.Fatalf("BootstrapStandalone() error = %v", err)
	}
	reg := payloadregistry.New()
	if err := semsourcegraph.RegisterPayloads(reg); err != nil {
		t.Fatalf("RegisterPayloads() error = %v", err)
	}
	mr := metric.NewMetricsRegistry()
	ingest := startGraphIngest(t, ctx, tc.Client, reg, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, ingest.Stop) })
	index := startGraphIndex(t, ctx, tc.Client, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, index.Stop) })
	q := startGraphQuery(t, ctx, tc.Client, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, q.Stop) })

	scfg, _ := json.Marshal(map[string]any{"max_entities": 1000})
	sdisc, err := supersession.NewComponent(scfg, component.Dependencies{NATSClient: tc.Client, Platform: lcPlatform})
	if err != nil {
		t.Fatalf("supersession NewComponent: %v", err)
	}
	scomp := sdisc.(*supersession.Component)
	if err := scomp.Start(ctx); err != nil {
		t.Fatalf("supersession Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, scomp.Stop) })
	return tc
}

// startVideoSource starts a watching video-source over root and returns its
// stop function, which a test may call early and Cleanup calls again.
func startVideoSource(t *testing.T, ctx context.Context, tc *natstest.Server, root string, extra map[string]any) func() {
	t.Helper()
	cfg := map[string]any{"paths": []string{root}, "org": "acme", "watch_enabled": true, "instance_name": "video-source-test"}
	for k, v := range extra {
		cfg[k] = v
	}
	raw, _ := json.Marshal(cfg)
	disc, err := videosource.NewComponent(raw, component.Dependencies{NATSClient: tc.Client, Platform: lcPlatform})
	if err != nil {
		t.Fatalf("video-source NewComponent: %v", err)
	}
	comp := disc.(*videosource.Component)
	if err := comp.Start(ctx); err != nil {
		t.Fatalf("video-source Start: %v", err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		if err := stopWithin(10*time.Second, comp.Stop); err != nil {
			t.Errorf("video-source Stop: %v", err)
		}
	}
	t.Cleanup(stop)
	return stop
}

// requireFFmpegBinaries skips without ffmpeg, except when
// SEMSOURCE_REQUIRE_FFMPEG is set, as CI's test-media job sets it.
func requireFFmpegBinaries(t *testing.T) {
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

// writeVideoClip renders a 64x48 clip from an ffmpeg filter graph into a
// scratch file and renames it over path, so the watcher never reads a
// half-written video.
func writeVideoClip(t *testing.T, path string, filter string) {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-filter_complex", filter,
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-y", tmp)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %s: %v\n%s", filter, err, b)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	staged := path + ".part"
	if err := os.WriteFile(staged, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, path); err != nil {
		t.Fatal(err)
	}
}

// graphConsumers pauses and resumes graph-ingest's consumers on the GRAPH
// stream, holding stream writes back from the graph while reads still work.
type graphConsumers struct {
	t      *testing.T
	ctx    context.Context
	stream jetstream.Stream
	names  []string
}

func newGraphConsumers(t *testing.T, ctx context.Context, tc *natstest.Server) *graphConsumers {
	t.Helper()
	js, err := jetstream.New(tc.Client.GetConnection())
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(ctx, "GRAPH")
	if err != nil {
		t.Fatal(err)
	}
	g := &graphConsumers{t: t, ctx: ctx, stream: stream}
	lister := stream.ConsumerNames(ctx)
	for name := range lister.Name() {
		g.names = append(g.names, name)
	}
	if err := lister.Err(); err != nil {
		t.Fatal(err)
	}
	if len(g.names) == 0 {
		t.Fatal("graph-ingest has no consumer on GRAPH")
	}
	return g
}

func (g *graphConsumers) pause() {
	g.t.Helper()
	for _, name := range g.names {
		if _, err := g.stream.PauseConsumer(g.ctx, name, time.Now().Add(time.Hour)); err != nil {
			g.t.Fatalf("pause %s: %v", name, err)
		}
	}
}

func (g *graphConsumers) resume() {
	g.t.Helper()
	for _, name := range g.names {
		if _, err := g.stream.ResumeConsumer(g.ctx, name); err != nil {
			g.t.Fatalf("resume %s: %v", name, err)
		}
	}
}

// waitHeld polls until at least n stream writes wait undelivered behind the
// paused consumers.
func (g *graphConsumers) waitHeld(n uint64, timeout time.Duration) {
	g.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var held uint64
		for _, name := range g.names {
			c, err := g.stream.Consumer(g.ctx, name)
			if err != nil {
				g.t.Fatal(err)
			}
			info, err := c.Info(g.ctx)
			if err != nil {
				g.t.Fatal(err)
			}
			held = max(held, info.NumPending)
		}
		if held >= n {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	g.t.Fatalf("fewer than %d stream writes held after %s", n, timeout)
}

// A two-frame video edited to one frame while graph application is held:
// the keyframe pass must judge the edit's applied revision, so once
// application resumes the dropped frame goes stale with no further edit.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestIntegration_KeyframePassJudgesTheAppliedEdit(t *testing.T) {
	requireFFmpegBinaries(t)
	ctx := context.Background()
	tc := startStalenessStack(t, ctx)
	root := filepath.Join(t.TempDir(), "clips")
	video := filepath.Join(root, "v.mp4")
	// 5 fps for 2s: the first frames of the 1s slots are at 0s and 1s.
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=2")
	startVideoSource(t, ctx, tc, root, map[string]any{"keyframe_interval": "1s"})
	waitTriple(t, ctx, tc.Client, lcVideoID, source.MediaKeyframe, lcKeyframeID+"1000000", 60*time.Second)

	consumers := newGraphConsumers(t, ctx, tc)
	consumers.pause()
	// 1s long: one slot, the frame at 0s.
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=1")
	// The video and its one keyframe are on the stream, not in the graph.
	consumers.waitHeld(2, 30*time.Second)
	consumers.resume()

	// A resumed pull consumer can take a fetch expiry to deliver again.
	waitTriple(t, ctx, tc.Client, lcKeyframeID+"1000000", source.EntityLifecycleStale,
		semsourcegraph.LifecycleReasonKeyframeRemoved, 60*time.Second)
	if e, ok := fetchEntity(ctx, tc.Client, lcKeyframeID+"0"); !ok {
		t.Error("the kept keyframe is gone")
	} else if n := countPredicate(e, source.EntityLifecycleStale); n != 0 {
		t.Errorf("the kept keyframe carries %d stale markers", n)
	}
}

// A video seeded with a scene cut, replaced while semsource is stopped by a
// constant scene that successfully yields no keyframe: the restart's seed
// removes the stored references and the old keyframe goes stale.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestIntegration_RestartAfterAnEmptyExtractionRetiresTheOldKeyframes(t *testing.T) {
	requireFFmpegBinaries(t)
	ctx := context.Background()
	tc := startStalenessStack(t, ctx)
	root := filepath.Join(t.TempDir(), "clips")
	video := filepath.Join(root, "v.mp4")
	scene := map[string]any{"keyframe_mode": "scene"}
	// Red for 6s, then blue: the one scene change is at 6s.
	writeVideoClip(t, video, "color=c=red:s=64x48:r=5:d=6[a];color=c=blue:s=64x48:r=5:d=7[b];[a][b]concat=n=2:v=1")
	stop := startVideoSource(t, ctx, tc, root, scene)
	old := lcKeyframeID + "6000000"
	waitTriple(t, ctx, tc.Client, lcVideoID, source.MediaKeyframe, old, 60*time.Second)
	stop()

	writeVideoClip(t, video, "color=c=red:s=64x48:r=5:d=13")
	startVideoSource(t, ctx, tc, root, scene)

	waitTriple(t, ctx, tc.Client, old, source.EntityLifecycleStale,
		semsourcegraph.LifecycleReasonKeyframeRemoved, 60*time.Second)
	waitPredicateAbsent(t, ctx, tc.Client, lcVideoID, source.MediaKeyframe, 30*time.Second)
}

// One slot, then two, then back to the original one while graph application
// is held: the stored one-slot parent matches the final listing all along,
// so only the final publish's stamp tells the source its write applied. Once
// application resumes, the real pass marks the intermediate keyframe.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestIntegration_OverlappingEditsAreJudgedAgainstTheLastPublish(t *testing.T) {
	requireFFmpegBinaries(t)
	ctx := context.Background()
	tc := startStalenessStack(t, ctx)
	root := filepath.Join(t.TempDir(), "clips")
	video := filepath.Join(root, "v.mp4")
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=1")
	startVideoSource(t, ctx, tc, root, map[string]any{"keyframe_interval": "1s"})
	kept, dropped := lcKeyframeID+"0", lcKeyframeID+"1000000"
	waitTriple(t, ctx, tc.Client, lcVideoID, source.MediaKeyframe, kept, 60*time.Second)

	consumers := newGraphConsumers(t, ctx, tc)
	consumers.pause()
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=2")
	consumers.waitHeld(3, 30*time.Second) // the video and its two keyframes
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=1")
	consumers.waitHeld(5, 30*time.Second) // and the video and its one keyframe again
	consumers.resume()

	waitTriple(t, ctx, tc.Client, dropped, source.EntityLifecycleStale,
		semsourcegraph.LifecycleReasonKeyframeRemoved, 60*time.Second)
	if e, ok := fetchEntity(ctx, tc.Client, kept); !ok {
		t.Error("the kept keyframe is gone")
	} else if n := countPredicate(e, source.EntityLifecycleStale); n != 0 {
		t.Errorf("the kept keyframe carries %d stale markers", n)
	}
}

// A video's first publish, of two slots, is held, and the video is edited to
// one slot while its parent still reads as missing: the second publish takes
// over the first's obligation, so once application resumes the real pass
// marks the dropped keyframe.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestIntegration_AQueuedFirstPublishIsNoCleanBaseline(t *testing.T) {
	requireFFmpegBinaries(t)
	ctx := context.Background()
	tc := startStalenessStack(t, ctx)
	root := filepath.Join(t.TempDir(), "clips")
	video := filepath.Join(root, "v.mp4")
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=2")

	consumers := newGraphConsumers(t, ctx, tc)
	consumers.pause()
	startVideoSource(t, ctx, tc, root, map[string]any{"keyframe_interval": "1s"})
	consumers.waitHeld(3, 60*time.Second) // the video and its two keyframes
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=1")
	consumers.waitHeld(5, 30*time.Second) // and the video and its one keyframe again
	consumers.resume()

	kept, dropped := lcKeyframeID+"0", lcKeyframeID+"1000000"
	waitTriple(t, ctx, tc.Client, dropped, source.EntityLifecycleStale,
		semsourcegraph.LifecycleReasonKeyframeRemoved, 60*time.Second)
	if e, ok := fetchEntity(ctx, tc.Client, kept); !ok {
		t.Error("the kept keyframe is gone")
	} else if n := countPredicate(e, source.EntityLifecycleStale); n != 0 {
		t.Errorf("the kept keyframe carries %d stale markers", n)
	}
}

// A video whose keyframe extraction fails on restart lists no keyframe: the
// seed drops the parent's old source.media.keyframe edges, and since a failed
// extraction is no evidence, every keyframe keeps the marker it had.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestIntegration_RestartAfterAFailedExtractionDropsTheOldEdges(t *testing.T) {
	requireFFmpegBinaries(t)
	ctx := context.Background()
	tc := startStalenessStack(t, ctx)
	root := filepath.Join(t.TempDir(), "clips")
	video := filepath.Join(root, "v.mp4")
	interval := map[string]any{"keyframe_interval": "1s"}
	// 5 fps for 2s: the first frames of the 1s slots are at 0s and 1s.
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=2")
	stop := startVideoSource(t, ctx, tc, root, interval)
	kept, dropped := lcKeyframeID+"0", lcKeyframeID+"1000000"
	waitTriple(t, ctx, tc.Client, lcVideoID, source.MediaKeyframe, dropped, 60*time.Second)
	// A live edit to one slot marks the 1s keyframe, so there is a marker to keep.
	writeVideoClip(t, video, "testsrc=s=64x48:r=5:d=1")
	waitTriple(t, ctx, tc.Client, dropped, source.EntityLifecycleStale,
		semsourcegraph.LifecycleReasonKeyframeRemoved, 60*time.Second)
	stop()

	staged := video + ".part"
	if err := os.WriteFile(staged, []byte("not a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, video); err != nil {
		t.Fatal(err)
	}
	stop = startVideoSource(t, ctx, tc, root, interval)
	waitTriple(t, ctx, tc.Client, lcVideoID, source.MediaKeyframeExtraction, source.KeyframeExtractionFailed, 60*time.Second)
	waitPredicateAbsent(t, ctx, tc.Client, lcVideoID, source.MediaKeyframe, 30*time.Second)
	stop()

	for id, want := range map[string]int{kept: 0, dropped: 1} {
		e, ok := fetchEntity(ctx, tc.Client, id)
		if !ok {
			t.Errorf("keyframe %s is gone", id)
			continue
		}
		if n := countPredicate(e, source.EntityLifecycleStale); n != want {
			t.Errorf("keyframe %s carries %d stale markers after the failed restart, want %d", id, n, want)
		}
	}
}

// countPredicate counts e's triples with predicate.
func countPredicate(e *semgraph.EntityState, predicate string) int {
	n := 0
	for i := range e.Triples {
		if e.Triples[i].Predicate == predicate {
			n++
		}
	}
	return n
}

// An ingested image replaced, while image-source is stopped, by a directory
// of the same name or by a link out of the root is no longer an image the
// source ingests: the restart's sweep marks both.
// spec: entity-staleness / Media entities go stale with their file
func TestIntegration_RestartMarksAnImageReplacedByADirectoryOrAnOutwardLink(t *testing.T) {
	ctx := context.Background()
	tc := startStalenessStack(t, ctx)
	base := t.TempDir()
	root := filepath.Join(base, "photos")
	outside := filepath.Join(base, "outside.png")
	writeManifest(t, outside, "not really a png")
	writeManifest(t, filepath.Join(root, "img", "a.png"), "not really a png")
	writeManifest(t, filepath.Join(root, "img", "b.png"), "not really a png")

	start := func() func() {
		raw, _ := json.Marshal(map[string]any{
			"paths": []string{root}, "org": "acme", "watch_enabled": true, "instance_name": "image-source-test",
		})
		disc, err := imagesource.NewComponent(raw, component.Dependencies{NATSClient: tc.Client, Platform: lcPlatform})
		if err != nil {
			t.Fatalf("image-source NewComponent: %v", err)
		}
		comp := disc.(*imagesource.Component)
		if err := comp.Start(ctx); err != nil {
			t.Fatalf("image-source Start: %v", err)
		}
		stopped := false
		stop := func() {
			if !stopped {
				stopped = true
				if err := stopWithin(10*time.Second, comp.Stop); err != nil {
					t.Errorf("image-source Stop: %v", err)
				}
			}
		}
		t.Cleanup(stop)
		return stop
	}

	// EncodeInstance("img/a.png"): '/' is _2f, '.' is _2e.
	const (
		dirID  = "acme.test-a1b2c3.photos.media.image.img_2fa_2epng"
		linkID = "acme.test-a1b2c3.photos.media.image.img_2fb_2epng"
	)
	stop := start()
	waitTriple(t, ctx, tc.Client, dirID, source.MediaFilePath, "img/a.png", 30*time.Second)
	waitTriple(t, ctx, tc.Client, linkID, source.MediaFilePath, "img/b.png", 30*time.Second)
	stop()

	if err := os.Remove(filepath.Join(root, "img", "a.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "img", "a.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "img", "b.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "img", "b.png")); err != nil {
		t.Fatal(err)
	}
	start()

	for _, id := range []string{dirID, linkID} {
		waitTriple(t, ctx, tc.Client, id, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonPathMissing, 30*time.Second)
	}
}
