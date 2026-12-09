package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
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
	"github.com/c360studio/semsource/source/ast/golang"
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
	// omit leaves IDs out of the prefix listing only (semengine#821); listView
	// gives the listing an older state of an entity than its exact read.
	omit     map[string]bool
	listView map[string]gtypes.EntityState
	// lookupErr refuses every lookup; unreadable reports rows left out.
	lookupErr  error
	unreadable int
	// notReached refuses that many lookups as not yet indexed; indexed, when
	// set, is the revision the index reflects, and unindexed are IDs it lacks.
	notReached int
	indexed    uint64
	// indexAtAsk makes a byName reply reflect exactly the revision asked for;
	// head, when set, is the head the pass reads instead of rev.
	indexAtAsk bool
	// head is the head the pass reads for its first staleHeads reads, rev
	// after; beforeRead runs before each exact read.
	head       uint64
	staleHeads int
	// headFailOn fails that head read (1 is the first) with errHeadRead.
	headFailOn int
	headReads  int
	beforeRead func(id string)
	// ghosts are extra byName rows, per name, for IDs no longer stored;
	// holderNotReached refuses that many holder listings as not yet indexed.
	ghosts           map[string][]string
	holderNotReached int
	holderCode       string
	unindexed        map[string]bool
	// rawReplies overrides the raw byName reply for a name.
	rawReplies map[string][]byte
	// beforeWrite runs before a reconcile is applied.
	beforeWrite func(projection.ReconcileMutation)
	lookups     []string
	listings    int
	names       []string
	holderLists int
	maxEntities int
	linkTries   int
	linkWrites  []string
	minRevs     []uint64
}

func newLinkWorld(states ...gtypes.EntityState) *linkWorld {
	w := &linkWorld{entities: map[string]gtypes.EntityState{}, revs: map[string]uint64{}, omit: map[string]bool{}, unindexed: map[string]bool{}, listView: map[string]gtypes.EntityState{}}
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
		w.listings++
		var out []gtypes.EntityState
		for _, id := range w.ids() {
			if v, ok := w.listView[id]; ok {
				out = append(out, v)
			} else if !w.omit[id] {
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
		indexed := w.indexedAt()
		if req.MinRevision > indexed {
			return nil, errs.ClassifiedCode(errs.ErrorTransient, gtypes.ErrorCodeRevisionNotReached, errors.New("min_revision above the indexed revision"))
		}
		if w.indexAtAsk {
			indexed = req.MinRevision
		}
		if raw, ok := w.rawReplies[req.Name]; ok {
			return raw, nil
		}
		matches := []gtypes.NameMatch{}
		for _, id := range w.ghosts[req.Name] {
			matches = append(matches, gtypes.NameMatch{EntityID: id, MatchedName: req.Name, ExactCase: true})
		}
		for _, id := range w.ids() {
			if title := tripleString(w.entities[id].Triples, semsourceast.DcTitle); strings.EqualFold(title, req.Name) && !w.unindexed[id] {
				matches = append(matches, gtypes.NameMatch{EntityID: id, MatchedName: title, ExactCase: title == req.Name})
			}
		}
		return json.Marshal(gtypes.QueryResponse[gtypes.NameData]{
			Data: gtypes.NameData{Matches: matches, UnreadableRecords: w.unreadable}, IndexedRevision: indexed, Producer: "graph-index",
		})
	case predicateSubject:
		return w.holders(raw)
	}
	return nil, fmt.Errorf("unexpected subject %s", subject)
}

// holders answers a predicate listing of doc.link.mentions holders.
func (w *linkWorld) holders(raw []byte) ([]byte, error) {
	var req gtypes.PredicateRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	if req.Predicate != source.DocLinkMentions || req.Value != nil {
		return nil, fmt.Errorf("unexpected predicate request %s", raw)
	}
	w.holderLists++
	if w.holderNotReached > 0 {
		w.holderNotReached--
		code := gtypes.ErrorCodeRevisionNotReached
		if w.holderCode != "" {
			code = w.holderCode
		}
		return nil, errs.ClassifiedCode(errs.ErrorTransient, code, errors.New("index behind"))
	}
	if raw, ok := w.rawReplies[predicateSubject]; ok {
		return raw, nil
	}
	holders := []string{}
	for _, id := range w.ids() {
		if hasPredicate(w.entities[id].Triples, source.DocLinkMentions) {
			holders = append(holders, id)
		}
	}
	return json.Marshal(gtypes.QueryResponse[gtypes.PredicateData]{
		Data: gtypes.PredicateData{Entities: holders}, IndexedRevision: w.indexedAt(), Producer: "graph-index",
	})
}

func (w *linkWorld) indexedAt() uint64 {
	if w.indexed != 0 {
		return w.indexed
	}
	return w.rev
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
	if w.beforeRead != nil {
		w.beforeRead(id)
	}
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
	cfg := DefaultConfig()
	if w.maxEntities > 0 {
		cfg.MaxEntities = w.maxEntities
	}
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: cfg,
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: w}, mutClient: w,
		entityHead: func(context.Context) (uint64, error) {
			w.headReads++
			if w.headReads == w.headFailOn {
				return 0, errHeadRead
			}
			if w.staleHeads > 0 {
				w.staleHeads--
				return w.head, nil
			}
			return w.rev, nil
		},
		// Short, so the re-run on revision_not_reached takes its wait branch.
		indexRetryWait: time.Millisecond,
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
	// The parsers record the ID's domain (golang, java, ...) as the language.
	if parts := strings.Split(id, "."); len(parts) == 6 && parts[3] != "code" {
		triples = append(triples, message.Triple{Subject: id, Predicate: semsourceast.CodeLanguage, Object: parts[3]})
	}
	if pkg != "" {
		triples = append(triples, message.Triple{Subject: id, Predicate: semsourceast.CodePackage, Object: pkg})
	}
	return gtypes.EntityState{ID: id, Triples: append(triples, extra...)}
}

func fn(id, title, filePath, pkg string) gtypes.EntityState {
	return linkCode(id, "function", title, filePath, pkg)
}

// passageWith records mentions as the doc source spells them: an identifier
// form, written here bare, is spelled id// and the identifier (D2).
func passageWith(id string, mentions ...string) gtypes.EntityState {
	spelled := make([]string, len(mentions))
	for i, m := range mentions {
		spelled[i] = m
		if _, ok := parseIdentifier(m); ok {
			spelled[i] = identifierPrefix + m
		}
	}
	return retainedPassage(id, spelled...)
}

// retainedPassage records mentions exactly as given, as a passage the doc
// source recorded before D2's spelling holds them.
func retainedPassage(id string, mentions ...string) gtypes.EntityState {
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
		{"id//NewController", mentionRef{name: "NewController", quals: []string{}}},
		{"id//Start()", mentionRef{name: "Start", quals: []string{}}},
		{"id//natsclient.Client", mentionRef{name: "Client", quals: []string{"natsclient"}}},
		{"id//a.b.Name", mentionRef{name: "Name", quals: []string{"b", "a"}}},
		{"id//(*T).M", mentionRef{name: "M", quals: []string{"T"}, recv: true}},
		{"id//(*T).M()", mentionRef{name: "M", quals: []string{"T"}, recv: true}},
		{"processor/supersession", mentionRef{path: "processor/supersession"}},
		{"processor/supersession/", mentionRef{path: "processor/supersession"}},
		{"pkg/x.go", mentionRef{path: "pkg/x.go"}},
		{"docker-compose.yml", mentionRef{path: "docker-compose.yml"}},
		{"id//main.go", mentionRef{name: "go", quals: []string{"main"}}},
		// A bare identifier form predates D2's spelling: its kind is unknown.
		{"main.go", mentionRef{}},
		{"Start", mentionRef{}},
		{"a.b.Name", mentionRef{}},
		{"id//pkg/x.go", mentionRef{}},
		// A file named with backticks is an explicit path, never a symbol.
		{"`Start", mentionRef{path: "`Start"}},
		{"`Start`", mentionRef{path: "`Start`"}},
		{"./main.go", mentionRef{path: "main.go"}},
		{"./Start", mentionRef{path: "Start"}},
		{"./x", mentionRef{path: "x"}},
		{"./..", mentionRef{}},
	}
	for _, tt := range tests {
		got := parseMention(tt.in)
		if got.name != tt.want.name || got.path != tt.want.path || got.recv != tt.want.recv || !slices.Equal(got.quals, tt.want.quals) {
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
	t.Run("two candidates in the listing remove a link only on a complete lookup", func(t *testing.T) {
		// Round 3, finding 2 (comment 7533965379): a tie is not proven by the
		// listing; a refused lookup leaves the link and fails the pass.
		w := newLinkWorld(fn(c1, "NewController", "a.go", "svc"), passageWith(p, "NewController"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		w.put(fn(c2, "NewController", "b.go", "svc"))
		w.lookupErr = errors.New("index unavailable")
		if err := w.pass(t); err == nil {
			t.Fatal("pass succeeded, want the refused lookup to fail it")
		}
		if got := w.links(p); !slices.Equal(got, []string{c1}) {
			t.Fatalf("links after a refused lookup = %v, want [%s] kept", got, c1)
		}
		w.lookupErr = nil
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none once the lookup confirms the tie", got)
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

// Review round 1 (PR #631, comment 7531732209), finding 1: a link rests on
// the index reply and exact reads, never on the listing alone.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerResolvesAgainstTheConfirmedReply(t *testing.T) {
	const (
		a     = sysSvc + "golang.function.a-go-Start"
		b     = sysSvc + "golang.function.b-go-Start"
		fileA = sysSvc + "golang.file.pkg-x-go"
		fileB = "acme.semsource.svc-v2.golang.file.pkg-x-go"
		p     = sysSvc + "web.chunk.p"
	)
	fails := func(t *testing.T, w *linkWorld) {
		t.Helper()
		if err := w.pass(t); err == nil {
			t.Fatal("pass succeeded, want it to fail without writing")
		}
		if got := w.links(p); got != nil || len(w.linkWrites) != 0 {
			t.Fatalf("links = %v, writes = %v, want none", got, w.linkWrites)
		}
	}
	t.Run("a lookup that does not show the listed target", func(t *testing.T) {
		w := newLinkWorld(fn(a, "Start", "a.go", "svc"), passageWith(p, "Start"))
		w.unindexed[a] = true
		fails(t, w)
	})
	t.Run("a success envelope with no data", func(t *testing.T) {
		// The listing omits Start's only target, so only its reply can name it;
		// Other's listed target makes the passage change. Read as an empty
		// answer, the null reply would leave Start unlinked and the pass
		// succeeding.
		const other = sysSvc + "golang.function.o-go-Other"
		w := newLinkWorld(fn(a, "Start", "a.go", "svc"), fn(other, "Other", "o.go", "svc"), passageWith(p, "Start", "Other"))
		w.omit[a] = true
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got, want := w.links(p), []string{a, other}; !slices.Equal(got, want) {
			t.Fatalf("fixture: links = %v, want %v, Start's from its reply alone", got, want)
		}
		w = newLinkWorld(fn(a, "Start", "a.go", "svc"), fn(other, "Other", "o.go", "svc"), passageWith(p, "Start", "Other"))
		w.omit[a] = true
		w.rawReplies = map[string][]byte{"Start": []byte(`{"data":null,"indexed_revision":100,"producer":"graph-index"}`)}
		fails(t, w)
	})
	t.Run("a target renamed since the listing", func(t *testing.T) {
		w := newLinkWorld(fn(a, "Begin", "a.go", "svc"), passageWith(p, "Start"))
		w.listView[a] = fn(a, "Start", "a.go", "svc")
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none", got)
		}
	})
	t.Run("a target deleted since the listing", func(t *testing.T) {
		w := newLinkWorld(passageWith(p, "Start"))
		w.listView[a] = fn(a, "Start", "a.go", "svc")
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("links = %v, want none", got)
		}
	})
	t.Run("a second name target the lagging index and the listing both miss", func(t *testing.T) {
		w := newLinkWorld(passageWith(p, "Start"), fn(a, "Start", "a.go", "svc"))
		w.indexed = w.rev
		w.put(fn(b, "Start", "b.go", "svc"))
		w.omit[b], w.unindexed[b] = true, true
		fails(t, w)
	})
	t.Run("a second path target the lagging index and the listing both miss", func(t *testing.T) {
		w := newLinkWorld(passageWith(p, "pkg/x.go"), linkCode(fileA, "file", "x.go", "pkg/x.go", "pkg"))
		w.indexed = w.rev
		w.put(linkCode(fileB, "file", "x.go", "pkg/x.go", "pkg"))
		w.omit[fileB], w.unindexed[fileB] = true, true
		// The passage is in svc and fileB in svc-v2: alone, fileA would link.
		fails(t, w)
	})
}

// Finding 2: a competitor one passage's lookup finds decides every passage
// naming it, whatever order the passages come in.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerDecisionsDoNotDependOnPassageOrder(t *testing.T) {
	const (
		a1 = sysSvc + "golang.function.a-go-NewController"
		a2 = sysSvc + "golang.function.b-go-NewController"
	)
	for _, order := range [][2]string{{"p1", "p2"}, {"p2", "p1"}} {
		linked, added := sysSvc+"web.chunk."+order[0], sysSvc+"web.chunk."+order[1]
		t.Run("linked passage "+order[0], func(t *testing.T) {
			w := newLinkWorld(fn(a1, "NewController", "a.go", "svc"), passageWith(linked, "NewController"))
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(linked); !slices.Equal(got, []string{a1}) {
				t.Fatalf("first pass links = %v, want [%s]", got, a1)
			}
			w.put(fn(a2, "NewController", "b.go", "svc"))
			w.omit[a2] = true
			w.put(passageWith(added, "NewController"))
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if l1, l2 := w.links(linked), w.links(added); l1 != nil || l2 != nil {
				t.Fatalf("links = %v and %v, want none for either", l1, l2)
			}
		})
	}
}

// goCode parses files with the production Go parser and returns their
// entities, with the folder and repository entities a full index builds.
func goCode(t *testing.T, files map[string]string) []gtypes.EntityState {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		full := root + "/" + name
		if err := os.MkdirAll(path.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	authority := entityid.Authority{Org: "acme", Platform: "semsource"}
	results, err := golang.NewParser(authority, "svc", root).ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var out []gtypes.EntityState
	add := func(e *semsourceast.CodeEntity) {
		out = append(out, gtypes.EntityState{ID: e.ID, Triples: e.Triples()})
	}
	for _, e := range semsourceast.BuildHierarchy(results, authority, "svc") {
		add(e)
	}
	for _, r := range results {
		add(r.FileEntity)
		for _, e := range r.Entities {
			if e.ID != r.FileEntity.ID {
				add(e)
			}
		}
	}
	return out
}

// Finding 3: the package a file declares is a symbol's package scope, and
// `(*T).M` needs a receiver.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerMatchesParsedGoScopes(t *testing.T) {
	code := goCode(t, map[string]string{
		"go.mod":         "module example.com/svc\n\ngo 1.23\n",
		"tools/entry.go": "package ctl\n\nfunc Start() {}\n",
		"tools/t.go":     "package ctl\n\ntype T struct{}\n\nfunc (t *T) Run() {}\n",
		"run/run.go":     "package run\n\nfunc Run() {}\n",
	})
	var start, method, free string
	for _, e := range code {
		switch {
		case strings.HasSuffix(e.ID, ".function.tools-entry-go-Start"):
			start = e.ID
		case strings.HasSuffix(e.ID, ".method.tools-t-go-T-Run"):
			method = e.ID
		case strings.HasSuffix(e.ID, ".function.run-run-go-Run"):
			free = e.ID
		}
	}
	if start == "" || method == "" || free == "" {
		ids := make([]string, 0, len(code))
		for _, e := range code {
			ids = append(ids, e.ID)
		}
		t.Fatalf("parsed entities lack a fixture symbol: %v", ids)
	}
	tests := []struct {
		mention string
		want    []string
	}{
		{"ctl.Start", []string{start}},
		{"tools.ctl.Start", []string{start}},
		{"tools.Start", nil},
		{"(*tools).Start", nil},
		{"(*T).Run", []string{method}},
		{"T.Run", []string{method}},
		{"ctl.T.Run", []string{method}},
		{"(*run).Run", nil},
		{"run.Run", []string{free}},
		{"Run", nil},
	}
	for _, tt := range tests {
		t.Run(tt.mention, func(t *testing.T) {
			p := sysSvc + "web.chunk.p"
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

// Finding 4 as ruled on PR #631 (comment 7532434887): the doc source records
// `[source](./main.go)` and `[folder](./Start/)` as ./main.go and ./Start, a
// path that resolves only to that file or folder; an identifier is never a path.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerKeepsExplicitPathsApartFromIdentifiers(t *testing.T) {
	const (
		mainFile = sysSvc + "golang.file.main-go"
		folder   = sysSvc + "code.folder.Start"
		startFn  = sysSvc + "golang.function.a-go-Start"
		p        = sysDocs + "web.chunk.p"
	)
	tests := []struct {
		mention string
		want    []string
	}{
		{"./main.go", []string{mainFile}},
		{"main.go", nil},
		{"retained:Start", nil},
		{"retained:main.go", nil},
		{"./Start", []string{folder}},
		{"Start", []string{startFn}},
		{"Start()", []string{startFn}},
		{"svc.Start", []string{startFn}},
	}
	for _, tt := range tests {
		t.Run(tt.mention, func(t *testing.T) {
			w := newLinkWorld(
				linkCode(mainFile, "file", "main.go", "main.go", "main"),
				linkCode(folder, "folder", "Start", "Start", ""),
				fn(startFn, "Start", "a.go", "svc"),
				passageWith(p, tt.mention),
			)
			if bare, ok := strings.CutPrefix(tt.mention, "retained:"); ok {
				w.put(retainedPassage(p, bare))
			}
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(p); !slices.Equal(got, tt.want) {
				t.Fatalf("links = %v, want %v", got, tt.want)
			}
		})
	}
}

// Finding 5: the pass that marks a target stale removes its incoming links,
// even from a passage its listing omitted.
//
// spec: doc-code-links / A link goes away with its passage or its target
func TestLinksToANewlyStaleTargetGoEvenFromAnOmittedPassage(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-Start"
		p = sysSvc + "web.chunk.p"
	)
	// p is the sole passage, and the listing omits it.
	w := newLinkWorld(fn(f, "Start", "a.go", "svc"), passageWith(p, "Start"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	w.omit[p] = true
	if err := w.pass(t, "a.go"); err != nil {
		t.Fatal(err)
	}
	if !isMarkedStale(w.entities[f].Triples) {
		t.Fatal("target not marked")
	}
	if got := w.links(p); got != nil || w.holderLists == 0 {
		t.Fatalf("links = %v after %d holder listings, want none after one", got, w.holderLists)
	}
}

// Finding 6: an entity an index lookup recovers counts against max_entities.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerCountsRecoveredCandidatesAgainstMaxEntities(t *testing.T) {
	const (
		local   = sysSvc + "golang.function.a-go-Start"
		foreign = sysOther + "golang.function.o-go-Start"
		p       = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(fn(local, "Start", "a.go", "svc"), fn(foreign, "Start", "o.go", "o"), passageWith(p, "Start"))
	w.omit[foreign] = true
	w.maxEntities = 2
	err := w.pass(t)
	if err == nil || !strings.Contains(err.Error(), "max_entities") {
		t.Fatalf("pass = %v, want the max_entities refusal", err)
	}
	if len(w.linkWrites) != 0 {
		t.Fatalf("link writes = %v, want none", w.linkWrites)
	}
}

// Finding 7: a cancelled linker returns at once, even when no passage changes.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stop ends a running staleness pass
func TestLinkerStopsWhenCancelledOnAnUnchangedPass(t *testing.T) {
	p := passageWith(sysSvc+"web.chunk.p", "Nothing")
	w := newLinkWorld(p)
	c := &Component{authority: entityid.Authority{Org: "acme", Platform: "semsource"}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.reconcileDocLinks(ctx, prefixQuerier{client: w}, w, linkInput{entities: []gtypes.EntityState{p}, head: w.rev, budget: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// The ruling's counterexample: a link to a root folder that does not exist
// never takes the one function of its name.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerLinksNoFunctionForAMissingFolder(t *testing.T) {
	const (
		startFn = sysSvc + "golang.function.a-go-Start"
		p       = sysDocs + "web.chunk.p"
	)
	for _, passage := range []gtypes.EntityState{passageWith(p, "./Start"), retainedPassage(p, "Start")} {
		w := newLinkWorld(fn(startFn, "Start", "a.go", "svc"), passage)
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil {
			t.Fatalf("%v: links = %v, want none", tripleStrings(passage.Triples, source.DocMention), got)
		}
	}
	w := newLinkWorld(fn(startFn, "Start", "a.go", "svc"), passageWith(p, "Start"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{startFn}) {
		t.Fatalf("`Start`: links = %v, want [%s]", got, startFn)
	}
	// A folder in another system, beside a function in the passage's own,
	// is the only path candidate: the link goes to the folder.
	const folder = sysOther + "code.folder.Start"
	w = newLinkWorld(fn(sysDocs+"golang.function.a-go-Start", "Start", "a.go", "docs"), linkCode(folder, "folder", "Start", "Start", ""), passageWith(p, "./Start"))
	w.put(retainedPassage(sysDocs+"web.chunk.r", "Start"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{folder}) {
		t.Fatalf("links = %v, want [%s]", got, folder)
	}
	if got := w.links(sysDocs + "web.chunk.r"); got != nil {
		t.Fatalf("retained Start: links = %v, want none", got)
	}
}

// Round 3, finding 1 (comment 7533965379): a passage written after the
// attempt's head restarts the pass from a head covering it, so no decision
// rests on a reply, an exact read or a remembered absence older than the
// passage. Both passage orders.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerRestartsAboveTheAttemptsHead(t *testing.T) {
	const (
		fileA = sysSvc + "golang.file.a-go"
		a     = sysSvc + "golang.function.a-go-Start"
		b     = sysSvc + "golang.function.b-go-Start"
		other = sysSvc + "golang.function.o-go-Other"
	)
	file := func(pkg string) gtypes.EntityState {
		return linkCode(fileA, "file", "a.go", "a.go", pkg, ref(semsourceast.CodeContains, a))
	}
	for _, order := range []struct{ name, first, second string }{
		{"the edited passage last", sysSvc + "web.chunk.p1", sysSvc + "web.chunk.p2"},
		{"the edited passage first", sysSvc + "web.chunk.p2", sysSvc + "web.chunk.p1"},
	} {
		// first already names the code; second is edited to name it once the
		// pass has begun, just as the code changes.
		t.Run("a package changed before the mention: "+order.name, func(t *testing.T) {
			w := newLinkWorld(file("ctl"), linkCode(a, "function", "Start", "a.go", "", ref(semsourceast.CodeBelongsTo, fileA)),
				fn(other, "Other", "o.go", "svc"), passageWith(order.first, "ctl.Start"), passageWith(order.second, "Other"))
			edited := false
			w.beforeRead = func(id string) {
				if id == order.second && !edited {
					edited = true
					w.put(file("util"))
					w.put(passageWith(order.second, "ctl.Start"))
				}
			}
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{order.first, order.second} {
				if got := w.links(p); got != nil {
					t.Fatalf("%s links = %v, want none: a.go declares util", p, got)
				}
			}
		})
		t.Run("a competitor created before the mention: "+order.name, func(t *testing.T) {
			w := newLinkWorld(fn(a, "Start", "a.go", "svc"), fn(other, "Other", "o.go", "svc"),
				passageWith(order.first, "Start"), passageWith(order.second, "Other"))
			w.ghosts = map[string][]string{"Start": {b}} // read as absent first
			edited := false
			w.beforeRead = func(id string) {
				if id == order.second && !edited {
					edited = true
					w.put(fn(b, "Start", "b.go", "svc"))
					w.put(passageWith(order.second, "Start"))
				}
			}
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{order.first, order.second} {
				if got := w.links(p); got != nil {
					t.Fatalf("%s links = %v, want none: Start is ambiguous", p, got)
				}
			}
		})
	}
}

// Review round 2 (PR #631, comment 7532506761), finding 1: a reply is complete
// only with its result array and rows that each name an entity.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerRefusesMalformedReplyRows(t *testing.T) {
	const (
		a     = sysSvc + "golang.function.a-go-Start"
		other = sysSvc + "golang.function.o-go-Other"
		p     = sysSvc + "web.chunk.p"
	)
	for name, raw := range map[string]string{
		"an empty row after a valid match": `{"data":{"matches":[{"entity_id":"` + a + `","matched_name":"Start","exact_case":true},{}]},"indexed_revision":100,"producer":"graph-index"}`,
		"a null result array":              `{"data":{"matches":null},"indexed_revision":100,"producer":"graph-index"}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newLinkWorld(fn(a, "Start", "a.go", "svc"), fn(other, "Other", "o.go", "svc"), passageWith(p, "Start", "Other"))
			w.rawReplies = map[string][]byte{"Start": []byte(raw)}
			if err := w.pass(t); err == nil {
				t.Fatal("pass succeeded, want the malformed reply refused")
			}
			if len(w.linkWrites) != 0 {
				t.Fatalf("link writes = %v, want none", w.linkWrites)
			}
		})
	}
	t.Run("a null holder list", func(t *testing.T) {
		w := newLinkWorld(fn(a, "Start", "a.go", "svc"), passageWith(p, "Start"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		w.rawReplies = map[string][]byte{predicateSubject: []byte(`{"data":{"entities":null},"indexed_revision":100,"producer":"graph-index"}`)}
		if err := w.pass(t, "a.go"); err == nil {
			t.Fatal("pass succeeded, want the malformed holder list refused")
		}
	})
}

// Finding 3: `(*T).M` is Go syntax; `T.M` names a method in any language.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerReadsAPointerReceiverAsGoOnly(t *testing.T) {
	const (
		typ    = sysSvc + "java.class.T"
		method = sysSvc + "java.method.T-Run"
		p      = sysSvc + "web.chunk.p"
	)
	for mention, want := range map[string][]string{"(*T).Run": nil, "T.Run": {method}} {
		t.Run(mention, func(t *testing.T) {
			w := newLinkWorld(
				linkCode(typ, "class", "T", "T.java", "", ref(semsourceast.CodeContains, method)),
				linkCode(method, "method", "Run", "T.java", "", ref(semsourceast.CodeReceiver, typ)),
				passageWith(p, mention),
			)
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(p); !slices.Equal(got, want) {
				t.Fatalf("links = %v, want %v", got, want)
			}
		})
	}
}

// Finding 3: qualifiers are judged on the exact state of the file a symbol
// belongs to, for the target and for a competitor alike.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerJudgesQualifiersOnExactScopes(t *testing.T) {
	const (
		fileA = sysSvc + "golang.file.a-go"
		fileB = sysSvc + "golang.file.b-go"
		a     = sysSvc + "golang.function.a-go-Start"
		b     = sysSvc + "golang.function.b-go-Start"
		p     = sysSvc + "web.chunk.p"
	)
	file := func(id, path, pkg, child string) gtypes.EntityState {
		return linkCode(id, "file", path, path, pkg, ref(semsourceast.CodeContains, child))
	}
	sym := func(id, path, parent string) gtypes.EntityState {
		return linkCode(id, "function", "Start", path, "", ref(semsourceast.CodeBelongsTo, parent))
	}
	tests := []struct {
		name    string
		mention string
		listedB string // file b's package in the listing; its exact state is ctl
		want    []string
	}{
		{"the target's listed package is gone", "tools.Start", "tools", nil},
		{"a competitor's file now shares the package", "ctl.Start", "util", nil},
	}
	t.Run("the target's exact package links it", func(t *testing.T) {
		// The listing shows a.go in util, so only its exact read makes ctl.Start
		// match a; Other makes the passage change.
		const other = sysSvc + "golang.function.o-go-Other"
		w := newLinkWorld(file(fileA, "a.go", "ctl", a), sym(a, "a.go", fileA), file(fileB, "b.go", "util", b), sym(b, "b.go", fileB),
			fn(other, "Other", "o.go", "svc"), passageWith(p, "ctl.Start", "Other"))
		w.listView[fileA] = file(fileA, "a.go", "util", a)
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		if got, want := w.links(p), []string{a, other}; !slices.Equal(got, want) {
			t.Fatalf("links = %v, want %v", got, want)
		}
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newLinkWorld(file(fileA, "a.go", "ctl", a), sym(a, "a.go", fileA), file(fileB, "b.go", "ctl", b), sym(b, "b.go", fileB), passageWith(p, tt.mention))
			w.listView[fileB] = file(fileB, "b.go", tt.listedB, b)
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(p); !slices.Equal(got, tt.want) {
				t.Fatalf("links = %v, want %v", got, tt.want)
			}
		})
	}
}

// Finding 5: a link to stale code goes even when the attempt that marked it
// failed, or the holder listing lagged, while the passage stays omitted.
//
// spec: doc-code-links / A link goes away with its passage or its target
func TestStaleTargetCleanupSurvivesAFailedAttempt(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-Start"
		p = sysSvc + "web.chunk.p"
	)
	setup := func(t *testing.T) *linkWorld {
		t.Helper()
		w := newLinkWorld(fn(f, "Start", "a.go", "svc"), passageWith(p, "Start"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		w.omit[p] = true
		w.holderLists = 0
		return w
	}
	t.Run("the link removal conflicts once", func(t *testing.T) {
		w := setup(t)
		republished := false
		w.beforeWrite = func(r projection.ReconcileMutation) {
			if r.Group == graph.GroupLinks && !republished {
				republished = true
				w.put(w.entities[p])
			}
		}
		if err := w.pass(t, "a.go"); err != nil {
			t.Fatal(err)
		}
		if got := w.links(p); got != nil || w.holderLists != 2 {
			t.Fatalf("links = %v after %d holder listings, want none after two", got, w.holderLists)
		}
	})
	for _, code := range []string{gtypes.ErrorCodeRevisionNotReached, gtypes.ErrorCodeIndexNotReady} {
		t.Run("the holder listing is refused once as "+code, func(t *testing.T) {
			w := setup(t)
			w.holderNotReached, w.holderCode = 1, code
			if err := w.pass(t, "a.go"); err != nil {
				t.Fatal(err)
			}
			if got := w.links(p); got != nil || w.holderLists != 2 {
				t.Fatalf("links = %v after %d holder listings, want none after two", got, w.holderLists)
			}
		})
	}
}

// D5 as ruled on PR #631 (comment 7533204263): an attempt observing stale code
// asks for the holders once, and an empty holder array finishes the cleanup.
//
// spec: doc-code-links / A link goes away with its passage or its target
func TestCodeOnlyPassFinishesOnAnEmptyHolderList(t *testing.T) {
	const f = sysSvc + "golang.function.a-go-Start"
	w := newLinkWorld(fn(f, "Start", "a.go", "svc"))
	w.lookupErr = errors.New("must not be asked")
	if err := w.pass(t, "a.go"); err != nil {
		t.Fatal(err)
	}
	if !isMarkedStale(w.entities[f].Triples) || w.holderLists != 1 || len(w.linkWrites) != 0 {
		t.Fatalf("marked = %v, holder listings = %d, link writes = %v, want marked, one listing, no write",
			isMarkedStale(w.entities[f].Triples), w.holderLists, w.linkWrites)
	}
}

// Finding 6: an index row for an entity deleted since costs no budget.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerChargesOnlyFoundEntitiesAgainstMaxEntities(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-Start"
		p = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(fn(f, "Start", "a.go", "svc"), passageWith(p, "Start"))
	w.ghosts = map[string][]string{"Start": {sysSvc + "golang.function.gone-go-Start"}}
	w.maxEntities = 2
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{f}) {
		t.Fatalf("links = %v, want [%s]", got, f)
	}
}

// Finding 7: a cancelled linker returns at once, even with no passage.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stop ends a running staleness pass
func TestLinkerStopsWhenCancelledOnACodeOnlyPass(t *testing.T) {
	code := fn(sysSvc+"golang.function.a-go-Start", "Start", "a.go", "svc")
	w := newLinkWorld(code)
	c := &Component{authority: entityid.Authority{Org: "acme", Platform: "semsource"}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.reconcileDocLinks(ctx, prefixQuerier{client: w}, w, linkInput{entities: []gtypes.EntityState{code}, head: w.rev, budget: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// The approval judge's ruling at 198ad98295c0 (comment 7533425804): a link to
// a file named `Start` is recorded as `Start`, apart from the span `Start`,
// recorded as id//Start; with no such file and one function Start, only the
// identifier links it.
//
// spec: doc-code-links / A passage records the code it names
func TestLinkerKeepsABacktickedFileNameApartFromAnIdentifier(t *testing.T) {
	const (
		startFn = sysSvc + "golang.function.a-go-Start"
		file    = sysSvc + "golang.file.pkg-x-go"
		p       = sysDocs + "web.chunk.p"
	)
	tests := []struct {
		name     string
		mentions []string // as recorded
		want     []string
	}{
		{"the backticked file name alone", []string{"`Start`"}, nil},
		{"the identifier alone", []string{"id//Start"}, []string{startFn}},
		{"both in one passage", []string{"`Start`", "id//Start"}, []string{startFn}},
		{"a retained #620 identifier-shaped value", []string{"Start"}, nil},
		{"a retained #620 path", []string{"pkg/x.go"}, []string{file}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newLinkWorld(fn(startFn, "Start", "a.go", "svc"), linkCode(file, "file", "x.go", "pkg/x.go", "pkg"),
				retainedPassage(p, tt.mentions...))
			if err := w.pass(t); err != nil {
				t.Fatal(err)
			}
			if got := w.links(p); !slices.Equal(got, tt.want) {
				t.Fatalf("links = %v, want %v", got, tt.want)
			}
		})
	}
}

// Round 3, finding 2 (comment 7533965379): a competitor whose file the listing
// omitted is judged on its exact scopes before it can erase a link.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestLinkerKeepsALinkAnOmittedScopeOnlySeemsToTie(t *testing.T) {
	const (
		fileA = sysSvc + "golang.file.a-go"
		fileB = sysSvc + "golang.file.b-go"
		a     = sysSvc + "golang.function.a-go-Start"
		b     = sysSvc + "golang.function.b-go-Start"
		p     = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(
		linkCode(fileA, "file", "a.go", "a.go", "ctl", ref(semsourceast.CodeContains, a)),
		linkCode(a, "function", "Start", "a.go", "", ref(semsourceast.CodeBelongsTo, fileA)),
		linkCode(fileB, "file", "b.go", "b.go", "util", ref(semsourceast.CodeContains, b)),
		linkCode(b, "function", "Start", "b.go", "", ref(semsourceast.CodeBelongsTo, fileB)),
		passageWith(p, "ctl.Start"),
	)
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{a}) {
		t.Fatalf("fixture: links = %v, want [%s]", got, a)
	}
	w.omit[fileB] = true
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{a}) || len(w.names) == 1 {
		t.Fatalf("links = %v after %d lookups, want [%s] kept after a second lookup", got, len(w.names), a)
	}
}

// Round 3, finding 4 (comment 7533965379): stale code first seen in a
// candidate's exact read triggers the holder lookup, and the holder it
// recovers loses its link in the same pass.
//
// spec: doc-code-links / A link goes away with its passage or its target
func TestStaleCodeSeenInAReadTriggersTheHolderLookup(t *testing.T) {
	const (
		stale = sysSvc + "golang.function.t-go-Start"
		other = sysSvc + "golang.function.o-go-Other"
		p     = sysSvc + "web.chunk.p"
		q     = sysSvc + "web.chunk.q"
	)
	w := newLinkWorld(fn(stale, "Start", "t.go", "svc"), fn(other, "Other", "o.go", "svc"), passageWith(p, "Start"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	// Marked by another root's pass, so this pass's marker judge leaves it.
	marked := gtypes.EntityState{ID: stale, Triples: []message.Triple{staleMarkerTriple(stale)}}
	for _, tr := range w.entities[stale].Triples {
		if tr.Predicate == source.EntityLifecycleOwner {
			tr.Object = "another-root"
		}
		marked.Triples = append(marked.Triples, tr)
	}
	w.put(marked)
	// The listing omits the stale target and its holder; q's lookup for Start
	// recovers the target, and Other makes q change.
	w.omit[stale], w.omit[p] = true, true
	w.put(passageWith(q, "Start", "Other"))
	w.holderLists = 0
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); got != nil || w.holderLists != 1 {
		t.Fatalf("p links = %v after %d holder lookups, want none after one", got, w.holderLists)
	}
	if got := w.links(q); !slices.Equal(got, []string{other}) {
		t.Fatalf("q links = %v, want [%s]", got, other)
	}
}

// Round 3, finding 6 (comment 7533965379): Stop interrupts the scans that run
// before any request, graph construction and passage discovery, and the
// candidate scan.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stop ends a running staleness pass
func TestLinkerScansStopWhenCancelled(t *testing.T) {
	code := []gtypes.EntityState{fn(sysSvc+"golang.function.a-go-Start", "Start", "a.go", "svc")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newLinkGraph(ctx, code, nil, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("graph construction: err = %v, want context.Canceled", err)
	}
	g, err := newLinkGraph(context.Background(), code, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	w := newLinkWorld(code...)
	l := &linker{look: prefixQuerier{client: w}, mut: w, g: g, in: linkInput{entities: code, head: w.rev}, prefix: "acme.semsource."}
	if _, err := l.passages(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("passage discovery: err = %v, want context.Canceled", err)
	}
	if err := l.confirm(ctx, mentionRef{name: "Start"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("candidate scan: err = %v, want context.Canceled", err)
	}
}

// The graph-event specialist's R5-1: the attempt's own marker write on a
// linked passage does not restart the attempt; the linker reads a head after
// the markers.
//
// spec: doc-code-links / A link goes away with its passage or its target
func TestMarkingALinkedPassageTakesOneAttempt(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-Start"
		p = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(fn(f, "Start", "a.go", "svc"), passageWith(p, "Start"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	w.listings = 0
	if err := w.pass(t, "docs/guide.md"); err != nil {
		t.Fatal(err)
	}
	if !isMarkedStale(w.entities[p].Triples) {
		t.Fatal("fixture: passage not marked")
	}
	if got := w.links(p); got != nil || w.listings != 1 {
		t.Fatalf("links = %v after %d attempts, want none after one", got, w.listings)
	}
}

// cancelAfter is a context whose Err reports cancellation from its n+1th call
// on, so a test cancels a scan midway with no timing.
type cancelAfter struct {
	context.Context
	n int
}

func (c *cancelAfter) Err() error {
	if c.n <= 0 {
		return context.Canceled
	}
	c.n--
	return nil
}

// The specialist's R5-3: a scan keeps checking past its first step.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stop ends a running staleness pass
func TestLinkerScansStopWhenCancelledMidway(t *testing.T) {
	var many []gtypes.EntityState
	for i := 0; i < 2048; i++ {
		many = append(many, passageWith(fmt.Sprintf("%sweb.chunk.p%04d", sysSvc, i), "Start"))
	}
	if _, err := newLinkGraph(&cancelAfter{Context: context.Background(), n: 1}, many, nil, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("graph construction: err = %v, want context.Canceled at its second check", err)
	}
	g, err := newLinkGraph(context.Background(), many, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	l := &linker{g: g, in: linkInput{entities: many}}
	if _, err := l.passages(&cancelAfter{Context: context.Background(), n: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("passage discovery: err = %v, want context.Canceled at its second check", err)
	}
}

var errHeadRead = errors.New("stream info unavailable")

// Round 4, finding 1a (comment 7534600814): a holder the attempt already read,
// as a candidate titled like the code it names, is still decided, and drops
// its edge to stale code; the named one links the unique replacement.
//
// spec: doc-code-links / A link goes away with its passage or its target
func TestAHolderReadAsACandidateIsStillDecided(t *testing.T) {
	const (
		stale = sysSvc + "golang.function.t-go-Start"
		live  = sysSvc + "golang.function.r-go-Start"
		other = sysSvc + "golang.function.o-go-Other"
		p     = sysSvc + "web.chunk.p" // a passage of a document headed # Start
		q     = sysSvc + "web.chunk.q"
	)
	named := passageWith(p, "Start")
	named.Triples = append(named.Triples, message.Triple{Subject: p, Predicate: source.DcTitle, Object: "Start"})
	w := newLinkWorld(fn(stale, "Start", "t.go", "svc"), fn(other, "Other", "o.go", "svc"), named)
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{stale}) {
		t.Fatalf("fixture: links = %v, want [%s]", got, stale)
	}
	marked := gtypes.EntityState{ID: stale, Triples: []message.Triple{staleMarkerTriple(stale)}}
	for _, tr := range w.entities[stale].Triples {
		if tr.Predicate == source.EntityLifecycleOwner {
			tr.Object = "another-root"
		}
		marked.Triples = append(marked.Triples, tr)
	}
	w.put(marked)
	w.put(fn(live, "Start", "r.go", "svc"))
	// The listing omits the stale target and p; q's lookup for Start returns
	// both, p by its title, and Other makes q change.
	w.omit[stale], w.omit[p] = true, true
	w.put(passageWith(q, "Start", "Other"))
	if err := w.pass(t); err != nil {
		t.Fatal(err)
	}
	if got := w.links(p); !slices.Equal(got, []string{live}) {
		t.Fatalf("p links = %v, want [%s]: the stale edge gone, the replacement linked", got, live)
	}
}

// Round 4, finding 2: cancellation during candidate resolution of the last,
// unchanged passage is returned, not swallowed by its unchanged exit.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stop ends a running staleness pass
func TestLinkerStopsWhileResolvingAnUnchangedPassage(t *testing.T) {
	var states []gtypes.EntityState
	for i := 0; i < 2048; i++ {
		states = append(states, fn(fmt.Sprintf("%sgolang.function.f%04d-go-Start", sysSvc, i), "Start", fmt.Sprintf("f%04d.go", i), "svc"))
	}
	p := passageWith(sysSvc+"web.chunk.p", "Start") // ambiguous, so unchanged
	states = append(states, p)
	g, err := newLinkGraph(context.Background(), states, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	w := newLinkWorld(states...)
	l := &linker{look: prefixQuerier{client: w}, mut: w, g: g, in: linkInput{entities: states, head: w.rev},
		prefix: "acme.semsource.", failed: map[string]error{}}
	// The round's check and the passage's check pass; the scan's first check
	// then reports the cancellation.
	if _, err := l.decide(&cancelAfter{Context: context.Background(), n: 2}, []string{p.ID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("decide = %v, want context.Canceled", err)
	}
	if _, err := l.decide(context.Background(), []string{p.ID}); err != nil {
		t.Fatalf("fixture: an uncancelled decide = %v, want nil", err)
	}
}

// Round 4, finding 3: a failed head read surfaces its own error on the first
// attempt, before any comparison needs the floor, for the read before the
// listing and the one after the markers.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestAFailedHeadReadSurfacesOnTheFirstAttempt(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-Start"
		p = sysSvc + "web.chunk.p"
	)
	t.Run("the read before the listing", func(t *testing.T) {
		w := newLinkWorld(fn(f, "Start", "a.go", "svc"), passageWith(p, "Start"))
		w.headFailOn = 1
		if err := w.pass(t); !errors.Is(err, errHeadRead) || w.listings != 1 {
			t.Fatalf("pass = %v after %d attempts, want the stream error after one", err, w.listings)
		}
	})
	t.Run("the refresh after the markers", func(t *testing.T) {
		w := newLinkWorld(fn(f, "Start", "a.go", "svc"), passageWith(p, "Start"))
		if err := w.pass(t); err != nil {
			t.Fatal(err)
		}
		w.listings, w.headReads, w.headFailOn = 0, 0, 2
		if err := w.pass(t, "a.go"); !errors.Is(err, errHeadRead) || w.listings != 1 {
			t.Fatalf("pass = %v after %d attempts, want the stream error after one", err, w.listings)
		}
	})
}
