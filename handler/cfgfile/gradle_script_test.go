package cfgfile_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cfgfile "github.com/c360studio/semsource/handler/cfgfile"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// oshRoot is osh-core's root at 235c0eab, cut to the lines that declare:
// build.gradle applies two scripts and declares nothing external itself.
var oshRoot = map[string]string{
	"build.gradle": "apply from: 'common.gradle'\napply from: 'release.gradle'\n\n" +
		"dependencies {\n  project.subprojects.each {\n    p -> implementation p\n  }\n}\n",
	"common.gradle": "buildscript {\n  dependencies {\n    classpath \"biz.aQute.bnd:biz.aQute.bnd.gradle:6.1.0\"\n  }\n}\n" +
		"subprojects {\n  dependencies {\n    testImplementation 'junit:junit:4.13'\n    testImplementation 'xmlunit:xmlunit:1.6'\n  }\n}\n",
	"release.gradle": "buildscript {\n    dependencies {\n      classpath 'org.ajoberstar:gradle-git:1.6.0'\n" +
		"      classpath 'org.sonarsource.scanner.gradle:sonarqube-gradle-plugin:2.2.1'\n" +
		"      classpath 'org.kohsuke:github-api:1.132'\n    }\n}\n",
	"settings.gradle": "buildscript {\n  dependencies {\n    classpath 'org.acme:settings-plugin:1.0'\n  }\n}\n",
}

// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
func TestIngestEntityStates_AppliedGradleScripts(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, oshRoot)
	states := ingestTree(t, root)

	for name, want := range map[string]struct{ version, configuration string }{
		"biz.aQute.bnd:biz.aQute.bnd.gradle": {"6.1.0", "classpath"},
		"junit:junit":                        {"4.13", "testImplementation"},
		"xmlunit:xmlunit":                    {"1.6", "testImplementation"},
		"org.ajoberstar:gradle-git":          {"1.6.0", "classpath"},
		"org.sonarsource.scanner.gradle:sonarqube-gradle-plugin": {"2.2.1", "classpath"},
		"org.kohsuke:github-api":                                 {"1.132", "classpath"},
	} {
		got := statesTitled(states, "dependency", name)
		if len(got) != 1 {
			t.Errorf("%s: %d dependency entities, want 1", name, len(got))
			continue
		}
		for _, s := range got {
			if v, c := tripleObject(s, source.ConfigDepVersion), tripleObject(s, source.ConfigDepConfiguration); v != want.version || c != want.configuration {
				t.Errorf("%s: version %q configuration %q, want %+v", name, v, c, want)
			}
		}
	}
	if got := statesTitled(states, "dependency", "org.acme:settings-plugin"); len(got) != 0 {
		t.Errorf("settings.gradle was read: %d dependency entities", len(got))
	}

	// A script is a file, not a project: its manifest entity declares exactly
	// its own dependencies, and the only project is build.gradle's.
	for title, want := range map[string]int{"common.gradle": 3, "release.gradle": 3} {
		got := statesTitled(states, "manifest", title)
		if len(got) != 1 {
			t.Errorf("%s: %d manifest entities, want 1", title, len(got))
			continue
		}
		for _, m := range got {
			var fromFile []any
			for _, d := range collectByType(states, "dependency") {
				if tripleObject(d, source.ConfigFilePath) == filepath.Join(root, title) {
					fromFile = append(fromFile, d.ID)
				}
			}
			declares := tripleValues(m, source.ConfigDeclares)
			if len(fromFile) != want || len(declares) != want {
				t.Fatalf("%s: %d dependencies carry its path and it declares %d, want %d of each", title, len(fromFile), len(declares), want)
			}
			for _, id := range fromFile {
				if !slices.Contains(declares, id) {
					t.Errorf("%s does not declare %v", title, id)
				}
			}
		}
	}
	projects := collectByType(states, "project")
	if len(projects) != 1 || tripleObject(projects[0], source.ConfigFilePath) != filepath.Join(root, "build.gradle") {
		t.Fatalf("%d project entities, want only build.gradle's", len(projects))
	}
	if n := len(tripleValues(projects[0], source.ConfigRequires)); n != 0 {
		t.Errorf("build.gradle's project requires %d dependencies its file does not declare", n)
	}
}

// The untyped path invents no project for a script, and two scripts of one
// name declaring one coordinate keep apart.
// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
func TestIngest_GradleScriptsInventNoProject(t *testing.T) {
	const junit = "dependencies {\n  testImplementation 'junit:junit:4.13'\n}\n"
	root := t.TempDir()
	writeTree(t, root, map[string]string{"a/common.gradle": junit, "b/common.gradle": junit})
	entities, err := cfgfile.New(nil).Ingest(t.Context(), &stubSourceConfig{sourceType: "config", path: root})
	if err != nil {
		t.Fatal(err)
	}
	instances := map[string]bool{}
	for _, e := range entities {
		if e.EntityType != "dependency" || e.Properties["name"] != "junit:junit" || len(e.Edges) != 0 {
			t.Errorf("unexpected entity %s %q", e.EntityType, e.Instance)
		}
		instances[e.Instance] = true
	}
	if len(entities) != 2 || len(instances) != 2 {
		t.Errorf("%d entities under %d instances, want 2 under 2", len(entities), len(instances))
	}
}

// A file the line reader cannot finish publishes nothing, not even its
// manifest entity, so the last listing stands.
// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
func TestIngestEntityStates_UnfinishedGradleReadPublishesNothing(t *testing.T) {
	root := t.TempDir()
	content := "// " + strings.Repeat("x", 70_000) + "\ndependencies {\n  implementation 'junit:junit:4.13'\n}\n"
	writeTree(t, root, map[string]string{"build.gradle": content, "common.gradle": content})
	if states := ingestTree(t, root); len(states) != 0 {
		t.Errorf("published %d states from files it could not finish, want none", len(states))
	}
}
