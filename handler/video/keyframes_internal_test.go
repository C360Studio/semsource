package video

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// showinfoLog is ffmpeg 8.1 stderr for an interval extraction of a 5 fps
// clip whose per-slot first frames are at 0.2s, 1.2s and 2.2s.
const showinfoLog = `[Parsed_showinfo_1 @ 0xab8c29980] config in time_base: 1/10240, frame_rate: 5/1
[Parsed_showinfo_1 @ 0xab8c29980] config out time_base: 0/0, frame_rate: 0/0
[Parsed_showinfo_1 @ 0xab8c29980] n:   0 pts:   2048 pts_time:0.2     duration:   2048 duration_time:0.2     fmt:yuv444p cl:left sar:1/1 s:64x48 i:P iskey:1 type:I
[Parsed_showinfo_1 @ 0xab8c29980]   side data - H.26[45] User Data Unregistered SEI message: UUID=dc45e9bd-e6d9-48b7-962c-d820d923eeef
[Parsed_showinfo_1 @ 0xab8c29980] color_range:unknown color_space:unknown color_primaries:unknown color_trc:unknown
[Parsed_showinfo_1 @ 0xab8c29980] n:   1 pts:  12288 pts_time:1.2     duration:   2048 duration_time:0.2     fmt:yuv444p cl:left sar:1/1 s:64x48 i:P iskey:0 type:P
[Parsed_showinfo_1 @ 0xab8c29980] n:   2 pts:  22528 pts_time:2.2     duration:   2048 duration_time:0.2     fmt:yuv444p cl:left sar:1/1 s:64x48 i:P iskey:0 type:P
`

// The canonical time is floor(pts × num × 10⁶ / den) in exact integer
// arithmetic, from the time base the record's filter was configured with.
// spec: entity-identity-safety / Keyframe identity is the frame's source presentation time
func TestParseShowinfoTimesFramesInExactMicroseconds(t *testing.T) {
	for _, tc := range []struct {
		name string
		log  string
		want []frameTime
	}{
		// 2048/10240 s = 0.2 s, 12288/10240 = 1.2 s, 22528/10240 = 2.2 s.
		{"real log", showinfoLog, []frameTime{{200000, true}, {1200000, true}, {2200000, true}}},
		// 1 × 1001 × 10⁶ / 30000 = 33366.6…, floored; -1 × 10⁶ / 3 = -333333.3…, floored.
		{"floor", "[Parsed_showinfo_2 @ 0x1] config in time_base: 1001/30000, frame_rate: 30000/1001\n" +
			"[Parsed_showinfo_2 @ 0x1] n:   0 pts:      1 pts_time:0.0333667\n" +
			"[Parsed_showinfo_2 @ 0x1] config in time_base: 1/3, frame_rate: 3/1\n" +
			"[Parsed_showinfo_2 @ 0x1] n:   0 pts:     -1 pts_time:-0.333333\n",
			[]frameTime{{33366, true}, {-333334, true}}},
		// 2⁶² × 10⁶ overflows int64 before the division; big arithmetic does not.
		{"large pts", "[Parsed_showinfo_1 @ 0x1] config in time_base: 1/1000000000\n" +
			"[Parsed_showinfo_1 @ 0x1] n:   0 pts: 4611686018427387904 pts_time:x\n",
			[]frameTime{{4611686018427387, true}}},
		{"no pts", "[Parsed_showinfo_1 @ 0x1] config in time_base: 1/10240\n" +
			"[Parsed_showinfo_1 @ 0x1] n:   0 pts: NOPTS pts_time:NOPTS\n", []frameTime{{0, false}}},
		{"no time base", "[Parsed_showinfo_1 @ 0x1] n:   0 pts:   2048 pts_time:0.2\n", []frameTime{{0, false}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseShowinfo([]byte(tc.log)); !slices.Equal(got, tc.want) {
				t.Errorf("parseShowinfo = %v, want %v", got, tc.want)
			}
		})
	}
}

func writeJPEG(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 6)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An extraction succeeds only when the files are exactly frame_0001 …
// frame_N, N is the showinfo record count, every frame reads as a JPEG and is
// timed, and no two frames share a time.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestCollectFramesRequiresEveryCondition(t *testing.T) {
	timed := []frameTime{{0, true}, {1000000, true}}
	for _, tc := range []struct {
		name  string
		files []string
		times []frameTime
		read  func(string) ([]byte, error)
		ok    bool
	}{
		{"complete", []string{"frame_0001.jpg", "frame_0002.jpg"}, timed, nil, true},
		{"none selected", nil, nil, nil, true},
		{"a gap", []string{"frame_0001.jpg", "frame_0003.jpg"}, timed, nil, false},
		{"an extra file", []string{"frame_0001.jpg", "frame_0002.jpg", "frame_0003.jpg"}, timed, nil, false},
		{"fewer records than files", []string{"frame_0001.jpg", "frame_0002.jpg"}, timed[:1], nil, false},
		{"an untimed frame", []string{"frame_0001.jpg", "frame_0002.jpg"}, []frameTime{{0, true}, {0, false}}, nil, false},
		{"two frames share a time", []string{"frame_0001.jpg", "frame_0002.jpg"}, []frameTime{{5, true}, {5, true}}, nil, false},
		{"a read fails", []string{"frame_0001.jpg", "frame_0002.jpg"}, timed, func(p string) ([]byte, error) {
			if filepath.Base(p) == "frame_0002.jpg" {
				return nil, errors.New("unreadable")
			}
			return os.ReadFile(p)
		}, false},
		{"a frame is not a JPEG", []string{"frame_0001.jpg", "frame_0002.jpg"}, timed, func(string) ([]byte, error) {
			return []byte("not a jpeg"), nil
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range tc.files {
				writeJPEG(t, filepath.Join(dir, name))
			}
			h := New(WithFrameReader(tc.read))
			frames, err := h.collectFrames(dir, tc.times)
			if (err == nil) != tc.ok {
				t.Fatalf("collectFrames err = %v, want ok=%v", err, tc.ok)
			}
			if !tc.ok {
				if frames != nil {
					t.Errorf("a failed extraction returned %d frames", len(frames))
				}
				return
			}
			if len(frames) != len(tc.times) {
				t.Fatalf("got %d frames, want %d", len(frames), len(tc.times))
			}
			for i, f := range frames {
				if f.TimeMicros != tc.times[i].micros || f.Width != 8 || f.Height != 6 || len(f.Data) == 0 {
					t.Errorf("frame %d = {%d µs, %dx%d, %d bytes}, want {%d µs, 8x6, data}",
						i, f.TimeMicros, f.Width, f.Height, len(f.Data), tc.times[i].micros)
				}
			}
		})
	}
}
