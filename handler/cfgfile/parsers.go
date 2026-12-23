package cfgfile

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
)

// GoModResult holds parsed data from a go.mod file.
type GoModResult struct {
	// Module is the module path declared by the module directive.
	Module string
	// GoVersion is the minimum Go version declared by the go directive.
	GoVersion string
	// Deps is the list of required modules from require directives.
	Deps []GoModDep
}

// GoModDep is a single require entry from a go.mod file.
type GoModDep struct {
	// Path is the module path.
	Path string
	// Version is the module version.
	Version string
	// Indirect is true if the dependency is marked // indirect.
	Indirect bool
}

// ParseGoMod parses the content of a go.mod file.
// Returns an error if the content is empty or the module directive is missing.
func ParseGoMod(content []byte) (*GoModResult, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, fmt.Errorf("go.mod: empty content")
	}

	result := &GoModResult{}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	inRequire := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if strings.HasPrefix(line, "module ") {
			result.Module = strings.TrimSpace(strings.TrimPrefix(line, "module "))
			continue
		}
		if strings.HasPrefix(line, "go ") {
			result.GoVersion = strings.TrimSpace(strings.TrimPrefix(line, "go "))
			continue
		}
		if line == "require (" {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		// Single-line require: require module version
		if strings.HasPrefix(line, "require ") {
			rest := strings.TrimPrefix(line, "require ")
			dep := parseRequireLine(rest)
			if dep != nil {
				result.Deps = append(result.Deps, *dep)
			}
			continue
		}
		if inRequire && line != "" {
			dep := parseRequireLine(line)
			if dep != nil {
				result.Deps = append(result.Deps, *dep)
			}
		}
	}

	if result.Module == "" {
		return nil, fmt.Errorf("go.mod: missing module directive")
	}
	return result, nil
}

// parseRequireLine parses a single require line: "module/path v1.2.3 // indirect"
func parseRequireLine(line string) *GoModDep {
	// Strip inline comment
	if idx := strings.Index(line, "//"); idx >= 0 {
		indirect := strings.Contains(line[idx:], "indirect")
		line = strings.TrimSpace(line[:idx])
		parts := strings.Fields(line)
		if len(parts) < 2 {
			return nil
		}
		return &GoModDep{Path: parts[0], Version: parts[1], Indirect: indirect}
	}
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return nil
	}
	return &GoModDep{Path: parts[0], Version: parts[1]}
}

// PackageJSONResult holds parsed data from a package.json file.
type PackageJSONResult struct {
	// Name is the package name.
	Name string
	// Version is the package version.
	Version string
	// Deps is the combined list of dependencies and devDependencies.
	Deps []PackageJSONDep
}

// PackageJSONDep is a single dependency entry from a package.json file.
type PackageJSONDep struct {
	// Name is the npm package name.
	Name string
	// Version is the version specifier.
	Version string
	// Dev is true if the dependency is in devDependencies.
	Dev bool
}

// ParsePackageJSON parses the content of a package.json file.
func ParsePackageJSON(content []byte) (*PackageJSONResult, error) {
	var raw struct {
		Name            string            `json:"name"`
		Version         string            `json:"version"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(content, &raw); err != nil {
		return nil, fmt.Errorf("package.json: %w", err)
	}

	result := &PackageJSONResult{
		Name:    raw.Name,
		Version: raw.Version,
	}

	for name, ver := range raw.Dependencies {
		result.Deps = append(result.Deps, PackageJSONDep{Name: name, Version: ver, Dev: false})
	}
	for name, ver := range raw.DevDependencies {
		result.Deps = append(result.Deps, PackageJSONDep{Name: name, Version: ver, Dev: true})
	}

	return result, nil
}

// DockerfileResult holds parsed data from a Dockerfile.
type DockerfileResult struct {
	// BaseImages is the list of base images from FROM directives (deduplicated).
	BaseImages []string
	// ExposedPorts is the list of ports declared by EXPOSE directives.
	ExposedPorts []string
}

// ParseDockerfile parses the content of a Dockerfile.
func ParseDockerfile(content []byte) (*DockerfileResult, error) {
	result := &DockerfileResult{}
	seen := make(map[string]bool)

	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		upper := strings.ToUpper(line)

		if strings.HasPrefix(upper, "FROM ") {
			rest := strings.TrimSpace(line[5:])
			// Strip AS alias: "golang:1.21 AS builder" -> "golang:1.21"
			if idx := strings.Index(strings.ToUpper(rest), " AS "); idx >= 0 {
				rest = strings.TrimSpace(rest[:idx])
			}
			if rest != "" && !seen[rest] {
				seen[rest] = true
				result.BaseImages = append(result.BaseImages, rest)
			}
			continue
		}

		if strings.HasPrefix(upper, "EXPOSE ") {
			port := strings.TrimSpace(line[7:])
			if port != "" {
				result.ExposedPorts = append(result.ExposedPorts, port)
			}
		}
	}

	return result, nil
}

// ---------------------------------------------------------------------------
// Maven POM parser
// ---------------------------------------------------------------------------

// POMResult holds parsed data from a Maven pom.xml file.
type POMResult struct {
	// GroupID is the Maven group identifier (e.g. "org.example").
	GroupID string
	// ArtifactID is the Maven artifact identifier (e.g. "my-app").
	ArtifactID string
	// Version is the declared project version.
	Version string
	// Packaging is the declared packaging type (e.g. "jar", "war", "pom").
	// Defaults to "jar" when absent per Maven convention.
	Packaging string
	// Deps is the list of declared dependencies.
	Deps []POMDep
	// Modules is the list of child module names for multi-module POMs.
	Modules []string
}

// POMDep is a single <dependency> entry from a pom.xml file.
type POMDep struct {
	// GroupID is the dependency group identifier.
	GroupID string
	// ArtifactID is the dependency artifact identifier.
	ArtifactID string
	// Version is the dependency version (may be empty when managed by a BOM).
	Version string
	// Scope is the Maven dependency scope: compile, test, provided, runtime, system.
	// Defaults to "compile" when absent.
	Scope string
	// Type is the declared <type> (e.g. "test-jar"); empty means "jar".
	Type string
	// Classifier is the declared <classifier>, if any.
	Classifier string
}

// pomXML mirrors the pom.xml structure for xml.Unmarshal.
type pomXML struct {
	XMLName    xml.Name    `xml:"project"`
	GroupID    string      `xml:"groupId"`
	ArtifactID string      `xml:"artifactId"`
	Version    string      `xml:"version"`
	Packaging  string      `xml:"packaging"`
	Modules    pomModules  `xml:"modules"`
	Deps       pomDepsList `xml:"dependencies"`
}

type pomModules struct {
	Module []string `xml:"module"`
}

type pomDepsList struct {
	Dependency []pomDepXML `xml:"dependency"`
}

type pomDepXML struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
	Version    string `xml:"version"`
	Scope      string `xml:"scope"`
	Type       string `xml:"type"`
	Classifier string `xml:"classifier"`
}

// ParsePOM parses the content of a Maven pom.xml file.
// Returns an error if content is empty or XML cannot be decoded.
func ParsePOM(content []byte) (*POMResult, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, fmt.Errorf("pom.xml: empty content")
	}

	var raw pomXML
	if err := xml.Unmarshal(content, &raw); err != nil {
		return nil, fmt.Errorf("pom.xml: %w", err)
	}

	result := &POMResult{
		GroupID:    raw.GroupID,
		ArtifactID: raw.ArtifactID,
		Version:    raw.Version,
		Packaging:  raw.Packaging,
		Modules:    raw.Modules.Module,
	}

	for _, d := range raw.Deps.Dependency {
		scope := d.Scope
		if scope == "" {
			scope = "compile"
		}
		result.Deps = append(result.Deps, POMDep{
			GroupID:    d.GroupID,
			ArtifactID: d.ArtifactID,
			Version:    d.Version,
			Scope:      scope,
			Type:       strings.TrimSpace(d.Type),
			Classifier: strings.TrimSpace(d.Classifier),
		})
	}

	return result, nil
}

// ---------------------------------------------------------------------------
// Gradle build file parser (MVP regex-based)
// ---------------------------------------------------------------------------

// GradleResult holds parsed data from a build.gradle file.
type GradleResult struct {
	// Deps is the list of parsed dependency declarations.
	Deps []GradleDep
}

// GradleDep is a single dependency declaration from a build.gradle file.
type GradleDep struct {
	// Configuration is the Gradle configuration name
	// (e.g. "implementation", "testImplementation", "api").
	Configuration string
	// Group is the Maven group identifier portion of the dependency notation.
	Group string
	// Name is the Maven artifact identifier portion of the dependency notation.
	Name string
	// Version is the notation's remainder after group:name: the version with
	// any ":classifier" and "@ext" suffix. The version part is empty when the
	// notation gives none or computes it from a variable (#807).
	Version string
}

// gradleDepRE matches a string-notation declaration starting its own line,
// under any configuration name (#807):
//
//	<configuration> '<group>:<name>[:<rest>]'
//	<configuration>("<group>:<name>[:<rest>]")
//	<configuration> platform('<group>:<name>[:<rest>]')  (also enforcedPlatform)
//
// followed optionally by "+ <variable>" (a version or qualifier concatenated
// from a variable) and "+ ':<classifier>'" or "+ '@<ext>'" after it. The
// group and name charset keeps project(':x'), URLs and manifest attributes
// ('Key': value) out, and keeps a symbolic part such as
// scala-xml_${scalaBinaryVersion} as written.
var gradleDepRE = regexp.MustCompile(
	`^\s*([A-Za-z_]\w*)\s*\(?\s*(?:(?:platform|enforcedPlatform)\s*\(\s*)?(['"])([\w.\-${}]+):([\w.\-${}]+)(:[^'"]*)?['"](\s*\+\s*([\w.]+)(?:\s*\+\s*['"]([:@][^'"]*)['"])?|\s*\+)?`,
)

// gradleMapHeadRE matches a map-notation declaration's start:
// <configuration> group: ... or <configuration>(group: ...).
var gradleMapHeadRE = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s*\(?\s*group\s*:`)

// gradleMapPairRE matches one map entry: key: 'value' with an optional
// trailing "+ variable" (concatenation), or key: variable.
var gradleMapPairRE = regexp.MustCompile(`(\w+)\s*:\s*(?:(['"])([^'"]*)['"](\s*\+\s*([A-Za-z_][\w.]*)|\s*\+)?|([A-Za-z_][\w.]*))`)

// gradleCoordRE is the group and name charset string notation accepts.
var gradleCoordRE = regexp.MustCompile(`^[\w.\-${}]+$`)

// ParseGradle parses the content of a Gradle build file. A declaration is
// read only when it starts its own line inside a dependencies block and
// outside that block's constraints block (#807). It never returns an error;
// an empty file yields an empty GradleResult.
func ParseGradle(content []byte) (*GradleResult, error) {
	result := &GradleResult{}
	var sc gradleBlockScanner
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if sc.inDependencies() {
			if dep, ok := parseGradleDepLine(line); ok {
				result.Deps = append(result.Deps, dep)
			}
		}
		sc.scan(line)
	}
	return result, nil
}

// parseGradleDepLine reads one declaration line in string or map notation.
func parseGradleDepLine(line string) (GradleDep, bool) {
	if m := gradleDepRE.FindStringSubmatch(line); m != nil {
		rest := strings.TrimPrefix(m[5], ":")
		switch {
		case m[6] == "":
		case !strings.ContainsAny(rest, ":@"):
			// The concatenated variable completes the version.
			rest = m[8]
		case m[7] != "":
			// It completes a classifier or extension after the version: keep
			// it symbolic, as "...:3.3.1:$natives" is, so the qualified
			// artifact stays distinct from the plain jar.
			rest += "$" + m[7] + m[8]
		}
		return GradleDep{Configuration: m[1], Group: m[3], Name: m[4], Version: strings.TrimSpace(clearComputedVersion(rest))}, true
	}
	m := gradleMapHeadRE.FindStringSubmatch(line)
	if m == nil {
		return GradleDep{}, false
	}
	vals := map[string]string{}
	for _, p := range gradleMapPairRE.FindAllStringSubmatch(mapArgs(line[strings.LastIndex(m[0], "group"):]), -1) {
		v := p[3]
		// A variable, alone or concatenated, stays symbolic as in string
		// notation ("natives-" + platform is natives-$platform); a computed
		// version is emptied below.
		switch {
		case p[6] != "":
			v = "$" + p[6]
		case p[4] != "":
			v += "$" + p[5]
		}
		vals[p[1]] = v
	}
	if strings.Contains(vals["version"], "$") {
		vals["version"] = ""
	}
	group, name := vals["group"], vals["name"]
	if !gradleCoordRE.MatchString(group) || !gradleCoordRE.MatchString(name) {
		return GradleDep{}, false
	}
	version := vals["version"]
	if c := vals["classifier"]; c != "" {
		version += ":" + c
	}
	if e := vals["ext"]; e != "" {
		version += "@" + e
	}
	return GradleDep{Configuration: m[1], Group: group, Name: name, Version: version}, true
}

// clearComputedVersion empties the version part of a notation's remainder
// when it is computed and keeps its ":classifier" and "@ext" suffix, so
// "$v:natives-linux" becomes ":natives-linux" and the entity builder still
// keys the native artifact on its own (#393, #807). A computed classifier
// after a literal version ("3.3.1:$natives") is kept as written.
func clearComputedVersion(rest string) string {
	version, suffix := rest, ""
	if i := strings.IndexAny(rest, ":@"); i >= 0 {
		version, suffix = rest[:i], rest[i:]
	}
	if strings.Contains(version, "$") {
		return suffix
	}
	return rest
}

// mapArgs is a map-notation argument list up to its own closing parenthesis,
// a trailing closure or a line comment, so an exclude inside the closure or a
// commented alternative never overwrites the declared coordinate. Parentheses
// nested in a value (project.property('v')) do not end it.
//
// shortcut: a block comment inside the arguments is read as arguments; upgrade
// if a real build file disables a map field that way.
func mapArgs(s string) string {
	var quote byte
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == ')' || c == '{' || c == '/' && i+1 < len(s) && s[i+1] == '/':
			return s[:i]
		}
	}
	return s
}

// gradleBlockScanner tracks brace depth across lines, skipping quoted text and
// comments, to know whether a line starts inside a dependencies block and
// outside the rule closures nested in it (constraints, components, modules,
// capabilities), which name coordinates without declaring dependencies.
//
// shortcut: braces are counted outside quotes and comments only; a multi-line
// string or an unbalanced brace in a slashy string or regex literal can
// misplace a block's end. Upgrade if a real build file shows it.
type gradleBlockScanner struct {
	depth        int
	depsAt       int  // depth inside the open dependencies block; 0 = none
	skipAt       int  // depth inside the open rule closure; 0 = none
	blockComment bool // inside /* ... */ at the current position
}

// gradleRuleClosures are the closures inside a dependencies block whose
// coordinates are rules, not declarations.
var gradleRuleClosures = map[string]bool{"constraints": true, "components": true, "modules": true, "capabilities": true}

func (s *gradleBlockScanner) inDependencies() bool {
	return !s.blockComment && s.depsAt > 0 && s.skipAt == 0
}

func (s *gradleBlockScanner) scan(line string) {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case s.blockComment:
			if c == '*' && i+1 < len(line) && line[i+1] == '/' {
				s.blockComment = false
				i++
			}
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			return
		case c == '/' && i+1 < len(line) && line[i+1] == '*':
			s.blockComment = true
			i++
		case c == '{':
			s.depth++
			switch word := lastWord(line[:i]); {
			case word == "dependencies" && s.depsAt == 0:
				s.depsAt = s.depth
			case gradleRuleClosures[word] && s.depsAt > 0 && s.skipAt == 0:
				s.skipAt = s.depth
			}
		case c == '}':
			if s.depth == s.skipAt {
				s.skipAt = 0
			}
			if s.depth == s.depsAt {
				s.depsAt = 0
			}
			if s.depth > 0 {
				s.depth--
			}
		}
	}
}

// lastWord is the identifier ending s, ignoring trailing spaces.
func lastWord(s string) string {
	s = strings.TrimRight(s, " \t")
	i := len(s)
	for i > 0 && (s[i-1] == '_' || s[i-1] >= 'a' && s[i-1] <= 'z' || s[i-1] >= 'A' && s[i-1] <= 'Z' || s[i-1] >= '0' && s[i-1] <= '9') {
		i--
	}
	return s[i:]
}
