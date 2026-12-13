package golang

import (
	goast "go/ast"
	"go/build/constraint"
	"strconv"
	"strings"
)

// goIgnoredName reports a file name the go tool never compiles.
func goIgnoredName(name string) bool {
	return strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".")
}

// buildConstrained reports whether f compiles only in some builds: it carries
// a `//go:build` or `// +build` line above its package clause, it imports "C"
// (an implicit cgo constraint; the path is decoded as the compiler decodes it,
// so a raw-string or escaped spelling counts, #563), or its name ends in a known GOOS or GOARCH
// suffix (go/build's goodOSArchFile rule, which judges the name before its
// first dot, so impl_linux.gen.go is Linux-only). A trailing `_test` is dropped
// first, as go/build does, so helper_linux_test.go is Linux-only too.
func buildConstrained(f *goast.File, name string) bool {
	return buildConstraintKey(f, name) != ""
}

// buildConstraintKey names the builds f compiles in, by what buildConstrained
// reads: its `//go:build` expression (normalized; `// +build` lines when it
// has none), "cgo" when it imports "C", and the GOOS/GOARCH its name implies.
// It is "" for a file every build compiles. Two files with equal keys compile
// in the same builds; the key is compared, never evaluated against a platform
// (type-param-binding D2).
func buildConstraintKey(f *goast.File, name string) string {
	var parts []string
	for _, imp := range f.Imports {
		if imp.Path == nil {
			continue
		}
		if path, err := strconv.Unquote(imp.Path.Value); err == nil && path == "C" {
			parts = append(parts, "cgo")
			break
		}
	}
	var goBuild string
	var plusBuild []string
	for _, g := range f.Comments {
		if g.Pos() >= f.Package {
			break
		}
		for _, c := range g.List {
			switch {
			case constraint.IsGoBuild(c.Text):
				goBuild = strings.TrimSpace(c.Text)
				if expr, err := constraint.Parse(c.Text); err == nil {
					goBuild = expr.String()
				}
			case constraint.IsPlusBuild(c.Text):
				plusBuild = append(plusBuild, strings.Join(strings.Fields(c.Text), " "))
			}
		}
	}
	switch {
	case goBuild != "":
		parts = append(parts, "build:"+goBuild)
	case len(plusBuild) > 0:
		parts = append(parts, "+build:"+strings.Join(plusBuild, "&&"))
	}
	if suffix := fileNameConstraint(name); suffix != "" {
		parts = append(parts, suffix)
	}
	return strings.Join(parts, ";")
}

// fileNameConstraint is the GOOS/GOARCH a file name implies (go/build's
// goodOSArchFile rule), as "os_arch", "os" or "arch", or "" for none.
func fileNameConstraint(name string) string {
	if dot := strings.Index(name, "."); dot >= 0 {
		name = name[:dot]
	}
	name = strings.TrimSuffix(name, "_test")
	i := strings.Index(name, "_")
	if i < 0 {
		return ""
	}
	l := strings.Split(name[i:], "_")
	n := len(l)
	if n >= 2 && knownOS[l[n-2]] && knownArch[l[n-1]] {
		return "file:" + l[n-2] + "_" + l[n-1]
	}
	if knownOS[l[n-1]] || knownArch[l[n-1]] {
		return "file:" + l[n-1]
	}
	return ""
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
