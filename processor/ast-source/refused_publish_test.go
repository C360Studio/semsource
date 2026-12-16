package astsource

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// TestReindex_FileWithARefusedSendIsOfferedAgain — #460: a publisher with no
// room left refuses one Send, in the seed or on a watch edit. The file is not
// touched again, and the next reindex still publishes every entity of it, and
// of no other file; the reindex after that publishes nothing.
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestReindex_FileWithARefusedSendIsOfferedAgain(t *testing.T) {
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	method := func(recv string) string {
		return semsourceast.NewScopedCodeEntity(auth, "golang", "proj", semsourceast.TypeMethod, []string{recv}, "Run", "dep/types.go").ID
	}
	strct := func(name string) string {
		return semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeStruct, name, "dep/types.go").ID
	}
	// dep/types.go is the last file of the walk: its file entity and the four
	// symbols newGoFixture declares in it.
	file := "acme.test.proj.golang.file.dep-types-go"
	want := []string{file, strct("A"), strct("B"), method("A"), method("B")}
	slices.Sort(want)

	for _, tc := range []struct {
		name     string
		admitted int // entities of dep/types.go admitted before the refusal
		watch    bool
	}{
		{"seed refuses the file's first entity", 0, false},
		{"seed refuses the file's last entity", 4, false},
		{"watch edit refuses the file's first entity", 0, true},
		{"watch edit refuses the file's last entity", 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dry := newGoFixture(t)
			dry.seed()
			all := dry.payloadIDs()
			if got := slices.Sorted(slices.Values(all[len(all)-5:])); !slices.Equal(got, want) {
				t.Fatalf("the seed ends with %v, want dep/types.go's %v", got, want)
			}

			f := newGoFixture(t)
			room := len(all) - 5 + tc.admitted
			if tc.watch {
				f.seed()
				f.write("dep/types.go", "package dep\n\ntype A struct{}\nfunc (*A) Run() {}\ntype B struct{}\nfunc (*B) Run() {}\n")
				room = tc.admitted
			}
			healthy := f.c.publisher
			refusing := f.fullAfter(room)
			f.c.publisher = refusing
			if tc.watch {
				f.watchModify("dep/types.go")
			} else if _, err := f.c.seedPath(f.ctx, f.pw); err != nil {
				t.Fatal(err)
			}
			if got := refusing.Dropped(); got != 1 {
				t.Fatalf("%d sends were refused, want 1", got)
			}

			f.c.publisher = healthy
			f.reset()
			f.reindex()
			if got := slices.Sorted(slices.Values(f.payloadIDs())); !slices.Equal(got, want) {
				t.Errorf("the next reindex published %v, want %v", got, want)
			}
			f.reset()
			f.reindex()
			if got := f.payloadIDs(); len(got) != 0 {
				t.Errorf("once admitted, the file was published again: %v", got)
			}
		})
	}
}

// fullAfter returns a publisher that admits room entities and refuses the
// next: it is never started, so nothing drains. Room 0 uses a filled buffer,
// as a buffer has capacity for at least one.
func (f *foldFixture) fullAfter(room int) *entitypub.Publisher {
	f.t.Helper()
	pub, err := entitypub.New(f.client, f.c.logger,
		entitypub.WithCapacity(max(room, 1)), entitypub.WithSendTimeout(200*time.Millisecond))
	if err != nil {
		f.t.Fatal(err)
	}
	if room == 0 {
		filler := semsourceast.NewCodeEntity(f.c.authority, "golang", "proj", semsourceast.TypeFunction, "Filler", "filler.go")
		payload, err := payloadFromASTState(filler.EntityState(), nil)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := pub.Send(context.Background(), payload); err != nil {
			f.t.Fatal(err)
		}
	}
	return pub
}
