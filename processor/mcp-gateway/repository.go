package mcpgateway

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semengine/message"
)

// repositoryOf is the repository an entity ID names: its source system as
// message.ParseEntityID reads it, the value the read tools' repository argument
// takes (#529, D1). It is "" for a value that is not a full entity ID.
func repositoryOf(id string) string {
	eid, err := message.ParseEntityID(id)
	if err != nil {
		return ""
	}
	return eid.System
}

// fusionRequestBody is the fusion request a query tool sends: the query, and
// the repository whenever the caller sent one, an explicit "" included, which
// code-context refuses as unknown. An omitted repository is left out, so an
// unscoped request stays byte-identical to before.
func fusionRequestBody(query string, repository *string) ([]byte, error) {
	return json.Marshal(struct {
		Query      string  `json:"query"`
		Repository *string `json:"repository,omitempty"`
	}{query, repository})
}

// repositoryArgument is the repository the caller sent, read from the raw tool
// arguments, or nil when none was sent. QueryInput's string field cannot tell
// an omitted repository from an explicit "", and the two must not mean the same.
func repositoryArgument(req *mcp.CallToolRequest) *string {
	if req == nil || req.Params == nil {
		return nil
	}
	var args struct {
		Repository *string `json:"repository"`
	}
	if json.Unmarshal(req.Params.Arguments, &args) != nil {
		return nil
	}
	return args.Repository
}

// withRepositories adds "repository" to every node of a fusion reply that
// carries a handle. Every other field passes through as sent. A reply with no
// such node, or one that is not a fusion reply, is returned byte for byte.
func withRepositories(raw []byte) []byte {
	var reply map[string]json.RawMessage
	if json.Unmarshal(raw, &reply) != nil || len(reply["nodes"]) == 0 {
		return raw
	}
	var nodes []map[string]json.RawMessage
	if json.Unmarshal(reply["nodes"], &nodes) != nil {
		return raw
	}
	named := false
	for _, node := range nodes {
		var handle string
		if json.Unmarshal(node["handle"], &handle) != nil {
			continue
		}
		if repo := repositoryOf(handle); repo != "" {
			node["repository"], _ = json.Marshal(repo)
			named = true
		}
	}
	if !named {
		return raw
	}
	encoded, err := json.Marshal(nodes)
	if err != nil {
		return raw
	}
	reply["nodes"] = encoded
	out, err := json.Marshal(reply)
	if err != nil {
		return raw
	}
	return out
}
