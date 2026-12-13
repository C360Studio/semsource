package astsource

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// aliasPackage is a two-file package whose b.go never changes while a.go
// retargets the alias b.go's call goes through (go-type-checked-uses-trial D6).
const (
	aliasA = `package tc

type A struct{}

func (A) Run() {}

type B struct{}

func (B) Run() {}

type Client = A
`
	aliasB = "package tc\n\nfunc use(c Client) { c.Run() }\n"
)

func newGoWatchFixture(t *testing.T) *foldFixture {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	root := t.TempDir()
	f := &foldFixture{t: t, root: root, client: &recordingClient{}}
	f.write("go.mod", "module example.com/tc\n\ngo 1.22\n")
	f.write("a.go", aliasA)
	f.write("b.go", aliasB)

	auth := entityid.Authority{Org: "acme", Platform: "test"}
	parser, err := semsourceast.DefaultRegistry.CreateParser("go", auth, "proj", root)
	if err != nil {
		t.Fatalf("create parser: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	pub, err := entitypub.New(f.client, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	f.ctx = ctx
	pub.Start(ctx)
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })

	f.pw = &pathWatcher{
		root:         root,
		scopedSystem: "proj",
		owner:        "ast-source",
		config:       WatchPathConfig{Org: "acme", Project: "proj"},
		parsers:      map[string]semsourceast.FileParser{"go": parser},
		routes:       map[string]string{".go": "go"},
		excludes:     map[string]bool{},
	}
	f.c = &Component{
		authority:  auth,
		logger:     logger,
		bodyStore:  newFakeStore(),
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		fileHashes: make(map[string]string),
		watchers:   []*pathWatcher{f.pw},
	}
	return f
}

// objects is every object published for subject and predicate since the
// recorder was last reset.
func (f *foldFixture) objects(subject, predicate string) []string {
	f.t.Helper()
	f.client.mu.Lock()
	msgs := slices.Clone(f.client.msgs)
	f.client.mu.Unlock()
	var out []string
	for _, m := range msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			f.t.Fatalf("decode published message: %v", err)
		}
		walkTriples(v, func(s, p string, o any) {
			if s == subject && p == predicate {
				if str, ok := o.(string); ok {
					out = append(out, str)
				}
			}
		})
	}
	return out
}

func goID(kind semsourceast.CodeEntityType, name, file string) string {
	return semsourceast.NewCodeEntity(entityid.Authority{Org: "acme", Platform: "test"}, "golang", "proj", kind, name, file).ID
}

func goMethodID(recv, name, file string) string {
	return semsourceast.NewScopedCodeEntity(entityid.Authority{Org: "acme", Platform: "test"}, "golang", "proj",
		semsourceast.TypeMethod, []string{recv}, name, file).ID
}

// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchAliasRetargetRepublishesUnchangedSibling(t *testing.T) {
	f := newGoWatchFixture(t)
	use := goID(semsourceast.TypeFunction, "use", "b.go")
	aRun, bRun := goMethodID("A", "Run", "a.go"), goMethodID("B", "Run", "a.go")

	f.seed()
	if got := f.objects(use, semsourceast.CodeCalls); !slices.Contains(got, aRun) || slices.Contains(got, bRun) {
		t.Fatalf("seed: use calls %v, want A.Run only", got)
	}
	if got := f.objects(use, semsourceast.CodeProvider); !slices.Equal(got, []string{semsourceast.ProviderChecked}) {
		t.Fatalf("seed: use provider %v, want checked", got)
	}

	f.reset()
	f.write("a.go", strings.Replace(aliasA, "type Client = A", "type Client = B", 1))
	f.watchModify("a.go")
	f.settle()

	got := f.objects(use, semsourceast.CodeCalls)
	if slices.Contains(got, aRun) || !slices.Contains(got, bRun) {
		t.Errorf("after retarget: unchanged b.go's use calls %v, want B.Run and no A.Run", got)
	}
}

// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchFailedRecheckRestoresHandEdgesAcrossPackage(t *testing.T) {
	f := newGoWatchFixture(t)
	use := goID(semsourceast.TypeFunction, "use", "b.go")
	aRun := goMethodID("A", "Run", "a.go")
	f.seed()
	if got := f.objects(use, semsourceast.CodeCalls); !slices.Contains(got, aRun) {
		t.Fatalf("seed: use calls %v, want the checked A.Run", got)
	}

	// The hand pass alone, for the oracle of what b.go publishes on fallback.
	hand, err := f.pw.parsers["go"].ParseFile(f.ctx, f.root+"/b.go")
	if err != nil {
		t.Fatal(err)
	}
	var handCalls []string
	for _, e := range hand.Entities {
		if e.ID == use {
			handCalls = e.Calls
		}
	}

	f.reset()
	f.write("a.go", aliasA+"\nfunc broken() int { return undefinedName }\n")
	f.watchModify("a.go")
	f.settle()

	if got := f.objects(use, semsourceast.CodeProvider); !slices.Equal(got, []string{semsourceast.ProviderHand}) {
		t.Errorf("b.go's use provider %v, want hand after the package stopped checking", got)
	}
	if got := f.objects(use, semsourceast.CodeCalls); !slices.Equal(got, handCalls) {
		t.Errorf("b.go's use calls %v, want exactly the hand edges %v", got, handCalls)
	}
	if got := f.objects(use, semsourceast.CodeUses); len(got) != 0 {
		t.Errorf("b.go's use kept checked uses %v", got)
	}
}
