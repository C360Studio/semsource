package java

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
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
	"lib/Cloneable.java": `package lib;
public interface Cloneable { default void add(String s) {} }
`,
	"model/Object.java": `package model;
public class Object {}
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
	"src/main/java/org/b/data/Factory.java": `package org.b.data;
public interface Factory {
    static Factory of(String s) { return null; }
    Factory of(int n);
    static Factory empty() { return null; }
}
`,
	"src/main/java/org/b/data/SubFactory.java": `package org.b.data;
public interface SubFactory extends Factory {}
`,
	"src/main/java/org/b/data/Token.java": `package org.b.data;
public class Token {
    public Token(int n) {}
    private Token(String s) {}
    public void p(int n) {}
    private void p(String s) {}
}
`,
	"src/main/java/org/b/data/Span.java": `package org.b.data;
public record Span(int lo) { public Span {} private Span(String s) { this(0); } }
`,
	"src/main/java/org/b/data/Money2.java": `package org.b.data;
import model.Object;
public class Money2 { public boolean equals(Object o) { return true; } }
`,
	"src/main/java/org/b/data/Log2.java": `package org.b.data;
import lib.Cloneable;
public class Log2 implements Cloneable { public void add(int n) {} }
`,
	"src/main/java/org/b/data/Copy.java": `package org.b.data;
public class Copy implements Cloneable { public void dup() {} }
`,
	"src/main/java/org/b/data/Rec.java": `package org.b.data;
public record Rec(int a) { public void wait(String s) {} }
`,
	"src/main/java/org/b/data/Mode2.java": `package org.b.data;
public enum Mode2 { A; public void wait(String s) {} }
`,
	"src/main/java/api/Conn.java": `package api;
public class Conn { public Conn() {} public void send() {} }
`,
	"src/main/java/api/Outer2.java": `package api;
public class Outer2 { public class Conn { public Conn() {} public void send() {} } }
`,
	"src/main/java/api/Deep.java": `package api;
public class Deep { public static class Nested { public static class Item { public Item() {} public void go() {} } } }
`,
	"src/main/java/staticpkg/Widget.java": `package staticpkg;
public class Widget { public void w() {} }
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
public class Outer { public static class Client { public Client() {} public void send() {} } }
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
	"src/main/java/app/Access.java": `package app;
import org.b.data.Factory;
import org.b.data.SubFactory;
import org.b.data.Token;
import org.b.data.Span;
class Access {
    void acc(SubFactory sf, Token t) { Factory.of("foo"); Factory.empty(); sf.of(1); new Token(1); t.p(1); new Span(1); }
}
`,
	"src/main/java/app/Competitors.java": `package app;
import org.b.data.Copy;
import org.b.data.Log2;
import org.b.data.Mode2;
import org.b.data.Money2;
import org.b.data.Rec;
class Competitors {
    void comp(Money2 m, Object o, Log2 log, Copy c, Rec r, Mode2 e) throws InterruptedException {
        m.equals(o); log.add("str"); c.dup(); r.wait(10); e.wait(10);
    }
}
`,
	"src/main/java/app/Loc.java": `package app;
class Loc { class Conn { Conn() {} void send() {} } }
`,
	"src/main/java/app/InnerNew.java": `package app;
import api.Conn;
import api.Outer2;
class InnerNew { void mk() { new Conn(); } void mkq(Outer2 o) { o.new Conn(); } void mk2(Loc l) { l.new Conn(); } }
`,
	"src/main/java/app/Outer3.java": `package app;
public class Outer3 { public class W { public W(String s) {} } }
`,
	"src/main/java/app/InTreeNew.java": `package app;
import app.Outer3.W;
class InTreeNew { void itn(Outer3 o) { W w = o.new W(null); } }
`,
	"src/main/java/app/StaticDot.java": `package app;
import static api.Deep.Nested;
class StaticDot {
    void sd(Nested.Item i) { i.go(); }
    void sd2(boolean f) { if (f) { Nested.Item i = new Nested.Item(); i.go(); } else { Nested.Item i = new Nested.Item(); i.go(); } }
}
`,
	"src/main/java/app/PlainDot.java": `package app;
import api.Deep;
import staticpkg.Widget;
class PlainDot { void pd(Deep.Nested.Item i, Widget w) { i.go(); new Deep.Nested.Item(); w.w(); } }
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
		// An interface's static of(String) competes with of(int) on Factory
		// itself, so Factory.of("foo") stays unlinked; empty() links; a
		// subinterface inherits no static, so sf.of(1) is of(int). A private
		// constructor or method never competes; a record's compact constructor
		// records its access.
		"acc": {"external:org.b.data.Factory.of", "b:Factory.java:5:empty", "b:Factory.java:4:of",
			"b:Token.java:3:Token", "b:Token.java:5:p", "b:Span.java:2:Span"},
		// Competitors from Object or a library are judged by the binding where
		// they were written: equals(model.Object) competes with
		// Object.equals(Object); lib.Cloneable is no method-free JDK type; a
		// bare Cloneable is; wait(String) on a record or enum competes with
		// Object.wait(long).
		"comp": {"external:org.b.data.Money2.equals", "external:org.b.data.Log2.add", "b:Copy.java:2:dup",
			"external:org.b.data.Rec.wait", "external:org.b.data.Mode2.wait"},
		// o.new Conn() names Outer2's inner Conn (javap: api/Outer2$Conn): no
		// edge; the ordinary new Conn() links.
		"mk": {"b:Conn.java:2:Conn"},
		// In-tree qualified creation is unchanged: an imported member type of
		// o's type keeps its link (osh-core's writer.new StringWriter(null)).
		"itn": {"a:Outer3.java:2:W"},
		// A static import's first segment proves nothing; an ordinary import's
		// does, and a package named static... is no static import.
		"sd": {"external:Nested.Item.go"},
		"pd": {"b:Deep.java:2:go", "b:Deep.java:2:Item", "b:Widget.java:2:w"},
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
	for _, none := range []string{"bare", "wi", "er", "diff", "st", "mkq", "mk2", "sd2"} {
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

// rootModule is a caller whose repository root is itself the module: its test
// root imports api types its own main root declares, as B also does.
var rootModule = map[string]string{
	"src/main/java/api/Client.java": `package api;
public class Client { public Client() {} public void send() {} }
`,
	"src/main/java/api/Outer.java": `package api;
public class Outer { public static class Client { public void send() {} } }
`,
	"src/test/java/app/Use.java": `package app;
import api.Client;
import api.Outer;
class Use {
    void call(Client c) { c.send(); }
    void qual(api.Client c) { c.send(); }
    void mkr() { new api.Client(); }
    void nest(Outer.Client c) { c.send(); }
    void nestq(api.Outer.Client c) { c.send(); }
}
`,
}

// twoModules is a caller declaring api.Client in two modules, its app module
// compiling against either: A's own name is doubt, never B's.
var twoModules = map[string]string{
	"one/src/main/java/api/Client.java": `package api;
public class Client { public Client() {} public void send() {} }
`,
	"two/src/main/java/api/Client.java": `package api;
public class Client { public Client() {} public void send() {} }
`,
	"app/src/main/java/app/Use.java": `package app;
import api.Client;
class Use {
    void call(Client c) { c.send(); }
    void qual(api.Client c) { c.send(); }
    void mkr() { new api.Client(); }
}
`,
}

// generatedOwn is a caller whose own api.Client is annotation-processor
// output outside any src/<set>/java root, which no bounded probe reaches: the
// local miss must not grant peer proof.
var generatedOwn = map[string]string{
	"build/generated/sources/annotationProcessor/java/main/api/Client.java": `package api;
public class Client { public Client() {} public void send() {} }
`,
	"src/main/java/app/Gen.java": `package app;
import api.Client;
class Gen { void gen(Client c) { c.send(); } void genq(api.Client c) { c.send(); } }
`,
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerCallsOwnTreeWins(t *testing.T) {
	t.Run("a local miss grants no peer proof", func(t *testing.T) {
		got := peerCalls(t, generatedOwn, &peerRepo{project: "b", files: peerB})
		want := map[string][]string{"gen": {"external:api.Client.send"}, "genq": {"external:api.Client.send"}}
		if !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	})
	t.Run("a root-level module proves its own type", func(t *testing.T) {
		got := peerCalls(t, rootModule, &peerRepo{project: "b", files: peerB})
		want := map[string][]string{
			"call": {"a:Client.java:2:send"}, "qual": {"a:Client.java:2:send"}, "mkr": {"a:Client.java:2:Client"},
			"nest": {"a:Outer.java:2:send"}, "nestq": {"a:Outer.java:2:send"},
		}
		if !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	})
	t.Run("a name two modules declare is doubt, never B's", func(t *testing.T) {
		got := peerCalls(t, twoModules, &peerRepo{project: "b", files: peerB})
		if len(got) != 0 {
			t.Errorf("want no call edge, got %v", got)
		}
	})
}

// libErr is a dependency no path indexes that ships app.Error with a member
// type Client; errCaller extends that bare Error (javac binds app.Error, and
// its Client) and, as the control, java.lang.Error written in full.
var libErr = map[string]string{
	"app/Error.java": `package app;
public class Error { public static class Client { public void send() {} } }
`,
}

var errCaller = map[string]string{
	"src/main/java/app/UseErr.java": `package app;
import api.Client;
class UseErr extends Error { void ue(Client c) { c.send(); } }
`,
	"src/main/java/app/UseLang.java": `package app;
import api.Client;
class UseLang extends java.lang.Error { void ul(Client c) { c.send(); } }
`,
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerCallsBareAncestorProvesNothing(t *testing.T) {
	got := peerCalls(t, errCaller, &peerRepo{project: "b", files: peerB})
	want := map[string][]string{
		"ue": {"external:api.Client.send"},
		"ul": {"b:Client.java:2:send"},
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// testDoubles is a caller whose production code imports api types B declares,
// while its test source set holds doubles of the same names: production code
// compiles without them (javac), so they never bind its names.
var testDoubles = map[string]string{
	"src/test/java/api/Client.java": `package api;
public class Client { public Client() {} public void send() {} }
`,
	"src/test/java/api/Outer.java": `package api;
public class Outer { public static class Client { public Client() {} public void send() {} } }
`,
	"src/main/java/app/Use.java": `package app;
import api.Client;
import api.Outer;
class Use {
    void call(Client c) { c.send(); }
    void qual(api.Client c) { c.send(); }
    void nest(Outer.Client c) { c.send(); new Outer.Client(); }
    void nestq(api.Outer.Client c) { c.send(); new api.Outer.Client(); }
}
`,
	"src/test/java/app/UseTest.java": `package app;
import api.Client;
class UseTest { void tcall(Client c) { c.send(); new Client(); } }
`,
}

// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestPeerCallsMainSeesNoTestSources(t *testing.T) {
	test := map[string][]string{"tcall": {"a:Client.java:2:send", "a:Client.java:2:Client"}}
	t.Run("with B", func(t *testing.T) {
		got := peerCalls(t, testDoubles, &peerRepo{project: "b", files: peerB})
		want := map[string][]string{
			"call": {"b:Client.java:2:send"}, "qual": {"b:Client.java:2:send"},
			"nest":  {"b:Outer.java:2:send", "b:Outer.java:2:Client"},
			"nestq": {"b:Outer.java:2:send", "b:Outer.java:2:Client"},
			"tcall": test["tcall"],
		}
		if !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	})
	t.Run("without B", func(t *testing.T) {
		got := peerCalls(t, testDoubles)
		want := map[string][]string{
			"call": {"external:api.Client.send"}, "qual": {"external:api.Client.send"},
			// A dotted marker stays as written.
			"nest":  {"external:Outer.Client.send"},
			"nestq": {"external:api.Outer.Client.send"},
			"tcall": test["tcall"],
		}
		if !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	})
	// B holds only test doubles of api.Client and api.Outer; the API itself
	// comes from a JAR no path indexes. No caller links into B's tests.
	splitB := map[string]string{}
	mainOnly := map[string]string{}
	for rel, src := range testDoubles {
		if strings.HasPrefix(rel, "src/test/java/api/") {
			splitB[rel] = src
		}
		if strings.HasPrefix(rel, "src/main/") {
			mainOnly[rel] = src
		}
	}
	markers := map[string][]string{
		"call": {"external:api.Client.send"}, "qual": {"external:api.Client.send"},
		"nest": {"external:Outer.Client.send"}, "nestq": {"external:api.Outer.Client.send"},
	}
	t.Run("B's test doubles are no target", func(t *testing.T) {
		if got := peerCalls(t, mainOnly, &peerRepo{project: "b", files: splitB}); !maps.EqualFunc(got, markers, slices.Equal) {
			t.Errorf("got  %v\nwant %v", got, markers)
		}
		want := maps.Clone(markers)
		want["tcall"] = test["tcall"]
		if got := peerCalls(t, testDoubles, &peerRepo{project: "b", files: splitB}); !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("with A's doubles: got  %v\nwant %v", got, want)
		}
	})
	t.Run("a test double beside B's production type still blanks it", func(t *testing.T) {
		both := maps.Clone(peerB)
		both["src/test/java/api/Client.java"] = testDoubles["src/test/java/api/Client.java"]
		got := peerCalls(t, mainOnly, &peerRepo{project: "b", files: both})
		if !slices.Equal(got["call"], markers["call"]) || !slices.Equal(got["qual"], markers["qual"]) {
			t.Errorf("got  %v, want the markers for call and qual", got)
		}
	})
}
