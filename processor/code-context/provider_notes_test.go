package codecontext

import (
	"context"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// TestImpactDependentsGoNotesNameTheProvider: each Go seed's note opens with
// the provider sentence its published provider picks (none reads as hand),
// then the either-provider and stale-importer sentences, then its kind's
// scoped sentences; complete stays false and no note says only calls are
// linked (go-type-checked-uses-trial D4, task 1.7).
// spec: fusion-gateway / A Go seed's note says which provider answered
// spec: fusion-gateway / Go type and value dependents disclose uses from other repositories that may be missing
func TestImpactDependentsGoNotesNameTheProvider(t *testing.T) {
	sys := "github-com-acme-engine"
	fn := depPrefix + sys + ".golang.function.Register"
	cst := depPrefix + sys + ".golang.const.DefaultSubject"
	callable := wantValueUseText + " " + wantCrossRepoNote + " " + wantOneShotNote
	for _, tc := range []struct {
		name, seed, provider, want string
	}{
		{"checked function", fn, ast.ProviderChecked,
			wantCheckedLead + " " + wantEither + " " + wantStale + " " + callable},
		{"hand function", fn, ast.ProviderHand, wantHandOpening + callable},
		{"function with no provider reads as hand", fn, "", wantHandOpening + callable},
		{"checked constant", cst, ast.ProviderChecked,
			wantCheckedLead + " " + wantEither + " " + wantStale + " " + wantOtherRepo + " " + wantConstNote},
		{"hand variable", depPrefix + sys + ".golang.var.ErrBad", ast.ProviderHand,
			wantHandOpening + wantOtherRepo + " " + wantConstNote},
	} {
		mem := fusiontest.NewMemGraph()
		props := map[string]any{ast.DcTitle: "x"}
		if tc.provider != "" {
			props[ast.CodeProvider] = tc.provider
		}
		mem.AddEntity(tc.seed, props)
		g := &incomingGraph{MemGraph: mem, seed: tc.seed}
		resp := fusion.Response{Nodes: []fusion.Node{{Name: "x", Handle: tc.seed}}}
		d := listDependents(context.Background(), g, code.New(), resp, dependentsPage{Limit: 25})[tc.seed]
		if d.Complete || d.Note != tc.want {
			t.Errorf("%s: complete %v, note\n%q\nwant\n%q", tc.name, d.Complete, d.Note, tc.want)
		}
		if strings.Contains(d.Note, "This index links only calls") {
			t.Errorf("%s: note still says the index links only calls", tc.name)
		}
	}
}

// TestImpactDependentsListCheckedUsers: a function with a uses edge to a Go
// constant is the constant's dependent with role used_by, and the constant
// stays incomplete (task 1.6).
// spec: fusion-gateway / Impact walks Go checked uses
func TestImpactDependentsListCheckedUsers(t *testing.T) {
	sys := "github-com-acme-teams"
	cst := depPrefix + sys + ".golang.const.DefaultGraphQueryEntitySubject"
	mem := fusiontest.NewMemGraph()
	mem.AddEntity(cst, map[string]any{ast.DcTitle: "DefaultGraphQueryEntitySubject", ast.CodeProvider: ast.ProviderChecked})
	user := addFunc(mem, sys, "NewNATSEntityReader", "cmd/semteams/chain/entity_reader.go", 85, false)
	mem.AddEdge(user, ast.CodeUses, cst)
	resp := fusion.Response{Nodes: []fusion.Node{{Name: "DefaultGraphQueryEntitySubject", Handle: cst}}}
	d := listDependents(context.Background(), mem, code.New(), resp, dependentsPage{Limit: 25})[cst]
	if d.Complete || d.Total != 1 || d.Entries[0].Role != "used_by" || d.Entries[0].Handle != user {
		t.Fatalf("dependents = %+v, want NewNATSEntityReader as used_by and complete false", d)
	}
}

// TestImpactDependentsGoFieldListsCheckedUsers: a Go struct field's readers are
// its used_by dependents; the page stays incomplete, and its note is the
// provider sentences then the field sentence, for either provider
// (go-field-entities D4, task 1.4).
// spec: fusion-gateway / A Go seed's note says which provider answered
func TestImpactDependentsGoFieldListsCheckedUsers(t *testing.T) {
	sys := "github-com-c360studio-semsource"
	field := depPrefix + sys + ".golang.field.config-config-go-Config-SourceRoots"
	const fieldNote = "In hand-resolved packages, this index links no use of a Go struct field, and it links no use " +
		"from another repository."
	for _, tc := range []struct{ provider, want string }{
		{ast.ProviderChecked, wantCheckedLead + " " + wantEither + " " + wantStale + " " + fieldNote},
		{ast.ProviderHand, wantHandOpening + fieldNote},
	} {
		mem := fusiontest.NewMemGraph()
		mem.AddEntity(field, map[string]any{ast.DcTitle: "SourceRoots", ast.CodeProvider: tc.provider})
		a := addFunc(mem, sys, "mcpGatewayComponentConfig", "cmd/semsource/run.go", 735, false)
		b := addFunc(mem, sys, "ingestHandlerConfig", "cmd/semsource/run.go", 1140, false)
		mem.AddEdge(a, ast.CodeUses, field)
		mem.AddEdge(b, ast.CodeUses, field)
		resp := fusion.Response{Nodes: []fusion.Node{{Name: "SourceRoots", Handle: field}}}
		d := listDependents(context.Background(), mem, code.New(), resp, dependentsPage{Limit: 25})[field]
		if d.Complete || d.Total != 2 || d.Note != tc.want {
			t.Fatalf("%s: complete %v total %d note\n%q\nwant\n%q", tc.provider, d.Complete, d.Total, d.Note, tc.want)
		}
		got := map[string]string{}
		for _, e := range d.Entries {
			got[e.Handle] = e.Role
		}
		if got[a] != "used_by" || got[b] != "used_by" {
			t.Errorf("%s: entries = %v, want both readers as used_by", tc.provider, got)
		}
	}
}
