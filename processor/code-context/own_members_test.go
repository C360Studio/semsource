package codecontext

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
)

// impactPage asks the impact route for one page of handle's dependents and
// returns its entries as role:name, in order, and the total.
func impactPage(t *testing.T, c *Component, handle string, limit int) ([]string, int) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"query": handle, "dependents": map[string]any{"limit": limit}})
	raw, err := c.serve(context.Background(), "impact", body)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Dependents map[string]struct {
			Entries []struct{ Role, Name string } `json:"entries"`
			Total   int                           `json:"total"`
		} `json:"dependents"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	d := out.Dependents[handle]
	got := []string{}
	for _, e := range d.Entries {
		got = append(got, e.Role+":"+e.Name)
	}
	return got, d.Total
}

// ownMembersSources is OR01's shape (#848): a Java class whose own methods
// outnumber the page, and a subclass in a file whose path sorts after the
// class's own; plus a TypeScript class and subclass of the same shape.
var ownMembersSources = map[string]string{
	"core/Base.java":   "package core;\npublic abstract class Base {\n  public void a() {}\n  public void b() {}\n  public Base c(Base other) { return this; }\n}\n",
	"sensors/Sub.java": "package sensors;\nimport core.Base;\npublic class Sub extends Base {}\n",
	"web/base.ts":      "export class TBase {\n  a(): void {}\n  b(): void {}\n}\nexport class TSub extends TBase {}\n",
}

// TestImpactDependentsOwnMembersAfterOutsideDependents: a Java class's own
// methods stay listed under receiver_of (#804), but its subclass in another
// file comes first, so a page smaller than its method count still shows it;
// c, which also takes and returns Base, moves with its receiver_of entry. A
// TypeScript class lists no receiver_of, so its order is unchanged. Expected
// lists are written from the fixture by hand.
// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestImpactDependentsOwnMembersAfterOutsideDependents(t *testing.T) {
	g, ids, _ := parseSources(t, ownMembersSources)
	c := sigComponent(t, g)
	base := mustID(t, ids, "core/Base.java:Base")

	got, total := impactPage(t, c, base, 2)
	if want := []string{"extended_by:Sub", "receiver_of:a"}; !slices.Equal(got, want) || total != 6 {
		t.Errorf("Base first page = %v total %d, want %v total 6", got, total, want)
	}
	got, _ = impactPage(t, c, base, 25)
	want := []string{
		"extended_by:Sub", "receiver_of:a", "receiver_of:b",
		"parameter_of:c", "receiver_of:c", "returned_by:c",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Base dependents = %v, want %v", got, want)
	}

	got, _ = impactPage(t, c, mustID(t, ids, "web/base.ts:TBase"), 25)
	if want := []string{"extended_by:TSub"}; !slices.Equal(got, want) {
		t.Errorf("TBase dependents = %v, want %v", got, want)
	}
}

// TestImpactDependentsGoOwnMethodBeforeOutsideTest: a Go struct's outside
// production user comes first even from a later path, its own method next, and
// a test helper taking it last: production stays the first split.
// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestImpactDependentsGoOwnMethodBeforeOutsideTest(t *testing.T) {
	root := writeFixture(t, map[string]string{
		"go.mod":    "module example.com/fix\n\ngo 1.22\n",
		"t.go":      "package fix\n\ntype T struct{}\n\nfunc (t *T) M() {}\n",
		"z.go":      "package fix\n\nfunc Use(v T) {}\n",
		"t_test.go": "package fix\n\nfunc helper(v T) {}\n",
	})
	results, err := golang.NewParser(sigAuthority, "fix", root).ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	g := fusiontest.NewMemGraph()
	ids := loadParsed(t, g, results)
	// loadParsed stores no test marker; the parser's own triple is added here.
	g.AddTriple(message.Triple{Subject: mustID(t, ids, "t_test.go:helper"), Predicate: ast.CodeTest, Object: "true"})
	c := sigComponent(t, g)
	got, _ := impactPage(t, c, mustID(t, ids, "t.go:T"), 25)
	if want := []string{"parameter_of:Use", "receiver_of:M", "parameter_of:helper"}; !slices.Equal(got, want) {
		t.Errorf("T dependents = %v, want %v", got, want)
	}
}
