package mcpgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semengine/pkg/errs"

	"github.com/c360studio/semsource/entityid"
	// The AST source registers every parser, as it does in the binary.
	_ "github.com/c360studio/semsource/processor/ast-source"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

const (
	shortAuthority = "acme.semsource-1a2b3c."
	startID        = shortAuthority + "github-com-acme-svc.golang.function.main-go-Start"
)

func shortIDComponent() *Component {
	c := newTestComponent(nil)
	c.authority = entityid.Authority{Org: "acme", Platform: "semsource-1a2b3c"}
	return c
}

// TestShortIDForm: the short form of each kind of ID a reply shows, written by
// hand. A form that would not rebuild the ID stays full.
// spec: mcp-gateway-contract / A read reply's IDs are short
func TestShortIDForm(t *testing.T) {
	c := shortIDComponent()
	own := shortAuthority + "github-com-acme-svc."
	for _, tc := range []struct{ name, id, path, want string }{
		{"code", startID, "main.go", "golang.function.main-go-Start"},
		{"code without a path", startID, "", "golang.function.main-go-Start"},
		{"java class", own + "java.class.src-Foo-java-Foo", "src/Foo.java", "java.class.src-Foo-java-Foo"},
		{"passage", own + "web.chunk.docs_2fguide_2emd_230012", "docs/guide.md", "docs/guide.md#12"},
		{"first passage", own + "web.chunk.README_2emd_230000", "README.md", "README.md#0"},
		{"dot directory", own + "web.chunk.0_2egithub_2fa_2emd_230003", ".github/a.md", ".github/a.md#3"},
		{"five digits", own + "web.chunk.a_2emd_2312345", "a.md", "a.md#12345"},
		{"hash in the path", own + "web.chunk.a_23b_2emd_230001", "a#b.md", "a#b.md#1"},
		{"space in the path", own + "web.chunk.my_20notes_2emd_230001", "my notes.md", own + "web.chunk.my_20notes_2emd_230001"},
		{"hashed path", own + "web.chunk.0h" + strings.Repeat("ab", 32), "docs/long.md", own + "web.chunk.0h" + strings.Repeat("ab", 32)},
		{"path that is not the ID's", own + "web.chunk.docs_2fguide_2emd_230012", "guide.md", own + "web.chunk.docs_2fguide_2emd_230012"},
		{"passage without a path", own + "web.chunk.docs_2fguide_2emd_230012", "", own + "web.chunk.docs_2fguide_2emd_230012"},
		{"document", own + "web.doc.README_2emd", "README.md", own + "web.doc.README_2emd"},
		{"dependency", own + "config.dependency.x-1", "go.mod", own + "config.dependency.x-1"},
		{"folder", own + "code.folder.pkg", "pkg", own + "code.folder.pkg"},
		{"another platform", "acme.other-9f.github-com-acme-svc.golang.function.main-go-Start", "main.go", "acme.other-9f.github-com-acme-svc.golang.function.main-go-Start"},
		{"another org", "zeta.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start", "main.go", "zeta.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start"},
		{"code that reads as a file name", own + "python.component.ts", ".ts", own + "python.component.ts"},
		{"not an ID", "h", "main.go", "h"},
	} {
		if got := c.shortID(tc.id, tc.path); got != tc.want {
			t.Errorf("%s: shortID = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestShortIDRecognition: which queries are short IDs. Ordinary queries that
// look similar are not.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
func TestShortIDRecognition(t *testing.T) {
	for _, tc := range []struct {
		query         string
		code, passage bool
	}{
		{"golang.function.main-go-Start", true, false},
		{"rust.trait.src-lib-rs-Read", true, false},
		{"README.md#3", false, true},
		{"docs/guide.adoc#0", false, true},
		{"java.util.List", false, false},
		{"java.class.path", false, false},
		{"c.file.Close", false, false},
		{"python.component.ts", false, false},
		{"rust.module.ts", false, false},
		{"golang.function.main-go-Gone", true, false},
		{"java.io.tmpdir", false, false},
		{"golang.function", false, false},
		{"golang.function.main.go", false, false},
		{"golang.function.", false, false},
		{"golang.function.*", false, false},
		{"Processor.Run", false, false},
		{startID, false, false},
		{"semengine#932", false, false},
		{"#12", false, false},
		{"issue #932", false, false},
		{"see README.md#3", false, false},
		{"README.md#03", false, false},
		{"README.md#-1", false, false},
		{"README.md#install", false, false},
		{"README.md", false, false},
		{"main.go#3", false, false},
		{"", false, false},
	} {
		if _, ok := codeTail(tc.query); ok != tc.code {
			t.Errorf("codeTail(%q) = %v, want %v", tc.query, ok, tc.code)
		}
		if _, ok := passageTail(tc.query); ok != tc.passage {
			t.Errorf("passageTail(%q) = %v, want %v", tc.query, ok, tc.passage)
		}
	}
}

// FuzzShortIDRebuildsItsID: whatever the path, a passage's short ID, read back
// under its repository, is the ID handler/doc minted; an ID that would not come
// back is left full.
// spec: mcp-gateway-contract / A read reply's IDs are short
func FuzzShortIDRebuildsItsID(f *testing.F) {
	for _, p := range []string{"README.md", ".github/a.md", "a#1.md", "docs/a b.md", "é/ü.adoc", "0.txt", "a_23.md", "x", strings.Repeat("d/", 150) + "a.md"} {
		f.Add(p, uint16(3))
	}
	f.Add("a.md", uint16(12345))
	c := shortIDComponent()
	const system = "github-com-acme-svc"
	f.Fuzz(func(t *testing.T, filePath string, ordinal uint16) {
		id, err := c.authority.BuildEncoded(system, "web", "chunk", entityid.PassageName(filePath, int(ordinal)))
		if err != nil {
			t.Skip()
		}
		short := c.shortID(id, filePath)
		if short == id {
			return
		}
		tail, ok := passageTail(short)
		if back := shortAuthority + system + "." + tail; !ok || back != id {
			t.Fatalf("path %q #%d: short %q reads back as %q (%v), want %q", filePath, ordinal, short, back, ok, id)
		}
	})
}

// lookupFusion answers the ID lookup with ids and every other request with reply.
type lookupFusion struct {
	fakeFusion
	ids       string
	lookupErr error
	patterns  []string
}

func (f *lookupFusion) request(ctx context.Context, subject string, data []byte) ([]byte, error) {
	if subject != prefixIDsSubject {
		return f.fakeFusion.request(ctx, subject, data)
	}
	var req struct {
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	f.patterns = append(f.patterns, req.Pattern)
	return []byte(f.ids), f.lookupErr
}

// TestShortIDIsFollowed: one match is asked for by its full ID with no
// repository beside it, on every tool that follows an ID; doc_context then
// returns the body, as for a full handle.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
// spec: mcp-gateway-contract / A read tool can be scoped to one repository
// spec: mcp-gateway-contract / A handle answers its one node with its body
func TestShortIDIsFollowed(t *testing.T) {
	const passageID = shortAuthority + "github-com-acme-svc.web.chunk.README_2emd_230003"
	for _, tc := range []struct{ name, tool, args, id, pattern, want string }{
		{"code_context", "code_context", `{"query":"golang.function.main-go-Start"}`, startID,
			shortAuthority + "*.golang.function.main-go-Start", `{"query":"` + startID + `"}`},
		{"code_context, spaces around it", "code_context", `{"query":" golang.function.main-go-Start "}`, startID,
			shortAuthority + "*.golang.function.main-go-Start", `{"query":"` + startID + `"}`},
		{"code_context in a repository", "code_context", `{"query":"golang.function.main-go-Start","repository":"github-com-acme-svc"}`, startID,
			startID, `{"query":"` + startID + `"}`},
		{"code_impact", "code_impact", `{"query":"golang.function.main-go-Start"}`, startID,
			shortAuthority + "*.golang.function.main-go-Start", `{"query":"` + startID + `","want":["impact"],"dependents":{"limit":25,"offset":0}}`},
		{"doc_context", "doc_context", `{"query":"README.md#3"}`, passageID,
			shortAuthority + "*.web.chunk.README_2emd_230003", `{"query":"` + passageID + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &lookupFusion{fakeFusion: fakeFusion{reply: `{"nodes":[{"name":"N","handle":"` + tc.id + `","path":"README.md","body":"B"}]}`},
				ids: `{"ids":["` + tc.id + `"],"total":1}`}
			c := shortIDComponent()
			c.requestFn = f.request
			res, err := connect(t, c).CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: json.RawMessage(tc.args)})
			if err != nil {
				t.Fatal(err)
			}
			text := resultText(t, res)
			if len(f.patterns) != 1 || f.patterns[0] != tc.pattern {
				t.Errorf("looked up %v, want %q", f.patterns, tc.pattern)
			}
			if len(f.requests) != 1 {
				t.Fatalf("sent %v, want one request", f.requests)
			}
			sameJSON(t, f.requests[0], tc.want)
			if !strings.Contains(text, `"body":"B"`) {
				t.Errorf("the body is missing: %s", text)
			}
		})
	}
}

// TestShortIDIsRefusedNeverGuessed: a shared ID names its repositories, an
// absent one says so, a failed or unusable lookup is an error, and none of them
// sends a query on.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
func TestShortIDIsRefusedNeverGuessed(t *testing.T) {
	const a, b = shortAuthority + "github-com-acme-a.web.chunk.README_2emd_230003", shortAuthority + "github-com-acme-b.web.chunk.README_2emd_230003"
	for _, tc := range []struct {
		name, repository, ids string
		err                   error
		want                  []string
	}{
		{"two repositories", "", `{"ids":["` + a + `","` + b + `"],"total":2}`, nil,
			[]string{"README.md#3", "github-com-acme-a", "github-com-acme-b", "Pass repository"}},
		{"nothing has it", "", `{"ids":[],"total":0}`, nil, []string{`no entity has the ID "README.md#3"`}},
		{"not in that repository", "github-com-acme-c", `{"ids":[],"total":0}`, nil,
			[]string{"no entity has the ID", `"github-com-acme-c"`}},
		{"a repository that is no name", "*", "", nil, []string{"no entity has the ID", `"*"`}},
		{"the lookup fails", "", "", errs.ClassifiedCode(errs.ErrorTransient, "index_not_ready", errors.New("still building")), []string{"look up ID", "index_not_ready", "still building"}},
		{"a reply without IDs", "", `{}`, nil, []string{"unreadable reply"}},
		{"a cut reply", "", `{"ids":["` + a + `"],"total":2,"next_cursor":"x"}`, nil, []string{"incomplete"}},
		{"another entity in the reply", "", `{"ids":["` + startID + `"],"total":1}`, nil, []string{"unexpected entity"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &lookupFusion{fakeFusion: fakeFusion{reply: `{"nodes":[]}`}, ids: tc.ids, lookupErr: tc.err}
			c := shortIDComponent()
			c.requestFn = f.request
			args := map[string]any{"query": "README.md#3"}
			if tc.repository != "" {
				args["repository"] = tc.repository
			}
			res := callTool(t, connect(t, c), "doc_context", args)
			text := res.Content[0].(*mcp.TextContent).Text
			if !res.IsError || len(f.requests) != 0 {
				t.Fatalf("isError %v, sent %v; want an error and no query: %s", res.IsError, f.requests, text)
			}
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("error %q does not say %q", text, want)
				}
			}
		})
	}
}

// TestFileNameIsNotAShortID: a file whose name reads language.type.extension is
// still found by its name, by both code tools, with and without a repository. No
// lookup is made, and the short ID the reply returns can be passed back.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
func TestFileNameIsNotAShortID(t *testing.T) {
	const name, short = "python.component.ts", "typescript.file.app-python-python-component-ts"
	const id = shortAuthority + "github-com-acme-web." + short
	for _, tool := range []string{"code_context", "code_impact"} {
		for _, repository := range []string{"", "github-com-acme-web"} {
			f := &lookupFusion{ids: `{"ids":["` + id + `"],"total":1}`,
				fakeFusion: fakeFusion{reply: `{"nodes":[{"name":"` + name + `","handle":"` + id + `","path":"app/python/` + name + `"}]}`}}
			c := shortIDComponent()
			c.requestFn = f.request
			cs := connect(t, c)
			args := map[string]any{"query": name}
			if repository != "" {
				args["repository"] = repository
			}
			text := resultText(t, callTool(t, cs, tool, args))
			if len(f.patterns) != 0 || len(f.requests) != 1 || !strings.Contains(f.requests[0], `"query":"`+name+`"`) ||
				strings.Contains(f.requests[0], `"repository"`) != (repository != "") {
				t.Fatalf("%s %v: looked up %v and sent %v, want the name sent on as given", tool, args, f.patterns, f.requests)
			}
			var reply struct {
				Nodes []struct{ Name, Handle string }
			}
			if err := json.Unmarshal([]byte(text), &reply); err != nil || len(reply.Nodes) != 1 || reply.Nodes[0].Name != name || reply.Nodes[0].Handle != short {
				t.Fatalf("%s %v: reply %s (%v), want the file with handle %s", tool, args, text, err, short)
			}
			args["query"] = reply.Nodes[0].Handle
			_ = resultText(t, callTool(t, cs, tool, args))
			if len(f.patterns) != 1 || len(f.requests) != 2 || !strings.Contains(f.requests[1], `"query":"`+id+`"`) {
				t.Fatalf("%s %v: looked up %v and sent %v, want the file's full ID", tool, args, f.patterns, f.requests)
			}
		}
	}
}

// TestNoSourceFileNameIsAShortID: whatever language and type its name starts
// with, no file a parser reads is taken for a short ID.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
func TestNoSourceFileNameIsAShortID(t *testing.T) {
	extensions := ast.DefaultRegistry.ListExtensions()
	if len(extensions) == 0 {
		t.Fatal("no parser is registered")
	}
	for _, ext := range extensions {
		for _, language := range code.Domains {
			for _, kind := range shortCodeTypes {
				name := language + "." + string(kind) + ext
				if _, ok := codeTail(name); ok {
					t.Errorf("file name %q is taken for a short ID", name)
				}
			}
		}
	}
}

// TestShortIDNeedsTheAuthority: a gateway that does not know its authority
// refuses a short ID instead of searching for its text.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
func TestShortIDNeedsTheAuthority(t *testing.T) {
	cs, f := connectFake(t, `{"nodes":[]}`)
	if res := callTool(t, cs, "code_context", map[string]any{"query": "golang.function.main-go-Start"}); !res.IsError || len(f.requests) != 0 {
		t.Fatalf("isError %v, sent %v; want an error and no query", res.IsError, f.requests)
	}
}

// TestShortIDLeavesOtherQueriesAlone: a full ID, an ordinary query, and any
// query to code_search are sent on as they came, with no lookup.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
func TestShortIDLeavesOtherQueriesAlone(t *testing.T) {
	for _, tc := range []struct{ tool, query string }{
		{"code_context", startID}, {"code_context", "java.util.List"}, {"code_impact", "Start"},
		{"doc_context", "semengine#932"}, {"doc_context", "#12"}, {"code_search", "java.class.path"},
	} {
		f := &lookupFusion{fakeFusion: fakeFusion{reply: `{"nodes":[]}`}}
		c := shortIDComponent()
		c.requestFn = f.request
		_ = resultText(t, callTool(t, connect(t, c), tc.tool, map[string]any{"query": tc.query, "repository": "github-com-acme-svc"}))
		if len(f.patterns) != 0 || len(f.requests) != 1 ||
			!strings.Contains(f.requests[0], fmt.Sprintf(`"query":%q`, tc.query)) || !strings.Contains(f.requests[0], `"repository":"github-com-acme-svc"`) {
			t.Errorf("%s %q: looked up %v and sent %v, want the query and repository as given", tc.tool, tc.query, f.patterns, f.requests)
		}
	}
}

// TestTrimReplyImpact: class goes, IDs are short on nodes, keys and entries, a
// repeated note points to the block that carries it, a different one is kept
// whole, and complete, total and next_offset stay on every block.
// spec: mcp-gateway-contract / A read reply leaves out what it already says
// spec: mcp-gateway-contract / A read reply's IDs are short
func TestTrimReplyImpact(t *testing.T) {
	const repo = shortAuthority + "github-com-acme-svc."
	reply := `{"contract_version":"2","truncated":false,"impact":{"nodes":3,"files":2,"truncated":true},"nodes":[` +
		`{"name":"A","class":"c:1","handle":"` + repo + `golang.function.a-go-A","path":"a.go"},` +
		`{"name":"B","class":"c:1","handle":"` + repo + `golang.function.b-go-B","path":"b.go"},` +
		`{"name":"C","class":"c:2","handle":"` + repo + `golang.struct.c-go-C","path":"c.go"}],` +
		`"dependents":{` +
		`"` + repo + `golang.function.a-go-A":{"complete":false,"total":30,"offset":0,"next_offset":1,"note":"Uses as a value.","entries":[` +
		`{"role":"caller","name":"T","kind":"function","path":"t_test.go","line":0,"handle":"` + repo + `golang.function.t_test-go-T","repository":"github-com-acme-svc","test":true}]},` +
		`"` + repo + `golang.function.b-go-B":{"complete":false,"total":0,"offset":0,"note":"Uses as a value.","entries":[]},` +
		`"` + repo + `golang.struct.c-go-C":{"complete":true,"total":0,"offset":0,"note":"Bodies.","entries":[]}}}`
	want := `{"contract_version":"2","truncated":false,"impact":{"nodes":3,"files":2,"truncated":true},"nodes":[` +
		`{"name":"A","handle":"golang.function.a-go-A","path":"a.go","repository":"github-com-acme-svc"},` +
		`{"name":"B","handle":"golang.function.b-go-B","path":"b.go","repository":"github-com-acme-svc"},` +
		`{"name":"C","handle":"golang.struct.c-go-C","path":"c.go","repository":"github-com-acme-svc"}],` +
		`"dependents":{` +
		`"golang.function.a-go-A":{"complete":false,"total":30,"offset":0,"next_offset":1,"note":"Uses as a value.","entries":[` +
		`{"role":"caller","name":"T","kind":"function","path":"t_test.go","line":0,"handle":"golang.function.t_test-go-T","repository":"github-com-acme-svc","test":true}]},` +
		`"golang.function.b-go-B":{"complete":false,"total":0,"offset":0,"note":"Same as golang.function.a-go-A.","entries":[]},` +
		`"golang.struct.c-go-C":{"complete":true,"total":0,"offset":0,"note":"Bodies.","entries":[]}}}`
	c := shortIDComponent()
	c.requestFn = (&fakeFusion{reply: reply}).request
	sameJSON(t, resultText(t, callTool(t, connect(t, c), "code_impact", map[string]any{"query": "A"})), want)
}

// TestTrimReplySharedShortForm: two code_impact symbols with one short form keep
// their full IDs as handles and as keys, and a shared note still points to a key
// of the reply. A search reply has no keys, so there both are short.
// spec: mcp-gateway-contract / A read reply's IDs are short
func TestTrimReplySharedShortForm(t *testing.T) {
	const a, b = shortAuthority + "github-com-acme-a.golang.function.x-go-New", shortAuthority + "github-com-acme-b.golang.function.x-go-New"
	nodes := `"nodes":[{"name":"New","handle":"` + a + `"},{"name":"New","handle":"` + b + `"}]`
	c := shortIDComponent()
	c.requestFn = (&fakeFusion{reply: `{` + nodes + `,"dependents":{"` + a + `":{"complete":false,"note":"N."},"` + b + `":{"complete":false,"note":"N."}}}`}).request
	cs := connect(t, c)
	sameJSON(t, resultText(t, callTool(t, cs, "code_impact", map[string]any{"query": "New"})),
		`{"nodes":[{"name":"New","handle":"`+a+`","repository":"github-com-acme-a"},{"name":"New","handle":"`+b+`","repository":"github-com-acme-b"}],`+
			`"dependents":{"`+a+`":{"complete":false,"note":"N."},"`+b+`":{"complete":false,"note":"Same as `+a+`."}}}`)

	c.requestFn = (&fakeFusion{reply: `{` + nodes + `}`}).request
	sameJSON(t, resultText(t, callTool(t, cs, "code_search", map[string]any{"query": "New"})),
		`{"nodes":[{"name":"New","handle":"golang.function.x-go-New","repository":"github-com-acme-a"},`+
			`{"name":"New","handle":"golang.function.x-go-New","repository":"github-com-acme-b"}]}`)
}

// TestTrimReplyLeavesOthersVerbatim: what is not a fusion reply with nodes is
// returned byte for byte, and one with an unreadable part is not half changed.
// spec: mcp-gateway-contract / A read reply leaves out what it already says
func TestTrimReplyLeavesOthersVerbatim(t *testing.T) {
	c := shortIDComponent()
	for _, raw := range []string{
		`{"provenance":"deterministic","misses":[{"query":"Absent"}],"contract_version":"2"}`,
		`{"answer":"x"}`, `not json`,
		`{"nodes":[{"class":"c","handle":"` + startID + `"}],"dependents":[1]}`,
		`{"nodes":[{"class":"c","handle":"` + startID + `"}],"dependents":{"` + startID + `":{"entries":3}}}`,
	} {
		if got, full := c.trimReply([]byte(raw), true); string(got) != raw || len(full) != 0 {
			t.Errorf("trimReply(%s) = %s with full IDs %v, want it unchanged and none", raw, got, full)
		}
	}
}

// TestFullIDsOnRequest: a call that asks gets every ID its reply shortened, by
// repository, and no other; the text is the same as without asking, which adds
// no _meta.
// spec: mcp-gateway-contract / A caller can ask for the full IDs behind short ones
func TestFullIDsOnRequest(t *testing.T) {
	const a, b = shortAuthority + "github-com-acme-a.", shortAuthority + "github-com-acme-b."
	const start, foreign = "golang.function.main-go-Start", "other.platform-9.x.golang.function.main-go-Start"
	node := func(id, path string) string { return `{"name":"N","handle":"` + id + `","path":"` + path + `"}` }
	for _, tc := range []struct{ name, tool, reply, want string }{
		{"two repositories share a short ID, a foreign ID stays full", "code_search",
			`{"nodes":[` + node(a+start, "main.go") + `,` + node(b+start, "main.go") + `,` + node(foreign, "main.go") + `]}`,
			`{"github-com-acme-a":{"` + start + `":"` + a + start + `"},"github-com-acme-b":{"` + start + `":"` + b + start + `"}}`},
		{"a symbol", "code_context", `{"nodes":[` + node(a+start, "main.go") + `]}`,
			`{"github-com-acme-a":{"` + start + `":"` + a + start + `"}}`},
		{"a passage", "doc_context", `{"nodes":[` + node(a+"web.chunk.docs_2fguide_2emd_230012", "docs/guide.md") + `]}`,
			`{"github-com-acme-a":{"docs/guide.md#12":"` + a + `web.chunk.docs_2fguide_2emd_230012"}}`},
		{"nodes and dependents", "code_impact",
			`{"nodes":[` + node(a+start, "main.go") + `],"dependents":{"` + a + start + `":{"entries":[` +
				node(b+"golang.function.b-go-Use", "b.go") + `,` + node(foreign, "main.go") + `]}}}`,
			`{"github-com-acme-a":{"` + start + `":"` + a + start + `"},"github-com-acme-b":{"golang.function.b-go-Use":"` + b + `golang.function.b-go-Use"}}`},
		{"two impact symbols share a short form and stay full", "code_impact",
			`{"nodes":[` + node(a+start, "main.go") + `,` + node(b+start, "main.go") + `],"dependents":{"` + a + start + `":{},"` + b + start + `":{}}}`, `{}`},
		{"nothing found", "code_search", `{"misses":[{"query":"N"}]}`, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := shortIDComponent()
			c.requestFn = (&fakeFusion{reply: tc.reply}).request
			cs := connect(t, c)
			plain := callTool(t, cs, tc.tool, map[string]any{"query": "N"})
			if plain.Meta != nil {
				t.Errorf("without the request _meta = %v, want none", plain.Meta)
			}
			declined, err := cs.CallTool(t.Context(), &mcp.CallToolParams{
				Meta: mcp.Meta{fullIDsKey: false}, Name: tc.tool, Arguments: map[string]any{"query": "N"}})
			if err != nil {
				t.Fatal(err)
			}
			if declined.Meta != nil {
				t.Errorf("declined: _meta = %v, want none", declined.Meta)
			}
			asked, err := cs.CallTool(t.Context(), &mcp.CallToolParams{
				Meta: mcp.Meta{fullIDsKey: true}, Name: tc.tool, Arguments: map[string]any{"query": "N"}})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := resultText(t, asked), resultText(t, plain); got != want {
				t.Errorf("text with the request = %s, want %s", got, want)
			}
			got, err := json.Marshal(asked.Meta[fullIDsKey])
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, string(got), tc.want)
		})
	}
}
