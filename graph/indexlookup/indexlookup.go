// Package indexlookup asks graph-index for complete, ready answers: a name
// lookup or a predicate's holders that reflect at least a given ENTITY_STATES
// revision, refused rather than shortened when the index is behind, left rows
// out, or replied without its result array. The lifecycle pass's doc linker
// and doc_context's unlinked-mentions check both read through it
// (doc-code-links D3, D4).
package indexlookup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

const (
	byNameSubject    = "graph.query.byName"
	predicateSubject = "graph.query.predicate"
	lookupTimeout    = 30 * time.Second
)

// Requester sends one classified request; *natsclient.Client is one.
type Requester interface {
	RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error)
}

// ByName asks the graph index, with byName and no result limit, for every
// entity titled name, exactly as cased: a symbol by its identifier, a file or
// folder by its basename (D3 as amended on PR #631). It returns the IDs and the
// revision the reply reflects. The reply must be ready at minRevision and
// complete: a refusal, a malformed reply, an unreadable index row or a damaged
// entity left out is an error, never a shorter list.
func ByName(ctx context.Context, r Requester, name string, minRevision uint64) (ids []string, indexed uint64, err error) {
	req := struct {
		Name string `json:"name"`
		gtypes.MinRevisionField
	}{Name: name, MinRevisionField: gtypes.MinRevisionField{MinRevision: minRevision}}
	var resp gtypes.QueryResponse[gtypes.NameData]
	if err := request(ctx, r, byNameSubject, req, &resp, "matches"); err != nil {
		return nil, 0, err
	}
	if err := completeReply(resp.IndexedRevision, minRevision, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
		return nil, 0, err
	}
	for _, m := range resp.Data.Matches {
		if m.EntityID == "" || m.MatchedName == "" {
			return nil, 0, fmt.Errorf("byName reply for %q holds a row naming no entity", name)
		}
		if m.ExactCase {
			ids = append(ids, m.EntityID)
		}
	}
	return ids, resp.IndexedRevision, nil
}

// Holders lists, complete and ready at minRevision, every entity holding
// predicate. The index lists a predicate's holders from its keys, without
// reading entities.
func Holders(ctx context.Context, r Requester, predicate string, minRevision uint64) ([]string, error) {
	req := gtypes.PredicateRequest{Predicate: predicate}
	req.MinRevision = minRevision
	var resp gtypes.QueryResponse[gtypes.PredicateData]
	if err := request(ctx, r, predicateSubject, req, &resp, "entities"); err != nil {
		return nil, err
	}
	if err := completeReply(resp.IndexedRevision, minRevision, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
		return nil, err
	}
	if slices.Contains(resp.Data.Entities, "") {
		return nil, errors.New("predicate reply holds an empty entity ID")
	}
	return resp.Data.Entities, nil
}

// Holding lists every entity whose current state holds predicate with exactly
// value, as graph-index's predicate value filter answers it: it lists the
// predicate's holders from its keys, then reads each one's state to compare.
// A refusal, a malformed reply or a row left out is an error, never a shorter
// list.
func Holding(ctx context.Context, r Requester, predicate, value string) ([]string, error) {
	req := gtypes.PredicateRequest{Predicate: predicate, Value: &value}
	var resp gtypes.QueryResponse[gtypes.PredicateData]
	if err := request(ctx, r, predicateSubject, req, &resp, "entities"); err != nil {
		return nil, err
	}
	if err := completeReply(resp.IndexedRevision, 0, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
		return nil, err
	}
	if slices.Contains(resp.Data.Entities, "") {
		return nil, errors.New("predicate reply holds an empty entity ID")
	}
	return resp.Data.Entities, nil
}

// request sends one enveloped query and decodes its reply, refusing a reply
// that names no producer or whose data lacks the result array the verb always
// sends (a null is no answer).
func request(ctx context.Context, r Requester, subject string, req, resp any, field string) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	raw, err := r.RequestClassified(ctx, subject, data, lookupTimeout)
	if err != nil {
		return fmt.Errorf("%s: %w", subject, err)
	}
	var envelope struct {
		Data     map[string]json.RawMessage `json:"data"`
		Producer string                     `json:"producer"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("decode %s reply: %w", subject, err)
	}
	if v := bytes.TrimSpace(envelope.Data[field]); !bytes.HasPrefix(v, []byte("[")) || envelope.Producer == "" {
		return fmt.Errorf("%s reply is not a complete answer: %s", subject, truncate(raw, 200))
	}
	if err := json.Unmarshal(raw, resp); err != nil {
		return fmt.Errorf("decode %s reply: %w", subject, err)
	}
	return nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}

// IsIndexBehind reports graph-index's refusal of a lookup whose min_revision
// it has not indexed yet, or before its initial build completes
// (index_not_ready), or a candidate newer than a reply. The index never
// waits, so a re-run asks again.
func IsIndexBehind(err error) bool {
	var ce *errs.ClassifiedError
	return errors.As(err, &ce) && (ce.Code == gtypes.ErrorCodeRevisionNotReached || ce.Code == gtypes.ErrorCodeIndexNotReady)
}

func completeReply(indexed, minRevision uint64, unreadable, damaged int) error {
	switch {
	case indexed < minRevision:
		return fmt.Errorf("index lookup at revision %d is behind %d", indexed, minRevision)
	case unreadable > 0:
		return fmt.Errorf("index lookup left out %d unreadable records", unreadable)
	case damaged > 0:
		return fmt.Errorf("index lookup left out %d damaged entities", damaged)
	}
	return nil
}

// EntityStatesHead returns the latest revision committed to ENTITY_STATES, so
// an index lookup can be asked to reflect everything that existed when it
// was read. graph.query.prefix reports no revision of its own.
func EntityStatesHead(ctx context.Context, client *natsclient.Client) (uint64, error) {
	js, err := client.JetStream()
	if err != nil {
		return 0, err
	}
	stream, err := js.Stream(ctx, "KV_"+gtypes.BucketEntityStates)
	if err != nil {
		return 0, err
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return 0, err
	}
	return info.State.LastSeq, nil
}
