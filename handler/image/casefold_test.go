package image_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	imagehandler "github.com/c360studio/semsource/handler/image"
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

// writeSolidPNG writes a 600x600 PNG of one colour: large enough that the
// handler stores a thumbnail for it.
func writeSolidPNG(t *testing.T, path string, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 600; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	writeBytes(t, path, buf.Bytes())
	return buf.Bytes()
}

// dominant names the strongest channel of the JPEG's centre pixel.
func dominant(t *testing.T, jpg []byte) string {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatalf("decode thumbnail: %v", err)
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

// Two roots whose systems differ only in case, photos and Photos, each hold
// cover.png with different bytes. On a case-folding store each entity's
// original and thumbnail must still read back its own bytes.
//
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestImageBlobsRoundTripThroughACaseFoldingStore(t *testing.T) {
	base := t.TempDir()
	rootLower := filepath.Join(base, "a", "photos")
	rootUpper := filepath.Join(base, "b", "Photos")
	if err := os.MkdirAll(rootLower, 0o755); err != nil {
		t.Fatal(err)
	}
	red := writeSolidPNG(t, filepath.Join(rootLower, "cover.png"), color.RGBA{R: 255, A: 255})
	blue := writeSolidPNG(t, filepath.Join(rootUpper, "cover.png"), color.RGBA{B: 255, A: 255})

	store := foldStore{newMemStore()}
	h := imagehandler.New(imagehandler.WithStore(store))
	cfg := sourceConfig{typ: "image", paths: []string{rootLower, rootUpper}}
	states, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	got := byID(states)

	// EncodeInstance("cover.png") = cover_2epng; the systems keep their case.
	want := map[string]struct {
		original []byte
		colour   string
	}{
		"acme.test-platform.photos.media.image.cover_2epng": {red, "red"},
		"acme.test-platform.Photos.media.image.cover_2epng": {blue, "blue"},
	}
	for id, w := range want {
		s, ok := got[id]
		if !ok {
			t.Fatalf("no entity %s; got %v", id, idsOf(states))
		}
		ref, _ := objectOf(s, source.MediaStorageRef).(string)
		original, err := store.Get(context.Background(), ref)
		if err != nil {
			t.Fatalf("%s: read original %q: %v", id, ref, err)
		}
		if !bytes.Equal(original, w.original) {
			t.Errorf("%s: original at %q reads back the other file's bytes", id, ref)
		}
		thumbRef, _ := objectOf(s, source.MediaThumbnailRef).(string)
		thumb, err := store.Get(context.Background(), thumbRef)
		if err != nil {
			t.Fatalf("%s: read thumbnail %q: %v", id, thumbRef, err)
		}
		if c := dominant(t, thumb); c != w.colour {
			t.Errorf("%s: thumbnail at %q is %s, want %s", id, thumbRef, c, w.colour)
		}
	}
}
