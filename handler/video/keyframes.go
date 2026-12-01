package video

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/internal/mediaroots"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// extractedFrame is one keyframe of a successful extraction.
type extractedFrame struct {
	// TimeMicros is the selected source frame's presentation time in whole
	// microseconds: the keyframe's identity (D6).
	TimeMicros int64
	Data       []byte // JPEG image data
	Width      int
	Height     int
}

// frameTime is the time showinfo logged for one selected frame; timed is
// false when it logged no usable pts or time base.
type frameTime struct {
	micros int64
	timed  bool
}

var (
	showinfoConfigIn = regexp.MustCompile(`\[Parsed_showinfo_\d+ @ [^\]]*\] config in time_base: (-?\d+)/(-?\d+)`)
	showinfoFrame    = regexp.MustCompile(`\[Parsed_showinfo_\d+ @ [^\]]*\] n:\s*\d+\s+pts:\s*(\S+)`)
)

// keyframeArgs builds the ffmpeg command line for mode. Every mode reads with
// -copyts and writes with -fps_mode passthrough, so each written frame keeps
// its source pts and no frame is duplicated or dropped; showinfo, the last
// filter, logs that pts and the time base (D6). Interval mode selects the
// first source frame in each new N-second slot rather than using fps, which
// would re-time frames onto its grid.
func keyframeArgs(path, mode, interval string, threshold float64, outPattern string) []string {
	var sel string
	switch mode {
	case "scene":
		sel = fmt.Sprintf("select='gt(scene,%g)'", threshold)
	case "iframes":
		sel = "select='eq(pict_type,I)'"
	default:
		n := intervalSeconds(interval)
		sel = fmt.Sprintf("select='isnan(prev_selected_t)+gte(floor(t/%d),floor(prev_selected_t/%d)+1)'", n, n)
	}
	return []string{
		"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info",
		"-copyts", "-i", path,
		"-vf", sel + ",showinfo",
		"-fps_mode", "passthrough",
		// Full-range pixel format for MJPEG compatibility.
		"-pix_fmt", "yuvj420p", "-q:v", "2",
		outPattern,
	}
}

// extractKeyframes runs ffmpeg on path and returns the selected frames with
// the extraction's outcome: source.KeyframeExtractionOK with every frame,
// KeyframeExtractionSkipped when ffmpeg is not installed, and
// KeyframeExtractionFailed, with no frames, when anything else goes wrong (D5).
func (h *Handler) extractKeyframes(ctx context.Context, path, mode, interval string, threshold float64) ([]extractedFrame, string, error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, source.KeyframeExtractionSkipped, fmt.Errorf("ffmpeg not found in PATH: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "semsource-video-*")
	if err != nil {
		return nil, source.KeyframeExtractionFailed, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg",
		keyframeArgs(path, mode, interval, threshold, filepath.Join(tmpDir, "frame_%04d.jpg"))...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, source.KeyframeExtractionFailed, fmt.Errorf("ffmpeg extract: %w\noutput: %s", err, tail(stderr.Bytes(), 2048))
	}

	frames, err := h.collectFrames(tmpDir, parseShowinfo(stderr.Bytes()))
	if err != nil {
		return nil, source.KeyframeExtractionFailed, err
	}
	return frames, source.KeyframeExtractionOK, nil
}

// parseShowinfo returns the time of each frame record showinfo logged, in
// order. A record takes the time base of the latest "config in" line before
// it, so a filter graph that reconfigures mid-stream times its later frames
// by their own base.
func parseShowinfo(log []byte) []frameTime {
	var (
		times    []frameTime
		num, den *big.Int
	)
	sc := bufio.NewScanner(bytes.NewReader(log))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := showinfoConfigIn.FindStringSubmatch(line); m != nil {
			num, _ = new(big.Int).SetString(m[1], 10)
			den, _ = new(big.Int).SetString(m[2], 10)
			continue
		}
		if m := showinfoFrame.FindStringSubmatch(line); m != nil {
			times = append(times, ptsMicros(m[1], num, den))
		}
	}
	return times
}

// ptsMicros converts pts in time base num/den to floor(pts × num × 10⁶ / den)
// microseconds, exactly. It is untimed for a pts that is not an integer
// (NOPTS), a missing or non-positive time base, or a result beyond int64.
func ptsMicros(pts string, num, den *big.Int) frameTime {
	p, ok := new(big.Int).SetString(pts, 10)
	if !ok || num == nil || den == nil || num.Sign() <= 0 || den.Sign() <= 0 {
		return frameTime{}
	}
	v := new(big.Int).Mul(p, num)
	v.Mul(v, big.NewInt(1_000_000))
	// Div is Euclidean division, which is the floor for a positive divisor.
	v.Div(v, den)
	if !v.IsInt64() {
		return frameTime{}
	}
	return frameTime{micros: v.Int64(), timed: true}
}

// collectFrames pairs showinfo record k with frame_<k+1>.jpg in dir and reads
// each. It fails unless the files are exactly frame_0001 … frame_N, N is the
// record count, every frame reads as a JPEG and is timed, and no two frames
// share a time; a failure returns no frames (D5).
func (h *Handler) collectFrames(dir string, times []frameTime) ([]extractedFrame, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read extracted frames: %w", err)
	}
	if len(entries) != len(times) {
		return nil, fmt.Errorf("ffmpeg wrote %d files for %d showinfo records", len(entries), len(times))
	}
	present := make(map[string]bool, len(entries))
	for _, e := range entries {
		present[e.Name()] = !e.IsDir()
	}
	read := h.readFrame
	if read == nil {
		read = os.ReadFile
	}
	frames := make([]extractedFrame, 0, len(times))
	seen := make(map[int64]bool, len(times))
	for k, ft := range times {
		name := fmt.Sprintf("frame_%04d.jpg", k+1)
		switch {
		case !present[name]:
			return nil, fmt.Errorf("frame %s is missing", name)
		case !ft.timed:
			return nil, fmt.Errorf("frame %s has no presentation time", name)
		case seen[ft.micros]:
			return nil, fmt.Errorf("frame %s shares time %dµs with an earlier frame", name, ft.micros)
		}
		seen[ft.micros] = true
		data, err := read(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read frame %s: %w", name, err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("decode frame %s: %w", name, err)
		}
		frames = append(frames, extractedFrame{TimeMicros: ft.micros, Data: data, Width: cfg.Width, Height: cfg.Height})
	}
	return frames, nil
}

// keyframeEntities extracts the video's keyframes and returns the extraction
// outcome with one RawEntity per keyframe. Every keyframe ID is built before
// any keyframe blob is written, and one that cannot fit fails the whole
// extraction, so a failed extraction publishes no keyframe and writes no blob.
// A keyframe's instance encodes the video's path and its frame time (D3, D6);
// its blob key derives from its full ID, never a frame index.
func (h *Handler) keyframeEntities(ctx context.Context, path, relPath, system, videoInstance string,
	cfg handler.SourceConfig, authority entityid.Authority) (string, []handler.RawEntity) {
	frames, status, err := h.extractKeyframes(ctx, path, keyframeMode(cfg), keyframeInterval(cfg), sceneThreshold(cfg))
	if err != nil {
		h.logger.Warn("video handler: keyframe extraction did not succeed",
			"path", path, "status", status, "error", err)
		return status, nil
	}
	ids, instances := make([]string, len(frames)), make([]string, len(frames))
	for i, f := range frames {
		id, inst, err := mediaroots.ID(authority, system, "keyframe", relPath+"#"+strconv.FormatInt(f.TimeMicros, 10))
		if err != nil {
			h.logger.Warn("video handler: keyframe ID cannot fit; extraction failed",
				"path", path, "time_us", f.TimeMicros, "error", err)
			return source.KeyframeExtractionFailed, nil
		}
		ids[i], instances[i] = id, inst
	}

	entities := make([]handler.RawEntity, 0, len(frames))
	for i, f := range frames {
		props := map[string]any{
			"media_type":  "keyframe",
			"file_path":   relPath,
			"timestamp":   f.TimeMicros,
			"frame_index": i,
			"width":       f.Width,
			"height":      f.Height,
		}
		// Store the keyframe binary when a store is configured. Non-fatal.
		if h.store != nil {
			key := mediaroots.BlobKey("videos", ids[i], "keyframe")
			if err := h.store.Put(ctx, key, f.Data); err != nil {
				h.logger.Warn("video handler: failed to store keyframe",
					"path", path, "time_us", f.TimeMicros, "error", err)
				props[propStoreFault] = true
			} else {
				props["storage_ref"] = key
			}
		}
		entities = append(entities, handler.RawEntity{
			SourceType: handler.SourceTypeVideo,
			Domain:     handler.DomainMedia,
			System:     system,
			EntityType: "keyframe",
			Instance:   instances[i],
			Properties: props,
			Edges: []handler.RawEdge{
				{FromHint: instances[i], ToHint: videoInstance, EdgeType: "keyframe_of", ToType: "video"},
			},
		})
	}
	return source.KeyframeExtractionOK, entities
}

// tail returns at most the last n bytes of b, so a failure log stays bounded.
func tail(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return b[len(b)-n:]
}
