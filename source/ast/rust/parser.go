// Package rust extracts code entities from Rust source files with tree-sitter
// and links a call only where its path names the function (rust-parser, #681).
// No toolchain is needed and no macro is expanded.
package rust

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	sitter "github.com/smacker/go-tree-sitter"
	rustgrammar "github.com/smacker/go-tree-sitter/rust"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
)

// domain is the {domain} segment of every Rust entity ID.
const domain = "rust"

func init() {
	ast.DefaultRegistry.Register("rust", []string{".rs"},
		func(authority entityid.Authority, project, repoRoot string) ast.FileParser {
			return NewParser(authority, project, repoRoot)
		})
}

// Parser extracts code entities from Rust source files. It is not safe for
// concurrent use: the source serializes the parses of one watch path.
type Parser struct {
	authority entityid.Authority
	project   string
	repoRoot  string
	parser    *sitter.Parser

	// files caches each file's declarations by size, time and hash, across
	// worlds (see world).
	files map[string]*fileSyntax

	admitDir  func(dir string) bool
	admitFile func(rel string, symbols int) bool

	// onCall, when set, is told each call site's form and target ("" when it
	// got no link). The corpus count uses it; production leaves it nil.
	onCall func(from *ast.CodeEntity, form, text, target string)
}

// NewParser creates a Rust parser for the source rooted at repoRoot.
func NewParser(authority entityid.Authority, project, repoRoot string) *Parser {
	p := sitter.NewParser()
	p.SetLanguage(rustgrammar.GetLanguage())
	return &Parser{
		authority: authority,
		project:   project,
		repoRoot:  repoRoot,
		parser:    p,
		files:     make(map[string]*fileSyntax),
	}
}

// SetDirAdmission gives the parser the walk's directory rule, so no link names
// an item the walk never publishes.
func (p *Parser) SetDirAdmission(admit func(dir string) bool) { p.admitDir = admit }

// SetFileAdmission gives the parser the source's per-file publication rule.
func (p *Parser) SetFileAdmission(admit func(rel string, symbols int) bool) { p.admitFile = admit }

// ParseFile parses one Rust file and resolves its calls and impl blocks.
func (p *Parser) ParseFile(ctx context.Context, filePath string) (*ast.ParseResult, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	rel, err := filepath.Rel(p.repoRoot, filePath)
	if err != nil {
		rel = filePath
	}
	tree, err := p.parser.ParseCtx(ctx, nil, content)
	if err != nil {
		return nil, fmt.Errorf("parse file: %w", err)
	}
	defer tree.Close()
	root := tree.RootNode()
	hash := ast.ComputeHash(content)

	x := &extractor{p: p, rel: rel, src: content}
	syntax := x.file(root)
	syntax.hash = hash

	file := ast.NewCodeEntity(p.authority, domain, p.project, ast.TypeFile, filepath.Base(filePath), rel)
	file.Hash = hash
	file.StartLine = 1
	file.EndLine = int(root.EndPoint().Row) + 1
	for _, e := range x.top {
		e.ContainedBy = file.ID
		file.Contains = append(file.Contains, e.ID)
	}
	file.Imports = x.imports

	nodes := p.worldFor(ctx, syntax).nodesFor(syntax)
	if fileIsTest(nodes, rel) {
		file.Test = true
		for _, e := range x.entities {
			e.Test = true
		}
	}
	for _, b := range x.bodies {
		p.linkBody(b, at(nodes, b.mod), content)
	}
	for _, i := range x.implBlocks {
		p.linkImpl(i, at(nodes, i.mod))
	}

	// #[cfg] twins in one file and split inherent impl blocks share one ID. A
	// test twin never replaces the production one.
	entities := ast.FoldDeclarations(append([]*ast.CodeEntity{file}, x.entities...),
		func(candidate, kept *ast.CodeEntity) bool { return kept.Test && !candidate.Test })
	return &ast.ParseResult{
		FileEntity: file,
		Entities:   entities,
		Imports:    x.imports,
		Path:       rel,
		Hash:       hash,
	}, nil
}
