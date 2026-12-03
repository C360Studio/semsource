package golang

import (
	goast "go/ast"
	"go/build/constraint"
	"slices"
	"strings"
)

// goIgnoredName reports a file name the go tool never compiles.
func goIgnoredName(name string) bool {
	return strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".")
}

// buildConstrained reports whether f compiles only in some builds: it carries
// a `//go:build` or `// +build` line above its package clause, it imports "C"
// (an implicit cgo constraint), or its name ends in a known GOOS or GOARCH
// suffix (go/build's goodOSArchFile rule, which judges the name before its
// first dot, so impl_linux.gen.go is Linux-only).
func buildConstrained(f *goast.File, name string) bool {
	for _, imp := range f.Imports {
		if imp.Path != nil && imp.Path.Value == `"C"` {
			return true
		}
	}
	for _, g := range f.Comments {
		if g.Pos() >= f.Package {
			break
		}
		for _, c := range g.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				return true
			}
		}
	}
	if dot := strings.Index(name, "."); dot >= 0 {
		name = name[:dot]
	}
	i := strings.Index(name, "_")
	if i < 0 {
		return false
	}
	l := strings.Split(name[i:], "_")
	n := len(l)
	if n >= 2 && knownOS[l[n-2]] && knownArch[l[n-1]] {
		return true
	}
	return knownOS[l[n-1]] || knownArch[l[n-1]]
}

// knownOS and knownArch mirror go/build's syslist (unexported there).
var knownOS = setOf("aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js",
	"linux", "nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos")

var knownArch = setOf("386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64", "mips",
	"mipsle", "mips64", "mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv",
	"riscv64", "s390", "s390x", "sparc", "sparc64", "wasm")

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// ignoredGenerator reports a file no build selects because its constraint
// requires the `ignore` tag, the convention for a `go run` generator: no
// assignment of the other tags satisfies it with `ignore` unset. A constraint
// that merely mentions the tag (`!ignore`, `linux || ignore`) is a library
// file some build compiles.
func ignoredGenerator(f *goast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() >= f.Package {
			break
		}
		for _, c := range g.List {
			if !constraint.IsGoBuild(c.Text) && !constraint.IsPlusBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err == nil && requiresIgnore(expr) {
				return true
			}
		}
	}
	return false
}

// maxIgnoreTags bounds the tag assignments requiresIgnore enumerates.
const maxIgnoreTags = 12

// requiresIgnore reports whether expr is unsatisfiable with the `ignore` tag
// unset. It first folds in what ignore=false forces (an AND with a false side
// is false, an OR with a true side is true), so `ignore && (13 tags)` is
// decided without enumerating anything; only the tags left undecided are then
// tried in every assignment. A remainder with more than maxIgnoreTags tags is
// assumed satisfiable, so its file keeps its vote.
//
// shortcut: a remainder past the cap that is itself unsatisfiable (x && !x and
// 12 more tags) keeps its vote; add a solver if a real generator writes one.
func requiresIgnore(expr constraint.Expr) bool {
	rest, val, decided := foldIgnoreUnset(expr)
	if decided {
		return !val
	}
	var tags []string
	seen := make(map[string]bool)
	rest.Eval(func(tag string) bool {
		if !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
		return false
	})
	if len(tags) > maxIgnoreTags {
		return false
	}
	for mask := 0; mask < 1<<len(tags); mask++ {
		if rest.Eval(func(tag string) bool {
			i := slices.Index(tags, tag)
			return i >= 0 && mask&(1<<i) != 0
		}) {
			return false
		}
	}
	return true
}

// foldIgnoreUnset simplifies expr with the `ignore` tag unset. It returns the
// expression's value when that alone decides it (decided), or else the
// remainder, which no longer mentions `ignore`.
func foldIgnoreUnset(expr constraint.Expr) (rest constraint.Expr, val, decided bool) {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		if e.Tag == "ignore" {
			return nil, false, true
		}
		return e, false, false
	case *constraint.NotExpr:
		x, v, ok := foldIgnoreUnset(e.X)
		if ok {
			return nil, !v, true
		}
		return &constraint.NotExpr{X: x}, false, false
	case *constraint.AndExpr:
		return foldBinary(e.X, e.Y, false, func(x, y constraint.Expr) constraint.Expr { return &constraint.AndExpr{X: x, Y: y} })
	case *constraint.OrExpr:
		return foldBinary(e.X, e.Y, true, func(x, y constraint.Expr) constraint.Expr { return &constraint.OrExpr{X: x, Y: y} })
	}
	return expr, false, false
}

// foldBinary folds an AND (dominant false) or an OR (dominant true): a decided
// side equal to dominant decides the whole; the other decided value drops out.
func foldBinary(xe, ye constraint.Expr, dominant bool, join func(x, y constraint.Expr) constraint.Expr) (constraint.Expr, bool, bool) {
	x, xv, xok := foldIgnoreUnset(xe)
	y, yv, yok := foldIgnoreUnset(ye)
	switch {
	case (xok && xv == dominant) || (yok && yv == dominant):
		return nil, dominant, true
	case xok && yok:
		return nil, !dominant, true
	case xok:
		return y, false, false
	case yok:
		return x, false, false
	}
	return join(x, y), false, false
}
