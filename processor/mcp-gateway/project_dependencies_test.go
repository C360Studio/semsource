package mcpgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	semtypes "github.com/c360studio/semengine/pkg/types"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler/cfgfile"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// configDir is a config source rooted at one directory.
type configDir struct{ path string }

func (c configDir) GetType() string             { return "config" }
func (c configDir) GetPath() string             { return c.path }
func (c configDir) GetPaths() []string          { return nil }
func (c configDir) GetURL() string              { return "" }
func (c configDir) GetBranch() string           { return "" }
func (c configDir) IsWatchEnabled() bool        { return false }
func (c configDir) GetKeyframeMode() string     { return "" }
func (c configDir) GetKeyframeInterval() string { return "" }
func (c configDir) GetSceneThreshold() float64  { return 0 }

// configGraph answers the listing and the batch read over stored entities, as
// graph-ingest does.
type configGraph struct {
	t        *testing.T
	entities map[string]gtypes.EntityState
	// fail refuses a subject; cutType leaves a cursor on that type's listing.
	fail, cutType string
	missing       string // an ID the batch read reports missing
	requests      []string
}

// indexed stores what the config handler records for each repository's files,
// named "<repository>/<path>".
func indexed(t *testing.T, files map[string]string) *configGraph {
	t.Helper()
	root, g := t.TempDir(), &configGraph{t: t, entities: map[string]gtypes.EntityState{}}
	repositories := map[string]bool{}
	for name, content := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		repository, _, _ := strings.Cut(name, "/")
		repositories[repository] = true
	}
	for repository := range repositories {
		states, err := cfgfile.New(&cfgfile.Config{Project: repository}).IngestEntityStates(t.Context(),
			configDir{filepath.Join(root, repository)}, entityid.Authority{Org: "acme", Platform: "semsource"})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range states {
			g.entities[s.ID] = gtypes.EntityState{ID: s.ID, Triples: s.Triples}
		}
	}
	return g
}

// one returns the only stored entity of a type with that title.
func (g *configGraph) one(entityType, title string) gtypes.EntityState {
	g.t.Helper()
	var found []gtypes.EntityState
	for _, e := range g.entities {
		if entityTypeSegment(e.ID) == entityType && entityTitle(e) == title {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		g.t.Fatalf("%d %s entities are titled %q, want 1", len(found), entityType, title)
	}
	return found[0]
}

// without drops e's edges to id.
func (g *configGraph) without(e gtypes.EntityState, id string) {
	e.Triples = slices.DeleteFunc(slices.Clone(e.Triples), func(t message.Triple) bool { return t.Object == any(id) })
	g.entities[e.ID] = e
}

func (g *configGraph) request(_ context.Context, subject string, data []byte) ([]byte, error) {
	g.requests = append(g.requests, subject)
	if subject == g.fail {
		return nil, errors.New("no responders")
	}
	switch subject {
	case prefixSubject:
		var req gtypes.PrefixQueryRequest
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, err
		}
		reply := gtypes.PrefixQueryResponse{Entities: []gtypes.EntityState{}}
		for id, e := range g.entities {
			if ok, err := semtypes.MatchEntityIDPattern(req.Pattern, id); err != nil {
				return nil, err
			} else if ok {
				reply.Entities = append(reply.Entities, e)
			}
		}
		if g.cutType != "" && strings.Contains(req.Pattern, "."+g.cutType+".") {
			for n := len(reply.Entities); n < req.Limit; n++ {
				id := fmt.Sprintf("acme.semsource.big.config.%s.filler-%d", g.cutType, n)
				reply.Entities = append(reply.Entities, gtypes.EntityState{ID: id})
			}
			reply.NextCursor = "more"
		}
		return json.Marshal(reply)
	case batchSubject:
		var req gtypes.EntityBatchRequest
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, err
		}
		var reply gtypes.EntityBatchResponse
		for _, id := range req.IDs {
			if e, ok := g.entities[id]; ok && id != g.missing {
				reply.Entities = append(reply.Entities, e)
			} else {
				reply.Missing = append(reply.Missing, gtypes.MissingEntity{ID: id, Reason: gtypes.MissingNotFound})
			}
		}
		return json.Marshal(reply)
	}
	return nil, fmt.Errorf("unexpected request to %s", subject)
}

func (g *configGraph) call(asked string) *mcp.CallToolResult {
	g.t.Helper()
	c := newTestComponent(nil)
	c.requestFn = g.request
	return callTool(g.t, connect(g.t, c), "graph_search", map[string]any{"dependencies_of": asked})
}

// answer is the decoded reply of a call that must succeed.
func (g *configGraph) answer(asked string) dependenciesResult {
	g.t.Helper()
	res := g.call(asked)
	text := resultText(g.t, res)
	var out dependenciesResult
	if res.IsError || json.Unmarshal([]byte(text), &out) != nil {
		g.t.Fatalf("dependencies_of %q failed: %s", asked, text)
	}
	return out
}

// refused is the error text of a call that must fail without a list.
func (g *configGraph) refused(asked string) string {
	g.t.Helper()
	res := g.call(asked)
	text := res.Content[0].(*mcp.TextContent).Text
	if !res.IsError || strings.Contains(text, `"projects"`) || strings.Contains(text, `"total"`) {
		g.t.Fatalf("dependencies_of %q = %s, want a tool error without a list", asked, text)
	}
	return text
}

// said renders an answer as "repository path: name@version(scope) ..." lines.
func said(r dependenciesResult) []string {
	out := []string{}
	for _, p := range r.Projects {
		line := p.Repository + " " + p.DeclaredIn + ":"
		for _, d := range p.Dependencies {
			line += " " + d.Name + "@" + d.Version + "(" + d.Scope + ")"
		}
		out = append(out, line)
	}
	return out
}

const (
	h2Gradle = "dependencies {\n  implementation 'com.h2database:h2-mvstore:1.4.200'\n}\n"
	pomAPI   = `<project><groupId>com.acme</groupId><artifactId>api</artifactId><version>1</version><dependencies>` +
		`<dependency><groupId>junit</groupId><artifactId>junit</artifactId><version>4.13</version><scope>test</scope></dependency>` +
		`</dependencies></project>`
	pomParent = `<project><groupId>com.acme</groupId><artifactId>parent</artifactId><version>1</version><packaging>pom</packaging>` +
		`<modules><module>api</module></modules></project>`
	goApp = "module github.com/acme/app/v2\n\ngo 1.27\n\nrequire github.com/google/uuid v1.6.0\n"
)

// spec: graphrag-access / A project's declared dependencies are listed on request
func TestDependenciesOfListsAProjectByNamePathOrID(t *testing.T) {
	g := indexed(t, map[string]string{
		"osh/h2/build.gradle":    h2Gradle,
		"osh/common.gradle":      "subprojects { dependencies {\n  testImplementation 'xmlunit:xmlunit:1.6'\n} }\n",
		"osh/Dockerfile":         "FROM golang:1.27\n",
		"svc/go.mod":             goApp,
		"web/ui/package.json":    `{"name":"@acme/ui","dependencies":{"svelte":"^5.0.0"},"devDependencies":{"vite":"^7.0.0"}}`,
		"web/tools/package.json": `{"dependencies":{"yargs":"^17.0.0"}}`,
		"java/pom.xml":           pomParent,
		"java/api/pom.xml":       pomAPI,
	})
	h2 := []string{"osh h2/build.gradle: com.h2database:h2-mvstore@1.4.200(implementation)"}
	app := []string{"svc go.mod: github.com/google/uuid@v1.6.0()"}
	ui := []string{"web ui/package.json: svelte@^5.0.0() vite@^7.0.0(dev)"}
	api := []string{"java api/pom.xml: junit:junit@4.13(test)"}
	for asked, want := range map[string][]string{
		"h2": h2, " H2 ": h2, "h2/build.gradle": h2, g.one("project", "h2").ID: h2,
		"app": app, "github.com/acme/app/v2": app, "v2": {},
		"ui": ui, "@acme/UI": ui, "tools/package.json": {"web tools/package.json: yargs@^17.0.0()"},
		"api": api, "com.acme:api": api, "parent": {"java pom.xml:"},
		// Not projects, and no part of a name is an answer.
		"common.gradle": {}, "Dockerfile": {}, "golang": {}, "h": {}, "acme": {}, "github.com/google/uuid": {},
		g.one("dependency", "svelte").ID: {},
	} {
		if got := said(g.answer(asked)); !slices.Equal(got, want) {
			t.Errorf("dependencies_of %q = %q, want %q", asked, got, want)
		}
	}
	if slices.Contains(g.requests, searchSubject) {
		t.Error("dependencies_of ran a search")
	}
	p := g.answer("h2").Projects[0]
	if p.Project != "h2" || p.Kind != "gradle" || p.ID != g.one("project", "h2").ID || p.Total != 1 || p.Shown != 1 {
		t.Errorf("project = %+v, want h2, gradle, its full ID and 1 of 1", p)
	}
}

// spec: graphrag-access / A project's declared dependencies are listed on request
func TestDependenciesOfListsASharedNameInEveryRepository(t *testing.T) {
	g := indexed(t, map[string]string{
		"two/core/build.gradle": "dependencies {\n  api 'org.b:b:2'\n}\n",
		"one/core/build.gradle": "dependencies {\n  api 'org.a:a:1'\n}\n",
	})
	want := []string{"one core/build.gradle: org.a:a@1(api)", "two core/build.gradle: org.b:b@2(api)"}
	if got := g.answer("core"); !slices.Equal(said(got), want) || got.ProjectsMatched != 2 {
		t.Errorf("core = %q of %d, want %q of 2", said(got), got.ProjectsMatched, want)
	}
}

// A classifier tells two artifacts of one name apart, and a dependency declared
// twice shows both values.
// spec: graphrag-access / A project's declared dependencies are listed on request
func TestDependenciesOfKeepsStoredQualifiers(t *testing.T) {
	g := indexed(t, map[string]string{"r/gl/build.gradle": "dependencies {\n  api 'org.lwjgl:lwjgl:3.3.1'\n" +
		"  runtimeOnly 'org.lwjgl:lwjgl:3.3.1:natives-linux'\n  testImplementation 'org.lwjgl:lwjgl:3.3.2'\n}\n"})
	got := g.answer("gl").Projects[0].Dependencies
	want := []dependencyRow{
		{Name: "org.lwjgl:lwjgl", Version: "3.3.1 | 3.3.2", Scope: "api | testImplementation"},
		{Name: "org.lwjgl:lwjgl", Version: "3.3.1", Scope: "runtimeOnly", Classifier: "natives-linux"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %+v, want %+v", got, want)
	}
}

// packageJSON declares n dependencies, d000 on.
func packageJSON(name string, n int) string {
	deps := make([]string, n)
	for i := range deps {
		deps[i] = fmt.Sprintf(`"d%03d":"1"`, i)
	}
	return fmt.Sprintf(`{"name":%q,"dependencies":{%s}}`, name, strings.Join(deps, ","))
}

// The limits hold over the whole reply, and every count is the uncut one. 250
// dependencies also need two batch reads.
// spec: graphrag-access / A dependency list says what it leaves out
func TestDependenciesOfSaysWhatItCut(t *testing.T) {
	long := indexed(t, map[string]string{"web/package.json": packageJSON("site", 250)}).answer("site").Projects[0]
	if long.Total != 250 || long.Shown != 100 || len(long.Dependencies) != 100 ||
		long.Dependencies[0].Name != "d000" || long.Dependencies[99].Name != "d099" {
		t.Errorf("total=%d shown=%d rows=%d, want 250, 100 and d000 to d099", long.Total, long.Shown, len(long.Dependencies))
	}

	files := map[string]string{}
	for i := range 12 {
		files[fmt.Sprintf("r%02d/package.json", i)] = packageJSON("site", 30)
	}
	many := indexed(t, files).answer("site")
	var shown []int
	for _, p := range many.Projects {
		if p.Total != 30 || p.Shown != len(p.Dependencies) || p.Dependencies == nil {
			t.Errorf("%s: total=%d shown=%d rows=%d, want 30 and matching counts", p.Repository, p.Total, p.Shown, len(p.Dependencies))
		}
		shown = append(shown, p.Shown)
	}
	if want := []int{30, 30, 30, 10, 0, 0, 0, 0, 0, 0}; many.ProjectsMatched != 12 || !slices.Equal(shown, want) {
		t.Errorf("matched=%d shown=%v, want 12 and %v", many.ProjectsMatched, shown, want)
	}
	if n := strings.Count(many.Note, "npm:"); n != 1 {
		t.Errorf("the npm limits are said %d times, want once: %s", n, many.Note)
	}
}

// spec: graphrag-access / A dependency list says what it leaves out
func TestDependenciesOfCountsGoIndirects(t *testing.T) {
	p := indexed(t, map[string]string{"r/go.mod": "module m.org/app\n\ngo 1.27\n\nrequire (\n\ta.org/a v1.0.0\n\tb.org/b v1.0.0\n" +
		"\tc.org/c v1.0.0 // indirect\n\td.org/d v1.0.0 // indirect\n\te.org/e v1.0.0 // indirect\n)\n"}).answer("app").Projects[0]
	if p.Total != 2 || p.Shown != 2 || p.Indirect != 3 || p.Dependencies[0].Name != "a.org/a" || p.Dependencies[1].Name != "b.org/b" {
		t.Errorf("answer = %+v, want a and b, total 2 and indirect 3", p)
	}
}

// spec: graphrag-access / A dependency list says what it leaves out
// spec: graphrag-access / An unknown project and an empty one answer differently
func TestDependenciesOfStatesItsReadersLimits(t *testing.T) {
	g := indexed(t, map[string]string{
		"r/lib/build.gradle": "dependencies {\n  api project(':core')\n  api 'com.google.guava:guava:33.0.0-jre'\n}\n",
		"r/lib/go.mod":       "module m.org/lib\n\ngo 1.27\n",
		"r/lib/package.json": `{"name":"lib"}`,
		"r/lib/pom.xml":      `<project><groupId>g</groupId><artifactId>lib</artifactId><version>1</version></project>`,
	})
	out := g.answer("lib")
	if out.ProjectsMatched != 4 || said(out)[0] != "r lib/build.gradle: com.google.guava:guava@33.0.0-jre(api)" {
		t.Fatalf("answer = %q, want four projects, guava alone under Gradle", said(out))
	}
	for _, part := range []string{"Indexed declarations only. Ingest may be incomplete.", "other modules of the build", "version-catalog entries",
		"applied scripts", "replace and exclude", "only dependencies and devDependencies", "parent and dependencyManagement"} {
		if strings.Count(out.Note, part) != 1 {
			t.Errorf("the note does not say %q once: %s", part, out.Note)
		}
	}
	if gradleOnly := g.answer("lib/build.gradle").Note; strings.Contains(gradleOnly, "npm") {
		t.Errorf("a Gradle answer states another kind's limits: %s", gradleOnly)
	}
}

// Every read that may be short fails the call: a list that looks whole would
// be a wrong answer.
// spec: graphrag-access / A dependency list says what it leaves out
// spec: graphrag-access / A project's declared dependencies are listed on request
func TestDependenciesOfFailsOnAnIncompleteRead(t *testing.T) {
	files := map[string]string{"r/go.mod": "module m.org/app\n\ngo 1.27\n\nrequire (\n\ta.org/a v1.0.0\n\tb.org/b v1.0.0\n)\n"}
	for name, tc := range map[string]struct {
		breaks func(*configGraph)
		says   string
	}{
		"listing fails": {func(g *configGraph) { g.fail = prefixSubject }, "no responders"},
		"batch fails":   {func(g *configGraph) { g.fail = batchSubject }, "no responders"},
		"manifests cut": {func(g *configGraph) { g.cutType = "manifest" }, "more than 5000"},
		"projects cut":  {func(g *configGraph) { g.cutType = "gomod" }, "more than 5000"},
		"target missing": {func(g *configGraph) { g.missing = g.one("dependency", "b.org/b").ID },
			"could not be read"},
		"declared without its project edge": {func(g *configGraph) {
			g.without(g.one("gomod", "m.org/app"), g.one("dependency", "b.org/b").ID)
		}, "does not name yet"},
	} {
		t.Run(name, func(t *testing.T) {
			g := indexed(t, files)
			tc.breaks(g)
			if text := g.refused("app"); !strings.Contains(text, tc.says) {
				t.Errorf("error = %s, want it to say %q", text, tc.says)
			}
		})
	}
}

// The manifest's list decides what is current, whatever an earlier project edge
// or a marker not yet cleared says.
// spec: graphrag-access / An unknown project and an empty one answer differently
func TestDependenciesOfFollowsTheManifest(t *testing.T) {
	one := map[string]string{"r/go.mod": "module m.org/app\n\ngo 1.27\n\nrequire a.org/a v1.0.0\n"}

	t.Run("a dependency put back is listed while still marked stale", func(t *testing.T) {
		g := indexed(t, one)
		dep := markedStale(g.one("dependency", "a.org/a"))
		g.entities[dep.ID] = dep
		if got := said(g.answer("app")); !slices.Equal(got, []string{"r go.mod: a.org/a@v1.0.0()"}) {
			t.Errorf("answer = %q, want a.org/a", got)
		}
	})
	t.Run("an edge the manifest no longer declares is left out", func(t *testing.T) {
		g := indexed(t, one)
		g.without(g.one("manifest", "go.mod"), g.one("dependency", "a.org/a").ID)
		p := g.answer("app").Projects[0]
		if p.Total != 0 || p.Shown != 0 || p.Dependencies == nil || p.Note != "No direct dependencies recorded." {
			t.Errorf("answer = %+v, want an empty project that says so", p)
		}
	})
	t.Run("a removed dependency is not listed", func(t *testing.T) {
		g := indexed(t, map[string]string{"r/go.mod": "module m.org/app\n\ngo 1.27\n\nrequire (\n\ta.org/a v1.0.0\n\tb.org/b v1.0.0\n)\n"})
		dep := markedStale(g.one("dependency", "b.org/b"))
		g.entities[dep.ID] = dep
		g.without(g.one("manifest", "go.mod"), dep.ID)
		g.without(g.one("gomod", "m.org/app"), dep.ID)
		if got := said(g.answer("app")); !slices.Equal(got, []string{"r go.mod: a.org/a@v1.0.0()"}) {
			t.Errorf("answer = %q, want a.org/a alone", got)
		}
	})
	for _, entityType := range []string{"gomod", "manifest"} {
		t.Run("a stale "+entityType+" is no project", func(t *testing.T) {
			g := indexed(t, one)
			title := map[string]string{"gomod": "m.org/app", "manifest": "go.mod"}[entityType]
			e := markedStale(g.one(entityType, title))
			g.entities[e.ID] = e
			if got := g.answer("app"); len(got.Projects) != 0 {
				t.Errorf("answer = %q, want no project", said(got))
			}
		})
	}
}

// spec: graphrag-access / An unknown project and an empty one answer differently
func TestDependenciesOfSaysAMissIsOfThisRead(t *testing.T) {
	g := indexed(t, map[string]string{"r/sensorhub-core/build.gradle": h2Gradle})
	// The manifest is published last, so during ingest a project can be alone.
	g.entities["acme.semsource.r.config.project.late"] = entityWithTriples("acme.semsource.r.config.project.late", source.DcTitle, "late")
	for _, asked := range []string{"sensorhub", "late"} {
		text := resultText(t, g.call(asked))
		want := `{"projects":[],"projects_matched":0,"note":"Indexed declarations only. Ingest may be incomplete. No matching project found in this read."}`
		if text != want {
			t.Errorf("dependencies_of %q = %s, want %s", asked, text, want)
		}
	}
}
