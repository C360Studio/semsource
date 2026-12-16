package astsource

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// lastUses is the uses objects of src in the last message client carries for it.
func lastUses(t *testing.T, client *recordingClient, src string) []string {
	t.Helper()
	client.mu.Lock()
	defer client.mu.Unlock()
	var last []string
	for _, m := range client.msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			t.Fatal(err)
		}
		var uses []string
		seen := false
		walkTriples(v, func(s, p string, o any) {
			if s != src {
				return
			}
			seen = true
			if id, ok := o.(string); ok && p == semsourceast.CodeUses {
				uses = append(uses, id)
			}
		})
		if seen {
			last = uses
		}
	}
	slices.Sort(last)
	return last
}

// TestPeerUsesFollowTheOtherRepositorysIndex: a consumer indexed before the
// repository it uses gains its type and constant edges at its next sweep or,
// indexed once, at its re-link, with no source edit; a constant that repository
// then removes loses its user at the next sweep.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestPeerUsesFollowTheOtherRepositorysIndex(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	const typeSrc = "package msg\n\ntype Triple struct{}\n"
	engine := map[string]string{"go.mod": "module example.org/engine\n\ngo 1.22\n",
		"msg/type.go": typeSrc, "msg/const.go": "package msg\n\nconst Invalid = 3\n"}
	goSum := testutil.ServeGoModule(t, "example.org/engine", engine)
	entity := func(system string, typ semsourceast.CodeEntityType, name, rel string) string {
		return semsourceast.NewCodeEntity(peerAuth, "golang", system, typ, name, rel).ID
	}
	user := entity("app", semsourceast.TypeFunction, "Use", "use/use.go")
	triple := entity("engine", semsourceast.TypeStruct, "Triple", "msg/type.go")
	invalid := entity("engine", semsourceast.TypeConst, "Invalid", "msg/const.go")
	both := []string{triple, invalid}
	slices.Sort(both)

	setup := func(t *testing.T) (f *relinkFixture, ca, ce *Component, app, eng *pathWatcher, client *recordingClient, engDir string) {
		f = newRelinkFixture(t)
		appDir := t.TempDir()
		engDir = t.TempDir()
		writeFiles(t, engDir, engine)
		writeFiles(t, appDir, map[string]string{
			"go.mod":     "module example.org/app\n\ngo 1.22\n\nrequire example.org/engine v1.0.0\n",
			"go.sum":     goSum,
			"use/use.go": "package use\n\nimport \"example.org/engine/msg\"\n\nfunc Use() int { _ = msg.Triple{}; return msg.Invalid }\n",
		})
		app = newPeerPath(t, peerAuth, "app", appDir)
		eng = newPeerPath(t, peerAuth, "engine", engDir)
		ca, client = f.component(app)
		ce, _ = f.component(eng)
		seed(t, ca, app)
		f.wait(ca)
		if got := lastUses(t, client, user); len(got) != 0 {
			t.Fatalf("fixture: before the engine's first index Use uses %v", got)
		}
		seed(t, ce, eng)
		return
	}

	t.Run("sweep, then removal", func(t *testing.T) {
		f, ca, ce, app, eng, client, engDir := setup(t)
		reindex(t, ca, app)
		f.wait(ca)
		if got := lastUses(t, client, user); !slices.Equal(got, both) {
			t.Fatalf("after the sweep Use uses %v, want %v", got, both)
		}
		writeFiles(t, engDir, map[string]string{"msg/const.go": "package msg\n"})
		reindex(t, ce, eng)
		reindex(t, ca, app)
		f.wait(ca)
		if got := lastUses(t, client, user); !slices.Equal(got, []string{triple}) {
			t.Fatalf("after the constant's removal Use uses %v, want [%s]", got, triple)
		}
	})

	t.Run("frozen re-link", func(t *testing.T) {
		f, ca, ce, _, _, client, _ := setup(t)
		f.finishSeed(ce)
		f.finishSeed(ca)
		if got := lastUses(t, client, user); !slices.Equal(got, both) {
			t.Fatalf("after the re-link Use uses %v, want %v", got, both)
		}
	})
}

// TestFrozenRelinkLinksAVendoredDependency: a source indexed once, whose
// dependency is vendored, links its type, constant and call to the repository
// that dependency comes from once it is indexed, with the vendored copy in or
// out of the index.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestFrozenRelinkLinksAVendoredDependency(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "")
	const msg = "package msg\n\ntype Triple struct{}\n\nconst Invalid = 3\n\nfunc Plain() {}\n"
	entity := func(system string, typ semsourceast.CodeEntityType, name, rel string) string {
		return semsourceast.NewCodeEntity(peerAuth, "golang", system, typ, name, rel).ID
	}
	user := entity("app", semsourceast.TypeFunction, "Use", "use/use.go")
	wantUses := []string{entity("engine", semsourceast.TypeStruct, "Triple", "msg/msg.go"), entity("engine", semsourceast.TypeConst, "Invalid", "msg/msg.go")}
	slices.Sort(wantUses)
	plain := entity("engine", semsourceast.TypeFunction, "Plain", "msg/msg.go")
	for name, excludes := range map[string]map[string]bool{"copy indexed": {}, "copy excluded": {"vendor": true}} {
		t.Run(name, func(t *testing.T) {
			f := newRelinkFixture(t)
			appDir, engDir := t.TempDir(), t.TempDir()
			writeFiles(t, engDir, map[string]string{"go.mod": "module example.org/engine\n\ngo 1.22\n", "msg/msg.go": msg})
			writeFiles(t, appDir, map[string]string{
				"go.mod":                               "module example.org/app\n\ngo 1.22\n\nrequire example.org/engine v1.0.0\n",
				"vendor/modules.txt":                   "# example.org/engine v1.0.0\n## explicit; go 1.22\nexample.org/engine/msg\n",
				"vendor/example.org/engine/msg/msg.go": msg,
				"use/use.go": "package use\n\nimport \"example.org/engine/msg\"\n\n" +
					"func Use() int { _ = msg.Triple{}; msg.Plain(); return msg.Invalid }\n",
			})
			app := newPeerPath(t, peerAuth, "app", appDir)
			app.excludes = excludes
			eng := newPeerPath(t, peerAuth, "engine", engDir)
			ca, client := f.component(app)
			ce, _ := f.component(eng)
			seed(t, ca, app)
			seed(t, ce, eng)
			f.finishSeed(ce)
			f.wait(ca)
			if got := lastUses(t, client, user); slices.Contains(got, wantUses[0]) {
				t.Fatalf("fixture: the seed already linked to the engine: %v", got)
			}
			f.finishSeed(ca)
			if got := lastUses(t, client, user); !slices.Equal(got, wantUses) {
				t.Errorf("after the re-link Use uses %v, want %v", got, wantUses)
			}
			if got := lastCalls(t, client, user); !slices.Equal(got, []any{plain}) {
				t.Errorf("after the re-link Use calls %v, want [%s]", got, plain)
			}
		})
	}
}

// TestPeerGenericMethodCallsFollowTheOtherRepositorysIndex: a consumer indexed
// before the repository whose generic type it calls gains the call at its next
// sweep or, indexed once, at its re-link, with no source edit; a method that
// repository then removes loses its caller at the next sweep.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestPeerGenericMethodCallsFollowTheOtherRepositorysIndex(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	engine := map[string]string{"go.mod": "module example.org/engine\n\ngo 1.22\n",
		"view/view.go": "package view\n\ntype View[T any] struct{}\n",
		"view/run.go":  "package view\n\nfunc (*View[T]) Run() {}\n"}
	goSum := testutil.ServeGoModule(t, "example.org/engine", engine)
	caller := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "Use", "use/use.go").ID
	want := []any{peerAuth.Org + "." + peerAuth.Platform + ".engine.golang.method.view-run-go-View-Run"}

	// linked keeps the last calls that name an entity, not a raw or external one.
	linked := func(t *testing.T, client *recordingClient) []any {
		return slices.DeleteFunc(slices.Clone(lastCalls(t, client, caller)), func(o any) bool {
			s, _ := o.(string)
			return !strings.Contains(s, ".golang.")
		})
	}
	setup := func(t *testing.T) (f *relinkFixture, ca, ce *Component, app, eng *pathWatcher, client *recordingClient, engDir string) {
		f = newRelinkFixture(t)
		appDir := t.TempDir()
		engDir = t.TempDir()
		writeFiles(t, engDir, engine)
		writeFiles(t, appDir, map[string]string{
			"go.mod":     "module example.org/app\n\ngo 1.22\n\nrequire example.org/engine v1.0.0\n",
			"go.sum":     goSum,
			"use/use.go": "package use\n\nimport \"example.org/engine/view\"\n\nfunc Use(v *view.View[int]) { v.Run() }\n",
		})
		app = newPeerPath(t, peerAuth, "app", appDir)
		eng = newPeerPath(t, peerAuth, "engine", engDir)
		ca, client = f.component(app)
		ce, _ = f.component(eng)
		seed(t, ca, app)
		f.wait(ca)
		if got := linked(t, client); len(got) != 0 {
			t.Fatalf("fixture: before the engine's first index Use calls %v", got)
		}
		seed(t, ce, eng)
		return
	}

	t.Run("sweep, then removal", func(t *testing.T) {
		f, ca, ce, app, eng, client, engDir := setup(t)
		reindex(t, ca, app)
		f.wait(ca)
		if got := linked(t, client); !slices.Equal(got, want) {
			t.Fatalf("after the sweep Use calls %v, want %v", got, want)
		}
		writeFiles(t, engDir, map[string]string{"view/run.go": "package view\n"})
		reindex(t, ce, eng)
		before := msgCount(client)
		reindex(t, ca, app)
		f.wait(ca)
		if msgCount(client) == before {
			t.Fatal("the sweep after the method's removal republished nothing")
		}
		if got := linked(t, client); len(got) != 0 {
			t.Fatalf("after the method's removal Use calls %v, want none", got)
		}
	})

	t.Run("frozen re-link", func(t *testing.T) {
		f, ca, ce, _, _, client, _ := setup(t)
		f.finishSeed(ce)
		f.finishSeed(ca)
		if got := linked(t, client); !slices.Equal(got, want) {
			t.Fatalf("after the re-link Use calls %v, want %v", got, want)
		}
	})
}
