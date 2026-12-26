package cfgfile_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// manifestStates splits one manifest's states into its manifest entity and
// the rest, failing unless there is exactly one manifest entity.
func manifestStates(t *testing.T, states []*handler.EntityState) (*handler.EntityState, []*handler.EntityState) {
	t.Helper()
	var manifest *handler.EntityState
	var rest []*handler.EntityState
	for _, s := range states {
		if strings.Contains(s.ID, ".config.manifest.") {
			if manifest != nil {
				t.Fatalf("two manifest entities: %s and %s", manifest.ID, s.ID)
			}
			manifest = s
			continue
		}
		rest = append(rest, s)
	}
	if manifest == nil {
		t.Fatal("no manifest entity")
	}
	return manifest, rest
}

// Every successful parse publishes one manifest entity, named by the file's
// path alone, that declares exactly the other states of that parse; it and
// the module/package/project root are flagged for a reconciled first publish,
// and nothing else is (#421 D1, D4, D5).
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
// spec: entity-publish-integrity / A watched cfgfile manifest root reconciles its first publish after a start
func TestIngestEntityStates_ManifestEntityDeclaresTheParse(t *testing.T) {
	for _, tc := range []struct {
		name, file, before, after string
		// idTail is the manifest entity's pinned ID tail: slug(file
		// name)-sha256(relative path)[:8], computed outside the code.
		idTail string
		// root names the flagged root's ID part; "" for a Dockerfile.
		root string
		// states is the number of states the "after" content parses into.
		states int
	}{
		{"go", "go.mod",
			"module example.com/a\n\ngo 1.23\n\nrequire github.com/a/b v1.2.0\n",
			"module example.com/renamed\n\ngo 1.23\n\nrequire (\n\tgithub.com/a/b v1.2.0\n\tgithub.com/c/d v1.0.0\n)\n",
			"go-mod-33ef32bf", ".config.gomod.", 3},
		{"npm", "package.json",
			`{"name":"old-app","version":"1.0.0","dependencies":{"left-pad":"1.0.0","chalk":"5.0.0"}}`,
			`{"name":"new-app","version":"1.0.0","dependencies":{"chalk":"5.0.0"}}`,
			"package-json-7ae45ad1", ".config.package.", 2},
		{"maven", "pom.xml",
			`<project><groupId>g</groupId><artifactId>a</artifactId><version>1</version></project>`,
			`<project><groupId>g</groupId><artifactId>b</artifactId><version>1</version><modules><module>core</module></modules><dependencies><dependency><groupId>junit</groupId><artifactId>junit</artifactId><version>4.13.2</version></dependency></dependencies></project>`,
			"pom-xml-9c5fb3d1", ".config.project.", 3},
		{"gradle", "build.gradle",
			"dependencies {\n    implementation 'org.slf4j:slf4j-api:2.0.8'\n}\n",
			"dependencies {\n    implementation 'org.slf4j:slf4j-api:2.0.8'\n    testImplementation 'junit:junit:4.13.2'\n}\n",
			"build-gradle-49a96e7e", ".config.project.", 3},
		{"docker", "Dockerfile",
			"FROM node:20 AS build\nFROM nginx:1.27\n",
			"FROM golang:1.23 AS build\nFROM nginx:1.27\n",
			"dockerfile-dd2c0eb6", "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, map[string]string{tc.file: tc.before})
			before, _ := manifestStates(t, ingestTree(t, root))

			writeTree(t, root, map[string]string{tc.file: tc.after})
			manifest, rest := manifestStates(t, ingestTree(t, root))

			if manifest.ID != before.ID {
				t.Errorf("the edit changed the manifest entity's ID: %s -> %s", before.ID, manifest.ID)
			}
			if !strings.HasSuffix(manifest.ID, ".config.manifest."+tc.idTail) {
				t.Errorf("manifest ID = %s, want one ending .config.manifest.%s", manifest.ID, tc.idTail)
			}
			if len(rest) != tc.states {
				t.Fatalf("parse produced %d other states, want %d", len(rest), tc.states)
			}
			var want []any
			for _, s := range rest {
				want = append(want, s.ID)
				flagged := tc.root != "" && strings.Contains(s.ID, tc.root)
				if s.ReconcileFirstPublish != flagged {
					t.Errorf("%s ReconcileFirstPublish = %v, want %v", s.ID, s.ReconcileFirstPublish, flagged)
				}
			}
			got := tripleValues(manifest, source.ConfigDeclares)
			slices.SortFunc(got, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
			slices.SortFunc(want, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
			if !slices.Equal(got, want) {
				t.Errorf("manifest declares %v, want %v", got, want)
			}
			if !manifest.ReconcileFirstPublish {
				t.Error("the manifest entity is not flagged for a reconciled first publish")
			}
			if title := tripleValues(manifest, source.DcTitle); !slices.Equal(title, []any{tc.file}) {
				t.Errorf("manifest title = %v, want [%s]", title, tc.file)
			}
		})
	}
}

// A go.mod with no requirement left still publishes its manifest entity,
// declaring only the module; a manifest that fails to parse publishes
// nothing, so it is no evidence (#421 D1).
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
func TestIngestEntityStates_EmptyAndFailedParses(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"go.mod": "module example.com/a\n\ngo 1.23\n"})
	manifest, rest := manifestStates(t, ingestTree(t, root))
	if len(rest) != 1 || !strings.Contains(rest[0].ID, ".config.gomod.") {
		t.Fatalf("emptied go.mod parsed into %d other states, want only the module", len(rest))
	}
	if got := tripleValues(manifest, source.ConfigDeclares); !slices.Equal(got, []any{rest[0].ID}) {
		t.Errorf("manifest declares %v, want only the module %s", got, rest[0].ID)
	}

	broken := t.TempDir()
	writeTree(t, broken, map[string]string{"package.json": `{"name": "web", "dependencies": {`})
	if states := ingestTree(t, broken); len(states) != 0 {
		t.Errorf("an unparsable package.json produced %d states, want none", len(states))
	}
}

// A comment-only edit of a go.mod's require block leaves the module's
// requires edges and the manifest entity's listing as they were; a real
// removal, the positive control, drops the requirement from both (#421,
// review round 1 on PR #886).
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
func TestIngestEntityStates_CommentOnlyGoModEditKeepsTheListing(t *testing.T) {
	const plain = "module example.com/a\n\ngo 1.23\n\nrequire (\n\tgithub.com/a/b v1.0.0\n\tgithub.com/c/d v1.0.0 // indirect\n)\n"
	const commented = "module example.com/a\n\ngo 1.23\n\nrequire ( // direct dependencies\n\tgithub.com/a/b v1.0.0 // pinned\n\tgithub.com/c/d v1.0.0 // indirect\n) // end of requires\n"
	const removed = "module example.com/a\n\ngo 1.23\n\nrequire ( // direct dependencies\n\tgithub.com/c/d v1.0.0 // indirect\n) // end of requires\n"
	root := t.TempDir()
	edges := func(content string) (requires, declares []any) {
		t.Helper()
		writeTree(t, root, map[string]string{"go.mod": content})
		states := ingestTree(t, root)
		manifest, rest := manifestStates(t, states)
		for _, s := range rest {
			requires = append(requires, tripleValues(s, source.ConfigRequires)...)
		}
		declares = tripleValues(manifest, source.ConfigDeclares)
		sortAny := func(v []any) {
			slices.SortFunc(v, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		}
		sortAny(requires)
		sortAny(declares)
		return requires, declares
	}
	plainReq, plainDecl := edges(plain)
	if len(plainReq) != 2 || len(plainDecl) != 3 {
		t.Fatalf("plain go.mod: %d requires, %d declares; want 2 and 3 (module + 2 deps)", len(plainReq), len(plainDecl))
	}
	commentReq, commentDecl := edges(commented)
	if !slices.Equal(commentReq, plainReq) || !slices.Equal(commentDecl, plainDecl) {
		t.Errorf("comment-only edit changed the listing: requires %v -> %v, declares %v -> %v", plainReq, commentReq, plainDecl, commentDecl)
	}
	removedReq, removedDecl := edges(removed)
	if len(removedReq) != 1 || len(removedDecl) != 2 {
		t.Errorf("real removal: %d requires, %d declares; want 1 and 2", len(removedReq), len(removedDecl))
	}
}
