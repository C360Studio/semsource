package python

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// nameEdges parses mod.py beside base.py and extra.py and returns the named
// entity's base, parameter, return and reference edges that reach a declared
// class, as "role file:Class".
func nameEdges(t *testing.T, src string) map[string][]string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"base.py":  "class Client: pass\nclass Other: pass\n",
		"extra.py": "class Client: pass\n",
		"mod.py":   src,
	}
	p := NewParser(testAuthority("acme"), "proj", root)
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	labels := map[string]string{}
	out := map[string][]string{}
	for _, rel := range []string{"base.py", "extra.py", "mod.py"} {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entities {
			if e.Type == "class" {
				labels[e.ID] = strings.TrimSuffix(rel, ".py") + ":" + e.Name
			}
		}
		if rel != "mod.py" {
			continue
		}
		for _, e := range res.Entities {
			edges := []string{}
			for role, ids := range map[string][]string{
				"extends": e.Extends, "param": e.Parameters, "returns": e.Returns, "ref": e.References,
			} {
				for _, id := range ids {
					if id == "" {
						t.Errorf("%s has an empty %s ID", e.Name, role)
					}
					if l := labels[id]; l != "" {
						edges = append(edges, role+" "+l)
					}
				}
			}
			sort.Strings(edges)
			out[e.Name] = edges
		}
	}
	return out
}

// TestParseFile_AnnotationsBindNamesBoundOnce: an annotation binds only a name
// its module binds once and no enclosing class body binds; a base takes the
// latest unconditional binding before its class statement. Expected targets
// follow Python's execution model, "" standing for uncertain.
// spec: code-reference-resolution / A Python annotation binds only a name its module binds once
func TestParseFile_AnnotationsBindNamesBoundOnce(t *testing.T) {
	const adapter = `from .base import Client
class Client(Client):
    def clone(self) -> Client: return self
def wrap(x: Client) -> Client: return x
class Sub(Client): pass
held: Client = None
`
	adapterWant := map[string][]string{
		"Client": {"extends base:Client"}, "clone": {}, "wrap": {}, "Sub": {"extends mod:Client"}, "held": {},
	}
	for _, tc := range []struct {
		name, src string
		want      map[string][]string
	}{
		{"case 1: adapter subclass", adapter, adapterWant},
		{"case 7: postponed annotations", "from __future__ import annotations\n" + adapter, adapterWant},
		{"case 5: reassigned import", "from .base import Other\nclass A(Other): pass\nOther = int\ndef alias(x: Other) -> Other: return x\nclass B(Other): pass\n",
			map[string][]string{"A": {"extends base:Other"}, "alias": {}, "B": {}}},
		{"case 6: class-body name", "class Config: pass\nclass Server:\n    class Config: pass\n    def copy(self, c: Config) -> Config: return c\nclass Next:\n    def use(self, c: Config) -> Config: return c\n",
			map[string][]string{"copy": {}, "use": {"param mod:Config", "returns mod:Config"}}},
		{"a class-body annotation without a value binds nothing", "class Config: pass\nclass Server:\n    Config: Config\n    def copy(self, c: Config): pass\n",
			map[string][]string{"copy": {"param mod:Config"}}},
		{"bound once beside a star import", "from .base import Client\nfrom .extra import *\nheld: Client = None\ndef use(x: Client) -> Client: return x\n",
			map[string][]string{"use": {"param base:Client", "returns base:Client"}, "held": {"ref base:Client"}}},
		{"a second import wins for a later base", "from .base import Client\nclass A(Client): pass\nfrom .extra import Client\nclass B(Client): pass\ndef use(x: Client): pass\n",
			map[string][]string{"A": {"extends base:Client"}, "B": {"extends extra:Client"}, "use": {}}},
		{"a conditional rebinding leaves a later base uncertain", "from .base import Client\nif True:\n    class Client: pass\nclass B(Client): pass\n",
			map[string][]string{"B": {}}},
		{"a conditional import leaves a later base uncertain", "class Client: pass\nif v:\n    from .extra import Client\nclass B(Client): pass\n",
			map[string][]string{"B": {}}},
		{"a base reassigned from its own class is uncertain", "class Client: pass\nClient = wrap(Client)\nclass B(Client): pass\n",
			map[string][]string{"B": {}}},
		{"a class redefined from itself has no self edge", "class A: pass\nclass A(A): pass\n",
			map[string][]string{"A": {}}},
		{"names bound in another scope do not count", "from .base import Client\ndef f():\n    Client = 1\ng = lambda: (Client := 2)\nclass K:\n    Client = 1\nobj.Client = 1\nobj[Client] = 1\nxs = [Client for Client in xs]\nClient: type\ndef use(x: Client): pass\n",
			map[string][]string{"use": {"param base:Client"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := nameEdges(t, tc.src)
			for name, want := range tc.want {
				if !reflect.DeepEqual(got[name], want) {
					t.Errorf("%s edges = %v, want %v", name, got[name], want)
				}
			}
		})
	}
}

// TestParseFile_EveryBindingFormCounts: each statement that rebinds an imported
// name in the module's scope makes its annotation uncertain.
// spec: code-reference-resolution / A Python annotation binds only a name its module binds once
func TestParseFile_EveryBindingFormCounts(t *testing.T) {
	for _, stmt := range []string{
		"Client = 1", "Client: type = int", "x = Client = 1", "a, (b, *Client) = v", "[Client] = v", "Client += 1",
		"print(Client := 1)", "xs = [(Client := y) for y in v]",
		"for Client in v: pass", "for a, Client in v: pass", "with o() as Client: pass", "with o() as (a, Client): pass",
		"try: pass\nexcept E as Client: pass", "del Client", "del a, Client",
		"import Client", "import Client.sub", "import z as Client", "from .extra import Client", "from z import y as Client",
		"def Client(): pass", "@d\ndef Client(): pass", "class Client: pass", "@d\nclass Client: pass", "type Client = int",
		"if v:\n    Client = 1", "try:\n    Client = 1\nfinally: pass", "while v:\n    Client = 1",
	} {
		t.Run(stmt, func(t *testing.T) {
			got := nameEdges(t, "from .base import Client\n"+stmt+"\ndef use(x: Client) -> Client: return x\n")
			if edges, ok := got["use"]; !ok || len(edges) > 0 {
				t.Errorf("use edges = %v (found %v), want none", edges, ok)
			}
		})
	}
}
