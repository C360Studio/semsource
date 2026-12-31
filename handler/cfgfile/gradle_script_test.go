package cfgfile_test

import (
	"slices"
	"testing"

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

// spec: config-dependency-extraction / Gradle scripts under any name are read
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

	// Each script has its own project entity, named by its file, holding the
	// edges to what that file declares and claiming no Gradle project name.
	for title, wantEdges := range map[string]int{"common.gradle": 3, "release.gradle": 3} {
		got := statesTitled(states, "project", title)
		if len(got) != 1 {
			t.Errorf("%s: %d project entities, want 1", title, len(got))
			continue
		}
		for _, s := range got {
			edges := 0
			for _, tr := range s.Triples {
				if tr.Predicate == source.ConfigRequires {
					edges++
				}
			}
			if edges != wantEdges {
				t.Errorf("%s: %d requires edges, want %d", title, edges, wantEdges)
			}
			if a := tripleObject(s, source.ConfigProjectArtifact); a != "" {
				t.Errorf("%s: claims the Gradle project name %q", title, a)
			}
		}
	}
}

// A file the reader loses its place in publishes nothing, so the staleness
// pass keeps what the file declared before.
// spec: config-dependency-extraction / A Gradle file that cannot be read whole fails its parse
func TestIngestEntityStates_UnbalancedGradlePublishesNothing(t *testing.T) {
	const dep = "dependencies {\n  implementation 'org.slf4j:slf4j-api:2.0.9'\n"
	for name, content := range map[string]string{
		"unclosed block":   "subprojects {\n" + dep + "}\n",
		"unclosed comment": dep + "}\n/* todo\ndependencies {\n  implementation 'junit:junit:4.13'\n}\n",
		"extra brace":      "}\n" + dep + "}\n",
	} {
		for _, file := range []string{"build.gradle", "common.gradle"} {
			t.Run(name+"/"+file, func(t *testing.T) {
				root := t.TempDir()
				writeTree(t, root, map[string]string{file: content, "ok/build.gradle": dep + "}\n"})
				var titles []string
				for _, s := range ingestTree(t, root) {
					titles = append(titles, tripleObject(s, source.DcTitle))
				}
				slices.Sort(titles)
				if want := []string{"ok", "ok/build.gradle", "org.slf4j:slf4j-api"}; !slices.Equal(titles, want) {
					t.Errorf("published %q, want only the readable file's %q", titles, want)
				}
			})
		}
	}
}
