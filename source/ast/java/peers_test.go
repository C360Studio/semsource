package java

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// Fixtures for calls into another indexed repository (#682). Each compiles
// with javac 21 as its build would: peerB, peerC and peerLib (a dependency no
// path indexes) on their own; callerA against peerB and peerLib; dupCaller
// against peerSvcC. javap confirms the targets the tests name.

var peerLib = map[string]string{
	"lib/Base.java": `package lib;
public class Base { public static class Client { public void send() {} } }
`,
}

var peerB = map[string]string{
	"src/main/java/org/b/api/IModule.java": `package org.b.api;
public interface IModule { String getId(); }
`,
	"src/main/java/org/b/api/ISensor.java": `package org.b.api;
public interface ISensor extends IModule { void start(); }
`,
	"src/main/java/org/b/data/Block.java": `package org.b.data;
public class Block {
    public Block(int n) {}
    public double get(int i) { return 0; }
    public double get() { return 0; }
    private double get(String s) { return 0; }
    public void put(String... xs) {}
    public static Block of() { return null; }
}
`,
	"src/main/java/org/b/data/Twin.java": `package org.b.data;
public class Twin { public void set(int i) {} public void set(String s) {} }
`,
	"src/main/java/org/b/data/Key.java": `package org.b.data;
public record Key(String value) { public Key(int i) { this(String.valueOf(i)); } public Key() { this(0); } }
`,
	"src/main/java/org/b/data/Log.java": `package org.b.data;
public class Log extends java.util.ArrayList<String> { public Log() {} public boolean add(int count) { return true; } }
`,
	"src/main/java/org/b/data/Mode.java": `package org.b.data;
public enum Mode { ON; public void flip() {} }
`,
	"src/main/java/org/b/data/Money.java": `package org.b.data;
public class Money { public boolean equals(Money m) { return true; } }
`,
	"src/main/java/org/b/data/Job.java": `package org.b.data;
public interface Job { boolean equals(Job j); }
`,
	"src/main/java/org/b/data/Amount.java": `package org.b.data;
public class Amount { @Override public boolean equals(Object o) { return true; } public String toString() { return ""; } }
`,
	"src/main/java/org/b/data/Plain.java": `package org.b.data;
public class Plain { public void go() {} }
`,
	"src/main/java/org/b/data/Error.java": `package org.b.data;
public class Error { public String getMessage() { return ""; } }
`,
	"src/main/java/org/b/util/Util.java": `package org.b.util;
public class Util { public void u() {} }
`,
	"src/main/java/org/shared/Client.java": `package org.shared;
public class Client { public void send() {} }
`,
	"src/main/java/org/x/Helper.java": `package org.x;
public class Helper { public void run() {} }
`,
	"src/main/java/org/dup2/Thing.java": `package org.dup2;
public class Thing { public void t() {} }
`,
	"src/main/java/api/Client.java": `package api;
public class Client { public void send() {} }
`,
	"src/main/java/api/Faults.java": `package api;
public class Faults { public static class Error { public void raise() {} } }
`,
	"src/main/java/api/Outer.java": `package api;
public class Outer { public static class Client { public void send() {} } }
`,
}

var peerC = map[string]string{
	"src/main/java/org/c/util/Util.java": `package org.c.util;
public class Util { public void u() {} }
`,
	"src/main/java/org/shared/Client.java": `package org.shared;
public class Client { public void send() {} }
`,
}

var callerA = map[string]string{
	"src/main/java/app/Inherit.java": `package app;
import org.b.api.ISensor;
class Inherit { void inh(ISensor s) { s.getId(); s.start(); } }
`,
	"src/main/java/app/Overloads.java": `package app;
import org.b.data.Block;
import org.b.data.Twin;
class Overloads {
    void ov(Block b, Twin t) { b.get(0); b.get(); b.put("a", "b"); t.set(1); Block.of(); new Block(1); }
}
`,
	"src/main/java/app/Records.java": `package app;
import org.b.data.Key;
class Records { void rec() { new Key("abc"); new Key(3); new Key(); } }
`,
	"src/main/java/app/Logs.java": `package app;
import org.b.data.Log;
class Logs { void lg(Log log) { log.add("x"); new Log(); } }
`,
	"src/main/java/app/Modes.java": `package app;
import org.b.data.Mode;
class Modes { void md(Mode m) { Mode.values(); m.flip(); } }
`,
	"src/main/java/app/Objects.java": `package app;
import org.b.data.Amount;
import org.b.data.Job;
import org.b.data.Money;
import org.b.data.Plain;
class Objects {
    void obj(Money money, Job j, Amount a, Plain p, Object o) { money.equals(o); j.equals(o); a.equals(o); a.toString(); p.hashCode(); }
}
`,
	"src/main/java/app/Plains.java": `package app;
import org.b.data.Plain;
class Plains { void pl() { Plain p = new Plain(); p.go(); } }
`,
	"src/main/java/app/Errors.java": `package app;
class Errors { void er(Error e) { e.getMessage(); } }
`,
	"src/main/java/app/Utils.java": `package app;
import org.b.util.Util;
class Utils { void ut(Util u) { u.u(); } }
`,
	"src/main/java/app/Shared.java": `package app;
import org.shared.Client;
class Shared { void sh(Client c) { c.send(); } }
`,
	"src/main/java/org/x/Local.java": `package org.x;
class Local { void bare(Helper h) { h.run(); } }
`,
	"src/main/java/org/x/Imported.java": `package org.x;
import org.x.Helper;
class Imported { void imp(Helper h) { h.run(); } }
`,
	"src/main/java/org/dup2/Thing.java": `package org.dup2;
public class Thing { public void t() {} }
`,
	"src/main/java/app/Things.java": `package app;
import org.dup2.Thing;
class Things { void th(Thing x) { x.t(); } }
`,
	"src/main/java/app/Wild.java": `package app;
import org.b.data.*;
class Wild { void wi(Block b) { b.get(0); } }
`,
	"src/main/java/app/StaticImp.java": `package app;
import static api.Outer.Client;
class StaticImp { void si(Client c) { c.send(); } }
`,
	"src/main/java/app/StaticTwice.java": `package app;
import static api.Outer.Client;
class StaticTwice {
    void st(boolean f) { if (f) { Client c = new Client(); c.send(); } else { Client c = new Client(); c.send(); } }
}
`,
	"src/main/java/app/StaticErr.java": `package app;
import static api.Faults.Error;
class StaticErr { void se(Error e) { e.raise(); } }
`,
	"src/main/java/app/Direct.java": `package app;
import api.Client;
class Direct { void dir(Client c) { c.send(); } }
`,
	"src/main/java/app/Inherits.java": `package app;
import api.Client;
import lib.Base;
class Inherits extends Base { void nearer(Client c) { c.send(); } }
`,
	"src/main/java/app/Sender.java": `package app;
public interface Sender { void send(); }
`,
	"src/main/java/app/TypeVar.java": `package app;
import api.Client;
class TypeVar { <Client extends Sender> void tv(Client c) { c.send(); } }
`,
	"src/main/java/app/LocalCls.java": `package app;
import api.Client;
class LocalCls { void lc() { class Client { void send() {} } Client c = new Client(); c.send(); } }
`,
	"src/main/java/app/Blocks.java": `package app;
import api.Client;
import org.b.data.Plain;
class Blocks {
    void same(boolean f) { if (f) { Client c = new Client(); c.send(); } else { Client c = new Client(); c.send(); } }
    void diff(boolean f) { if (f) { Client c = new Client(); c.send(); } else { Plain c = new Plain(); c.go(); } }
}
`,
}

// peerSvcB declares org.dup.Svc in two modules; peerSvcC once.
var peerSvcB = map[string]string{
	"one/src/main/java/org/dup/Svc.java": svcSource,
	"two/src/main/java/org/dup/Svc.java": svcSource,
}

const svcSource = `package org.dup;
public class Svc {
    public void send() {}
    public void other() {}
    public void ping(int i) {}
    public void ping(String s) {}
}
`

var peerSvcC = map[string]string{"src/main/java/org/dup/Svc.java": svcSource}

var dupCaller = map[string]string{
	"src/main/java/app/Dup.java": `package app;
import org.dup.Svc;
class Dup { void dup(Svc s) { s.send(); s.other(); s.ping(1); } }
`,
}

// peerRepo is one indexed path of a fixture: its project and files, and the
// entities its pass must leave unadmitted (by name), as a cap or fold would.
type peerRepo struct {
	project  string
	files    map[string]string
	unadmit  []string
	resolved []*ast.ParseResult
}

// index parses repo as a walk does and builds its view.
func (r *peerRepo) index(t *testing.T, labels map[string]string) *View {
	t.Helper()
	root := writeTree(t, r.files)
	p := NewParser(testAuthority("acme"), r.project, root)
	walk := ast.WithWalkScope(context.Background())
	for _, rel := range slices.Sorted(maps.Keys(r.files)) {
		res, err := p.ParseFile(walk, filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		labelResult(res, r.project, labels)
		kept := res.Entities[:0:0]
		for _, e := range res.Entities {
			if !slices.Contains(r.unadmit, e.Name) {
				kept = append(kept, e)
			}
		}
		res.Entities = kept
		r.resolved = append(r.resolved, res)
	}
	return p.BuildView(r.resolved)
}

// labelResult names each entity project:file:line:name, so overloads differ.
func labelResult(res *ast.ParseResult, project string, labels map[string]string) {
	for _, e := range res.Entities {
		if e.Type == ast.TypeFile {
			continue
		}
		labels[e.ID] = fmt.Sprintf("%s:%s:%d:%s", project, filepath.Base(res.Path), e.StartLine, e.Name)
	}
}

// peerCalls indexes each peer, parses caller with their views, and returns
// each caller callable's calls, a peer's or caller's entity by its label and a
// marker verbatim.
func peerCalls(t *testing.T, caller map[string]string, peers ...*peerRepo) map[string][]string {
	t.Helper()
	labels := map[string]string{}
	var views []*View
	for _, r := range peers {
		if v := r.index(t, labels); v != nil {
			views = append(views, v)
		}
	}
	root := writeTree(t, caller)
	p := NewParser(testAuthority("acme"), "a", root)
	p.SetPeers(Lookup(views))
	var results []*ast.ParseResult
	for _, rel := range slices.Sorted(maps.Keys(caller)) {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		labelResult(res, "a", labels)
		results = append(results, res)
	}
	out := map[string][]string{}
	for _, res := range results {
		for _, e := range res.Entities {
			if e.Type != ast.TypeMethod || len(e.Calls) == 0 {
				continue
			}
			var calls []string
			for _, id := range e.Calls {
				if l := labels[id]; l != "" {
					id = l
				}
				calls = append(calls, id)
			}
			out[e.Name] = calls
		}
	}
	return out
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerCallsSiblingShapes(t *testing.T) {
	got := peerCalls(t, callerA,
		&peerRepo{project: "b", files: peerB},
		&peerRepo{project: "c", files: peerC},
	)
	want := map[string][]string{
		// An interface's inherited method links to its declaring interface.
		"inh": {"b:IModule.java:2:getId", "b:ISensor.java:2:start"},
		// Arity picks one overload; a private one never competes; varargs
		// accepts two; two one-argument overloads give nothing; static and
		// constructor calls link.
		"ov": {"b:Block.java:4:get", "b:Block.java:5:get", "b:Block.java:7:put", "external:org.b.data.Twin.set",
			"b:Block.java:8:of", "b:Block.java:3:Block"},
		// The implicit Key(String) and explicit Key(int) both accept one
		// argument: only new Key() links.
		"rec": {"b:Key.java:2:Key"},
		// Log extends a library collection: no method links (javac binds
		// ArrayList.add(E)); its constructor does.
		"lg": {"external:org.b.data.Log.add", "b:Log.java:2:Log"},
		// An enum's implicit values() is the unique winner and has no entity:
		// the marker stays; its declared flip() links.
		"md": {"external:org.b.data.Mode.values", "b:Mode.java:2:flip"},
		// java.lang.Object is every class's and interface's ancestor: a
		// covariant equals(Money) or equals(Job) does not win against
		// Object.equals(Object) (javap: Object.equals), while an override of
		// equals(Object) or toString() links, and Object's own hashCode() has no
		// entity.
		"obj": {"external:org.b.data.Money.equals", "external:org.b.data.Job.equals", "b:Amount.java:2:equals",
			"b:Amount.java:2:toString", "external:org.b.data.Plain.hashCode"},
		// The implicit default constructor has no entity.
		"pl": {"b:Plain.java:2:go"},
		// The imported Util is B's, not C's of another package.
		"ut": {"b:Util.java:2:u"},
		// B and C both declare org.shared.Client.
		"sh": {"external:org.shared.Client.send"},
		// A split package links through an import, never by its bare name.
		"imp": {"b:Helper.java:2:run"},
		// A's own org.dup2.Thing wins over B's.
		"th": {"a:Thing.java:2:t"},
		// A static import keeps its marker and proves nothing, a name spelled
		// like a java.lang type included.
		"si": {"external:api.Outer.Client.send"},
		"se": {"external:api.Faults.Error.raise"},
		// The control: an ordinary import links.
		"dir": {"b:Client.java:2:send"},
		// lib.Base's member Client binds nearer (javac: lib.Base.Client.send).
		"nearer": {"external:api.Client.send"},
		// A method type variable or a local class named Client binds nearer:
		// the marker stays as written, the proof goes (javac: Sender.send, the
		// local Client.send).
		"tv": {"external:api.Client.send"},
		"lc": {"external:api.Client.send"},
		// Two blocks proving the same imported type keep it.
		"same": {"b:Client.java:2:send"},
	}
	// No edge at all: bare split-package name, wildcard import, java.lang
	// spelling, two blocks of different types, two blocks of a type no
	// declaration proves (a static import).
	for _, none := range []string{"bare", "wi", "er", "diff", "st"} {
		if calls, ok := got[none]; ok {
			t.Errorf("%s: want no call edge, got %v", none, calls)
		}
	}
	for caller, w := range want {
		g := got[caller]
		if !slices.Equal(g, w) {
			t.Errorf("%s:\n got  %v\n want %v", caller, g, w)
		}
	}
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerCallsOwnership(t *testing.T) {
	cases := []struct {
		name  string
		peers func() []*peerRepo
		want  []string
	}{
		{"B declaring the name twice blocks it, beside C", func() []*peerRepo {
			return []*peerRepo{{project: "b", files: peerSvcB}, {project: "c", files: peerSvcC}}
		}, []string{"external:org.dup.Svc.send", "external:org.dup.Svc.other", "external:org.dup.Svc.ping"}},
		{"B declaring the name twice blocks it, alone", func() []*peerRepo {
			return []*peerRepo{{project: "b", files: peerSvcB}}
		}, []string{"external:org.dup.Svc.send", "external:org.dup.Svc.other", "external:org.dup.Svc.ping"}},
		// C alone links send() although other() and ping(String) were not
		// admitted; an unadmitted candidate still competes, so ping(1) has no
		// unique admitted winner, and other() has no target.
		{"C alone, some candidates unadmitted", func() []*peerRepo {
			return []*peerRepo{{project: "c", files: peerSvcC, unadmit: []string{"other"}}}
		}, []string{"c:Svc.java:3:send", "external:org.dup.Svc.other", "external:org.dup.Svc.ping"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := peerCalls(t, dupCaller, tc.peers()...)["dup"]
			if !slices.Equal(got, tc.want) {
				t.Errorf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerCallsUnadmittedOverloadCompetes(t *testing.T) {
	// ping(String) is unadmitted (both ping overloads share the name, so the
	// cut is by line): ping(1) still sees two one-argument candidates.
	r := &peerRepo{project: "c", files: peerSvcC}
	labels := map[string]string{}
	v := r.index(t, labels)
	pings := v.Types["org.dup.Svc"].Methods["ping"]
	if len(pings) != 2 {
		t.Fatalf("ping candidates: %v", pings)
	}
	cut := map[string]bool{pings[1].ID: true}
	for _, res := range r.resolved {
		res.Entities = slices.DeleteFunc(res.Entities, func(e *ast.CodeEntity) bool { return cut[e.ID] })
	}
	p := NewParser(testAuthority("acme"), "c", "")
	view := p.BuildView(r.resolved)
	if _, ok := selectPeer(view.Types["org.dup.Svc"].Methods["ping"], 1); ok {
		t.Errorf("ping(1) linked with an unadmitted one-argument overload competing")
	}
	if id, ok := selectPeer(view.Types["org.dup.Svc"].Methods["send"], 0); !ok || labels[id] != "c:Svc.java:3:send" {
		t.Errorf("send(): %q %v", labels[id], ok)
	}
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerViewOnlyFromWalkParses(t *testing.T) {
	root := writeTree(t, peerC)
	p := NewParser(testAuthority("acme"), "c", root)
	var results []*ast.ParseResult
	for _, rel := range slices.Sorted(maps.Keys(peerC)) {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, res)
	}
	if v := p.BuildView(results); v != nil {
		t.Errorf("a watch parse carries no view input, got %d types", len(v.Types))
	}
	if Lookup(nil) != nil {
		t.Errorf("no view gives no lookup")
	}
}
