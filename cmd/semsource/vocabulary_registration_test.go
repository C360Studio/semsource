package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestEveryVocabularyPackageRegistersTogether fails in CI where a contradiction
// would otherwise stop the binary at startup. semengine panics when a
// registration changes a detail an earlier one set, and ours run in init, so a
// contradiction between two packages this test binary links fails the package
// before any test runs. That only covers linked packages, so the test also
// requires every package in the module that registers vocabulary to be one the
// semsource binary links.
//
// spec: openspec/specs/source-vocabulary-contract/spec.md#Requirement: The beta.148 migration vocabulary is canonical and complete
func TestEveryVocabularyPackageRegistersTogether(t *testing.T) {
	const module = "github.com/c360studio/semsource"
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("list the binary's packages: %v", err)
	}
	linked := map[string]bool{}
	for _, pkg := range strings.Fields(string(out)) {
		linked[pkg] = true
	}

	registers := regexp.MustCompile(`\bvocabulary\.Register(EntityType|Pack)?\(`)
	root := filepath.Join("..", "..")
	found := map[string]bool{}
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == "testdata" || name == "node_modules" || (file != root && strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		body, err := os.ReadFile(file)
		if err != nil || !registers.Match(body) {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(file))
		found[path.Join(module, filepath.ToSlash(rel))] = true
		return err
	})
	if err != nil {
		t.Fatalf("scan the module: %v", err)
	}
	for _, want := range []string{"source/ast", "source/vocabulary", "source/ontology"} {
		if !found[path.Join(module, want)] {
			t.Errorf("the scan did not find %s, which registers vocabulary; the scan is broken", want)
		}
	}
	for pkg := range found {
		if !linked[pkg] {
			t.Errorf("%s registers vocabulary but the semsource binary does not link it, so nothing checks it against the others", pkg)
		}
	}
}

// TestSharedPredicatesKeepOneMeaning pins the two predicates registered from
// more than one package: both names of the parent link are one predicate with
// a description, and dc.terms.title keeps SemEngine's own description and the
// label alias graph-index builds NAME_INDEX from.
//
// spec: openspec/specs/source-vocabulary-contract/spec.md#Requirement: The beta.148 migration vocabulary is canonical and complete
// spec: openspec/specs/source-vocabulary-contract/spec.md#Requirement: Queryable entities carry a registered title predicate
func TestSharedPredicatesKeepOneMeaning(t *testing.T) {
	if ast.CodeBelongsTo != source.CodeBelongs {
		t.Errorf("parent link predicates differ: %q and %q", ast.CodeBelongsTo, source.CodeBelongs)
	}
	if meta := vocabulary.GetPredicateMetadata(source.CodeBelongs); meta == nil || meta.Description == "" {
		t.Errorf("%s has no description: %+v", source.CodeBelongs, meta)
	}
	if _, ok := vocabulary.DiscoverLabelPredicates()[ast.DcTitle]; !ok {
		t.Errorf("%s is not a label predicate, so names would not resolve", ast.DcTitle)
	}
}
