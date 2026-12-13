package golang

import (
	"context"
	goast "go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// TestParseDirectory_LocalTypesBindWithinPackageAndVariant pins #718 D1/D2 on
// the #691 round-2 fixture: a bare local type binds to the same file's
// declaration first, else to the one declaration of the package compiled
// under the referring file's build constraint, else to nothing. The oracle is
// each definition's own emitted entity ID, found by file and name.
// spec: code-reference-resolution / Go local type names bind within the package and build variant
func TestParseDirectory_LocalTypesBindWithinPackageAndVariant(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":               "module example.com/fix\n\ngo 1.22\n",
		"fix.go":               "package fix\n\ntype T struct{}\n\nfunc (T) M() {}\n",
		"fix_test.go":          "package fix_test\n\ntype T struct{}\n\nfunc (T) TestOnly() {}\n\nfunc UseT(t T) T { return t }\n\nfunc UseHelper(h Helper) {}\n",
		"helpers_test.go":      "package fix_test\n\ntype Helper struct{}\n",
		"fix_internal_test.go": "package fix\n\nfunc helper(t T) {}\n",
		"impl_darwin.go":       "package fix\n\ntype Platform struct{}\n\nfunc (Platform) Ondarwin() {}\n",
		"impl_linux.go":        "package fix\n\ntype Platform struct{ c Conn }\n\nfunc (Platform) Onlinux() {}\n\nfunc Dial(c Conn) Conn { return c }\n",
		"types_linux.go":       "package fix\n\ntype Conn struct{}\n",
		"types.go":             "package fix\n\ntype Shared struct{}\n\ntype Helper struct{}\n",
		"methods.go":           "package fix\n\nfunc (s *Shared) Do() {}\n\nfunc Take(s Shared) Shared { return s }\n",
		"common.go":            "package fix\n\nfunc Use(p Platform) {}\n\nfunc Open(c Conn) {}\n",
		// Conflicting input a compiler would reject (two declarations under one
		// constraint): the guard binds neither.
		"dup_a.go":   "//go:build tools\n\npackage fix\n\ntype Dup struct{}\n",
		"dup_b.go":   "//go:build tools\n\npackage fix\n\ntype Dup struct{}\n",
		"dup_use.go": "//go:build tools\n\npackage fix\n\nfunc UseDup(d Dup) {}\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	results, err := NewParser(testAuthority("acme"), "proj", root).ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	byFile := map[string]*ast.CodeEntity{}
	for _, r := range results {
		for _, e := range r.Entities {
			byFile[r.Path+":"+e.Name] = e
		}
	}
	def := func(key string) string {
		t.Helper()
		e := byFile[key]
		if e == nil {
			t.Fatalf("%s not emitted", key)
		}
		return e.ID
	}
	fixT, testT := def("fix.go:T"), def("fix_test.go:T")
	darwin, linux := def("impl_darwin.go:Platform"), def("impl_linux.go:Platform")
	conn, shared := def("types_linux.go:Conn"), def("types.go:Shared")
	none := []string(nil)

	tests := []struct {
		key                  string
		receiver             string
		params, rets, refers []string
	}{
		{key: "fix.go:M", receiver: fixT},
		{key: "fix_test.go:TestOnly", receiver: testT},
		{key: "fix_test.go:UseT", params: []string{testT}, rets: []string{testT}},
		{key: "fix_internal_test.go:helper", params: []string{fixT}},
		{key: "impl_darwin.go:Ondarwin", receiver: darwin},
		{key: "impl_linux.go:Onlinux", receiver: linux},
		{key: "impl_linux.go:Platform", refers: []string{conn}},
		{key: "impl_linux.go:Dial", params: []string{conn}, rets: []string{conn}},
		{key: "methods.go:Do", receiver: shared},
		{key: "methods.go:Take", params: []string{shared}, rets: []string{shared}},
		{key: "common.go:Use", params: none},
		// An external test package's bare Helper is the one helpers_test.go
		// declares, which the production scan never sees: no edge, never the
		// production Helper of the same name.
		{key: "fix_test.go:UseHelper", params: none},
		// An unconstrained file's only candidate is Linux-only: no edge.
		{key: "common.go:Open", params: none},
		{key: "dup_use.go:UseDup", params: none},
	}
	for _, tc := range tests {
		e := byFile[tc.key]
		if e == nil {
			t.Errorf("%s: not emitted", tc.key)
			continue
		}
		if e.Receiver != tc.receiver {
			t.Errorf("%s receiver = %q, want %q", tc.key, e.Receiver, tc.receiver)
		}
		if !reflect.DeepEqual(e.Parameters, tc.params) {
			t.Errorf("%s parameters = %v, want %v", tc.key, e.Parameters, tc.params)
		}
		if !reflect.DeepEqual(e.Returns, tc.rets) {
			t.Errorf("%s returns = %v, want %v", tc.key, e.Returns, tc.rets)
		}
		if !reflect.DeepEqual(e.References, tc.refers) {
			t.Errorf("%s references = %v, want %v", tc.key, e.References, tc.refers)
		}
	}
}

// TestBuildConstraintKey_EqualKeysMeanTheSameBuilds pins D2's key: files that
// compile in the same builds share a key, and a file every build compiles has
// none. Expected keys are written out by hand from go/build's rules.
// spec: code-reference-resolution / Go local type names bind within the package and build variant
func TestBuildConstraintKey_EqualKeysMeanTheSameBuilds(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"types.go", "package p\n", ""},
		{"impl_linux.go", "package p\n", "file:linux"},
		{"impl_linux_amd64.go", "package p\n", "file:linux_amd64"},
		{"impl_amd64_test.go", "package p\n", "file:amd64"},
		{"tagged.go", "//go:build linux && !cgo\n\npackage p\n", "build:linux && !cgo"},
		{"spaced.go", "//go:build   linux&&!cgo\n\npackage p\n", "build:linux && !cgo"},
		{"plus.go", "// +build linux darwin\n\npackage p\n", "+build:// +build linux darwin"},
		{"cgo.go", "package p\n\nimport \"C\"\n", "cgo"},
		{"both_linux.go", "//go:build cgo\n\npackage p\n\nimport \"C\"\n", "cgo;build:cgo;file:linux"},
	}
	for _, tc := range tests {
		f := mustParseGo(t, tc.name, tc.src)
		if got := buildConstraintKey(f, tc.name); got != tc.want {
			t.Errorf("buildConstraintKey(%s) = %q, want %q", tc.name, got, tc.want)
		}
		if got := buildConstrained(f, tc.name); got != (tc.want != "") {
			t.Errorf("buildConstrained(%s) = %v, want %v", tc.name, got, tc.want != "")
		}
	}
}

// mustParseGo parses src as a Go file named name, with comments.
func mustParseGo(t *testing.T, name, src string) *goast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestParseDirectory_DeclaredNamesShadowPredeclared pins review round 1,
// finding 3: a package that declares a predeclared spelling (`type error
// struct{}`) binds its receiver, parameter, result and field uses to that
// declaration, in the same file or an eligible sibling; a declaration D2
// cannot pick gives no edge rather than the builtin; and a package declaring
// none keeps the builtin markers.
// spec: code-reference-resolution / Go local type names bind within the package and build variant
func TestParseDirectory_DeclaredNamesShadowPredeclared(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":          "module example.com/m\n\ngo 1.22\n",
		"same/shadow.go":  "package same\n\ntype error struct{ msg string }\n\nfunc (error) Mark() {}\n\nfunc F(x error) error { return x }\n\ntype Holder struct{ e error }\n",
		"sib/decl.go":     "package sib\n\ntype comparable struct{}\n",
		"sib/use.go":      "package sib\n\nfunc (c *comparable) M() {}\n\nfunc G(c comparable) comparable { return c }\n\ntype W struct{ c comparable }\n",
		"amb/r_linux.go":  "package amb\n\ntype rune struct{}\n",
		"amb/r_darwin.go": "package amb\n\ntype rune struct{}\n",
		"amb/common.go":   "package amb\n\nfunc R(r rune) {}\n",
		"plain/plain.go":  "package plain\n\nfunc H(n int, e error) string { return \"\" }\n\ntype P struct{ e error }\n",
	}
	for name, src := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	results, err := NewParser(testAuthority("acme"), "proj", root).ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	byFile := map[string]*ast.CodeEntity{}
	for _, r := range results {
		for _, e := range r.Entities {
			byFile[r.Path+":"+e.Name] = e
		}
	}
	def := func(key string) string {
		t.Helper()
		e := byFile[key]
		if e == nil {
			t.Fatalf("%s not emitted", key)
		}
		return e.ID
	}
	errT, cmpT := def("same/shadow.go:error"), def("sib/decl.go:comparable")
	tests := []struct {
		key                  string
		receiver             string
		params, rets, refers []string
	}{
		{key: "same/shadow.go:Mark", receiver: errT},
		{key: "same/shadow.go:F", params: []string{errT}, rets: []string{errT}},
		{key: "same/shadow.go:Holder", refers: []string{errT}},
		{key: "sib/use.go:M", receiver: cmpT},
		{key: "sib/use.go:G", params: []string{cmpT}, rets: []string{cmpT}},
		{key: "sib/use.go:W", refers: []string{cmpT}},
		{key: "amb/common.go:R"},
		{key: "plain/plain.go:H", params: []string{"builtin:int", "builtin:error"}, rets: []string{"builtin:string"}},
		{key: "plain/plain.go:P", refers: []string{"builtin:error"}},
	}
	for _, tc := range tests {
		e := byFile[tc.key]
		if e == nil {
			t.Errorf("%s: not emitted", tc.key)
			continue
		}
		if e.Receiver != tc.receiver {
			t.Errorf("%s receiver = %q, want %q", tc.key, e.Receiver, tc.receiver)
		}
		if !reflect.DeepEqual(e.Parameters, tc.params) {
			t.Errorf("%s parameters = %v, want %v", tc.key, e.Parameters, tc.params)
		}
		if !reflect.DeepEqual(e.Returns, tc.rets) {
			t.Errorf("%s returns = %v, want %v", tc.key, e.Returns, tc.rets)
		}
		if !reflect.DeepEqual(e.References, tc.refers) {
			t.Errorf("%s references = %v, want %v", tc.key, e.References, tc.refers)
		}
	}
}
