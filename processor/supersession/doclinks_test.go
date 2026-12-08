package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// linkWorld is one authority's graph for linker tests. It answers the prefix
// listing, the byName and predicate lookups and the mutation lane from one
// store, applying a reconcile to the named contract group only and refusing one
// whose expected revision is not the entity's.
type linkWorld struct {
	entities map[string]gtypes.EntityState
	revs     map[string]uint64
	rev      uint64
	// omit leaves IDs out of the prefix listing only (semengine#821).
	omit map[string]bool
	// lookupErr refuses every lookup; unreadable reports rows left out.
	lookupErr  error
	unreadable int
	// notReached refuses that many lookups as not yet indexed.
	notReached int
	// beforeWrite runs before a reconcile is applied.
	beforeWrite func(projection.ReconcileMutation)
	lookups     []string
	names       []string
	linkTries   int
	linkWrites  []string
	minRevs     []uint64
}

func newLinkWorld(states ...gtypes.EntityState) *linkWorld {
	w := &linkWorld{entities: map[string]gtypes.EntityState{}, revs: map[string]uint64{}, omit: map[string]bool{}}
	for _, s := range states {
		w.put(s)
	}
	return w
}

func (w *linkWorld) put(s gtypes.EntityState) {
	w.rev++
	w.entities[s.ID] = s
	w.revs[s.ID] = w.rev
}

func (w *linkWorld) RequestClassified(_ context.Context, subject string, raw []byte, _ time.Duration) ([]byte, error) {
	switch subject {
	case prefixQuerySubject:
		var out []gtypes.EntityState
		for _, id := range w.ids() {
			if !w.omit[id] {
				out = append(out, w.entities[id])
			}
		}
		return json.Marshal(gtypes.PrefixQueryResponse{Entities: out})
	case byNameSubject:
		w.lookups = append(w.lookups, subject)
		if w.lookupErr != nil {
			return nil, w.lookupErr
		}
		if w.notReached > 0 {
			w.notReached--
			return nil, errs.ClassifiedCode(errs.ErrorTransient, gtypes.ErrorCodeRevisionNotReached, errors.New("min_revision above the indexed revision"))
		}
		var req struct {
			Name        string `json:"name"`
			Limit       int    `json:"limit"`
			MinRevision uint64 `json:"min_revision"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if req.Limit != 0 {
			return nil, fmt.Errorf("byName limit %d, want none", req.Limit)
		}
		w.minRevs = append(w.minRevs, req.MinRevision)
		w.names = append(w.names, req.Name)
		var matches []gtypes.NameMatch
		for _, id := range w.ids() {
			if title := tripleString(w.entities[id].Triples, semsourceast.DcTitle); strings.EqualFold(title, req.Name) {
				matches = append(matches, gtypes.NameMatch{EntityID: id, MatchedName: title, ExactCase: title == req.Name})
			}
		}
		return json.Marshal(gtypes.QueryResponse[gtypes.NameData]{
			Data: gtypes.NameData{Matches: matches, UnreadableRecords: w.unreadable}, IndexedRevision: w.rev, Producer: "graph-index",
		})
	}
	return nil, fmt.Errorf("unexpected subject %s", subject)
}

func (w *linkWorld) ids() []string {
	ids := make([]string, 0, len(w.entities))
	for id := range w.entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (w *linkWorld) ReadAuthoritative(_ context.Context, id string) (*gtypes.ExactEntity, error) {
	e, ok := w.entities[id]
	if !ok {
		return nil, errs.ClassifiedCode(errs.ErrorInvalid, gtypes.ErrorCodeEntityNotFound, errors.New("not found"))
	}
	return &gtypes.ExactEntity{Entity: &e, KVRevision: w.revs[id]}, nil
}

func (w *linkWorld) Reconcile(_ context.Context, r projection.ReconcileMutation) (projection.MutationReceipt, error) {
	if r.Group == graph.GroupLinks {
		w.linkTries++
	}
	if w.beforeWrite != nil {
		w.beforeWrite(r)
	}
	if r.ExpectedRevision != 0 && r.ExpectedRevision != w.revs[r.EntityID] {
		return projection.MutationReceipt{}, &projection.MutationError{
			Kind: projection.MutationRevisionConflict, Code: gtypes.ErrorCodeRevisionMismatch,
			Commit: projection.CommitNotCommitted, Err: errors.New("revision mismatch"),
		}
	}
	var group []string
	for _, g := range graph.SourceEntityContract().Groups {
		if g.Name == r.Group {
			group = g.Predicates
		}
	}
	e := w.entities[r.EntityID]
	kept := []message.Triple{}
	for _, tr := range e.Triples {
		if !slices.Contains(group, tr.Predicate) {
			kept = append(kept, tr)
		}
	}
	e.Triples = append(kept, r.Desired...)
	if r.Group == graph.GroupLinks {
		w.linkWrites = append(w.linkWrites, r.EntityID)
	}
	w.put(e)
	return projection.MutationReceipt{Entity: &e, KVRevision: w.revs[e.ID]}, nil
}

// pass runs one lifecycle pass whose absent set is absent (owner "o").
func (w *linkWorld) pass(t *testing.T, absent ...string) error {
	t.Helper()
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: w}, mutClient: w,
	}
	_, err := c.runLifecyclePass(context.Background(), graph.LifecycleRunRequest{
		Org: "acme", Systems: []string{"svc", "docs", "other", "svc-v1", "svc-v2"}, Reason: graph.LifecycleReasonFileDeleted,
		Owner: "o", Absent: append([]string{}, absent...),
	})
	return err
}

func (w *linkWorld) links(id string) []string {
	return currentLinks(w.entities[id].Triples)
}

const (
	sysSvc   = "acme.semsource.svc."
	sysDocs  = "acme.semsource.docs."
	sysOther = "acme.semsource.other."
)

func linkCode(id, typ, title, filePath, pkg string, extra ...message.Triple) gtypes.EntityState {
	triples := []message.Triple{
		{Subject: id, Predicate: semsourceast.CodeType, Object: typ},
		{Subject: id, Predicate: semsourceast.DcTitle, Object: title},
		{Subject: id, Predicate: semsourceast.CodePath, Object: filePath},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: "o"},
	}
	if pkg != "" {
		triples = append(triples, message.Triple{Subject: id, Predicate: semsourceast.CodePackage, Object: pkg})
	}
	return gtypes.EntityState{ID: id, Triples: append(triples, extra...)}
}

func fn(id, title, filePath, pkg string) gtypes.EntityState {
	return linkCode(id, "function", title, filePath, pkg)
}

func passageWith(id string, mentions ...string) gtypes.EntityState {
	triples := []message.Triple{
		{Subject: id, Predicate: source.DocFilePath, Object: "docs/guide.md"},
		{Subject: id, Predicate: source.DocChunkIndex, Object: 0},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: "o"},
	}
	for _, m := range mentions {
		triples = append(triples, message.Triple{Subject: id, Predicate: source.DocMention, Object: m, Datatype: "xsd:string"})
	}
	return gtypes.EntityState{ID: id, Triples: triples}
}

func ref(predicate, target string) message.Triple {
	return message.Triple{Predicate: predicate, Object: target, Datatype: message.EntityReferenceDatatype}
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestParseMention(t *testing.T) {
	tests := []struct {
		in   string
		want mentionRef
	}{
		{"NewController", mentionRef{name: "NewController", quals: []string{}}},
		{"Start()", mentionRef{name: "Start", quals: []string{}}},
		{"natsclient.Client", mentionRef{name: "Client", quals: []string{"natsclient"}}},
		{"a.b.Name", mentionRef{name: "Name", quals: []string{"b", "a"}}},
		{"(*T).M", mentionRef{name: "M", quals: []string{"T"}}},
		{"(*T).M()", mentionRef{name: "M", quals: []string{"T"}}},
		{"processor/supersession", mentionRef{path: "processor/supersession"}},
		{"processor/supersession/", mentionRef{path: "processor/supersession"}},
		{"pkg/x.go", mentionRef{path: "pkg/x.go"}},
		{"docker-compose.yml", mentionRef{path: "docker-compose.yml"}},
		{"main.go", mentionRef{name: "go", quals: []string{"main"}}},
	}
	for _, tt := range tests {
		got := parseMention(tt.in)
		if got.name != tt.want.name || got.path != tt.want.path || !slices.Equal(got.quals, tt.want.quals) {
			t.Errorf("parseMention(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerLinksExactlyOneLiveMatch(t *testing.T) {
	const (
		svcStart   = sysSvc + "golang.function.svc-a-go-Start"
		svcStart2  = sysSvc + "golang.function.svc-b-go-Start"
		otherStart = sysOther + "golang.function.o-go-Start"
		v1         = "acme.semsource.svc-v1.golang.function.x-go-Run"
		v2         = "acme.semsource.svc-v2.golang.function.x-go-Run"
	)
	tests := []struct {
		name    string
		code    []gtypes.EntityState
		passage string
		mention string
		want    []string
	}{
		{"unique in own system", []gtypes.EntityState{fn(svcStart, "Start", "a.go", "svc"), fn(otherStart, "Start", "o.go", "o")},
			sysSvc + "web.chunk.p", "Start", []string{svcStart}},
		{"none in own system, unique elsewhere", []gtypes.EntityState{fn(otherStart, "Start", "o.go", "o")},
			sysDocs + "web.chunk.p", "Start", []string{otherStart}},
		{"two in own system and one elsewhere", []gtypes.EntityState{fn(svcStart, "Start", "a.go", "svc"), fn(svcStart2, "Start", "b.go", "svc"), fn(otherStart, "Start", "o.go", "o")},
			sysSvc + "web.chunk.p", "Start", nil},
		{"none in own system, two elsewhere", []gtypes.EntityState{fn(svcStart, "Start", "a.go", "svc"), fn(otherStart, "Start", "o.go", "o")},
			sysDocs + "web.chunk.p", "Start", nil},
		{"two versions from a third system", []gtypes.EntityState{fn(v1, "Run", "x.go", "x"), fn(v2, "Run", "x.go", "x")},
			sysDocs + "web.chunk.p", "Run", nil},
		{"two versions from one of them", []gtypes.EntityState{fn(v1, "Run", "x.go", "x"), fn(v2, "Run", "x.go", "x")},
			"acme.semsource.svc-v2.web.chunk.p", "Run", []string{v2}},
		{"a name differing in case is not a match", []gtypes.EntityState{fn(svcStart, "start", "a.go", "svc")},
			sysSvc + "web.chunk.p", "Start", nil},
		// The own-system method's receiver is not in the pass, so T.M may be it:
		// the candidate elsewhere is not the only one.
		{"an unverifiable own-system candidate blocks the one elsewhere", []gtypes.EntityState{
			linkCode(sysSvc+"golang.method.a-go-T-M", "method", "M", "a.go", "svc", ref(semsourceast.CodeReceiver, sysSvc+"golang.struct.gone-go-T")),
			linkCode(sysOther+"golang.struct.o-go-T", "struct", "T", "o.go", "o"),
			linkCode(sysOther+"golang.method.o-go-T-M", "method", "M", "o.go", "o", ref(semsourceast.CodeReceiver, sysOther+"golang.struct.o-go-T")),
		}, sysSvc + "web.chunk.p", "T.M", nil},
		{"the verifiable candidate elsewhere links when the own system has none", []gtypes.EntityState{
			linkCode(sysOther+"golang.struct.o-go-T", "struct", "T", "o.go", "o"),
			linkCode(sysOther+"golang.method.o-go-T-M", "method", "M", "o.go", "o", ref(semsourceast.CodeReceiver, sysOther+"golang.struct.o-go-T")),
		}, sysSvc + "web.chunk.p", "T.M", []string{sysOther + "golang.method.o-go-T-M"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newLinkWorld(append(tt.code, passageWith(tt.passage, tt.mention))...)
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(tt.passage); !slices.Equal(got, tt.want) {
				t.Fatalf("links = %v, want %v", got, tt.want)
			}
		})
	}
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerMatchesEveryWrittenQualifier(t *testing.T) {
	const (
		natsFile   = sysSvc + "golang.file.natsclient-client-go"
		natsClient = sysSvc + "golang.struct.natsclient-client-go-Client"
		otherCli   = sysSvc + "golang.struct.httpx-client-go-Client"
		typeT      = sysSvc + "golang.struct.pkg-t-go-T"
		typeU      = sysSvc + "golang.struct.pkg-t-go-U"
		methodTM   = sysSvc + "golang.method.pkg-t-go-T-M"
		methodUM   = sysSvc + "golang.method.pkg-t-go-U-M"
		deepName   = sysSvc + "golang.function.a-b-c-go-Name"
		otherName  = sysSvc + "golang.function.z-b-c-go-Name"
		javaClass  = sysSvc + "java.class.Foo-java-Foo"
		javaBar    = sysSvc + "java.method.Foo-java-Foo-bar"
		javaBar2   = sysSvc + "java.method.Baz-java-Baz-bar"
		javaBaz    = sysSvc + "java.class.Baz-java-Baz"
		javaQ      = sysSvc + "java.class.com-acme-Q-java-Q"
		javaRun    = sysSvc + "java.method.com-acme-Q-java-Q-run"
	)
	code := []gtypes.EntityState{
		linkCode(natsFile, "file", "client.go", "natsclient/client.go", "natsclient", ref(semsourceast.CodeContains, natsClient)),
		linkCode(natsClient, "struct", "Client", "natsclient/client.go", "natsclient", ref(semsourceast.CodeBelongsTo, natsFile)),
		linkCode(otherCli, "struct", "Client", "httpx/client.go", "httpx"),
		linkCode(typeT, "struct", "T", "pkg/t.go", "pkg"),
		linkCode(typeU, "struct", "U", "pkg/t.go", "pkg"),
		linkCode(methodTM, "method", "M", "pkg/t.go", "pkg", ref(semsourceast.CodeReceiver, typeT)),
		linkCode(methodUM, "method", "M", "pkg/t.go", "pkg", ref(semsourceast.CodeReceiver, typeU)),
		fn(deepName, "Name", "a/b/c/c.go", "c"),
		fn(otherName, "Name", "z/b/c/c.go", "c"),
		linkCode(javaClass, "class", "Foo", "Foo.java", "", ref(semsourceast.CodeContains, javaBar)),
		linkCode(javaBar, "method", "bar", "Foo.java", "", ref(semsourceast.CodeBelongsTo, javaClass)),
		linkCode(javaBaz, "class", "Baz", "Baz.java", "", ref(semsourceast.CodeContains, javaBar2)),
		linkCode(javaBar2, "method", "bar", "Baz.java", "", ref(semsourceast.CodeBelongsTo, javaBaz)),
		linkCode(javaQ, "class", "Q", "src/com/acme/Q.java", "com.acme", ref(semsourceast.CodeContains, javaRun)),
		linkCode(javaRun, "method", "run", "src/com/acme/Q.java", "com.acme", ref(semsourceast.CodeBelongsTo, javaQ)),
	}
	tests := []struct {
		mention string
		want    []string
	}{
		{"natsclient.Client", []string{natsClient}},
		{"Client", nil},
		{"(*T).M", []string{methodTM}},
		{"U.M()", []string{methodUM}},
		{"pkg.M", nil},
		{"V.M", nil},
		{"pkg.T.M", []string{methodTM}},
		{"a.b.c.Name", []string{deepName}},
		{"b.c.Name", nil},
		{"Foo.bar", []string{javaBar}},
		{"bar", nil},
		{"com.acme.Q.run", []string{javaRun}},
		{"src.com.acme.Q.run", []string{javaRun}},
		{"org.acme.Q.run", nil},
	}
	for _, tt := range tests {
		t.Run(tt.mention, func(t *testing.T) {
			const p = sysSvc + "web.chunk.p"
			w := newLinkWorld(append(slices.Clone(code), passageWith(p, tt.mention))...)
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(p); !slices.Equal(got, tt.want) {
				t.Fatalf("links = %v, want %v", got, tt.want)
			}
		})
	}
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerLinksFileAndFolderPaths(t *testing.T) {
	const (
		file   = sysSvc + "golang.file.pkg-x-go"
		folder = sysSvc + "code.folder.processor-supersession"
		sym    = sysSvc + "golang.function.pkg-x-go-F"
		p      = sysDocs + "web.chunk.p"
	)
	w := newLinkWorld(
		linkCode(file, "file", "x.go", "pkg/x.go", "pkg"),
		linkCode(folder, "folder", "supersession", "processor/supersession", ""),
		fn(sym, "F", "pkg/x.go", "pkg"),
		passageWith(p, "pkg/x.go", "processor/supersession/", "pkg/missing.go"),
	)
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got, want := w.links(p), []string{folder, file}; !slices.Equal(got, want) {
		t.Fatalf("links = %v, want %v", got, want)
	}
	// The fake answers only byName: a predicate request would fail the pass.
	slices.Sort(w.names)
	if want := []string{"missing.go", "supersession", "x.go"}; !slices.Equal(w.names, want) {
		t.Fatalf("byName lookups = %v, want the basenames %v", w.names, want)
	}
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerConfirmsAPathByItsBasename(t *testing.T) {
	const (
		file     = sysSvc + "golang.file.pkg-x-go"
		v2File   = "acme.semsource.svc-v2.golang.file.pkg-x-go"
		elseFile = sysOther + "golang.file.other-x-go"
		p        = sysDocs + "web.chunk.p"
	)
	t.Run("a competing file at the same path the listing missed blocks the link", func(t *testing.T) {
		w := newLinkWorld(linkCode(file, "file", "x.go", "pkg/x.go", "pkg"), linkCode(v2File, "file", "x.go", "pkg/x.go", "pkg"), passageWith(p, "pkg/x.go"))
		w.omit[v2File] = true
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none", got)
		}
	})
	t.Run("a file with the same basename at another path drops out", func(t *testing.T) {
		w := newLinkWorld(linkCode(file, "file", "x.go", "pkg/x.go", "pkg"), linkCode(elseFile, "file", "x.go", "other/x.go", "other"), passageWith(p, "pkg/x.go"))
		w.omit[elseFile] = true
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); !slices.Equal(got, []string{file}) {
			t.Fatalf("links = %v, want [%s]", got, file)
		}
	})
}

// spec: doc-code-links / A link goes away with its passage or its target
func TestLinksFollowTheMarkersThePassApplies(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-subscribeQueries"
		p = sysSvc + "web.chunk.p"
	)
	t.Run("a stale candidate is not linked", func(t *testing.T) {
		// Owned by another root, so this pass leaves its marker as it is.
		stale := fn(f, "subscribeQueries", "a.go", "svc")
		for i := range stale.Triples {
			if stale.Triples[i].Predicate == source.EntityLifecycleOwner {
				stale.Triples[i].Object = "another-root"
			}
		}
		stale.Triples = append(stale.Triples, staleTriple(f, graph.LifecycleReasonSymbolRemoved))
		w := newLinkWorld(stale, passageWith(p, "subscribeQueries"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if !isMarkedStale(w.entities[f].Triples) {
			t.Fatal("fixture: the candidate's marker was cleared")
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none", got)
		}
	})
	t.Run("a target marked by the pass loses its link and a restored one regains it", func(t *testing.T) {
		w := newLinkWorld(fn(f, "subscribeQueries", "a.go", "svc"), passageWith(p, "subscribeQueries"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); !slices.Equal(got, []string{f}) {
			t.Fatalf("first pass links = %v, want [%s]", got, f)
		}
		// The listing this pass reads still shows the target unmarked: only the
		// marker the pass applied can tell the linker it is gone.
		if err := w.pass(t, "a.go"); err != nil {
			t.Fatal(err)
		}
		if !isMarkedStale(w.entities[f].Triples) {
			t.Fatal("target not marked")
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links after the target went stale = %v, want none", got)
		}
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); !slices.Equal(got, []string{f}) {
			t.Fatalf("links after the target was restored = %v, want [%s]", got, f)
		}
	})
	t.Run("a passage marked by the pass is emptied", func(t *testing.T) {
		w := newLinkWorld(fn(f, "subscribeQueries", "a.go", "svc"), passageWith(p, "subscribeQueries"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if err := w.pass(t, "docs/guide.md"); err != nil {
			t.Fatal(err)
		}
		if !isMarkedStale(w.entities[p].Triples) {
			t.Fatal("passage not marked")
		}
		if got := w.links(p); got != nil {
			t.Fatalf("stale passage links = %v, want none", got)
		}
	})
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinksConvergeOverPasses(t *testing.T) {
	const (
		c1 = sysSvc + "golang.function.a-go-NewController"
		c2 = sysSvc + "golang.function.b-go-NewController"
		p  = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(passageWith(p, "NewController"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); got != nil {
		t.Fatalf("doc before code: links = %v, want none", got)
	}
	w.put(fn(c1, "NewController", "a.go", "svc"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{c1}) {
		t.Fatalf("after the code arrived: links = %v, want [%s]", got, c1)
	}
	// A code-only change: a second NewController in the passage's system.
	w.put(fn(c2, "NewController", "b.go", "svc"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); got != nil {
		t.Fatalf("after the name became ambiguous: links = %v, want none", got)
	}
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerConfirmsUniquenessWithACompleteLookup(t *testing.T) {
	const (
		c1    = sysSvc + "golang.function.a-go-NewController"
		c2    = sysSvc + "golang.function.b-go-NewController"
		p     = sysSvc + "web.chunk.p"
		other = sysOther + "golang.function.o-go-NewController"
	)
	t.Run("a second candidate the listing missed blocks the link", func(t *testing.T) {
		w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), fn(c2, "NewController", "b.go", "svc"), passageWith(p, "NewController"))
		w.omit[c2] = true
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none", got)
		}
		if !slices.Equal(w.lookups, []string{byNameSubject}) || w.minRevs[0] != w.revs[p] {
			t.Fatalf("lookups = %v at %v, want one byName at the passage's revision %d", w.lookups, w.minRevs, w.revs[p])
		}
	})
	t.Run("an own-system candidate the listing missed wins over one elsewhere", func(t *testing.T) {
		w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), fn(other, "NewController", "o.go", "o"), passageWith(p, "NewController"))
		w.omit[c1] = true
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); !slices.Equal(got, []string{c1}) {
			t.Fatalf("links = %v, want [%s]", got, c1)
		}
	})
	t.Run("an index not yet at the passage's revision re-runs the pass", func(t *testing.T) {
		w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), passageWith(p, "NewController"))
		w.notReached = 1
		if err := w.pass(t); err != nil {
			t.Fatalf("pass = %v, want the re-run to link", err)
		}
		if got := w.links(p); !slices.Equal(got, []string{c1}) {
			t.Fatalf("links = %v, want [%s]", got, c1)
		}
	})
	t.Run("a linked target the listing missed keeps its link", func(t *testing.T) {
		w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), passageWith(p, "NewController"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		w.omit[c1] = true
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); !slices.Equal(got, []string{c1}) || len(w.linkWrites) != 1 {
			t.Fatalf("links = %v after writes %v, want [%s] written once", got, w.linkWrites, c1)
		}
	})
	for _, tt := range []struct {
		name       string
		lookupErr  error
		unreadable int
	}{
		{name: "a refused lookup", lookupErr: errs.ClassifiedCode(errs.ErrorTransient, gtypes.ErrorCodeRevisionNotReached, errors.New("min_revision above the indexed revision"))},
		{name: "a lookup with unreadable rows", unreadable: 1},
	} {
		t.Run(tt.name+" writes nothing and fails the pass", func(t *testing.T) {
			w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), passageWith(p, "NewController"))
			w.lookupErr, w.unreadable = tt.lookupErr, tt.unreadable
			if err := w.pass(t); err == nil {
				t.Fatal("pass succeeded, want the lookup's failure")
			}
			if len(w.linkWrites) != 0 || w.links(p) != nil {
				t.Fatalf("link writes = %v, links = %v, want none", w.linkWrites, w.links(p))
			}
		})
	}
	t.Run("two candidates in the listing remove a link with no lookup", func(t *testing.T) {
		w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), passageWith(p, "NewController"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		w.put(fn(c2, "NewController", "b.go", "svc"))
		w.lookupErr = errors.New("must not be asked")
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none", got)
		}
	})
}

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkWriteIsFencedAtThePassagesReadRevision(t *testing.T) {
	const (
		c1 = sysSvc + "golang.function.a-go-Start"
		p  = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(fn(c1, "Start", "a.go", "svc"), passageWith(p, "Start"))
	republished := false
	w.beforeWrite = func(r projection.ReconcileMutation) {
		if r.Group == graph.GroupLinks && !republished {
			republished = true
			w.put(w.entities[p]) // the doc source republishes between read and write
		}
	}
	if err := w.pass(t); err != nil {
		t.Fatalf("pass = %v, want the conflict re-run to succeed", err)
	}
	if got := w.links(p); !slices.Equal(got, []string{c1}) {
		t.Fatalf("links = %v, want [%s]", got, c1)
	}
	if w.linkTries != 2 || len(w.linkWrites) != 1 {
		t.Fatalf("link tries = %d, writes = %v, want the first refused and one write", w.linkTries, w.linkWrites)
	}
}
