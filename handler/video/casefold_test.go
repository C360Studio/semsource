package video_test

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	videohandler "github.com/c360studio/semsource/handler/video"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// foldStore is a blob store that folds key case the way a case-insensitive
// filesystem does: keys differing only in case name one blob, and the later
// write wins.
type foldStore struct{ *memStore }

func (s foldStore) Put(ctx context.Context, key string, data []byte) error {
	return s.memStore.Put(ctx, strings.ToLower(key), data)
}

func (s foldStore) Get(ctx context.Context, key string) ([]byte, error) {
	return s.memStore.Get(ctx, strings.ToLower(key))
}

func (s foldStore) List(ctx context.Context, prefix string) ([]string, error) {
	return s.memStore.List(ctx, strings.ToLower(prefix))
}

func (s foldStore) Delete(ctx context.Context, key string) error {
	return s.memStore.Delete(ctx, strings.ToLower(key))
}

// writeColourClip writes a one-second 64x48 clip of one colour.
func writeColourClip(t *testing.T, path, colour string) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c="+colour+":s=64x48:r=5:d=1",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-y", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// dominant names the strongest channel of the JPEG's centre pixel.
func dominant(t *testing.T, jpg []byte) string {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatalf("decode keyframe: %v", err)
	}
	b := img.Bounds()
	r, g, bl, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
	switch {
	case r > g && r > bl:
		return "red"
	case bl > r && bl > g:
		return "blue"
	}
	return "other"
}

// Two roots whose systems differ only in case, clips and Clips, each hold
// v.mp4: one red, one blue. On a case-folding store each video's original and
// each keyframe's frame must still read back its own bytes.
//
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestVideoBlobsRoundTripThroughACaseFoldingStore(t *testing.T) {
	if !ffmpegAvailable() {
		if os.Getenv("SEMSOURCE_REQUIRE_FFMPEG") != "" {
			t.Fatal("SEMSOURCE_REQUIRE_FFMPEG is set and ffmpeg or ffprobe is missing; this test would otherwise not run")
		}
		t.Skip("ffmpeg/ffprobe not available in PATH")
	}
	base := t.TempDir()
	rootLower := filepath.Join(base, "a", "clips")
	rootUpper := filepath.Join(base, "b", "Clips")
	red := writeColourClip(t, filepath.Join(rootLower, "v.mp4"), "red")
	blue := writeColourClip(t, filepath.Join(rootUpper, "v.mp4"), "blue")

	store := foldStore{newMemStore()}
	h := videohandler.New(videohandler.WithStore(store))
	cfg := sourceConfig{typ: "video", paths: []string{rootLower, rootUpper}}
	states, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	got := map[string][]byte{}
	refs := map[string]string{}
	for _, s := range states {
		ref, _ := objectOf(s, source.MediaStorageRef).(string)
		data, err := store.Get(context.Background(), ref)
		if err != nil {
			t.Fatalf("%s: read %q: %v", s.ID, ref, err)
		}
		got[s.ID], refs[s.ID] = data, ref
	}

	// EncodeInstance("v.mp4") = v_2emp4. Interval mode's first slot selects
	// the frame at 0 µs, so each keyframe's raw name is "v.mp4#0" = v_2emp4_230.
	originals := map[string][]byte{
		"acme.test-platform.clips.media.video.v_2emp4": red,
		"acme.test-platform.Clips.media.video.v_2emp4": blue,
	}
	for id, want := range originals {
		if data, ok := got[id]; !ok {
			t.Errorf("no entity %s", id)
		} else if !bytes.Equal(data, want) {
			t.Errorf("%s: original at %q reads back the other file's bytes", id, refs[id])
		}
	}
	frames := map[string]string{
		"acme.test-platform.clips.media.keyframe.v_2emp4_230": "red",
		"acme.test-platform.Clips.media.keyframe.v_2emp4_230": "blue",
	}
	for id, want := range frames {
		if data, ok := got[id]; !ok {
			t.Errorf("no entity %s", id)
		} else if c := dominant(t, data); c != want {
			t.Errorf("%s: frame at %q is %s, want %s", id, refs[id], c, want)
		}
	}
	if len(got) != 4 {
		t.Errorf("got %d entities, want the two videos and their two keyframes", len(got))
	}
}
