package java

import (
	"path/filepath"
	"sort"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/source/ast"
)

// resolver state is refreshed per ParseFile (see Parser.pkg / importMap /
// localKinds). It lets a type reference resolve to the entity ID of its
// DEFINITION — same-file, same-package (sibling file), or an imported type in
// another package — so `extends` / `implements` / field-type edges connect
// instead of dangling (task #46, code-reference-resolution).

// staticImportKey prefixes the extra key a single static import adds: a space
// no Java name holds, so no lookup of a simple name meets it.
const staticImportKey = "static "

// extractImportMap builds simpleName -> fully-qualified name from a file's
// `import a.b.C;` declarations. A wildcard import (`import a.b.*;`) cannot bind
// a specific simple name, so it is kept only as the key "a.b.*", which no simple
// name equals: onDemandImports reads it back as evidence of what a name can mean.
func extractImportMap(root *sitter.Node, content []byte) map[string]string {
	m := make(map[string]string)
	for i := 0; i < int(root.NamedChildCount()); i++ {
		child := root.NamedChild(i)
		if child.Type() != "import_declaration" {
			continue
		}
		raw := string(content[child.StartByte():child.EndByte()])
		wildcard := strings.Contains(raw, "*")
		static := false
		for j := 0; j < int(child.ChildCount()); j++ {
			if child.Child(j).Type() == "static" {
				static = true
			}
		}
		for j := 0; j < int(child.NamedChildCount()); j++ {
			n := child.NamedChild(j)
			if n.Type() != "scoped_identifier" && n.Type() != "identifier" {
				continue
			}
			fqn := string(content[n.StartByte():n.EndByte()])
			if wildcard {
				m[fqn+".*"] = fqn
			} else if idx := strings.LastIndex(fqn, "."); idx >= 0 {
				m[fqn[idx+1:]] = fqn
				if static {
					// Kept beside the binding so the name binds as before, but a
					// static import never proves a type outside the tree to a peer
					// lookup (java-cross-repository-calls D3).
					m[staticImportKey+fqn[idx+1:]] = fqn
				}
			} else {
				m[fqn] = fqn
			}
		}
	}
	return m
}

// extractLocalKinds pre-scans a file's top-level type declarations into a
// name -> entity-kind table, so an unknown-kind reference (a field/return type)
// that names a type defined in the SAME file resolves to that type's real kind
// (D5). Built before edge extraction so it is order-independent within the file.
func extractLocalKinds(root *sitter.Node, content []byte) map[string]ast.CodeEntityType {
	kinds := make(map[string]ast.CodeEntityType)
	for i := 0; i < int(root.NamedChildCount()); i++ {
		child := root.NamedChild(i)
		kind, ok := typeDeclKind(child.Type())
		if !ok {
			continue
		}
		if nameNode := child.ChildByFieldName("name"); nameNode != nil {
			kinds[string(content[nameNode.StartByte():nameNode.EndByte()])] = kind
		}
	}
	return kinds
}

// parentIDs builds the entity IDs of the types an `extends` or `implements`
// clause names, written in the type declared at scope. A name is found as a
// call's type is (resolveClass), so the stored edge and the call walk agree on
// a type's parent, and the ID is the definition's own, with its real kind. A
// name that resolves to no in-tree type and no `external:` or `builtin:`
// marker gives nothing.
func (p *Parser) parentIDs(names []string, fromRelPath string, scope []string) []string {
	var ids []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		// The builtin: marker only displays a builtin spelling no type binds;
		// it is not an identity, and a withheld binding gets none (#834).
		if isBuiltinType(name) {
			if b := p.bindingOf(name, fromRelPath, strings.Join(scope, ".")); b.cm == nil && !b.withheld &&
				(b.proved == "" || b.proved == "java.lang."+name) {
				ids = append(ids, "builtin:"+name)
				continue
			}
		}
		cm, rel, ext := p.resolveClass(name, fromRelPath, strings.Join(scope, "."))
		switch {
		case cm != nil:
			outer := cm.methodScope[:len(cm.methodScope)-1]
			ids = append(ids, ast.NewScopedCodeEntity(p.authority, "java", p.project, cm.kind, outer, cm.name, rel).ID)
		case ext != "":
			ids = append(ids, "external:"+ext)
		}
	}
	return ids
}

// typeRefID builds the entity ID for an unknown-kind reference (a field, return,
// or parameter type) written in the type declared at scope. A bare name is first
// looked up as a member type from that scope outward (type_scope.go), which can
// answer that it must give no edge: "". Otherwise its kind is not knowable from
// position, so it resolves only against a SAME-FILE top-level definition via the
// local-kind table (D5); any other cross-file unknown-kind reference stays inert
// (a non-goal) rather than guess a kind.
func (p *Parser) typeRefID(name, fromRelPath string, scope []string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if strings.Contains(name, ".") {
		return "external:" + name
	}
	id, found := p.scopedTypeID(name, scope)
	if id != "" {
		return id
	}
	if isBuiltinType(name) {
		return "builtin:" + name
	}
	if found {
		return ""
	}
	if kind, ok := p.localKinds[name]; ok {
		return ast.NewCodeEntity(p.authority, "java", p.project, kind, name, fromRelPath).ID
	}
	// Unresolved cross-file / unknown-kind: keep the historical local construction
	// (now via NewCodeEntity, so SystemSlug is applied). Inert if no entity exists.
	return ast.NewCodeEntity(p.authority, "java", p.project, ast.TypeType, name, fromRelPath).ID
}

// resolveJavaTypeIn resolves an unqualified type name to the repo-root-relative
// path of the file that defines it, binding it through importMap: the imports of
// the file the name was written in. It returns (relPath, "", true) for an in-tree
// definition; ("", fqn, false) for an imported but out-of-tree type; and
// ("", "", false) when the name is unknown. doubt reports a same-package file
// the name may bind to that cannot be proved (packageFile). Import binding takes
// precedence over same-package layout.
func (p *Parser) resolveJavaTypeIn(name, fromRelPath string, importMap map[string]string) (relPath, external string, ok, doubt bool) {
	if fqn, imported := importMap[name]; imported {
		if rel, found := p.fqnToRelPath(fqn, fromRelPath); found {
			return rel, "", true, false
		}
		return "", fqn, false, false // imported from another (out-of-tree) package
	}
	relPath, ok, doubt = p.packageFile(name, fromRelPath)
	return relPath, "", ok, doubt
}

// packageFile is the one package-local lookup: the file of the type name a
// member of the referrer's package, assuming the standard
// one-public-type-per-eponymous-file layout, so `Base` lives in a `Base.java`
// of the package. The referrer's own directory wins outright, as the sources
// javac compiles win over the classpath (a test class shadowing a main class).
//
// A Gradle or Maven module splits one package across its source sets (#808):
// `src/test/java/a` and `src/main/java/a` are one package, and a test compiles
// against main (and Gradle's testFixtures). So a referrer under
// `<module>/src/<set>/java` also probes the same package path under its own
// module's other source roots. A file of that path under exactly one
// root its set compiles against (test: main and testFixtures; testFixtures:
// main) binds. Any other match is doubt, never a binding: two visible roots,
// or a root whose visibility is not known (a source set other than these, such
// as integrationTest, either way). main compiles against no other set, so its
// lookup is unchanged.
//
// A package-private type sharing another file (e.g. `Base` declared inside
// `Types.java`) is not found here and gives no edge — a missing edge, never a
// wrong one. Resolving that would need a sibling-file scan (as Go does); out of
// scope for the common Java case.
func (p *Parser) packageFile(name, fromRelPath string) (relPath string, found, doubt bool) {
	dir := filepath.ToSlash(filepath.Dir(fromRelPath))
	cand := name + ".java"
	if dir != "." && dir != "" {
		cand = dir + "/" + cand
	}
	if ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(cand))) {
		return filepath.FromSlash(cand), true, false
	}
	own := filepath.ToSlash(p.sourceRootPrefix(fromRelPath))
	if layoutSuffix(own) == "" {
		return "", false, false
	}
	parts := strings.Split(own, "/")
	set := parts[len(parts)-2]
	if set == "main" {
		return "", false, false
	}
	module := strings.Join(parts[:len(parts)-3], "/")
	pkgFile := strings.TrimPrefix(cand, own+"/")
	var hit string
	matches := 0
	// The own root's probe is the own-directory miss above.
	for _, root := range p.moduleSourceRoots(module) {
		rel := filepath.FromSlash(root + "/" + pkgFile)
		if !ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, rel)) {
			continue
		}
		rootParts := strings.Split(root, "/")
		if !compilesAgainst(set, rootParts[len(rootParts)-2]) {
			return "", false, true
		}
		matches++
		hit = rel
	}
	switch matches {
	case 0:
		return "", false, false
	case 1:
		return hit, true, false
	}
	return "", false, true
}

// compilesAgainst reports a Gradle or Maven source set whose compilation sees
// another's classes by convention: test sees main and testFixtures, and
// testFixtures sees main.
func compilesAgainst(set, other string) bool {
	switch set {
	case "test":
		return other == "main" || other == "testFixtures"
	case "testFixtures":
		return other == "main"
	}
	return false
}

// moduleSourceRoots lists module's source roots (`<module>/src/*/java`),
// repo-root-relative with forward slashes, sorted, memoized for this ParseFile
// beside siblingSourceRoots' layouts.
func (p *Parser) moduleSourceRoots(module string) []string {
	pattern := "src/*/java"
	if module != "" {
		pattern = module + "/" + pattern
	}
	key := "module:" + pattern
	if roots, ok := p.sourceRoots[key]; ok {
		return roots
	}
	var roots []string
	matches, _ := filepath.Glob(filepath.Join(p.repoRoot, filepath.FromSlash(pattern)))
	for _, m := range matches {
		if rel, err := filepath.Rel(p.repoRoot, m); err == nil {
			roots = append(roots, filepath.ToSlash(rel))
		}
	}
	sort.Strings(roots)
	if p.sourceRoots == nil {
		p.sourceRoots = make(map[string][]string)
	}
	p.sourceRoots[key] = roots
	return roots
}

// fqnToRelPath maps a fully-qualified type name to its file, probing the source
// tree. The source-root prefix is derived by stripping the referrer's package
// path from its directory (so `src/main/java/a/B.java` in package `a` yields the
// prefix `src/main/java/`); the FQN's dotted path is joined under that prefix,
// with a repoRoot-relative probe as a fallback.
//
// A multi-module repo (Gradle/Maven) has one source root PER MODULE, so a type
// imported from a sibling module lives under a root the referrer's own prefix
// never reaches. Measured on OSH Core, that left 4,682 call targets marked
// `external:` despite naming an in-repo package. Sibling roots are therefore
// probed too — after the referrer's own root, which still wins outright, and
// only when the FQN is found under exactly ONE of them.
func (p *Parser) fqnToRelPath(fqn, fromRelPath string) (string, bool) {
	// One file resolves the same FQN once per call site, and each miss costs a
	// stat per source root. Memoized for this ParseFile only, so the filesystem
	// is still re-read on the next parse.
	//
	// The key includes the REFERRER, because the first probe is relative to the
	// referrer's own source root: an ancestor walk resolves names as written in
	// another file, and in a repo where two modules declare the same FQN each
	// referrer must legitimately get its own module's copy.
	key := fqn + "\x00" + fromRelPath
	if hit, ok := p.fqnMemo[key]; ok {
		return hit.relPath, hit.ok
	}
	relPath, found, ambiguous := p.probeFQN(fqn, fromRelPath)
	if p.fqnMemo == nil {
		p.fqnMemo = make(map[string]fqnResult)
	}
	p.fqnMemo[key] = fqnResult{relPath: relPath, ok: found, ambiguous: ambiguous}
	if ambiguous {
		p.ambiguousFQNs[fqn] = true
	}
	return relPath, found
}

// fqnResult is one memoized FQN lookup. `ambiguous` distinguishes "this name is
// in the tree more than once" from "this name is not in the tree at all" — the
// two are both unresolved, but only the latter is genuinely external.
type fqnResult struct {
	relPath   string
	ok        bool
	ambiguous bool
}

// fqnIsAmbiguous reports whether a previously-probed FQN matched several source
// roots. Tracked by FQN alone — independent of which file asked — because the
// question "is this name in the tree more than once?" is a property of the tree.
// Valid only after fqnToRelPath has been called for that FQN.
func (p *Parser) fqnIsAmbiguous(fqn string) bool {
	return p.ambiguousFQNs[fqn]
}

// probeFQN does the actual filesystem probing behind fqnToRelPath.
func (p *Parser) probeFQN(fqn, fromRelPath string) (relPath string, found, ambiguous bool) {
	fqnPath := filepath.FromSlash(strings.ReplaceAll(fqn, ".", "/")) + ".java"
	for _, cand := range []string{
		filepath.Join(p.sourceRootPrefix(fromRelPath), fqnPath),
		fqnPath,
	} {
		if ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, cand)) {
			return cand, true, false
		}
	}
	var hit string
	matches := 0
	for _, root := range p.siblingSourceRoots(fromRelPath) {
		cand := filepath.Join(root, fqnPath)
		if ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, cand)) {
			matches++
			hit = cand
		}
	}
	if matches == 1 {
		return hit, true, false
	}
	// Zero matches, or the same FQN path under several roots — the latter is
	// ambiguous, so it stays unresolved rather than resolving to an arbitrary
	// module, and callers must not mistake it for a third-party type.
	return "", false, matches > 1
}

// siblingSourceRoots lists the repo's other source roots that share the
// referrer's layout convention (e.g. every `*/src/main/java`). It is discovered
// by bounded globbing rather than a tree walk, and memoized for the duration of
// one ParseFile so the result cannot go stale across a watch-mode re-parse.
// A repo with no recognised layout yields none, leaving behavior unchanged.
//
// The memo is keyed by the referrer's LAYOUT, not taken once per ParseFile: an
// ancestor walk resolves names as written in other files, and the first such
// referrer may have no recognised layout (its package does not mirror its
// directory). A single memo let that referrer's empty answer stand for every
// later lookup in the file, so which edges resolved depended on walk order.
func (p *Parser) siblingSourceRoots(fromRelPath string) []string {
	layout := layoutSuffix(p.sourceRootPrefix(fromRelPath))
	if layout == "" {
		return nil
	}
	if roots, ok := p.sourceRoots[layout]; ok {
		return visibleRoots(fromRelPath, roots)
	}
	var roots []string
	// Modules sit one or two levels below the repo root in practice
	// (`sensorhub-core/...`, `lib-ogc/swe-common-core/...`).
	// The repository root may itself be a module (review round 1 on #837).
	for _, depth := range []string{"", "*/", "*/*/"} {
		pattern := filepath.Join(p.repoRoot, filepath.FromSlash(depth+layout))
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, m := range matches {
			if rel, relErr := filepath.Rel(p.repoRoot, m); relErr == nil {
				roots = append(roots, rel)
			}
		}
	}
	// Sorted so resolution never depends on filesystem enumeration order.
	sort.Strings(roots)
	if p.sourceRoots == nil {
		p.sourceRoots = make(map[string][]string)
	}
	p.sourceRoots[layout] = roots
	return visibleRoots(fromRelPath, roots)
}

// visibleRoots keeps the roots a referrer's compilation can see: production
// code (src/main) sees no other source set, a test or other set sees every
// root (review round 2 on #837).
func visibleRoots(fromRelPath string, roots []string) []string {
	if sourceSet(fromRelPath) != "main" {
		return roots
	}
	var out []string
	for _, r := range roots {
		if visibleFrom(fromRelPath, r) {
			out = append(out, r)
		}
	}
	return out
}

// sourceSet names the build-tool source set a path lies in (the <set> of
// src/<set>/java), or "" outside that layout.
func sourceSet(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "src" && parts[i+2] == "java" {
			return parts[i+1]
		}
	}
	return ""
}

// visibleFrom reports whether rel, a file or source root, can be on the
// classpath of the file from: a main source set sees only main sources and
// sources outside any recognised layout, which stay uncertain.
func visibleFrom(from, rel string) bool {
	set := sourceSet(rel)
	return sourceSet(from) != "main" || set == "" || set == "main"
}

// layoutSuffix returns a glob for the build-tool layout a source root ends with,
// or "" for a flat layout. The middle segment stays a wildcard so a referrer
// under `src/test/java` still reaches `src/main/java` roots — the common case of
// a test calling the code it exercises.
func layoutSuffix(sourceRoot string) string {
	parts := strings.Split(filepath.ToSlash(sourceRoot), "/")
	if len(parts) < 3 {
		return ""
	}
	tail := parts[len(parts)-3:]
	if tail[0] == "src" && tail[2] == "java" {
		return "src/*/java"
	}
	return ""
}

// sourceRootPrefix returns the referrer's directory with its package path suffix
// removed — the on-disk root that fully-qualified names are resolved against.
// Returns "" (repoRoot) when the layout does not mirror the package. The package
// is the REFERRER's: during an ancestor walk that is another file, often in
// another module, and stripping the parsed file's package from it finds no root.
func (p *Parser) sourceRootPrefix(fromRelPath string) string {
	dir := filepath.Dir(fromRelPath)
	pkg := p.packageFor(fromRelPath)
	if pkg == "" {
		return dir
	}
	pkgPath := filepath.FromSlash(strings.ReplaceAll(pkg, ".", "/"))
	if dir == pkgPath {
		return ""
	}
	if trimmed := strings.TrimSuffix(dir, string(filepath.Separator)+pkgPath); trimmed != dir {
		return trimmed
	}
	return ""
}
