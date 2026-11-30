package supersession

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// videoState is a stored video whose latest extraction succeeded and listed
// keyframes, the way graph-ingest stores it.
func videoState(id, path string, keyframes ...string) gtypes.EntityState {
	tr := []message.Triple{
		{Subject: id, Predicate: source.MediaFilePath, Object: path},
		{Subject: id, Predicate: source.MediaKeyframeExtraction, Object: source.KeyframeExtractionOK},
		{Subject: id, Predicate: source.MediaKeyframeCount, Object: float64(len(keyframes))},
	}
	for _, kf := range keyframes {
		tr = append(tr, message.Triple{Subject: id, Predicate: source.MediaKeyframe, Object: kf,
			Datatype: message.EntityReferenceDatatype})
	}
	return gtypes.EntityState{ID: id, Triples: tr}
}

// keyframeState is a stored keyframe of parent, carrying its video's path.
func keyframeState(id, path, parent string) gtypes.EntityState {
	return gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.MediaFilePath, Object: path},
		{Subject: id, Predicate: source.MediaKeyframeOf, Object: parent, Datatype: message.EntityReferenceDatatype},
	}}
}

// applyDecision applies a decision to states and returns every marked ID with
// its reason.
func applyDecision(states map[string]gtypes.EntityState, toMark []message.Triple, toClear []string) map[string]string {
	for _, tr := range toMark {
		s := states[tr.Subject]
		s.Triples = append(s.Triples, tr)
		states[tr.Subject] = s
	}
	for _, id := range toClear {
		s := states[id]
		var kept []message.Triple
		for _, tr := range s.Triples {
			if tr.Predicate != source.EntityLifecycleStale {
				kept = append(kept, tr)
			}
		}
		s.Triples = kept
		states[id] = s
	}
	reasons := map[string]string{}
	for id, s := range states {
		for _, tr := range s.Triples {
			if tr.Predicate == source.EntityLifecycleStale {
				reasons[id] = tr.Object.(string)
			}
		}
	}
	return reasons
}

func statesSlice(states map[string]gtypes.EntityState) []gtypes.EntityState {
	out := make([]gtypes.EntityState, 0, len(states))
	for _, s := range states {
		out = append(out, s)
	}
	return out
}

// A.mp4 drops a keyframe while B.mp4 is deleted, and A's keyframe pass runs
// before B's delete pass. The keyframe reason is evidence about a present
// video's listing, so only A's dropped frame carries it; B and its keyframe,
// whose path is gone, carry the filesystem reason, and B's own delete pass
// keeps it (#517).
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestAKeyframePassGivesADeletedVideoTheFilesystemReason(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.mp4"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	const (
		videoA = "acme.p.clips.media.video.a_2emp4"
		kfA0   = "acme.p.clips.media.keyframe.a_2emp4_230"
		kfA1   = "acme.p.clips.media.keyframe.a_2emp4_231000000"
		videoB = "acme.p.clips.media.video.b_2emp4"
		kfB0   = "acme.p.clips.media.keyframe.b_2emp4_230"
	)
	states := map[string]gtypes.EntityState{
		videoA: videoState(videoA, "a.mp4", kfA0),
		kfA0:   keyframeState(kfA0, "a.mp4", videoA),
		kfA1:   keyframeState(kfA1, "a.mp4", videoA),
		videoB: videoState(videoB, "b.mp4", kfB0),
		kfB0:   keyframeState(kfB0, "b.mp4", videoB),
	}
	stat, err := livenessOracle(graph.LifecycleRunRequest{RootPath: root, Owner: "video-source"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		kfA1:   graph.LifecycleReasonKeyframeRemoved,
		videoB: graph.LifecycleReasonPathMissing,
		kfB0:   graph.LifecycleReasonPathMissing,
	}

	toMark, toClear, _ := decideLifecycleActions(statesSlice(states), graph.LifecycleReasonKeyframeRemoved, stat)
	if got := applyDecision(states, toMark, toClear); !reflect.DeepEqual(got, want) {
		t.Errorf("after A's keyframe pass: stale = %v, want %v", got, want)
	}
	toMark, toClear, _ = decideLifecycleActions(statesSlice(states), graph.LifecycleReasonFileDeleted, stat)
	if got := applyDecision(states, toMark, toClear); !reflect.DeepEqual(got, want) {
		t.Errorf("after B's delete pass: stale = %v, want %v", got, want)
	}
}

// A media path is live only while the media walk would still ingest it: a
// regular file, or a link that resolves to one inside the root, reached
// through real directories. A restart's sweep marks a file replaced by a
// directory, by a link out of the root, or moved behind a linked directory,
// as the walk no longer ingests any of them.
// spec: entity-staleness / Media entities go stale with their file
func TestMediaPresenceFollowsTheMediaWalk(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "photos")
	outside := filepath.Join(base, "outside.png")
	for _, p := range []string{outside, filepath.Join(root, "img", "kept.png"), filepath.Join(root, "real", "e.png")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// a.png is now a directory; b.png links out of the root; c.png links to
	// a file inside it; linked/ is a link to real/, so linked/e.png is no
	// longer walked.
	if err := os.MkdirAll(filepath.Join(root, "img", "a.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(root, "img", "b.png"): outside,
		filepath.Join(root, "img", "c.png"): "kept.png",
		filepath.Join(root, "linked"):       "real",
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}

	states := map[string]gtypes.EntityState{}
	for id, path := range map[string]string{
		"a": "img/a.png", "b": "img/b.png", "c": "img/c.png", "kept": "img/kept.png",
		"linked": "linked/e.png", "real": "real/e.png",
	} {
		states[id] = mediaEntity(id, path, false)
	}
	stat, err := livenessOracle(graph.LifecycleRunRequest{RootPath: root, Owner: "image-source/abc"})
	if err != nil {
		t.Fatal(err)
	}
	toMark, toClear, _ := decideLifecycleActions(statesSlice(states), graph.LifecycleReasonPathMissing, stat)
	want := map[string]string{
		"a":      graph.LifecycleReasonPathMissing,
		"b":      graph.LifecycleReasonPathMissing,
		"linked": graph.LifecycleReasonPathMissing,
	}
	if got := applyDecision(states, toMark, toClear); !reflect.DeepEqual(got, want) {
		t.Errorf("stale = %v, want %v", got, want)
	}
}
