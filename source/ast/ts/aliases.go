package ts

import (
	"bytes"
	"encoding/json"
	"path"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/source/ast"
	sitter "github.com/smacker/go-tree-sitter"
)

// Path aliases (#704, ts-path-aliases): a non-relative specifier resolves
// through the nearest tsconfig.json/jsconfig.json `paths`, then SvelteKit's
// `$lib`. Every directory below is repo-root-relative in slash form, and the
// lookups never climb above the source root.

// tsPathRule is one `compilerOptions.paths` entry, in declaration order. A
// pattern holds at most one `*`; targets are kept as written, relative to the
// config's base directory.
type tsPathRule struct {
	prefix, suffix string
	wildcard       bool
	targets        []string
}

// tsAliasConfig is what the alias lookup needs for one importing directory.
type tsAliasConfig struct {
	base   string // directory `paths` targets are relative to (baseUrl or the config's own)
	paths  []tsPathRule
	libDir string // `$lib`'s directory; "" when no svelte.config.* is found
}

var svelteConfigNames = []string{"svelte.config.js", "svelte.config.ts", "svelte.config.mjs", "svelte.config.cjs"}

// resolveTSAlias resolves a non-relative specifier written in fromRelPath to
// an in-tree file. Matched `paths` targets are tried in order, then `$lib`.
func (p *Parser) resolveTSAlias(spec, fromRelPath string) (relPath string, ok bool) {
	for _, joined := range p.aliasTargets(spec, fromRelPath) {
		if rel, ok := p.probeTSAliasTarget(joined); ok {
			return rel, true
		}
	}
	return "", false
}

// aliasTargets lists, in the order they are tried, the normalized
// repo-root-relative paths a non-relative specifier written in fromRelPath
// names: matched `paths` targets, then `$lib`. Nothing is probed here.
func (p *Parser) aliasTargets(spec, fromRelPath string) []string {
	cfg := p.aliasConfig(path.Dir(filepath.ToSlash(fromRelPath)))
	var out []string
	for _, target := range matchTSPaths(cfg.paths, spec) {
		// A substitution can make the target absolute (`*` -> `*` with
		// "/outside/m"): it names a file outside this checkout.
		if isAbsPath(target) {
			continue
		}
		// Substitute first, then normalize the whole path once, so the
		// probed file and the ID built from it are the same path.
		out = append(out, path.Join(cfg.base, target))
	}
	// shortcut: `$lib` is SvelteKit's default src/lib; kit.files.lib and
	// kit.alias are not read (they need JavaScript evaluated), upgrade when a
	// corpus moves its lib directory.
	if cfg.libDir != "" && (spec == "$lib" || strings.HasPrefix(spec, "$lib/")) {
		out = append(out, path.Join(cfg.libDir, strings.TrimPrefix(spec, "$lib")))
	}
	return out
}

// DefaultImports maps each name a script default-imports to its module
// specifier (`import Button from './Button.svelte'` -> Button ->
// "./Button.svelte").
func DefaultImports(root *sitter.Node, content []byte) map[string]string {
	return extractDefaultImports(root, content)
}

// ResolveComponentImport resolves spec, a default import's `.svelte` module
// specifier written in fromRelPath (relative, or through tsconfig `paths` or
// `$lib`), to that in-tree file's repo-root-relative path. Anything else,
// including a package component or a path above the root, gives ok=false.
//
// shortcut: the specifier itself must end in .svelte, so a `paths` alias whose
// target alone names the file (`"@button": ["./Button.svelte"]`) stays
// unresolved; upgrade when a corpus imports components that way.
func (p *Parser) ResolveComponentImport(spec, fromRelPath string) (relPath string, ok bool) {
	if !strings.HasSuffix(spec, ".svelte") {
		return "", false
	}
	candidates := []string{path.Join(path.Dir(filepath.ToSlash(fromRelPath)), spec)}
	if !strings.HasPrefix(spec, ".") {
		candidates = p.aliasTargets(spec, fromRelPath)
	}
	for _, c := range candidates {
		if c == ".." || strings.HasPrefix(c, "../") || !p.fileInRoot(c) {
			continue
		}
		return filepath.FromSlash(c), true
	}
	return "", false
}

// probeTSAliasTarget resolves a normalized alias target (`paths` or `$lib`). A target that
// already names a source file is that file or nothing, as in TypeScript;
// otherwise it is probed like a relative specifier.
func (p *Parser) probeTSAliasTarget(joined string) (relPath string, ok bool) {
	for _, ext := range tsExtensions {
		if strings.HasSuffix(joined, ext) {
			if joined == ".." || strings.HasPrefix(joined, "../") || !p.fileInRoot(joined) {
				return "", false
			}
			return filepath.FromSlash(joined), true
		}
	}
	return p.probeTSModule(joined)
}

// aliasConfig finds, for dir, the nearest tsconfig/jsconfig and the nearest
// svelte.config.*, memoized per parsed file (reset with moduleInfoMemo).
func (p *Parser) aliasConfig(dir string) tsAliasConfig {
	if cfg, ok := p.aliasMemo[dir]; ok {
		return cfg
	}
	var cfg tsAliasConfig
	foundTS, foundSvelte := false, false
	for d := dir; ; d = path.Dir(d) {
		if !foundTS {
			for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
				if p.fileInRoot(path.Join(d, name)) {
					cfg.base, cfg.paths = p.readTSPaths(d, name)
					foundTS = true
					break
				}
			}
		}
		if !foundSvelte {
			for _, name := range svelteConfigNames {
				if p.fileInRoot(path.Join(d, name)) {
					cfg.libDir = path.Join(d, "src", "lib")
					foundSvelte = true
					break
				}
			}
		}
		if (foundTS && foundSvelte) || d == "." || d == "/" {
			break
		}
	}
	if p.aliasMemo == nil {
		p.aliasMemo = make(map[string]tsAliasConfig)
	}
	p.aliasMemo[dir] = cfg
	return cfg
}

// readTSPaths reads compilerOptions.paths from the config at dir/name, in
// declaration order, with the directory its targets are relative to (baseUrl,
// or the config's own). An unreadable or unparsable config gives no rules.
//
// shortcut: `extends` is not followed, so an inherited `paths` stays
// unresolved; upgrade when a corpus keeps its paths in a base config.
// shortcut: an absolute baseUrl or target is dropped (it names a place outside
// this checkout's layout); upgrade when a corpus writes absolute paths that
// point inside its own root.
func (p *Parser) readTSPaths(dir, name string) (base string, rules []tsPathRule) {
	content, err := ast.ReadInRoot(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(path.Join(dir, name))))
	if err != nil {
		return "", nil
	}
	var doc struct {
		CompilerOptions struct {
			BaseURL string          `json:"baseUrl"`
			Paths   json.RawMessage `json:"paths"`
		} `json:"compilerOptions"`
	}
	if json.Unmarshal(stripJSONC(content), &doc) != nil || isAbsPath(doc.CompilerOptions.BaseURL) {
		return "", nil
	}
	entries, ok := decodeOrderedPaths(doc.CompilerOptions.Paths)
	if !ok {
		return "", nil
	}
	for _, e := range entries {
		rule := tsPathRule{prefix: e.pattern}
		if i := strings.IndexByte(e.pattern, '*'); i >= 0 {
			if strings.Count(e.pattern, "*") > 1 {
				continue // TypeScript rejects such a pattern too
			}
			rule.prefix, rule.suffix, rule.wildcard = e.pattern[:i], e.pattern[i+1:], true
		}
		for _, t := range e.targets {
			if !isAbsPath(t) {
				rule.targets = append(rule.targets, filepath.ToSlash(t))
			}
		}
		rules = append(rules, rule)
	}
	return path.Join(dir, filepath.ToSlash(doc.CompilerOptions.BaseURL)), rules
}

type pathsEntry struct {
	pattern string
	targets []string
}

// decodeOrderedPaths decodes a `paths` object keeping declaration order, which
// breaks a tie between equally long wildcard prefixes. Absent paths is ok.
func decodeOrderedPaths(raw json.RawMessage) ([]pathsEntry, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var out []pathsEntry
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		var e pathsEntry
		e.pattern, _ = tok.(string)
		if dec.Decode(&e.targets) != nil {
			return nil, false
		}
		out = append(out, e)
	}
	return out, true
}

func isAbsPath(p string) bool {
	return path.IsAbs(filepath.ToSlash(p)) || filepath.IsAbs(p) || filepath.VolumeName(p) != ""
}

// matchTSPaths returns the targets spec maps to, as TypeScript picks them: an
// exact pattern first, else the wildcard pattern with the longest prefix (the
// first declared on a tie), its `*` replaced by what it matched.
func matchTSPaths(rules []tsPathRule, spec string) []string {
	var best *tsPathRule
	for i := range rules {
		r := &rules[i]
		if !r.wildcard {
			if r.prefix == spec {
				return r.targets
			}
			continue
		}
		if len(spec) < len(r.prefix)+len(r.suffix) || !strings.HasPrefix(spec, r.prefix) || !strings.HasSuffix(spec, r.suffix) {
			continue
		}
		if best == nil || len(r.prefix) > len(best.prefix) {
			best = r
		}
	}
	if best == nil {
		return nil
	}
	star := spec[len(best.prefix) : len(spec)-len(best.suffix)]
	out := make([]string, 0, len(best.targets))
	for _, t := range best.targets {
		out = append(out, strings.Replace(t, "*", star, 1))
	}
	return out
}

// fileInRoot reports whether rel (slash form) is a file inside the source root;
// ast.FileExists refuses one that resolves outside it.
func (p *Parser) fileInRoot(rel string) bool {
	return ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(rel)))
}

// stripJSONC removes // and /* */ comments outside strings and a comma that
// only whitespace or comments separate from a closing } or ], which
// tsconfig.json allows and encoding/json does not.
func stripJSONC(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inString {
			out = append(out, c)
			if c == '\\' && i+1 < len(src) {
				i++
				out = append(out, src[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				out = append(out, '\n')
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(string(src[i+2:]), "*/")
			if end < 0 {
				return out
			}
			i += end + 3
			out = append(out, ' ')
		case c == '}' || c == ']':
			// Drop a trailing comma: the last non-space byte already emitted.
			j := len(out) - 1
			for j >= 0 && isJSONSpace(out[j]) {
				j--
			}
			if j >= 0 && out[j] == ',' {
				out = append(out[:j], out[j+1:]...)
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}

func isJSONSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
