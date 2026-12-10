package golang

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/c360studio/semsource/source/ast"
)

// InputRecord is what one bulk walk's parses read from module, workspace and
// package state to resolve calls: every entry of each parse's memo, keyed by
// table and key, with the value the parse used (one-shot-relationship-links
// D2). A frozen source keeps its seed's record and re-links only when the
// re-link's own record is covered by it, so the inputs compared are the ones
// the resolver consumed, not a separate sample of the disk.
type InputRecord struct {
	mu       sync.Mutex
	vals     map[string]string
	conflict bool
}

// NewInputRecord is an empty record.
func NewInputRecord() *InputRecord { return &InputRecord{vals: make(map[string]string)} }

// Add records key read as val. A key read with two values in one walk marks
// the record conflicting: the walk resolved against state that moved under it.
func (r *InputRecord) Add(key, val string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.vals[key]; ok && old != val {
		r.conflict = true
	}
	r.vals[key] = val
}

// CoveredBy reports whether every input r read was read by seed with the same
// value and neither record conflicts. A key seed never read is unknown
// equivalence, so it is not covered. The first uncovered key is returned for
// the log.
func (r *InputRecord) CoveredBy(seed *InputRecord) (bool, string) {
	if r == nil || seed == nil {
		return false, "no record"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	seed.mu.Lock()
	defer seed.mu.Unlock()
	if r.conflict || seed.conflict {
		return false, "an input changed during a walk"
	}
	for _, k := range slices.Sorted(maps.Keys(r.vals)) {
		if old, ok := seed.vals[k]; !ok || old != r.vals[k] {
			return false, k
		}
	}
	return true, ""
}

// Len is how many inputs the record holds.
func (r *InputRecord) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.vals)
}

// inputRecordKey keys a parser's record in a walk's scope.
type inputRecordKey struct{ p *Parser }

// WalkInputs returns parser's input record for the walk scope belongs to,
// creating it empty, which turns recording on for that walk; nil when scope is
// nil or parser is not a Go parser. Only a source that compares walks asks.
func WalkInputs(scope *ast.WalkScope, parser ast.FileParser) *InputRecord {
	p, ok := parser.(*Parser)
	if !ok || scope == nil {
		return nil
	}
	v, _ := scope.Value(inputRecordKey{p: p}, func() (any, error) { return NewInputRecord(), nil })
	return v.(*InputRecord)
}

// endParse records the parse's inputs, when its walk records them, and drops
// its memo.
func (p *Parser) endParse() {
	p.recordInputs()
	p.memo = nil
}

// recordInputs adds this parse's memo, and the root module claim the owning
// source supplied, to the walk's record. A parse outside a walk, or in a walk
// no one asked to record, records nothing.
func (p *Parser) recordInputs() {
	if p.memo == nil || p.memo.walk == nil {
		return
	}
	v, ok := p.memo.walk.Peek(inputRecordKey{p: p})
	if !ok {
		return
	}
	r := v.(*InputRecord)
	m := p.memo
	// A walk with a peer registered decides, for each import, whether the
	// caller's own module owns it before asking the peer (peerPackageFor,
	// uniqueBinding); a walk with none never asks. Evaluate that evidence here,
	// results unused, so a seed walked alone records what its re-link will
	// read.
	for _, imp := range m.imports {
		p.importIsLocal(imp.path, m.rel)
		p.importWithheld(imp.path, m.rel)
	}
	r.Add("root", fmt.Sprintf("%t|%s", p.rootSupplied, p.peerRoot))
	for k, v := range m.current {
		r.Add("current\x00"+k, fmt.Sprintf("%t|%s", v.known, v.val))
	}
	for k, v := range m.modPaths {
		r.Add("modpath\x00"+k, fmt.Sprintf("%t|%s", v.known, v.val))
	}
	for k, v := range m.replaces {
		r.Add("replace\x00"+k, fmt.Sprintf("%t|%s", v.known, strings.Join(v.olds, "\x00")))
	}
	for k, v := range m.workspace {
		r.Add("workspace\x00"+k, fmt.Sprint(v))
	}
	for k, v := range m.origins {
		r.Add("origin\x00"+k, v.sig+"|"+v.modulePath+"|"+v.moduleDir)
	}
	// A scan is compared by the signature the parser's own scan cache trusts
	// (each file's name, size and modification time) and whether it failed.
	//
	// shortcut: an edit that keeps a scanned file's size and modification time
	// reads as unchanged unless that file is also a parsed file, whose content
	// hash the component compares; upgrade to a content digest per scan if a
	// frozen checkout is ever rewritten that way between seed and re-link.
	for k, v := range m.scans {
		r.Add("scan\x00"+k, fmt.Sprintf("%t|%s", v.failed, v.sig))
	}
	for k, v := range m.testScans {
		r.Add("testscan\x00"+k, v.sig)
	}
	for k, v := range m.admits {
		r.Add("admit\x00"+k, fmt.Sprint(v))
	}
	for k, v := range m.files {
		r.Add("file\x00"+k, fmt.Sprint(v))
	}
}
