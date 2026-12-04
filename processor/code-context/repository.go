package codecontext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/fusion/lens/code"
	"github.com/c360studio/semsource/source/fusion/lens/docs"
)

// gatewayRequest is the fusion request this gateway decodes: the SemEngine
// fusion.Request plus the SemSource repository scope (#529, D2). Repository
// names one configured boot source system; every seed then belongs to it.
type gatewayRequest struct {
	fusion.Request
	Repository repositoryField `json:"repository"`
}

// repositoryField records whether the repository key was sent at all, so an
// omitted key (today's unscoped behaviour) stays distinct from an explicit ""
// or null, both of which are refused as an unknown repository.
type repositoryField struct {
	sent  bool
	value *string // nil when sent as null
}

// UnmarshalJSON runs only when the key is present, null included.
func (f *repositoryField) UnmarshalJSON(data []byte) error {
	f.sent = true
	if string(bytes.TrimSpace(data)) == "null" {
		f.value = nil
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	f.value = &value
	return nil
}

// repository is the request's repository once checkRepository has passed it:
// a configured system, or "" when none was sent.
func (r gatewayRequest) repository() string {
	if r.Repository.value == nil {
		return ""
	}
	return *r.Repository.value
}

// codeInvalidRequest is the public code of a request this gateway refuses as
// malformed; over NATS it rides the classified error, over HTTP the envelope.
const codeInvalidRequest = "invalid_request"

// repositoryError is a request whose repository cannot be honoured. It is
// refused before any graph read and is never retryable.
type repositoryError struct{ message string }

func (e *repositoryError) Error() string { return e.message }

// checkRepository refuses a sent repository that names no configured source
// system, listing the configured ones (an explicit "" or null included), or a
// known one sent beside an explicit scope. An omitted repository passes.
func (c *Component) checkRepository(req gatewayRequest) error {
	if !req.Repository.sent {
		return nil
	}
	configured := strings.Join(c.sourceSystems, ", ")
	var refusal *repositoryError
	switch {
	case req.Repository.value == nil:
		refusal = &repositoryError{message: "unknown repository null: configured source systems are " + configured}
	case !slices.Contains(c.sourceSystems, *req.Repository.value):
		refusal = &repositoryError{message: fmt.Sprintf("unknown repository %q: configured source systems are %s",
			*req.Repository.value, configured)}
	case len(req.Scope) > 0:
		refusal = &repositoryError{message: "repository and scope cannot be combined: send one"}
	default:
		return nil
	}
	return errs.ClassifiedCode(errs.ErrorInvalid, codeInvalidRequest, refusal)
}

// asRepositoryError reports whether err is a repository refusal.
func asRepositoryError(err error) (*repositoryError, bool) {
	var refusal *repositoryError
	return refusal, errors.As(err, &refusal)
}

// repositoryKey carries a request's repository from fuse to the resolve
// decorators, which the engine calls with the request's context.
type repositoryKey struct{}

func withRepository(ctx context.Context, system string) context.Context {
	if system == "" {
		return ctx
	}
	return context.WithValue(ctx, repositoryKey{}, system)
}

func repositoryFrom(ctx context.Context) string {
	system, _ := ctx.Value(repositoryKey{}).(string)
	return system
}

// systemOf is an entity ID's source system, the value a repository names, or
// "" when id is not a full entity ID.
func systemOf(id string) string {
	eid, err := message.ParseEntityID(id)
	if err != nil {
		return ""
	}
	return eid.System
}

// repositoryClient keeps every seed of a repository-scoped request inside that
// system, and filters before the engine's candidate limit (D2): a symbol or path
// resolve is read without the limit, filtered by system, then limited, so the
// first in-repository match ranked past the limit overall is still a seed. NL
// resolves arrive already narrowed by the request's scope; an ID prefix whose
// system segment names another system resolves to nothing without a prefix
// read (the engine's miss path still asks for name suggestions). A code path's
// basename candidates are filtered by system inside pathSeedClient, before they
// are hydrated, so an unreadable file in another system cannot fail it. A
// request without a repository passes through untouched.
type repositoryClient struct {
	fusion.RetrievalClient
	lens string
}

// Resolve applies the request's repository to one resolve.
func (c repositoryClient) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	system := repositoryFrom(ctx)
	if system == "" {
		return c.RetrievalClient.Resolve(ctx, q)
	}
	limit := q.Limit
	switch q.Mode {
	case fusion.ResolveModeSymbol:
		q.Limit = 0
	case fusion.ResolveModePrefix:
		if c.isPath(q.Query) {
			q.Limit = 0
			break
		}
		// shortcut: a dotted prefix too short to name a whole system segment is
		// filtered after the limit; no lens routes one to prefix mode today (the
		// docs lens needs four segments, the code lens sends none); upgrade if one does.
		if parts := strings.Split(strings.TrimSpace(q.Query), "."); len(parts) >= 4 && parts[2] != system {
			return fusion.Resolution{}, nil
		}
	}
	res, err := c.RetrievalClient.Resolve(ctx, q)
	if err != nil {
		return res, err
	}
	kept := make([]fusion.Seed, 0, len(res.Seeds))
	for _, s := range res.Seeds {
		if systemOf(s.ID) == system {
			kept = append(kept, s)
		}
	}
	if limit > 0 && len(kept) > limit {
		kept = kept[:limit]
	}
	res.Seeds = kept
	return res, nil
}

func (c repositoryClient) isPath(query string) bool {
	if c.lens == "docs" {
		return docs.IsPath(query)
	}
	return code.IsPath(query)
}
