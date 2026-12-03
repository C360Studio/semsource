package golang

import (
	goast "go/ast"
	"go/build/constraint"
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

// ignoredGenerator reports a file whose build constraint names the `ignore`
// tag, the convention for a `go run` generator no build of the package selects.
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
			if err == nil && namesTag(expr, "ignore") {
				return true
			}
		}
	}
	return false
}

// namesTag reports whether expr mentions tag anywhere.
func namesTag(expr constraint.Expr, tag string) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return e.Tag == tag
	case *constraint.NotExpr:
		return namesTag(e.X, tag)
	case *constraint.AndExpr:
		return namesTag(e.X, tag) || namesTag(e.Y, tag)
	case *constraint.OrExpr:
		return namesTag(e.X, tag) || namesTag(e.Y, tag)
	}
	return false
}
