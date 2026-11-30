package testutil

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// OutsideMarker is the text every file outside a SymlinkTree's root carries,
// so a test can prove no entity derives from it.
const OutsideMarker = "OUTSIDE-MARKER"

// SkippedLinksMessage is the summary line a pass writes for a root whose walk
// skipped symbolic links (inroot.Report).
const SkippedLinksMessage = "skipped symbolic links that do not resolve inside the source root"

// SymlinkTree builds a source root holding the regular file regular with
// content, a relative symbolic link named inward that points at it, and a
// relative symbolic link named outward that points at a file outside the
// root holding outside, which must contain OutsideMarker. Names may include
// subdirectories. It also returns via, a symbolic link to the root.
func SymlinkTree(t *testing.T, regular, inward, outward string, content, outside []byte) (root, via string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "root")
	writeFile(t, filepath.Join(root, regular), content)
	outsideFile := filepath.Join(base, "outside", filepath.Base(outward))
	writeFile(t, outsideFile, outside)
	relativeLink(t, filepath.Join(root, regular), filepath.Join(root, inward))
	relativeLink(t, outsideFile, filepath.Join(root, outward))
	via = filepath.Join(base, "via")
	if err := os.Symlink("root", via); err != nil {
		t.Fatal(err)
	}
	return root, via
}

func writeFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func relativeLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Dir(link), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, link); err != nil {
		t.Fatal(err)
	}
}

// LogRecorder is a slog.Handler that keeps every record it is handed.
// Attributes added with Logger.With are not kept.
type LogRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

// NewLogRecorder returns a logger writing to a new recorder.
func NewLogRecorder() (*slog.Logger, *LogRecorder) {
	r := &LogRecorder{}
	return slog.New(r), r
}

// CaptureDefaultLog routes slog.Default to a new recorder until the test
// ends, for code that logs through the default logger. The calling test must
// not be parallel.
func CaptureDefaultLog(t *testing.T) *LogRecorder {
	t.Helper()
	previous := slog.Default()
	logger, r := NewLogRecorder()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(previous) })
	return r
}

// Enabled implements slog.Handler.
func (r *LogRecorder) Enabled(context.Context, slog.Level) bool { return true }

// Handle implements slog.Handler.
func (r *LogRecorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec.Clone())
	return nil
}

// WithAttrs implements slog.Handler.
func (r *LogRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

// WithGroup implements slog.Handler.
func (r *LogRecorder) WithGroup(string) slog.Handler { return r }

// Attrs returns, for each record whose message is msg, its attributes with
// their values as strings.
func (r *LogRecorder) Attrs(msg string) []map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]string
	for _, rec := range r.records {
		if rec.Message != msg {
			continue
		}
		attrs := map[string]string{}
		rec.Attrs(func(a slog.Attr) bool {
			attrs[a.Key] = a.Value.String()
			return true
		})
		out = append(out, attrs)
	}
	return out
}

// OutsideMarkerSHA256 is the SHA-256 of OutsideMarker, written out so a test
// can prove no entity carries the hash of a file holding only the marker.
const OutsideMarkerSHA256 = "3c74ac2fb20eeaae6c117fd32f70c297b1bb27b167eab7d3f9ee5c64528fd0e9"

// AssertNothingFromOutside fails the test when the JSON encoding of v carries
// OutsideMarker, its hash, or the name of the outward link.
func AssertNothingFromOutside(t *testing.T, v any, outward string) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encode entities: %v", err)
	}
	for _, leak := range []string{OutsideMarker, OutsideMarkerSHA256, outward} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("an entity carries %q, which only the file outside the root holds", leak)
		}
	}
}
