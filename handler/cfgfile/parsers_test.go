package cfgfile_test

import (
	"slices"
	"testing"

	cfgfile "github.com/c360studio/semsource/handler/cfgfile"
)

func TestParseGoMod(t *testing.T) {
	tests := []struct {
		name         string
		content      string
		wantModule   string
		wantGoVer    string
		wantDepCount int
		wantErr      bool
	}{
		{
			name: "full go.mod",
			content: `module github.com/example/app

go 1.21

require (
	github.com/some/dep v1.2.3
	github.com/another/lib v0.5.0 // indirect
)
`,
			wantModule:   "github.com/example/app",
			wantGoVer:    "1.21",
			wantDepCount: 2,
		},
		{
			name: "minimal go.mod",
			content: `module example.com/simple

go 1.20
`,
			wantModule:   "example.com/simple",
			wantGoVer:    "1.20",
			wantDepCount: 0,
		},
		{
			name:    "empty content",
			content: "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := cfgfile.ParseGoMod([]byte(tt.content))
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseGoMod: %v", err)
			}
			if result.Module != tt.wantModule {
				t.Errorf("Module = %q, want %q", result.Module, tt.wantModule)
			}
			if result.GoVersion != tt.wantGoVer {
				t.Errorf("GoVersion = %q, want %q", result.GoVersion, tt.wantGoVer)
			}
			if len(result.Deps) != tt.wantDepCount {
				t.Errorf("len(Deps) = %d, want %d", len(result.Deps), tt.wantDepCount)
			}
		})
	}
}

func TestParsePackageJSON(t *testing.T) {
	tests := []struct {
		name         string
		content      string
		wantName     string
		wantVersion  string
		wantDepCount int
		wantErr      bool
	}{
		{
			name: "full package.json",
			content: `{
  "name": "my-app",
  "version": "2.0.0",
  "dependencies": {
    "react": "^18.0.0",
    "lodash": "^4.17.21"
  },
  "devDependencies": {
    "jest": "^29.0.0"
  }
}`,
			wantName:     "my-app",
			wantVersion:  "2.0.0",
			wantDepCount: 3,
		},
		{
			name: "no deps",
			content: `{
  "name": "simple",
  "version": "1.0.0"
}`,
			wantName:     "simple",
			wantVersion:  "1.0.0",
			wantDepCount: 0,
		},
		{
			name:    "invalid json",
			content: `not valid json`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := cfgfile.ParsePackageJSON([]byte(tt.content))
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePackageJSON: %v", err)
			}
			if result.Name != tt.wantName {
				t.Errorf("Name = %q, want %q", result.Name, tt.wantName)
			}
			if result.Version != tt.wantVersion {
				t.Errorf("Version = %q, want %q", result.Version, tt.wantVersion)
			}
			if len(result.Deps) != tt.wantDepCount {
				t.Errorf("len(Deps) = %d, want %d", len(result.Deps), tt.wantDepCount)
			}
		})
	}
}

func TestParsePOM_BasicProject(t *testing.T) {
	content := `<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <groupId>org.example</groupId>
  <artifactId>my-app</artifactId>
  <version>1.0.0</version>
  <packaging>jar</packaging>
  <dependencies>
    <dependency>
      <groupId>junit</groupId>
      <artifactId>junit</artifactId>
      <version>4.13</version>
      <scope>test</scope>
    </dependency>
    <dependency>
      <groupId>org.springframework</groupId>
      <artifactId>spring-core</artifactId>
      <version>5.3.21</version>
    </dependency>
  </dependencies>
</project>`

	result, err := cfgfile.ParsePOM([]byte(content))
	if err != nil {
		t.Fatalf("ParsePOM: %v", err)
	}
	if result.GroupID != "org.example" {
		t.Errorf("GroupID = %q, want %q", result.GroupID, "org.example")
	}
	if result.ArtifactID != "my-app" {
		t.Errorf("ArtifactID = %q, want %q", result.ArtifactID, "my-app")
	}
	if result.Version != "1.0.0" {
		t.Errorf("Version = %q, want %q", result.Version, "1.0.0")
	}
	if result.Packaging != "jar" {
		t.Errorf("Packaging = %q, want %q", result.Packaging, "jar")
	}
	if len(result.Deps) != 2 {
		t.Fatalf("len(Deps) = %d, want 2", len(result.Deps))
	}
	// First dep has an explicit scope.
	if result.Deps[0].Scope != "test" {
		t.Errorf("Deps[0].Scope = %q, want %q", result.Deps[0].Scope, "test")
	}
	// Second dep has no scope — should default to "compile".
	if result.Deps[1].Scope != "compile" {
		t.Errorf("Deps[1].Scope = %q, want %q (default)", result.Deps[1].Scope, "compile")
	}
}

func TestParsePOM_MultiModule(t *testing.T) {
	content := `<?xml version="1.0" encoding="UTF-8"?>
<project>
  <groupId>com.example</groupId>
  <artifactId>parent</artifactId>
  <version>2.0.0</version>
  <packaging>pom</packaging>
  <modules>
    <module>child-a</module>
    <module>child-b</module>
  </modules>
</project>`

	result, err := cfgfile.ParsePOM([]byte(content))
	if err != nil {
		t.Fatalf("ParsePOM: %v", err)
	}
	if len(result.Modules) != 2 {
		t.Fatalf("len(Modules) = %d, want 2", len(result.Modules))
	}
	if result.Modules[0] != "child-a" {
		t.Errorf("Modules[0] = %q, want %q", result.Modules[0], "child-a")
	}
	if result.Modules[1] != "child-b" {
		t.Errorf("Modules[1] = %q, want %q", result.Modules[1], "child-b")
	}
	if len(result.Deps) != 0 {
		t.Errorf("expected no deps in parent POM, got %d", len(result.Deps))
	}
}

func TestParsePOM_NoDependencies(t *testing.T) {
	content := `<?xml version="1.0"?>
<project>
  <groupId>io.example</groupId>
  <artifactId>minimal</artifactId>
  <version>0.1.0</version>
</project>`

	result, err := cfgfile.ParsePOM([]byte(content))
	if err != nil {
		t.Fatalf("ParsePOM: %v", err)
	}
	if len(result.Deps) != 0 {
		t.Errorf("expected 0 deps, got %d", len(result.Deps))
	}
	// Packaging defaults to empty string when not declared.
	if result.Packaging != "" {
		t.Errorf("Packaging = %q, want empty string when not declared", result.Packaging)
	}
}

func TestParsePOM_EmptyContent(t *testing.T) {
	_, err := cfgfile.ParsePOM([]byte(""))
	if err == nil {
		t.Error("expected error for empty content, got nil")
	}
}

func TestParseGradle_BasicDeps(t *testing.T) {
	content := `plugins {
    id 'java'
}

dependencies {
    implementation 'org.springframework:spring-core:5.3.21'
    testImplementation 'junit:junit:4.13'
    runtimeOnly 'com.h2database:h2:2.1.214'
}
`
	result, err := cfgfile.ParseGradle([]byte(content))
	if err != nil {
		t.Fatalf("ParseGradle: %v", err)
	}
	if len(result.Deps) != 3 {
		t.Fatalf("len(Deps) = %d, want 3", len(result.Deps))
	}

	dep0 := result.Deps[0]
	if dep0.Configuration != "implementation" {
		t.Errorf("Deps[0].Configuration = %q, want %q", dep0.Configuration, "implementation")
	}
	if dep0.Group != "org.springframework" {
		t.Errorf("Deps[0].Group = %q, want %q", dep0.Group, "org.springframework")
	}
	if dep0.Name != "spring-core" {
		t.Errorf("Deps[0].Name = %q, want %q", dep0.Name, "spring-core")
	}
	if dep0.Version != "5.3.21" {
		t.Errorf("Deps[0].Version = %q, want %q", dep0.Version, "5.3.21")
	}

	dep1 := result.Deps[1]
	if dep1.Configuration != "testImplementation" {
		t.Errorf("Deps[1].Configuration = %q, want %q", dep1.Configuration, "testImplementation")
	}
}

func TestParseGradle_MixedQuotes(t *testing.T) {
	content := `dependencies {
    implementation 'com.google.guava:guava:31.1-jre'
    api "com.fasterxml.jackson.core:jackson-databind:2.14.0"
    compileOnly 'org.projectlombok:lombok:1.18.26'
}
`
	result, err := cfgfile.ParseGradle([]byte(content))
	if err != nil {
		t.Fatalf("ParseGradle: %v", err)
	}
	if len(result.Deps) != 3 {
		t.Fatalf("len(Deps) = %d, want 3", len(result.Deps))
	}
	// Single-quoted entry.
	if result.Deps[0].Group != "com.google.guava" {
		t.Errorf("Deps[0].Group = %q, want %q", result.Deps[0].Group, "com.google.guava")
	}
	// Double-quoted entry.
	if result.Deps[1].Group != "com.fasterxml.jackson.core" {
		t.Errorf("Deps[1].Group = %q, want %q", result.Deps[1].Group, "com.fasterxml.jackson.core")
	}
	if result.Deps[2].Configuration != "compileOnly" {
		t.Errorf("Deps[2].Configuration = %q, want %q", result.Deps[2].Configuration, "compileOnly")
	}
}

func TestParseGradle_EmptyFile(t *testing.T) {
	result, err := cfgfile.ParseGradle([]byte(""))
	if err != nil {
		t.Fatalf("ParseGradle on empty file: %v", err)
	}
	if len(result.Deps) != 0 {
		t.Errorf("expected 0 deps from empty file, got %d", len(result.Deps))
	}
}

func TestParseDockerfile(t *testing.T) {
	tests := []struct {
		name            string
		content         string
		wantImageCount  int
		wantExposeCount int
		wantErr         bool
	}{
		{
			name: "multi-stage",
			content: `FROM golang:1.21-alpine AS builder
WORKDIR /app
RUN go build .

FROM alpine:3.18
EXPOSE 8080
CMD ["/app"]
`,
			wantImageCount:  2,
			wantExposeCount: 1,
		},
		{
			name: "single stage",
			content: `FROM ubuntu:22.04
EXPOSE 3000
EXPOSE 8080
`,
			wantImageCount:  1,
			wantExposeCount: 2,
		},
		{
			name:           "empty dockerfile",
			content:        "",
			wantImageCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := cfgfile.ParseDockerfile([]byte(tt.content))
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDockerfile: %v", err)
			}
			if len(result.BaseImages) != tt.wantImageCount {
				t.Errorf("len(BaseImages) = %d, want %d", len(result.BaseImages), tt.wantImageCount)
			}
			if len(result.ExposedPorts) != tt.wantExposeCount {
				t.Errorf("len(ExposedPorts) = %d, want %d", len(result.ExposedPorts), tt.wantExposeCount)
			}
		})
	}
}

// ParseGradle reads every declaration starting its own line inside a
// dependencies block, under its own configuration name, and nothing outside
// one (#807). Expected values are written by hand from Gradle's notation
// rules; the osh-core lines are from opensensorhub/osh-core at 235c0eab.
// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
func TestParseGradle_AnyConfigurationInDependenciesBlock(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          []cfgfile.GradleDep
	}{
		{"project configurations", `dependencies {
  implementation project(':sensorhub-core')
  embeddedApi 'org.apache.lucene:lucene-analyzers-common:8.11.2'
  embeddedImpl 'com.j2html:j2html:1.5.0'
  testFixturesImplementation 'junit:junit:4.13.1'
  annotationProcessor "org.projectlombok:lombok:1.18.30"
}
`, []cfgfile.GradleDep{
			{Configuration: "embeddedApi", Group: "org.apache.lucene", Name: "lucene-analyzers-common", Version: "8.11.2"},
			{Configuration: "embeddedImpl", Group: "com.j2html", Name: "j2html", Version: "1.5.0"},
			{Configuration: "testFixturesImplementation", Group: "junit", Name: "junit", Version: "4.13.1"},
			{Configuration: "annotationProcessor", Group: "org.projectlombok", Name: "lombok", Version: "1.18.30"},
		}},
		{"computed versions keep classifier and extension", `dependencies {
  embeddedImpl 'com.vaadin:vaadin-server:' + vaadinVersion
  vaadin 'com.vaadin:vaadin-client-compiler:' + project.vaadinVersion  
  implementation "io.acme:core:$coreVersion"
  implementation "io.acme:util:${versions.util}"
  implementation 'org.springframework.boot:spring-boot-starter-web'
  runtimeOnly "org.lwjgl:lwjgl:$lwjglVersion:natives-linux"
  runtimeOnly "org.lwjgl:lwjgl:${lwjglVersion}@zip"
  runtimeOnly 'org.lwjgl:lwjgl-glfw:' + lwjglVersion + ':natives-macos'
  implementation 'org.lwjgl:lwjgl:3.3.1:natives-linux'
}
`, []cfgfile.GradleDep{
			{Configuration: "embeddedImpl", Group: "com.vaadin", Name: "vaadin-server"},
			{Configuration: "vaadin", Group: "com.vaadin", Name: "vaadin-client-compiler"},
			{Configuration: "implementation", Group: "io.acme", Name: "core"},
			{Configuration: "implementation", Group: "io.acme", Name: "util"},
			{Configuration: "implementation", Group: "org.springframework.boot", Name: "spring-boot-starter-web"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: ":natives-linux"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "@zip"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl-glfw", Version: ":natives-macos"},
			{Configuration: "implementation", Group: "org.lwjgl", Name: "lwjgl", Version: "3.3.1:natives-linux"},
		}},
		{"parentheses, platforms and map notation", `dependencies {
  implementation("com.google.guava:guava:32.1.3-jre")
  implementation platform('org.springframework.boot:spring-boot-dependencies:3.2.0')
  implementation(enforcedPlatform("io.micronaut.platform:micronaut-platform:4.2.0"))
  testImplementation group: 'commons-io', name: 'commons-io', version: '2.15.1'
  compileOnly(group: 'org.osgi', name: 'org.osgi.core')
  runtimeOnly group: 'org.lwjgl', name: 'lwjgl', version: lwjglVersion, classifier: 'natives-linux'
  runtimeOnly group: 'org.lwjgl', name: 'lwjgl', version: '3.3.1', ext: 'zip'
  implementation group: 'io.acme', name: 'core', version: '1.' + minor
  implementation group: "io.acme", name: "util", version: "$utilVersion"
}
`, []cfgfile.GradleDep{
			{Configuration: "implementation", Group: "com.google.guava", Name: "guava", Version: "32.1.3-jre"},
			{Configuration: "implementation", Group: "org.springframework.boot", Name: "spring-boot-dependencies", Version: "3.2.0"},
			{Configuration: "implementation", Group: "io.micronaut.platform", Name: "micronaut-platform", Version: "4.2.0"},
			{Configuration: "testImplementation", Group: "commons-io", Name: "commons-io", Version: "2.15.1"},
			{Configuration: "compileOnly", Group: "org.osgi", Name: "org.osgi.core"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: ":natives-linux"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "3.3.1@zip"},
			{Configuration: "implementation", Group: "io.acme", Name: "core"},
			{Configuration: "implementation", Group: "io.acme", Name: "util"},
		}},
		{"only declarations inside a dependencies block", `plugins { id 'java' }
ext.details = 'Storage module {beta}' + ' and {more'
osgi {
  manifest {
    attributes 'Bundle-Vendor': 'Sensia Software LLC'
  }
}
ext.pom >>= {
  scm {
    connection 'scm:git:git://github.com/opensensorhub/osh-core.git'
  }
}
implementation 'outside:before:1.0'
dependencies {
  testImplementation(testFixtures(project(':sensorhub-core')))
  implementation files('libs/a.jar')
  // implementation 'commented:line:1.0'
  /* implementation 'commented:block:1.0'
     api 'commented:block2:1.0' } */
  constraints {
    implementation 'org.slf4j:slf4j-api:2.0.9'
  }
  embeddedApi(project(':ogc-services-sos')) {
    exclude group: 'org.vast.opengis', module: 'swe-common-om'
  }
  if (useH2) {
    implementation 'com.h2database:h2:2.2.224'
  }
  implementation "io.acme:brace:${v}" // a } in a comment
  implementation('io.acme:pinned:2.0') { because 'CVE fix, see {issue} or }' }
  implementation 'io.acme:last:1.0'
}
api 'outside:after:1.0'
`, []cfgfile.GradleDep{
			{Configuration: "implementation", Group: "com.h2database", Name: "h2", Version: "2.2.224"},
			{Configuration: "implementation", Group: "io.acme", Name: "brace"},
			{Configuration: "implementation", Group: "io.acme", Name: "pinned", Version: "2.0"},
			{Configuration: "implementation", Group: "io.acme", Name: "last", Version: "1.0"},
		}},
		{"buildscript and subprojects blocks", `buildscript {
  dependencies {
    classpath 'com.android.tools.build:gradle:8.2.0'
  }
}
subprojects {
  dependencies {
    testImplementation 'junit:junit:4.13'
  }
}
`, []cfgfile.GradleDep{
			{Configuration: "classpath", Group: "com.android.tools.build", Name: "gradle", Version: "8.2.0"},
			{Configuration: "testImplementation", Group: "junit", Name: "junit", Version: "4.13"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := cfgfile.ParseGradle([]byte(tc.content))
			if err != nil {
				t.Fatalf("ParseGradle: %v", err)
			}
			if !slices.Equal(result.Deps, tc.want) {
				t.Errorf("deps:\n got %+v\nwant %+v", result.Deps, tc.want)
			}
		})
	}
}

// Round-1 review of PR #843 (#807): a map declaration reads only its own
// arguments, rule closures declare nothing, a computed classifier after a
// literal version stays as written, and symbolic Scala artifact names are
// kept as the base parser kept them. Expected values are hand-written.
// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
func TestParseGradle_ReviewRound1Shapes(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          []cfgfile.GradleDep
	}{
		{"map reads only its arguments", `dependencies {
  implementation(group: 'com.google.guava', name: 'guava', version: '32.1.3-jre') { exclude group: 'com.google.code.findbugs', module: 'jsr305' }
  testImplementation group: 'commons-io', name: 'commons-io', version: '2.15.1' // version: '2.11.0'
}
`, []cfgfile.GradleDep{
			{Configuration: "implementation", Group: "com.google.guava", Name: "guava", Version: "32.1.3-jre"},
			{Configuration: "testImplementation", Group: "commons-io", Name: "commons-io", Version: "2.15.1"},
		}},
		{"rule closures declare nothing", `dependencies {
  components {
    withModule('com.google.guava:guava') {
    }
  }
  modules {
    module('com.google.collections:google-collections') {
      replacedBy('com.google.guava:guava')
    }
  }
  implementation('com.google.guava:guava:32.1.3-jre') {
    capabilities {
      requireCapability('com.google.guava:guava-android')
    }
  }
}
`, []cfgfile.GradleDep{
			{Configuration: "implementation", Group: "com.google.guava", Name: "guava", Version: "32.1.3-jre"},
		}},
		{"computed classifier after a literal version", `dependencies {
  runtimeOnly "org.lwjgl:lwjgl:3.3.1:$lwjglNatives"
  runtimeOnly 'org.lwjgl:lwjgl:3.3.1:' + lwjglNatives
  runtimeOnly group: 'org.lwjgl', name: 'lwjgl', version: '3.3.1', classifier: lwjglNatives
}
`, []cfgfile.GradleDep{
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "3.3.1:$lwjglNatives"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "3.3.1:$lwjglNatives"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "3.3.1:$lwjglNatives"},
		}},
		{"map values with calls and concatenated qualifiers", `dependencies {
  runtimeOnly(group: 'org.lwjgl', name: 'lwjgl', version: project.property('lwjglVersion'), classifier: 'natives-linux')
  runtimeOnly group: 'org.lwjgl', name: 'lwjgl', version: findProperty('lwjglVersion'), ext: 'zip'
  runtimeOnly group: 'org.lwjgl', name: 'lwjgl', version: '3.3.1', classifier: 'natives-' + platform
  runtimeOnly group: 'org.lwjgl', name: 'lwjgl', version: '3.' + minor, classifier: 'natives-' + platform
}
`, []cfgfile.GradleDep{
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: ":natives-linux"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "@zip"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: "3.3.1:natives-$platform"},
			{Configuration: "runtimeOnly", Group: "org.lwjgl", Name: "lwjgl", Version: ":natives-$platform"},
		}},
		{"symbolic group and name are kept", `dependencies {
  implementation "org.scala-lang.modules:scala-xml_${scalaBinaryVersion}:2.2.0"
  implementation "org.typelevel:cats-core_$scalaBinaryVersion:2.10.0"
  implementation "${springGroup}:spring-core:5.3.31"
  implementation group: 'org.scala-lang.modules', name: "scala-parser-combinators_${scalaBinaryVersion}", version: '2.3.0'
  implementation project(':core')
  implementation 'http://repo.example.com:8080/x'
}
`, []cfgfile.GradleDep{
			{Configuration: "implementation", Group: "org.scala-lang.modules", Name: "scala-xml_${scalaBinaryVersion}", Version: "2.2.0"},
			{Configuration: "implementation", Group: "org.typelevel", Name: "cats-core_$scalaBinaryVersion", Version: "2.10.0"},
			{Configuration: "implementation", Group: "${springGroup}", Name: "spring-core", Version: "5.3.31"},
			{Configuration: "implementation", Group: "org.scala-lang.modules", Name: "scala-parser-combinators_${scalaBinaryVersion}", Version: "2.3.0"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := cfgfile.ParseGradle([]byte(tc.content))
			if err != nil {
				t.Fatalf("ParseGradle: %v", err)
			}
			if !slices.Equal(result.Deps, tc.want) {
				t.Errorf("deps:\n got %+v\nwant %+v", result.Deps, tc.want)
			}
		})
	}
}

// A require directive is read however it is spaced or commented, indirect
// flags included, and a go.mod the go command cannot read is an error, never
// a partial list: a missed requirement would be marked declaration_removed
// (#421, review round 1 on PR #886). Expected deps are literals.
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
func TestParseGoMod_RequireGrammar(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          []cfgfile.GoModDep
	}{
		{"commented opener and closer",
			"module example.com/a\n\ngo 1.23\n\nrequire ( // direct dependencies\n\tgithub.com/google/uuid v1.6.0\n\tgolang.org/x/mod v0.43.0 // indirect\n) // end\n",
			[]cfgfile.GoModDep{{Path: "github.com/google/uuid", Version: "v1.6.0"}, {Path: "golang.org/x/mod", Version: "v0.43.0", Indirect: true}}},
		{"opener without a space, blank and comment lines inside",
			"module example.com/a\n\nrequire(\n\n\t// pinned\n\tgithub.com/a/b v1.0.0\n)\n",
			[]cfgfile.GoModDep{{Path: "github.com/a/b", Version: "v1.0.0"}}},
		{"single-line requires with comments, and two blocks",
			"module example.com/a\n\nrequire github.com/a/b v1.0.0 // pinned for #1\nrequire github.com/c/d v1.2.0 // indirect\n\nrequire (\n\tgithub.com/e/f v0.1.0\n)\n",
			[]cfgfile.GoModDep{{Path: "github.com/a/b", Version: "v1.0.0"}, {Path: "github.com/c/d", Version: "v1.2.0", Indirect: true}, {Path: "github.com/e/f", Version: "v0.1.0"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cfgfile.ParseGoMod([]byte(tc.content))
			if err != nil {
				t.Fatalf("ParseGoMod: %v", err)
			}
			if !slices.Equal(got.Deps, tc.want) {
				t.Errorf("deps = %+v, want %+v", got.Deps, tc.want)
			}
		})
	}

	for name, content := range map[string]string{
		"an unclosed block":             "module example.com/a\n\nrequire (\n\tgithub.com/a/b v1.0.0\n",
		"a requirement with no version": "module example.com/a\n\nrequire github.com/a/b\n",
		"no module directive":           "go 1.23\n\nrequire github.com/a/b v1.0.0\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := cfgfile.ParseGoMod([]byte(content)); err == nil {
				t.Errorf("ParseGoMod accepted it with deps %+v; want an error", got.Deps)
			}
		})
	}
}

// A dependencies block is found however its brace is placed or commented,
// and a brace on the next line opens only the block the line above names; a
// missed block would read as every dependency removed (#421). Expected deps
// are literals.
// spec: config-dependency-extraction / Gradle dependencies are read under any configuration in a dependencies block
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
func TestParseGradle_BlockPlacement(t *testing.T) {
	slf4j := cfgfile.GradleDep{Configuration: "implementation", Group: "org.slf4j", Name: "slf4j-api", Version: "2.0.8"}
	for _, tc := range []struct {
		name, content string
		want          []cfgfile.GradleDep
	}{
		{"brace on the next line", "dependencies\n{\n    implementation 'org.slf4j:slf4j-api:2.0.8'\n}\n", []cfgfile.GradleDep{slf4j}},
		{"brace on the next line after a comment line", "dependencies // libraries\n\n// pinned below\n{\n    implementation 'org.slf4j:slf4j-api:2.0.8'\n}\n", []cfgfile.GradleDep{slf4j}},
		{"commented opener and closer", "dependencies { // libraries\n    implementation 'org.slf4j:slf4j-api:2.0.8' // pinned\n} // end\n", []cfgfile.GradleDep{slf4j}},
		{"a next-line brace of another block", "repositories\n{\n    implementation 'org.slf4j:slf4j-api:2.0.8'\n}\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cfgfile.ParseGradle([]byte(tc.content))
			if err != nil {
				t.Fatalf("ParseGradle: %v", err)
			}
			if !slices.Equal(got.Deps, tc.want) {
				t.Errorf("deps = %+v, want %+v", got.Deps, tc.want)
			}
		})
	}
}
