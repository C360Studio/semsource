package astsource

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// recordingClient captures every message the publisher delivers.
type recordingClient struct {
	mu   sync.Mutex
	msgs [][]byte
	// gate, when set, holds every publish until it is closed; entered is
	// closed when the first held publish arrives.
	gate, entered chan struct{}
}

func (r *recordingClient) PublishToStream(ctx context.Context, _ string, data []byte) error {
	r.mu.Lock()
	gate, entered := r.gate, r.entered
	r.entered = nil
	r.mu.Unlock()
	if gate != nil {
		if entered != nil {
			close(entered)
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, append([]byte(nil), data...))
	return nil
}

func (r *recordingClient) PublishToStreamWithMsgID(ctx context.Context, subject string, data []byte, _ string) error {
	return r.PublishToStream(ctx, subject, data)
}

func (r *recordingClient) containing(needle string) [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out [][]byte
	for _, m := range r.msgs {
		if bytes.Contains(m, []byte(needle)) {
			out = append(out, m)
		}
	}
	return out
}

// TestPublishParseResult_DuplicateIDPublishesFirstDeclarationOnce pins the
// runtime half of the #329 guard: two declarations under one ID must reach
// graph-ingest as ONE entity carrying the FIRST declaration's body, never two
// writes it would merge into a hybrid, and never a body picked by whichever
// offload goroutine finished last.
// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: One entity ID per declaration within a parse pass
func TestPublishParseResult_DuplicateIDPublishesFirstDeclarationOnce(t *testing.T) {
	root := t.TempDir()
	src := "describe(() => {\n  const fetcher = () => 1;\n});\ndescribe(() => {\n  const fetcher = () => 22222;\n});\n"
	if err := os.WriteFile(filepath.Join(root, "a.test.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	const dupID = "o.p.s.typescript.function.a-test-ts-fetcher"
	result := &semsourceast.ParseResult{
		Path: "a.test.ts",
		Entities: []*semsourceast.CodeEntity{
			{ID: dupID, Name: "fetcher", Type: semsourceast.TypeFunction, StartLine: 2, EndLine: 2},
			{ID: dupID, Name: "fetcher", Type: semsourceast.TypeFunction, StartLine: 5, EndLine: 5},
		},
	}

	client := &recordingClient{}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	pub, err := entitypub.New(client, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pub.Start(ctx)
	defer func() { _ = pub.Stop(context.Background()) }()

	c := &Component{
		logger:    logger,
		bodyStore: newFakeStore(),
		publisher: pub,
		distinct:  entitypub.NewDistinctTracker(),
	}
	pw := &pathWatcher{root: root, owner: "ast-source"}

	if _, _, err := c.publishParseResult(ctx, result, pw, false); err != nil {
		t.Fatalf("publishParseResult: %v", err)
	}
	if err := pub.WaitSettled(ctx); err != nil {
		t.Fatalf("publisher did not settle: %v", err)
	}

	got := client.containing(dupID)
	if len(got) != 1 {
		t.Fatalf("published %d messages for %s, want exactly 1", len(got), dupID)
	}
	firstKey := bodyKeyPrefix + hashBody("  const fetcher = () => 1;")
	secondKey := bodyKeyPrefix + hashBody("  const fetcher = () => 22222;")
	if !bytes.Contains(got[0], []byte(firstKey)) {
		t.Errorf("published entity does not carry the first declaration's body key %s", firstKey)
	}
	if bytes.Contains(got[0], []byte(secondKey)) {
		t.Errorf("published entity carries the dropped declaration's body key %s", secondKey)
	}
	if n := c.idCollisions.Load(); n != 1 {
		t.Errorf("id_collisions = %d, want 1", n)
	}
	if r := c.buildStatusReport("watching"); r.IDCollisions != 1 {
		t.Errorf("status report id_collisions = %d, want 1", r.IDCollisions)
	}
	if n := bytes.Count(logs.Bytes(), []byte("share an entity ID")); n != 1 {
		t.Errorf("collision warnings = %d, want 1 aggregated warning", n)
	}
	if !bytes.Contains(logs.Bytes(), []byte("path=a.test.ts")) {
		t.Errorf("collision warning does not name the file: %s", logs.String())
	}
}

// TestDropDuplicateIDs_FoldedFileDropsTheWholeResult covers a file entity that
// collides across results: keeping the later file's symbols would make them,
// and its folder, point at the other file's entity.
// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: One entity ID per declaration within a parse pass
func TestDropDuplicateIDs_FoldedFileDropsTheWholeResult(t *testing.T) {
	firstFile := &semsourceast.CodeEntity{ID: "x.file.a-b-ts"}
	secondFile := &semsourceast.CodeEntity{ID: "x.file.a-b-ts"}
	first := &semsourceast.ParseResult{Path: "a/b.ts", FileEntity: firstFile,
		Entities: []*semsourceast.CodeEntity{firstFile, {ID: "x.a-b-ts-foo"}}}
	second := &semsourceast.ParseResult{Path: "a-b.ts", FileEntity: secondFile,
		Entities: []*semsourceast.CodeEntity{secondFile, {ID: "x.a-b-ts-baz"}}}
	c := &Component{logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}

	c.dropDuplicateIDs([]*semsourceast.ParseResult{first, second}, nil)

	if len(first.Entities) != 2 || first.FileEntity != firstFile {
		t.Errorf("first result changed: %+v", first)
	}
	if second.FileEntity != nil || len(second.Entities) != 0 {
		t.Errorf("second result kept entities under a folded file ID: file=%v entities=%+v", second.FileEntity, second.Entities)
	}
	if n := c.idCollisions.Load(); n != 2 {
		t.Errorf("id_collisions = %d, want 2 (file and symbol)", n)
	}
}

// TestDropDuplicateIDs_AcrossResultsKeepsFirstInWalkOrder covers the initial
// index's cross-file pass: path sanitizing can fold two files onto one ID
// segment, and the later file in walk order loses only the colliding entity.
// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: One entity ID per declaration within a parse pass
func TestDropDuplicateIDs_AcrossResultsKeepsFirstInWalkOrder(t *testing.T) {
	first := &semsourceast.ParseResult{Path: "a/b.ts", Entities: []*semsourceast.CodeEntity{
		{ID: "x.a-b-ts-foo"}, {ID: "x.a-b-ts-bar"},
	}}
	second := &semsourceast.ParseResult{Path: "a-b.ts", Entities: []*semsourceast.CodeEntity{
		{ID: "x.a-b-ts-foo"}, {ID: "x.a-b-ts-baz"},
	}}
	c := &Component{logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}

	c.dropDuplicateIDs([]*semsourceast.ParseResult{first, second}, nil)

	if len(first.Entities) != 2 {
		t.Errorf("first result lost entities: %d left, want 2", len(first.Entities))
	}
	if len(second.Entities) != 1 || second.Entities[0].ID != "x.a-b-ts-baz" {
		t.Errorf("second result = %+v, want only x.a-b-ts-baz", second.Entities)
	}
	if n := c.idCollisions.Load(); n != 1 {
		t.Errorf("id_collisions = %d, want 1", n)
	}
}
