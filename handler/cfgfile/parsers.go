package cfgfile

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/mod/modfile"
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

// ParseGoMod parses the content of a go.mod file with the go command's own
// grammar (golang.org/x/mod/modfile), so a require directive is read however
// it is spaced or commented, as in "require ( // direct", and a file the go
// command cannot read is an error rather than a partial result. A partial
// result would be evidence that every dependency it missed was removed (#421).
// Returns an error if the content is empty, does not parse, or has no module
// directive.
func ParseGoMod(content []byte) (*GoModResult, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, fmt.Errorf("go.mod: empty content")
	}
	f, err := modfile.ParseLax("go.mod", content, nil)
	if err != nil {
		return nil, fmt.Errorf("go.mod: %w", err)
	}
	if f.Module == nil || f.Module.Mod.Path == "" {
		return nil, fmt.Errorf("go.mod: missing module directive")
	}
	result := &GoModResult{Module: f.Module.Mod.Path}
	if f.Go != nil {
		result.GoVersion = f.Go.Version
	}
	for _, r := range f.Require {
		result.Deps = append(result.Deps, GoModDep{Path: r.Mod.Path, Version: r.Mod.Version, Indirect: r.Indirect})
	}
	return result, nil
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

// ParseDockerfile parses the content of a Dockerfile. It reads logical lines
// as Docker does (continuations joined, the `# escape=` directive honoured)
// and takes each FROM's image after its --name=value flags and before
// AS <name>. A FROM naming an earlier stage, or whose image name still holds
// a build argument, yields no image (#890). A FROM of any other shape, or a
// line the scanner cannot read whole, is an error: a shorter list would mark
// live images declaration_removed (#421).
func ParseDockerfile(content []byte) (*DockerfileResult, error) {
	lines, err := dockerfileLogicalLines(content)
	if err != nil {
		return nil, err
	}
	result := &DockerfileResult{}
	seen := make(map[string]bool)
	stages := make(map[string]bool)
	for _, l := range lines {
		fields := strings.Fields(l.text)
		switch strings.ToUpper(fields[0]) {
		case "FROM":
			ref, alias, err := parseDockerFrom(fields[1:])
			if err != nil {
				return nil, fmt.Errorf("dockerfile line %d: %w", l.num, err)
			}
			skip := stages[strings.ToLower(ref)] || strings.Contains(imageName(ref), "$")
			if alias != "" {
				stages[strings.ToLower(alias)] = true
			}
			if !skip && !seen[ref] {
				seen[ref] = true
				result.BaseImages = append(result.BaseImages, ref)
			}
		case "EXPOSE":
			if port := strings.TrimSpace(l.text[len(fields[0]):]); port != "" {
				result.ExposedPorts = append(result.ExposedPorts, port)
			}
		}
	}
	return result, nil
}

// dockerLine is one logical Dockerfile instruction and the physical line it
// starts on.
type dockerLine struct {
	num  int
	text string
}

// dockerDirectiveRE matches a parser directive line, e.g. "# escape=`".
var dockerDirectiveRE = regexp.MustCompile(`^#\s*([A-Za-z]+)\s*=\s*(\S+)\s*$`)

// dockerfileLogicalLines joins continued lines and drops blank and comment
// lines, including those inside a continuation, as Docker's parser does.
// Parser directives are read only before the first other line.
func dockerfileLogicalLines(content []byte) ([]dockerLine, error) {
	escape := "\\"
	directives := true
	var out []dockerLine
	var cur strings.Builder
	continued := false
	start := 0
	// An editor's UTF-8 byte order mark would hide the first instruction or
	// directive; Docker strips it too (#890 review round 1).
	content = bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for n := 1; scanner.Scan(); n++ {
		raw := scanner.Text()
		line := strings.TrimSpace(raw)
		if directives {
			if m := dockerDirectiveRE.FindStringSubmatch(line); m != nil {
				if strings.EqualFold(m[1], "escape") && (m[2] == "`" || m[2] == "\\") {
					escape = m[2]
				}
				continue
			}
			directives = false
		}
		if line == "" || line[0] == '#' {
			continue
		}
		if !continued {
			start = n
		}
		trimmed := strings.TrimRight(raw, " \t\r")
		if continuesDockerLine(trimmed, escape) {
			cur.WriteString(trimmed[:len(trimmed)-1])
			continued = true
			continue
		}
		cur.WriteString(raw)
		out = appendDockerLine(out, start, cur.String())
		cur.Reset()
		continued = false
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read Dockerfile: %w", err)
	}
	if continued {
		out = appendDockerLine(out, start, cur.String())
	}
	return out, nil
}

// continuesDockerLine reports whether a right-trimmed physical line ends in
// the escape character that continues it. As in BuildKit's
// ([^e])e[ \t]*$|^e[ \t]*$, an escape preceded by another escape does not
// continue, so `COPY app.exe C:\\` ends its instruction.
func continuesDockerLine(trimmed, escape string) bool {
	if !strings.HasSuffix(trimmed, escape) {
		return false
	}
	rest := trimmed[:len(trimmed)-len(escape)]
	return !strings.HasSuffix(rest, escape)
}

func appendDockerLine(out []dockerLine, num int, text string) []dockerLine {
	if text = strings.TrimSpace(text); text != "" {
		out = append(out, dockerLine{num: num, text: text})
	}
	return out
}

// parseDockerFrom reads FROM's arguments: [--name=value ...] <image> [AS <name>].
func parseDockerFrom(args []string) (ref, alias string, err error) {
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		name, value, ok := strings.Cut(args[0][2:], "=")
		if !ok || name == "" || value == "" {
			return "", "", fmt.Errorf("FROM flag %q is not --name=value", args[0])
		}
		args = args[1:]
	}
	switch {
	case len(args) == 1:
		return args[0], "", nil
	case len(args) == 3 && strings.EqualFold(args[1], "AS"):
		return args[0], args[2], nil
	}
	return "", "", fmt.Errorf("FROM %q is not [--name=value ...] <image> [AS <name>]", strings.Join(args, " "))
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
// Gradle script parser (MVP regex-based)
// ---------------------------------------------------------------------------

// GradleResult holds parsed data from a Gradle script.
type GradleResult struct {
	// Deps is the list of parsed dependency declarations.
	Deps []GradleDep
}

// GradleDep is a single dependency declaration from a Gradle script.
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

// ParseGradle parses the content of a Gradle script. A declaration is
// read only when it starts its own line inside a dependencies block and
// outside that block's constraints block (#807). An empty file yields an empty
// GradleResult; a file whose lines cannot all be read (one over bufio's 64 KiB
// limit) is an error, never a shorter list (#845).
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
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("gradle: %w", err)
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
	// prevWord is the identifier that ended the last line holding code, so
	// a brace alone on its line ("dependencies" then "{") opens the block the
	// line above names (#421: a missed block would read as every dependency
	// removed).
	prevWord string
}

// gradleRuleClosures are the closures inside a dependencies block whose
// coordinates are rules, not declarations.
var gradleRuleClosures = map[string]bool{"constraints": true, "components": true, "modules": true, "capabilities": true}

func (s *gradleBlockScanner) inDependencies() bool {
	return !s.blockComment && s.depsAt > 0 && s.skipAt == 0
}

func (s *gradleBlockScanner) scan(line string) {
	var quote byte
	codeEnd := len(line)
scan:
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
			codeEnd = i
			break scan
		case c == '/' && i+1 < len(line) && line[i+1] == '*':
			s.blockComment = true
			i++
		case c == '{':
			s.depth++
			word := lastWord(line[:i])
			if strings.TrimSpace(line[:i]) == "" {
				word = s.prevWord
			}
			switch {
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
	if code := line[:codeEnd]; strings.TrimSpace(code) != "" {
		s.prevWord = lastWord(code)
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
