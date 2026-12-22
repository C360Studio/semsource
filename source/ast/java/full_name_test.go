package java

import (
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// fullNameFixture compiles with javac 21 as written (#828), with ext.Framework
// (public class Framework { public static class Model {} }) on the class path
// and outside the tree; javap confirms each expected target. Map.java is in the
// default package, beside app.W's java.util.Map.Entry.
var fullNameFixture = map[string]string{
	"Map.java": `public class Map { public static class Entry { public Object getKey() { return null; } } }
`,
	"app/C3.java": `package app;
public class C3 implements lib.P3 {
    public void take(lib.Derived2.In i) {}
    void go(lib.Base2.In i) { take(i); i.hi(); }
}
`,
	"app/C6.java": `package app;
import lib.Events;
public class C6 implements lib.PE {
    public void take(lib.Events.Ev e) {}
    void go(Events.Ev e) { take(e); }
}
`,
	"app/C7.java": `package app;
import lib.Events.Ev;
public class C7 implements lib.PE {
    public void take(Ev e) {}
    void go(lib.Events.Ev e) { take(e); }
}
`,
	"app/C7F.java": `package app;
import lib.Events.Ev;
public interface C7F { void take(lib.Events.Ev e); }
`,
	"app/C7G.java": `package app;
import lib.Events.Ev;
public class C7G implements C7F {
    public void take(Ev e) {}
    void go(Ev e) { take(e); }
}
`,
	"app/CAB.java": `package app;
public class CAB extends lib.PAB {
    public void put(lib.B.Event e) {}
    void go(lib.A.Event e) { put(e); }
}
`,
	"app/CAB2.java": `package app;
import lib.B;
public class CAB2 extends lib.PAB {
    public void put(B.Event e) {}
    void go(lib.A.Event e) { put(e); }
}
`,
	"app/CB.java": `package app;
import lib.Box;
public class CB implements lib.PB {
    public void take(lib.Box<String>.In i) {}
    void go(Box<String>.In i) { take(i); }
}
`,
	"app/CJ.java": `package app;
public class CJ {
    void go(lib.JdkEvents.SimpleEntry<String, String> e) { e.getKey(); }
}
`,
	"app/CJP.java": `package app;
public class CJP extends lib.JdkEvents.SimpleEntry<String, String> {
    CJP() { super("k", "v"); }
}
`,
	"app/CU.java": `package app;
public abstract class CU extends ext.Framework implements lib.Bus {
    public void put(lib.Bus.Event e) {}
    void go(lib.Bus.Event e) { put(e); e.hello(); }
}
`,
	"app/CX.java": `package app;
public class CX extends ext.Framework.Model {}
`,
	"app/Sub.java": `package app;
public class Sub extends lib.Bus.Event {
    Object lib;
    void recv(lib.Events.Ev e) { e.hello(); }
    void make() { new lib.Events.Ev().hello(); }
    <Bus> void shadow(Bus b, lib.Bus.Event e) { e.hello(); }
}
`,
	"app/W.java": `package app;
import java.util.*;
public class W { void go(Map.Entry<String, String> e) { e.getKey(); } }
`,
	"lib/A.java": `package lib;
public class A { public static class Event {} }
`,
	"lib/B.java": `package lib;
public class B { public static class Event {} }
`,
	"lib/Base2.java": `package lib;
public class Base2 { public static class In { public void hi() {} } }
`,
	"lib/Box.java": `package lib;
public class Box<T> { public class In {} }
`,
	"lib/Bus.java": `package lib;
public interface Bus { class Event { public void hello() {} } void put(Event event); }
`,
	"lib/Derived2.java": `package lib;
public class Derived2 extends Base2 {}
`,
	"lib/Events.java": `package lib;
public class Events { public static class Ev { public Ev() {} public void hello() {} } }
`,
	"lib/FBus.java": `package lib;
public interface FBus { class Ev {} void put(lib.FBus.Ev e); }
`,
	"lib/FSink.java": `package lib;
public class FSink implements FBus {
    public void put(Ev e) {}
    void go(lib.FBus.Ev e) { put(e); }
}
`,
	"lib/JdkEvents.java": `package lib;
public abstract class JdkEvents extends java.util.AbstractMap<String, String> {}
`,
	"lib/P3.java": `package lib;
public interface P3 { void take(Base2.In i); }
`,
	"lib/PAB.java": `package lib;
public class PAB { public void put(lib.A.Event e) {} }
`,
	"lib/PB.java": `package lib;
public interface PB { void take(Box<String>.In i); }
`,
	"lib/PE.java": `package lib;
public interface PE { void take(Events.Ev e); }
`,
	"lib/Sink.java": `package lib;
public class Sink implements Bus {
    public void put(lib.Bus.Event e) {}
    void forward(Event e) { put(e); }
}
`,
	"lib/Stream.java": `package lib;
public interface Stream extends Bus {
    @Override void put(lib.Bus.Event event);
    default void forward(lib.Bus.Event e) { put(e); }
}
`,
}

// TestFullNestedNameLinks: a nested type written by its full name (lib.Bus.Event)
// binds to the in-tree type its package's outer declares, so it proves the same
// type as the short spelling (#828). javap: each override call takes the
// parent's descriptor (put:(Llib/Bus$Event;)V and so on), and Sub's parent,
// construction and receiver calls are lib/Bus$Event and lib/Events$Ev. Every
// listed link is missing at 6f04c0b.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestFullNestedNameLinks(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, fullNameFixture), map[string][]string{
		// The issue: full name in the child, short in the parent.
		"lib/Stream.java:Stream:forward": {"call lib/Stream.java:Stream:put"},
		"lib/Sink.java:Sink:forward":     {"call lib/Sink.java:Sink:put"},
		// Full name in the parent, short in the child.
		"lib/FSink.java:FSink:go": {"call lib/FSink.java:FSink:put"},
		// Through a member type inherited by the outer (Derived2.In is Base2.In).
		"app/C3.java:C3:go": {"call app/C3.java:C3:take", "call lib/Base2.java:Base2:In:hi"},
		// A generic outer, against an imported outer's spelling.
		"app/CB.java:CB:go": {"call app/CB.java:CB:take"},
		// An imported outer (Events.Ev) against the full name.
		"app/C6.java:C6:go": {"call app/C6.java:C6:take"},
		// A member import (Ev) against the full name.
		"app/C7G.java:C7G:go": {"call app/C7G.java:C7G:take"},
		// A parent, a construction and a receiver; a field named lib and a
		// method type variable named Bus do not shadow a package in a type name.
		"app/Sub.java:Sub":        {"extends lib/Bus.java:Bus:Event"},
		"app/Sub.java:Sub:make":   {"call lib/Events.java:Events:Ev:Ev"},
		"app/Sub.java:Sub:recv":   {"call lib/Events.java:Events:Ev:hello"},
		"app/Sub.java:Sub:shadow": {"call lib/Bus.java:Bus:Event:hello"},
	})
}

// TestFullNestedNameGuards: no wrong edge. Same-named nested types of two
// outers stay distinct, so CAB's put(lib.B.Event) or put(B.Event) is an
// overload of PAB.put(lib.A.Event) (javap: put:(Llib/A$Event;)V) and the
// same-arity call gets no link. Beside an unread ancestor (ext.Framework) the
// first segment could be its member type, so the name is withheld: no link
// (javap would give CU.put; missed, not wrong). A member the in-tree outer only
// inherits from the JDK (JdkEvents.SimpleEntry) gives no edge, and as a parent
// (CJP) no marker. A
// capitalized first segment is never read as a package, so java.util's
// Map.Entry (javap: java/util/Map$Entry) never reaches the default package's
// Map.Entry. A full name leaving the tree keeps its marker.
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestFullNestedNameGuards(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, fullNameFixture), map[string][]string{
		"app/CAB.java:CAB:go":   nil,
		"app/CAB2.java:CAB2:go": nil,
		"app/CU.java:CU:go":     nil,
		"app/CJ.java:CJ:go":     nil,
		"app/W.java:W:go":       nil,
	})
	ents := parseTree(t, fullNameFixture)
	// javap: CJP extends java.util.AbstractMap$SimpleEntry, which the in-tree
	// outer only inherits: no edge, and no marker naming lib.JdkEvents.
	for _, e := range ents {
		if e.Name == "CJP" && e.Type == ast.TypeClass && len(e.Extends) != 0 {
			t.Errorf("CJP extends %v, want nothing (an unproved in-tree member gives no marker)", e.Extends)
		}
	}
	if got := entityNamed(t, ents, "CX").Extends; !slices.Equal(got, []string{"external:ext.Framework.Model"}) {
		t.Errorf("CX extends %v, want the external marker", got)
	}
}

// substitutedFullNameFixture compiles with javac 21 as written (review round 1
// on #833), with ext.Framework and ext.Api on the class path outside the tree:
// a nested parameter type spelled two ways in a signature with a substituted
// type variable, or as the substituted argument itself.
var substitutedFullNameFixture = map[string]string{
	"app/IRelay.java": `package app;
import lib.Bus.Event;
import lib.Port;
public interface IRelay extends Port<Event> {
    @Override void put(lib.Bus.Event e);
    default void forward(Event e) { put(e); }
}
`,
	"app/IShell.java": `package app;
public interface IShell extends ext.Api, lib.Port<lib.Bus.Event> {
    @Override void put(lib.Bus.Event e);
    default void forward(lib.Bus.Event e) { put(e); }
}
`,
	"app/MapSink.java": `package app;
import java.util.Map;
public class MapSink extends lib.Base<Map.Entry<String, String>> {
    public void put(lib.Base.Event e, java.util.Map.Entry<String, String> v) {}
    void forward(lib.Base.Event e, Map.Entry<String, String> v) { put(e, v); }
}
`,
	"app/Relay.java": `package app;
import lib.Bus.Event;
import lib.Port;
public class Relay implements Port<Event> {
    @Override public void put(lib.Bus.Event e) {}
    void forward(Event e) { put(e); }
}
`,
	"app/Relay2.java": `package app;
import lib.Port;
public class Relay2 implements Port<lib.Bus.Event> {
    @Override public void put(lib.Bus.Event e) {}
    void forward(lib.Bus.Event e) { put(e); }
}
`,
	"app/Shell.java": `package app;
public class Shell extends ext.Framework implements lib.Port<lib.Bus.Event> {
    @Override public void put(lib.Bus.Event e) {}
    void forward(lib.Bus.Event e) { put(e); }
}
`,
	"lib/Base.java": `package lib;
public class Base<T> {
    public static class Event {}
    public void put(lib.Base.Event e, T value) {}
}
`,
	"lib/Bus.java": `package lib;
public interface Bus<T> { class Event {} void put(Event e, T value); }
`,
	"lib/FBus.java": `package lib;
public interface FBus<T> { class Ev {} void put(lib.FBus.Ev e, T value); }
`,
	"lib/FStream.java": `package lib;
public interface FStream extends FBus<String> {
    @Override void put(Ev e, String value);
    default void forward(lib.FBus.Ev e) { put(e, "ok"); }
}
`,
	"lib/Mixed.java": `package lib;
public class Mixed extends Base<String> {
    public void put(lib.Other.Event e, String value) {}
    void forward(lib.Base.Event e) { put(e, "ok"); }
}
`,
	"lib/Other.java": `package lib;
public class Other { public static class Event {} }
`,
	"lib/Port.java": `package lib;
public interface Port<T> { void put(T value); }
`,
	"lib/Sink.java": `package lib;
public class Sink extends Base<String> {
    @Override public void put(Event e, String value) {}
    void forward(lib.Base.Event e) { put(e, "ok"); }
}
`,
	"lib/Stream.java": `package lib;
public interface Stream extends Bus<String> {
    @Override void put(lib.Bus.Event e, String value);
    default void forward(Event e) { put(e, "ok"); }
}
`,
}

// TestSubstitutedFullNestedNameLinks: review round 1 on #833. When any
// parameter is substituted, the adapted comparison reads the same occurrence
// binding as the rest (provenName via boundKey), so a full, imported or short
// spelling of one nested type proves one type. javap: each forward invokes the
// parent's descriptor (put:(Llib/Bus$Event;Ljava/lang/String;)V and so on),
// which the child overrides. All seven positives miss at 6f04c0b and f355f80.
// Negatives: Mixed's put(lib.Other.Event, String) is an overload of
// Base.put(lib.Base.Event, T) (javap: put:(Llib/Base$Event;Ljava/lang/Object;)V),
// so the same-arity call gets no link; beside an unread ancestor (ext.Framework,
// ext.Api) the full name is withheld on class and interface paths: no link
// (missed, not wrong).
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestSubstitutedFullNestedNameLinks(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, substitutedFullNameFixture), map[string][]string{
		// Interface path: full in the child, then full in the parent.
		"lib/Stream.java:Stream:forward":   {"call lib/Stream.java:Stream:put"},
		"lib/FStream.java:FStream:forward": {"call lib/FStream.java:FStream:put"},
		// Class path: full in the parent, short in the child.
		"lib/Sink.java:Sink:forward": {"call lib/Sink.java:Sink:put"},
		// The substituted argument itself names the nested type: imported
		// (class and interface) or full.
		"app/Relay.java:Relay:forward":   {"call app/Relay.java:Relay:put"},
		"app/IRelay.java:IRelay:forward": {"call app/IRelay.java:IRelay:put"},
		"app/Relay2.java:Relay2:forward": {"call app/Relay2.java:Relay2:put"},
		// A type outside the tree, imported against full: one proved name.
		"app/MapSink.java:MapSink:forward": {"call app/MapSink.java:MapSink:put"},
		"lib/Mixed.java:Mixed:forward":     nil,
		"app/Shell.java:Shell:forward":     nil,
		"app/IShell.java:IShell:forward":   nil,
	})
}

// importedBuiltinNameFixture compiles with javac 21 as written (review round 2
// on #833), with ext.Framework and ext.Error on the class path outside the
// tree: a type imported under a java.lang name (api.Error, api.String,
// api.Exception) hides java.lang's.
var importedBuiltinNameFixture = map[string]string{
	"api/Error.java": `package api;
public class Error {}
`,
	"api/Exception.java": `package api;
public class Exception {}
`,
	"api/Record.java": `package api;
public class Record {}
`,
	"api/Response.java": `package api;
public class Response { public static class Error {} }
`,
	"api/String.java": `package api;
public class String {}
`,
	"app/Base.java": `package app;
public class Base<T> { public void handle(T value) {} }
`,
	"app/ErrorBase.java": `package app;
import api.Error;
public class ErrorBase extends Base<Error> {
    @Override public void handle(Error value) {}
    public void forward(Error value) { handle(value); }
}
`,
	"app/ErrorHandler.java": `package app;
import api.Error;
public class ErrorHandler implements Handler<Error> {
    @Override public void handle(Error value) {}
    public void forward(Error value) { handle(value); }
}
`,
	"app/Errors.java": `package app;
public class Errors extends Logger<Error> {}
`,
	"app/ExceptionHandler.java": `package app;
import api.Exception;
public class ExceptionHandler implements Handler<Exception> {
    @Override public void handle(Exception value) {}
    public void forward(Exception value) { handle(value); }
}
`,
	"app/ExtFailure.java": `package app;
import ext.Error;
public class ExtFailure extends Error {}
`,
	"app/Failure.java": `package app;
import api.Error;
public class Failure extends Error {}
`,
	"app/Handler.java": `package app;
public interface Handler<T> { void handle(T value); }
`,
	"app/IErrorHandler.java": `package app;
import api.Error;
public interface IErrorHandler extends Handler<Error> {
    @Override void handle(Error value);
    default void forward(Error value) { handle(value); }
}
`,
	"app/LangFailure.java": `package app;
public class LangFailure extends Error {}
`,
	"app/PShell.java": `package app;
import api.Error;
public class PShell extends ext.Framework { public void handle(Error value) {} }
`,
	"app/CShell.java": `package app;
import other.Error;
public class CShell extends PShell {
    public void handle(Error value) {}
    public void go(api.Error value) { handle(value); }
}
`,
	"app/LangImport.java": `package app;
import java.lang.Error;
public class LangImport extends Error {}
`,
	"app/LangVsApi.java": `package app;
import api.Error;
public class LangVsApi extends Base<Error> {
    public void handle(java.lang.Error value) {}
    public void forward(Error value) { handle(value); }
}
`,
	"app/ListHandler.java": `package app;
import api.Error;
import java.util.List;
public class ListHandler implements Handler<List<Error>> {
    @Override public void handle(List<Error> value) {}
    public void forward(List<Error> value) { handle(value); }
}
`,
	"app/Logger.java": `package app;
public class Logger<T> { public void log(T e) {} }
`,
	"app/NestedHandler.java": `package app;
import api.Response.Error;
public class NestedHandler implements Handler<Error> {
    @Override public void handle(Error value) {}
    public void forward(Error value) { handle(value); }
}
`,
	"app/OtherVsApi.java": `package app;
import api.Error;
public class OtherVsApi extends Base<Error> {
    public void handle(other.Error value) {}
    public void forward(Error value) { handle(value); }
}
`,
	"app/RecordHandler.java": `package app;
import api.Record;
public class RecordHandler implements Handler<Record> {
    @Override public void handle(Record value) {}
    public void forward(Record value) { handle(value); }
}
`,
	"app/Reporter.java": `package app;
import model.Error;
public class Reporter extends Errors {
    public void log(Error e) {}
    public void go(java.lang.Error e) { log(e); }
}
`,
	"app/ShellHandler.java": `package app;
import api.Error;
public class ShellHandler extends ext.Framework implements Handler<Error> {
    @Override public void handle(Error value) {}
    public void forward(Error value) { handle(value); }
}
`,
	"app/StringHandler.java": `package app;
import api.String;
public class StringHandler implements Handler<String> {
    @Override public void handle(String value) {}
    public void forward(String value) { handle(value); }
}
`,
	"app/Warn.java": `package app;
public class Warn extends Logger<Error> {
    @Override public void log(Error e) {}
    void go(Error e) { log(e); }
}
`,
	"model/Error.java": `package model;
public class Error {}
`,
	"other/Error.java": `package other;
public class Error {}
`,
}

// TestImportedBuiltinNames: review round 2 on #833. A single-type import of a
// type named like a java.lang one (import api.Error) hides java.lang's (JLS
// 6.4.1), so the shared occurrence binding proves the imported type before
// builtin classification, for override comparison, substituted or not, and
// for parents. javap: each forward invokes the child's descriptor
// (handle:(Lapi/Error;)V and so on); Failure extends api.Error, ExtFailure
// ext.Error, LangFailure and LangImport (import java.lang.Error)
// java.lang.Error. The five Error, String and Exception
// calls are lost at e8ba36f.
//
// No wrong edge: LangVsApi's handle(java.lang.Error) and OtherVsApi's
// handle(other.Error) are overloads of Base<api.Error>.handle (javap:
// handle:(Ljava/lang/Object;)V); beside an unread ancestor (ext.Framework) the
// imported name is withheld, which keeps CShell's handle(other.Error) apart
// from PShell's handle(api.Error) (javap: handle:(Lapi/Error;)V) rather than
// reading both as java.lang.Error; #830's cross-file controls hold: Reporter's
// imported model.Error does not override Errors' Logger<Error> (java.lang,
// written in another file; javap log:(Ljava/lang/Object;)V), and Warn's
// same-file Error still links.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
// spec: code-reference-resolution / A Java parent type binds as Java resolves its name
func TestImportedBuiltinNames(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, importedBuiltinNameFixture), map[string][]string{
		"app/ErrorHandler.java:ErrorHandler:forward":         {"call app/ErrorHandler.java:ErrorHandler:handle"},
		"app/IErrorHandler.java:IErrorHandler:forward":       {"call app/IErrorHandler.java:IErrorHandler:handle"},
		"app/ErrorBase.java:ErrorBase:forward":               {"call app/ErrorBase.java:ErrorBase:handle"},
		"app/ListHandler.java:ListHandler:forward":           {"call app/ListHandler.java:ListHandler:handle"},
		"app/StringHandler.java:StringHandler:forward":       {"call app/StringHandler.java:StringHandler:handle"},
		"app/ExceptionHandler.java:ExceptionHandler:forward": {"call app/ExceptionHandler.java:ExceptionHandler:handle"},
		// Controls: a nested import, and a name java.lang does not list.
		"app/NestedHandler.java:NestedHandler:forward": {"call app/NestedHandler.java:NestedHandler:handle"},
		"app/RecordHandler.java:RecordHandler:forward": {"call app/RecordHandler.java:RecordHandler:handle"},
		"app/LangVsApi.java:LangVsApi:forward":         nil,
		"app/OtherVsApi.java:OtherVsApi:forward":       nil,
		"app/ShellHandler.java:ShellHandler:forward":   nil,
		"app/CShell.java:CShell:go":                    nil,
		"app/Reporter.java:Reporter:go":                nil,
		"app/Warn.java:Warn:go":                        {"call app/Warn.java:Warn:log"},
		"app/Failure.java:Failure":                     {"extends api/Error.java:Error"},
	})
	ents := parseTree(t, importedBuiltinNameFixture)
	for name, want := range map[string]string{
		"ExtFailure": "external:ext.Error", "LangFailure": "builtin:Error", "LangImport": "builtin:Error",
	} {
		if got := entityNamedIn(t, ents, name, name+".java").Extends; !slices.Equal(got, []string{want}) {
			t.Errorf("%s extends %v, want [%s]", name, got, want)
		}
	}
}

// langImportFixture compiles with javac 21 as written (review round 3 on #833
// and the judge's ruling), with ext.Framework on the class path outside the
// tree: a schema package with its own Boolean imports java.lang.Boolean
// explicitly, which decides the type (javap: handle:(Ljava/lang/Boolean;)V
// with the import, handle:(Lmodel/Boolean;)V without it).
var langImportFixture = map[string]string{
	"model/Boolean.java": `package model;
public interface Boolean {}
`,
	"model/FlagBase.java": `package model;
public class FlagBase<T> { public void handle(T value) {} }
`,
	"model/FlagHandler.java": `package model;
import java.lang.Boolean;
public class FlagHandler implements Handler<Boolean> {
    @Override public void handle(Boolean value) {}
    public void forward(Boolean value) { handle(value); }
}
`,
	"model/FlagSub.java": `package model;
import java.lang.Boolean;
public class FlagSub extends FlagBase<Boolean> {
    @Override public void handle(Boolean value) {}
    public void forward(Boolean value) { handle(value); }
}
`,
	"model/Handler.java": `package model;
public interface Handler<T> { void handle(T value); }
`,
	"model/IFlagHandler.java": `package model;
import java.lang.Boolean;
public interface IFlagHandler extends Handler<Boolean> {
    @Override void handle(Boolean value);
    default void forward(Boolean value) { handle(value); }
}
`,
	"model/ListFlagHandler.java": `package model;
import java.lang.Boolean;
import java.util.List;
public class ListFlagHandler implements Handler<List<Boolean>> {
    @Override public void handle(List<Boolean> value) {}
    public void forward(List<Boolean> value) { handle(value); }
}
`,
	"model/MixHandler.java": `package model;
public class MixHandler extends FlagBase<Boolean> {
    public void handle(java.lang.Boolean value) {}
    public void forward(Boolean value) { handle(value); }
}
`,
	"model/MixImport.java": `package model;
import java.lang.Boolean;
public class MixImport extends FlagBase<Boolean> {
    public void handle(model.Boolean value) {}
    public void forward(Boolean value) { handle(value); }
}
`,
	"model/NoImportHandler.java": `package model;
public class NoImportHandler implements Handler<Boolean> {
    @Override public void handle(Boolean value) {}
    public void forward(Boolean value) { handle(value); }
}
`,
	"model/ShellFlag.java": `package model;
import java.lang.Boolean;
public class ShellFlag extends ext.Framework implements Handler<Boolean> {
    @Override public void handle(Boolean value) {}
    public void forward(Boolean value) { handle(value); }
}
`,
}

// TestExplicitLangImportProves: an explicit single-type import that wins
// lookup proves the imported type in comparison, java.lang's included, by the
// same occurrence binding for ordinary and substituted signatures; whether a
// parent renders as builtin: is separate (LangImport in TestImportedBuiltinNames
// keeps builtin:Error). FlagHandler (class), IFlagHandler (interface), FlagSub
// (superclass) and ListFlagHandler (Handler<List<Boolean>>, type arguments)
// link; each is lost at 48ca354 and linked at 6f04c0b. Controls: with no
// import, NoImportHandler's Boolean is model.Boolean on both sides and links;
// MixHandler's handle(java.lang.Boolean) beside FlagBase<model.Boolean>, and
// MixImport's handle(model.Boolean) beside FlagBase<java.lang.Boolean>, are
// overloads (javap: handle:(Ljava/lang/Object;)V), so no edge; beside an
// unread ancestor (ext.Framework) the import is withheld: no edge.
// spec: code-call-graph / Java calls to inherited methods resolve to the declaring ancestor
func TestExplicitLangImportProves(t *testing.T) {
	wantEdges(t, parentAndCallEdges(t, langImportFixture), map[string][]string{
		"model/FlagHandler.java:FlagHandler:forward":         {"call model/FlagHandler.java:FlagHandler:handle"},
		"model/IFlagHandler.java:IFlagHandler:forward":       {"call model/IFlagHandler.java:IFlagHandler:handle"},
		"model/FlagSub.java:FlagSub:forward":                 {"call model/FlagSub.java:FlagSub:handle"},
		"model/ListFlagHandler.java:ListFlagHandler:forward": {"call model/ListFlagHandler.java:ListFlagHandler:handle"},
		"model/NoImportHandler.java:NoImportHandler:forward": {"call model/NoImportHandler.java:NoImportHandler:handle"},
		"model/MixHandler.java:MixHandler:forward":           nil,
		"model/MixImport.java:MixImport:forward":             nil,
		"model/ShellFlag.java:ShellFlag:forward":             nil,
	})
}
