package mcpgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/lens/code"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// prefixIDsSubject lists the entity IDs a pattern selects and reads no entity.
const prefixIDsSubject = "graph.query.prefixIDs"

// shortCodeTypes are the entity types a short code ID may name. They keep a
// dotted name such as java.util.List an ordinary query. A type missing here
// only means its IDs stay full.
var shortCodeTypes = []ast.CodeEntityType{
	ast.TypeFile, ast.TypePackage, ast.TypeFunction, ast.TypeMethod, ast.TypeStruct, ast.TypeInterface,
	ast.TypeClass, ast.TypeEnum, ast.TypeComponent, ast.TypeConst, ast.TypeVar, ast.TypeType, ast.TypeField,
	ast.TypeTrait, ast.TypeImpl, ast.TypeModule,
}

// codeTail reads a short code ID, {domain}.{type}.{instance}. The tail is an
// entity ID's last three segments, so it is the short ID itself.
//
// An instance starts with its file's path, whose dots are dashes there
// (main.go is main-go), so a last part without a dash is no short ID. That
// leaves a file called python.component.ts, and a literal such as
// java.class.path, ordinary queries.
func codeTail(short string) (string, bool) {
	parts := strings.Split(short, ".")
	ok := len(parts) == 3 && strings.Contains(parts[2], "-") && slices.Contains(code.Domains, parts[0]) &&
		slices.Contains(shortCodeTypes, ast.CodeEntityType(parts[1])) && message.IsValidEntityID("o.p.s."+short)
	return short, ok
}

// passageTail reads a short passage ID, {path}#{number}, as an entity ID's last
// three segments. The path must be a document's, so "semengine#932" stays a
// question, and the number is written without leading zeros, so a passage has
// one short ID.
func passageTail(short string) (string, bool) {
	at := strings.LastIndexByte(short, '#')
	if at <= 0 || strings.ContainsFunc(short, unicode.IsSpace) || !source.IsDocExtension(path.Ext(short[:at])) {
		return "", false
	}
	number, err := strconv.Atoi(short[at+1:])
	if err != nil || number < 0 || strconv.Itoa(number) != short[at+1:] {
		return "", false
	}
	return "web.chunk." + entityid.EncodeInstance(entityid.PassageName(short[:at], number)), true
}

// shortID is the short form of id for a reply row that shows filePath and id's
// repository, or id itself unless that form and that repository rebuild exactly
// id under this deployment's authority (#935).
func (c *Component) shortID(id, filePath string) string {
	eid, err := message.ParseEntityID(id)
	if err != nil || eid.Org != c.authority.Org || eid.Platform != c.authority.Platform {
		return id
	}
	own := strings.Join([]string{eid.Domain, eid.Type, eid.Instance}, ".")
	short, read := own, codeTail
	if eid.Domain == "web" && eid.Type == "chunk" {
		// The number is the four or more digits after the encoded '#'.
		at := strings.LastIndex(eid.Instance, "_23")
		if at < 0 {
			return id
		}
		number, err := strconv.Atoi(eid.Instance[at+len("_23"):])
		if err != nil {
			return id
		}
		short, read = filePath+"#"+strconv.Itoa(number), passageTail
	}
	if tail, ok := read(short); !ok || tail != own {
		return id
	}
	return short
}

// followShortID returns the full ID a short one names, or query unchanged when
// read does not take it for a short ID. An ID that several repositories have is
// refused with their names, and one that nothing has, or that could not be
// looked up, is an error too: it is never sent on to a search. repository, when
// sent, selects the entity; the full ID then carries it, so the caller sends no
// repository on. That lets an entity of a source no longer configured, which the
// graph keeps, still be followed.
func (c *Component) followShortID(ctx context.Context, query string, repository *string, read func(string) (string, bool)) (string, *string, error) {
	short := strings.TrimSpace(query)
	tail, ok := read(short)
	if !ok {
		return query, repository, nil
	}
	if err := c.authority.Validate(); err != nil {
		return "", nil, fmt.Errorf("look up ID %q: %w", short, err)
	}
	prefix := c.authority.Org + "." + c.authority.Platform + "."
	pattern, where := prefix+"*."+tail, ""
	if repository != nil {
		pattern, where = prefix+*repository+"."+tail, fmt.Sprintf(" in repository %q", *repository)
		if !message.IsValidEntityID(pattern) {
			return "", nil, fmt.Errorf("no entity has the ID %q%s", short, where)
		}
	}
	data, err := json.Marshal(gtypes.PrefixQueryRequest{Pattern: pattern})
	if err != nil {
		return "", nil, fmt.Errorf("marshal ID lookup: %w", err)
	}
	raw, err := c.request(ctx, prefixIDsSubject, data)
	if err != nil {
		return "", nil, fmt.Errorf("look up ID %q: %w", short, withCode(err))
	}
	var found gtypes.PrefixIDsResponse
	if err := json.Unmarshal(raw, &found); err != nil || found.IDs == nil {
		return "", nil, fmt.Errorf("look up ID %q: unreadable reply", short)
	}
	repositories := make([]string, 0, len(found.IDs))
	for _, id := range found.IDs {
		if match, err := semtypes.MatchEntityIDPattern(pattern, id); err != nil || !match {
			return "", nil, fmt.Errorf("look up ID %q: unexpected entity %q in the reply", short, id)
		}
		repositories = append(repositories, repositoryOf(id))
	}
	switch {
	case len(found.IDs) > 1:
		return "", nil, fmt.Errorf("%q names an entity in %d repositories: %s. Pass repository with one of them",
			short, len(found.IDs), strings.Join(repositories, ", "))
	case found.NextCursor != "":
		return "", nil, fmt.Errorf("look up ID %q: the reply is incomplete", short)
	case len(found.IDs) == 0:
		return "", nil, fmt.Errorf("no entity has the ID %q%s", short, where)
	}
	return found.IDs[0], nil, nil
}

// fullIDsKey is the _meta key with which a caller asks for the full IDs behind
// a reply's short ones, and under which the result carries them (#925).
const fullIDsKey = "semsource/full_ids"

// fullIDs maps repository to short ID to full ID.
type fullIDs map[string]map[string]string

// add records that a reply shows id as shown, unless it is shown in full.
func (f fullIDs) add(shown, id string) {
	if shown == id {
		return
	}
	repository := repositoryOf(id)
	if f[repository] == nil {
		f[repository] = make(map[string]string)
	}
	f[repository][shown] = id
}

// fusionResult is a fusion reply as an agent gets it: each identifiable node's
// repository added, the rest trimmed. The full IDs ride beside that text only
// when the call asked for them.
func (c *Component) fusionResult(call *mcp.CallToolRequest, raw []byte, docContext bool) *mcp.CallToolResult {
	reply, full := c.trimReply(withRepositories(raw), docContext)
	result := textResult(reply)
	if call != nil && call.Params != nil && call.Params.Meta[fullIDsKey] == true {
		result.Meta = mcp.Meta{fullIDsKey: full}
	}
	return result
}

// trimReply leaves out of a fusion reply what an agent does not use or is told
// already, and shortens its IDs (#935): class on every node, fragment on a
// doc_context node, and a coverage note an earlier dependents block carries.
// Every other field passes through as sent. A reply without nodes, or one that
// is not a fusion reply, is returned byte for byte. It also returns the full IDs
// of those it shortened.
func (c *Component) trimReply(raw []byte, docContext bool) ([]byte, fullIDs) {
	var reply map[string]json.RawMessage
	if json.Unmarshal(raw, &reply) != nil || len(reply["nodes"]) == 0 {
		return raw, fullIDs{}
	}
	var nodes []map[string]json.RawMessage
	var blocks map[string]map[string]json.RawMessage
	if json.Unmarshal(reply["nodes"], &nodes) != nil ||
		len(reply["dependents"]) > 0 && json.Unmarshal(reply["dependents"], &blocks) != nil {
		return raw, fullIDs{}
	}

	// The dependents block is keyed by its node's handle, so two nodes with one
	// short form keep their full IDs there.
	short := make(map[string]string, len(nodes))
	named := make(map[string]int, len(nodes))
	for _, n := range nodes {
		delete(n, "class")
		if docContext {
			delete(n, "fragment")
		}
		if id := stringField(n, "handle"); id != "" && short[id] == "" {
			short[id] = c.shortID(id, stringField(n, "path"))
			named[short[id]]++
		}
	}
	nameOf := func(id string) string {
		if s := short[id]; s != "" && (blocks == nil || named[s] == 1) {
			return s
		}
		return id
	}
	full := fullIDs{}
	for _, n := range nodes {
		if id := stringField(n, "handle"); id != "" {
			n["handle"] = jsonString(nameOf(id))
			full.add(nameOf(id), id)
		}
	}
	var err error
	if reply["nodes"], err = json.Marshal(nodes); err != nil {
		return raw, fullIDs{}
	}
	if blocks != nil {
		trimmed, err := c.trimDependents(blocks, nameOf, full)
		if err != nil {
			return raw, fullIDs{}
		}
		reply["dependents"] = trimmed
	}
	out, err := json.Marshal(reply)
	if err != nil {
		return raw, fullIDs{}
	}
	return out, full
}

// trimDependents renames the blocks' keys by nameOf, shortens each entry's
// handle, and replaces a note that an earlier block carries by a pointer to it.
// Blocks are written in key order, so "earlier" is what the agent reads first.
// It adds the full IDs of the entries it shortened to full.
func (c *Component) trimDependents(blocks map[string]map[string]json.RawMessage, nameOf func(string) string, full fullIDs) (json.RawMessage, error) {
	named := make(map[string]map[string]json.RawMessage, len(blocks))
	keys := make([]string, 0, len(blocks))
	for id, block := range blocks {
		key := nameOf(id)
		named[key] = block
		keys = append(keys, key)
	}
	slices.Sort(keys)
	noted := make(map[string]string)
	for _, key := range keys {
		block := named[key]
		if note := stringField(block, "note"); note != "" {
			if first, repeated := noted[note]; repeated {
				block["note"] = jsonString("Same as " + first + ".")
			} else {
				noted[note] = key
			}
		}
		if len(block["entries"]) == 0 {
			continue
		}
		var entries []map[string]json.RawMessage
		if err := json.Unmarshal(block["entries"], &entries); err != nil {
			return nil, err
		}
		for _, e := range entries {
			if id := stringField(e, "handle"); id != "" {
				shown := c.shortID(id, stringField(e, "path"))
				e["handle"] = jsonString(shown)
				full.add(shown, id)
			}
		}
		var err error
		if block["entries"], err = json.Marshal(entries); err != nil {
			return nil, err
		}
	}
	return json.Marshal(named)
}

// stringField is a raw object's string field, or "" when it is absent or not a
// string.
func stringField(object map[string]json.RawMessage, name string) string {
	var s string
	if json.Unmarshal(object[name], &s) != nil {
		return ""
	}
	return s
}

// jsonString encodes s; a string always encodes.
func jsonString(s string) json.RawMessage {
	raw, _ := json.Marshal(s)
	return raw
}
