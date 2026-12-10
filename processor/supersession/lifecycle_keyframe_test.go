package supersession

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	videohandler "github.com/c360studio/semsource/handler/video"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// These tests drive keyframes end to end: ffmpeg extracts frames from a clip
// the test generates, the video handler builds the entity states, a stand-in
// for the graph keeps them the way graph-ingest does (a republish replaces an
// entity's source facts and keeps its lifecycle marker), and the lifecycle
// pass decides marks and clears over that stored state. Nothing is injected
// between ffmpeg and the pass except, for one failure case, a frame reader
// that cannot read one JPEG.

// The video is clips/v.mp4: the system is the root's base name, and the
// instance is EncodeInstance("v.mp4") = v_2emp4 ('.' is _2e). A keyframe's raw
// name is "v.mp4#<µs>", so its instance is v_2emp4_23<µs> ('#' is _23). A
// blob key is videos/<SHA-256 of the entity ID>/<suffix>; the video's digest
// is `printf %s <kfVideoID> | shasum -a 256`.
const (
	kfVideoID  = "acme.test-platform.clips.media.video.v_2emp4"
	kfVideoKey = "videos/3e9c57dda83e8bd21568b1e683e38ae8c40b106c96c03ffcf3ec6ef68aa0b2f9/original"
	kfIDPrefix = "acme.test-platform.clips.media.keyframe.v_2emp4_23"
)

func kfID(micros string) string { return kfIDPrefix + micros }

func kfKey(micros string) string {
	sum := sha256.Sum256([]byte(kfID(micros)))
	return "videos/" + hex.EncodeToString(sum[:]) + "/keyframe"
}

// requireFFmpeg skips without ffmpeg, except when SEMSOURCE_REQUIRE_FFMPEG is
// set, as CI's test-media job sets it: there a skip would hide the keyframe
// regressions entirely.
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

// Clip recipes, all 64x48. A 5 fps testsrc has a frame every 0.2s.
var (
	// clipSlots3s has frames at 0, 0.2 … 2.8s: the first frame of each
	// one-second slot is at 0s, 1s and 2s.
	clipSlots3s = []string{"-f", "lavfi", "-i", "testsrc=s=64x48:r=5:d=3"}
	// clipSlots2s is the same clip one second shorter: slots at 0s and 1s.
	clipSlots2s = []string{"-f", "lavfi", "-i", "testsrc=s=64x48:r=5:d=2"}
	// clipSlotsShifted drops every frame n%5==0 (0s, 1s, 2s), so the first
	// frame of each slot is at 0.2s, 1.2s and 2.2s: three slots, as before.
	clipSlotsShifted = []string{"-f", "lavfi", "-i", "testsrc=s=64x48:r=5:d=3",
		"-vf", `select='not(eq(mod(n\,5)\,0))'`, "-fps_mode", "vfr"}
)

// clipCut is a 13-second red clip that cuts to blue at cut seconds.
func clipCut(cut, rest string) []string {
	return []string{"-filter_complex", fmt.Sprintf(
		"color=c=red:s=64x48:r=5:d=%s[a];color=c=blue:s=64x48:r=5:d=%s[b];[a][b]concat=n=2:v=1", cut, rest)}
}

func writeClip(t *testing.T, out string, recipe []string) {
	t.Helper()
	args := append([]string{"-v", "error"}, recipe...)
	args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-y", out)
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %v: %v\n%s", recipe, err, b)
	}
}

// memStore is the blob store each ingest writes to.
type memStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (s *memStore) Put(_ context.Context, key string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		s.data = map[string][]byte{}
	}
	s.data[key] = data
	return nil
}

func (s *memStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.data[key]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("not found: %s", key)
}

func (s *memStore) List(_ context.Context, prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k := range s.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

type kfSource struct {
	root, mode, interval string
}

func (s kfSource) GetType() string             { return "video" }
func (s kfSource) GetPath() string             { return s.root }
func (s kfSource) GetPaths() []string          { return nil }
func (s kfSource) GetURL() string              { return "" }
func (s kfSource) GetBranch() string           { return "" }
func (s kfSource) IsWatchEnabled() bool        { return false }
func (s kfSource) GetKeyframeMode() string     { return s.mode }
func (s kfSource) GetKeyframeInterval() string { return s.interval }
func (s kfSource) GetSceneThreshold() float64  { return 0 }

// keyframeGraph ingests one video root and keeps the resulting entity states
// as graph-ingest would.
type keyframeGraph struct {
	t      *testing.T
	cfg    kfSource
	video  string
	states map[string]gtypes.EntityState
}

func newKeyframeGraph(t *testing.T, mode, interval string) *keyframeGraph {
	t.Helper()
	requireFFmpeg(t)
	root := filepath.Join(t.TempDir(), "clips")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return &keyframeGraph{
		t: t, cfg: kfSource{root: root, mode: mode, interval: interval},
		video: filepath.Join(root, "v.mp4"), states: map[string]gtypes.EntityState{},
	}
}

// ingest runs the video handler over the root, checks that the video's
// keyframe references equal the keyframe states it published, stores the
// states, and returns them by ID with the blob keys this ingest wrote.
func (g *keyframeGraph) ingest(opts ...videohandler.Option) (map[string]gtypes.EntityState, []string) {
	g.t.Helper()
	store := &memStore{}
	opts = append([]videohandler.Option{videohandler.WithStore(store),
		videohandler.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))}, opts...)
	h := videohandler.New(opts...)
	states, err := h.IngestEntityStates(context.Background(), g.cfg,
		entityid.Authority{Org: "acme", Platform: "test-platform"})
	if err != nil {
		g.t.Fatalf("IngestEntityStates: %v", err)
	}
	got := map[string]gtypes.EntityState{}
	for _, s := range states {
		got[s.ID] = roundTripState(g.t, s)
	}
	assertReferencesArePublishedKeyframes(g.t, got)
	for id, s := range got {
		if old, ok := g.states[id]; ok {
			for _, tr := range old.Triples {
				if tr.Predicate == source.EntityLifecycleStale {
					s.Triples = append(s.Triples, tr)
				}
			}
		}
		g.states[id] = s
	}
	keys, _ := store.List(context.Background(), "")
	return got, keys
}

// roundTripState is the state as a graph query returns it: through JSON.
func roundTripState(t *testing.T, s *handler.EntityState) gtypes.EntityState {
	t.Helper()
	data, err := json.Marshal(gtypes.EntityState{ID: s.ID, Triples: s.Triples})
	if err != nil {
		t.Fatal(err)
	}
	var out gtypes.EntityState
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// assertReferencesArePublishedKeyframes checks that each video references
// exactly the keyframes published with it.
func assertReferencesArePublishedKeyframes(t *testing.T, states map[string]gtypes.EntityState) {
	t.Helper()
	published := map[string][]string{}
	for id, s := range states {
		if parent := tripleString(s.Triples, source.MediaKeyframeOf); parent != "" {
			published[parent] = append(published[parent], id)
		}
	}
	for id, s := range states {
		if tripleString(s.Triples, source.MediaType) != "video" {
			continue
		}
		refs := objectStrings(s.Triples, source.MediaKeyframe)
		slices.Sort(refs)
		slices.Sort(published[id])
		if !slices.Equal(refs, published[id]) {
			t.Errorf("%s references %v, published keyframes %v", id, refs, published[id])
		}
	}
}

// pass runs the lifecycle decision over every stored state and applies it,
// returning what it marked (ID to reason) and what it cleared.
func (g *keyframeGraph) pass() (map[string]string, []string) {
	g.t.Helper()
	stat, err := livenessOracle(graph.LifecycleRunRequest{RootPath: g.cfg.root, Owner: "video-source"})
	if err != nil {
		g.t.Fatal(err)
	}
	ids := make([]string, 0, len(g.states))
	for id := range g.states {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	entities := make([]gtypes.EntityState, 0, len(ids))
	for _, id := range ids {
		entities = append(entities, g.states[id])
	}
	toMark, toClear, _ := decideLifecycleActions(entities, graph.LifecycleReasonPathMissing, stat)
	marked := map[string]string{}
	for _, tr := range toMark {
		marked[tr.Subject] = tr.Object.(string)
		s := g.states[tr.Subject]
		s.Triples = append(s.Triples, tr)
		g.states[tr.Subject] = s
	}
	for _, id := range toClear {
		s := g.states[id]
		s.Triples = slices.DeleteFunc(s.Triples, func(tr message.Triple) bool {
			return tr.Predicate == source.EntityLifecycleStale
		})
		g.states[id] = s
	}
	slices.Sort(toClear)
	return marked, toClear
}

// stale returns the stored IDs that carry the marker, sorted.
func (g *keyframeGraph) stale() []string {
	var out []string
	for id, s := range g.states {
		if isMarkedStale(s.Triples) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func objectStrings(triples []message.Triple, predicate string) []string {
	var out []string
	for _, tr := range triples {
		if tr.Predicate == predicate {
			v, _ := tr.Object.(string)
			out = append(out, v)
		}
	}
	return out
}

// keyframesOf returns the keyframe IDs of states, sorted.
func keyframesOf(states map[string]gtypes.EntityState) []string {
	var out []string
	for id := range states {
		if strings.Contains(id, ".media.keyframe.") {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// assertKeyframes checks one ingest's keyframes against the expected times:
// their IDs, the video's references, each keyframe's timestamp fact, blob key
// and file path, and the blob keys the ingest wrote.
func assertKeyframes(t *testing.T, states map[string]gtypes.EntityState, keys []string, micros ...string) {
	t.Helper()
	var wantIDs, wantKeys []string
	for _, us := range micros {
		wantIDs = append(wantIDs, kfID(us))
		wantKeys = append(wantKeys, kfKey(us))
	}
	slices.Sort(wantIDs)
	if got := keyframesOf(states); !slices.Equal(got, wantIDs) {
		t.Fatalf("keyframe IDs = %v, want %v", got, wantIDs)
	}
	video := states[kfVideoID]
	if got := tripleString(video.Triples, source.MediaKeyframeExtraction); got != source.KeyframeExtractionOK {
		t.Errorf("video keyframe-extraction = %q, want ok", got)
	}
	refs := objectStrings(video.Triples, source.MediaKeyframe)
	slices.Sort(refs)
	if !slices.Equal(refs, wantIDs) {
		t.Errorf("video references %v, want %v", refs, wantIDs)
	}
	for i, us := range micros {
		kf := states[kfID(us)]
		// The fact comes back through JSON as a float64, which holds these
		// microsecond values exactly.
		if got, ok := tripleInt(kf.Triples, source.MediaTimestamp); !ok || strconv.Itoa(got) != us {
			t.Errorf("%s timestamp = %d (%v), want %s", kf.ID, got, ok, us)
		}
		if got := tripleString(kf.Triples, source.MediaStorageRef); got != wantKeys[i] {
			t.Errorf("%s storage_ref = %q, want %q", kf.ID, got, wantKeys[i])
		}
		if got := tripleString(kf.Triples, source.MediaFilePath); got != "v.mp4" {
			t.Errorf("%s file path = %q, want v.mp4", kf.ID, got)
		}
	}
	want := append([]string{kfVideoKey}, wantKeys...)
	slices.Sort(want)
	if !slices.Equal(keys, want) {
		t.Errorf("blob keys written = %v, want %v", keys, want)
	}
}

func assertPass(t *testing.T, g *keyframeGraph, wantMarked map[string]string, wantCleared []string) {
	t.Helper()
	marked, cleared := g.pass()
	if fmt.Sprint(marked) != fmt.Sprint(wantMarked) {
		t.Errorf("pass marked %v, want %v", marked, wantMarked)
	}
	if !slices.Equal(cleared, wantCleared) {
		t.Errorf("pass cleared %v, want %v", cleared, wantCleared)
	}
}

// Interval mode: the 5 fps clip's first frames per one-second slot move from
// 0s/1s/2s to 0.2s/1.2s/2.2s at an equal count. The new keyframes take their
// source times, exactly, in microseconds, and the old ones go stale.
// spec: entity-identity-safety / Keyframe identity is the frame's source presentation time
func TestIntervalKeyframesThatMoveWithinTheirSlotsAreNewKeyframes(t *testing.T) {
	g := newKeyframeGraph(t, "interval", "1s")
	writeClip(t, g.video, clipSlots3s)
	states, keys := g.ingest()
	assertKeyframes(t, states, keys, "0", "1000000", "2000000")
	assertPass(t, g, map[string]string{}, nil)

	writeClip(t, g.video, clipSlotsShifted)
	states, keys = g.ingest()
	assertKeyframes(t, states, keys, "200000", "1200000", "2200000")
	assertPass(t, g, map[string]string{
		kfID("0"):       graph.LifecycleReasonKeyframeRemoved,
		kfID("1000000"): graph.LifecycleReasonKeyframeRemoved,
		kfID("2000000"): graph.LifecycleReasonKeyframeRemoved,
	}, nil)
}

// Scene mode: a cut that moves, by two seconds or within one second, at the
// same selected-frame count, is a new keyframe with its own blob key, and
// the old one goes stale.
// spec: entity-identity-safety / Keyframe identity is the frame's source presentation time
func TestSceneKeyframeThatMovesIsANewKeyframe(t *testing.T) {
	for _, tc := range []struct {
		name               string
		before, after      []string
		oldMicro, newMicro string
	}{
		{"10s to 12s", clipCut("10", "3"), clipCut("12", "1"), "10000000", "12000000"},
		{"10.2s to 10.6s", clipCut("10.2", "2.8"), clipCut("10.6", "2.4"), "10200000", "10600000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newKeyframeGraph(t, "scene", "")
			writeClip(t, g.video, tc.before)
			states, keys := g.ingest()
			assertKeyframes(t, states, keys, tc.oldMicro)

			writeClip(t, g.video, tc.after)
			states, keys = g.ingest()
			assertKeyframes(t, states, keys, tc.newMicro)
			assertPass(t, g, map[string]string{kfID(tc.oldMicro): graph.LifecycleReasonKeyframeRemoved}, nil)
		})
	}
}

// A shorter video marks the keyframe it no longer yields; when the video
// grows back, that keyframe returns and its mark is cleared.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestShorterVideoMarksItsDroppedKeyframeAndAReturningOneIsCleared(t *testing.T) {
	g := newKeyframeGraph(t, "interval", "1s")
	writeClip(t, g.video, clipSlots3s)
	g.ingest()
	assertPass(t, g, map[string]string{}, nil)

	writeClip(t, g.video, clipSlots2s)
	states, keys := g.ingest()
	assertKeyframes(t, states, keys, "0", "1000000")
	assertPass(t, g, map[string]string{kfID("2000000"): graph.LifecycleReasonKeyframeRemoved}, nil)

	writeClip(t, g.video, clipSlots3s)
	states, keys = g.ingest()
	assertKeyframes(t, states, keys, "0", "1000000", "2000000")
	assertPass(t, g, map[string]string{}, []string{kfID("2000000")})
	if got := g.stale(); len(got) != 0 {
		t.Errorf("stale after the keyframe returned: %v", got)
	}
}

// A failed extraction is no evidence: whether ffmpeg fails, one frame JPEG
// cannot be read, or ffmpeg is not installed, the video records it, publishes
// no keyframe and writes no keyframe blob, and the pass leaves a live keyframe
// live and a marked keyframe marked.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestFailedKeyframeExtractionLeavesKeyframesAsTheyWere(t *testing.T) {
	unreadable := videohandler.WithFrameReader(func(path string) ([]byte, error) {
		if filepath.Base(path) == "frame_0002.jpg" {
			return nil, errors.New("unreadable")
		}
		return os.ReadFile(path)
	})
	for _, tc := range []struct {
		name   string
		status string
		setup  func(t *testing.T, g *keyframeGraph) []videohandler.Option
	}{
		{"ffmpeg fails", source.KeyframeExtractionFailed, func(t *testing.T, g *keyframeGraph) []videohandler.Option {
			// The first 100 bytes of an mp4: ffmpeg finds no moov atom and exits non-zero.
			writeClip(t, g.video, clipSlots3s)
			data, err := os.ReadFile(g.video)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(g.video, data[:100], 0o644); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{"a frame is unreadable", source.KeyframeExtractionFailed, func(t *testing.T, g *keyframeGraph) []videohandler.Option {
			// The full clip again, which would bring the 2s keyframe back.
			writeClip(t, g.video, clipSlots3s)
			return []videohandler.Option{unreadable}
		}},
		{"ffmpeg is not installed", source.KeyframeExtractionSkipped, func(t *testing.T, g *keyframeGraph) []videohandler.Option {
			writeClip(t, g.video, clipSlots3s)
			t.Setenv("PATH", t.TempDir())
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newKeyframeGraph(t, "interval", "1s")
			writeClip(t, g.video, clipSlots3s)
			g.ingest()
			writeClip(t, g.video, clipSlots2s)
			g.ingest()
			assertPass(t, g, map[string]string{kfID("2000000"): graph.LifecycleReasonKeyframeRemoved}, nil)

			states, keys := g.ingest(tc.setup(t, g)...)
			video := states[kfVideoID]
			if got := tripleString(video.Triples, source.MediaKeyframeExtraction); got != tc.status {
				t.Errorf("video keyframe-extraction = %q, want %q", got, tc.status)
			}
			if refs := objectStrings(video.Triples, source.MediaKeyframe); len(refs) != 0 {
				t.Errorf("video references %v after a %s extraction", refs, tc.status)
			}
			if got := keyframesOf(states); len(got) != 0 {
				t.Errorf("published keyframes %v after a %s extraction", got, tc.status)
			}
			if !slices.Equal(keys, []string{kfVideoKey}) {
				t.Errorf("blob keys written = %v, want only the video's", keys)
			}

			assertPass(t, g, map[string]string{}, nil)
			if got, want := g.stale(), []string{kfID("2000000")}; !slices.Equal(got, want) {
				t.Errorf("stale = %v, want %v: live keyframes stay live, the marked one stays marked", got, want)
			}
		})
	}
}

// Keyframes carry their video's file path, so deleting the video marks the
// video and every keyframe, and re-creating it clears them all.
// spec: entity-staleness / Media entities go stale with their file
func TestDeletedVideoTakesItsKeyframesWithIt(t *testing.T) {
	g := newKeyframeGraph(t, "interval", "1s")
	writeClip(t, g.video, clipSlots2s)
	g.ingest()
	assertPass(t, g, map[string]string{}, nil)

	if err := os.Remove(g.video); err != nil {
		t.Fatal(err)
	}
	all := []string{kfID("0"), kfID("1000000"), kfVideoID}
	assertPass(t, g, map[string]string{
		kfID("0"):       graph.LifecycleReasonPathMissing,
		kfID("1000000"): graph.LifecycleReasonPathMissing,
		kfVideoID:       graph.LifecycleReasonPathMissing,
	}, nil)

	writeClip(t, g.video, clipSlots2s)
	g.ingest()
	assertPass(t, g, map[string]string{}, all)
}
