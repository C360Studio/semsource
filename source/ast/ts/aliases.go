package ts

import (
	"encoding/json"
	"path"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/source/ast"
)

// Path aliases (#704, ts-path-aliases): a non-relative specifier resolves
// through the nearest tsconfig.json/jsconfig.json `paths`, then SvelteKit's
// `$lib`. Every directory below is repo-root-relative in slash form, and the
// lookups never climb above the source root.

// tsPathRule is one `compilerOptions.paths` entry. A pattern holds at most one
// `*`; targets are already joined onto the config's base directory.
type tsPathRule struct {
	prefix, suffix string
	wildcard       bool
	targets        []string
}

// tsAliasConfig is what the alias lookup needs for one importing directory.
type tsAliasConfig struct {
	paths  []tsPathRule
	libDir string // `$lib`'s directory; "" when no svelte.config.* is found
}

var svelteConfigNames = []string{"svelte.config.js", "svelte.config.ts", "svelte.config.mjs", "svelte.config.cjs"}

// resolveTSAlias resolves a non-relative specifier written in fromRelPath to
// the slash-form path to probe, without extension. Matched `paths` targets are
// tried in order, then `$lib`.
func (p *Parser) resolveTSAlias(spec, fromRelPath string) (relPath string, ok bool) {
	cfg := p.aliasConfig(path.Dir(filepath.ToSlash(fromRelPath)))
	for _, target := range matchTSPaths(cfg.paths, spec) {
		if rel, ok := p.probeTSModule(target); ok {
			return rel, true
		}
	}
	// shortcut: `$lib` is SvelteKit's default src/lib; kit.files.lib and
	// kit.alias are not read (they need JavaScript evaluated), upgrade when a
	// corpus moves its lib directory.
	if cfg.libDir != "" && (spec == "$lib" || strings.HasPrefix(spec, "$lib/")) {
		return p.probeTSModule(path.Join(cfg.libDir, strings.TrimPrefix(spec, "$lib")))
	}
	return "", false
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
					cfg.paths = p.readTSPaths(d, name)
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

// readTSPaths reads compilerOptions.paths from the config at dir/name, joining
// each target onto baseUrl (or the config's own directory). An unreadable or
// unparsable config gives no rules.
//
// shortcut: `extends` is not followed, so an inherited `paths` stays
// unresolved; upgrade when a corpus keeps its paths in a base config.
func (p *Parser) readTSPaths(dir, name string) []tsPathRule {
	content, err := ast.ReadInRoot(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(path.Join(dir, name))))
	if err != nil {
		return nil
	}
	var doc struct {
		CompilerOptions struct {
			BaseURL string              `json:"baseUrl"`
			Paths   map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if json.Unmarshal(stripJSONC(content), &doc) != nil {
		return nil
	}
	base := path.Join(dir, filepath.ToSlash(doc.CompilerOptions.BaseURL))
	var rules []tsPathRule
	for pattern, targets := range doc.CompilerOptions.Paths {
		rule := tsPathRule{prefix: pattern}
		if i := strings.IndexByte(pattern, '*'); i >= 0 {
			if strings.Count(pattern, "*") > 1 {
				continue // TypeScript rejects such a pattern too
			}
			rule.prefix, rule.suffix, rule.wildcard = pattern[:i], pattern[i+1:], true
		}
		for _, t := range targets {
			rule.targets = append(rule.targets, path.Join(base, filepath.ToSlash(t)))
		}
		rules = append(rules, rule)
	}
	return rules
}

// matchTSPaths returns the targets spec maps to, as TypeScript picks them: an
// exact pattern first, else the wildcard pattern with the longest prefix, its
// `*` replaced by what it matched.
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
