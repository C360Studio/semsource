//go:build qualification

// Command storecheck reads a running deployment's stored graph for the beta.2
// qualification (#938). It is run by hand against a disposable stack:
//
//	storecheck count OUT.json            entity and embedding keys, by status
//	storecheck walk PAUSE LIMIT DELETE   our prefix walk (graph/prefixlist) over
//	                                     every entity, sleeping PAUSE between
//	                                     pages of LIMIT; with DELETE=true it
//	                                     deletes all entities of the third page
//	                                     after the second, so a page comes back
//	                                     empty with a cursor
//
// NATS_URL names the broker, PREFIX the org.platform to walk.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semsource/graph/prefixlist"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "storecheck:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: count OUT | walk PAUSE LIMIT DELETE")
	}
	nc, err := nats.Connect(os.Getenv("NATS_URL"))
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	switch args[0] {
	case "count":
		return count(ctx, js, args[1])
	case "walk":
		pause, err := time.ParseDuration(args[1])
		if err != nil {
			return err
		}
		limit, err := strconv.Atoi(args[2])
		if err != nil {
			return err
		}
		return walk(ctx, js, pause, limit, args[3] == "true")
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// values reads the current value of every key straight from the bucket's
// stream, not through a SemEngine listing, so it is independent of #821.
func values(ctx context.Context, js jetstream.JetStream, bucket string) (map[string][]byte, error) {
	kv, err := js.KeyValue(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("bucket %s: %w", bucket, err)
	}
	w, err := kv.WatchAll(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = w.Stop() }()
	out := map[string][]byte{}
	for e := range w.Updates() {
		if e == nil {
			return out, nil
		}
		if e.Operation() == jetstream.KeyValuePut {
			out[e.Key()] = e.Value()
		} else {
			delete(out, e.Key())
		}
	}
	return nil, fmt.Errorf("bucket %s: watch closed early", bucket)
}

func keys(m map[string][]byte) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func count(ctx context.Context, js jetstream.JetStream, out string) error {
	entities, err := values(ctx, js, "ENTITY_STATES")
	if err != nil {
		return err
	}
	result := map[string]any{"at": time.Now().UTC(), "entities": len(entities)}
	detail := map[string]any{"entity_ids": keys(entities)}
	embeddings, err := values(ctx, js, "EMBEDDING_INDEX")
	if err != nil && !errors.Is(err, jetstream.ErrBucketNotFound) {
		return err
	}
	byStatus := map[string]int{}
	ids := map[string][]string{}
	orphans, badVectors := 0, 0
	for _, id := range keys(embeddings) {
		var r struct {
			Status string    `json:"status"`
			Vector []float32 `json:"vector"`
		}
		if err := json.Unmarshal(embeddings[id], &r); err != nil {
			return fmt.Errorf("embedding %s: %w", id, err)
		}
		byStatus[r.Status]++
		ids[r.Status] = append(ids[r.Status], id)
		if r.Status == "generated" && len(r.Vector) != 384 {
			badVectors++
		}
		if _, ok := entities[id]; !ok {
			orphans++
		}
	}
	result["embeddings"] = len(embeddings)
	result["embeddings_by_status"] = byStatus
	result["embeddings_without_entity"] = orphans
	result["generated_not_384"] = badVectors
	detail["embedding_ids"] = ids
	detail["summary"] = result
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, raw, 0o600); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

// pagedClient sits under prefixlist.All, the walk supersession uses, and only
// slows it, caps its page size and deletes between pages.
type pagedClient struct {
	*natsclient.Client
	js      jetstream.JetStream
	all     []string
	pause   time.Duration
	limit   int
	remove  bool
	pages   int
	empty   int // empty pages that carried a cursor
	deleted map[string]bool
	slowest time.Duration
}

func (c *pagedClient) RequestClassified(ctx context.Context, subject string, data []byte, timeout time.Duration) ([]byte, error) {
	var req gtypes.PrefixQueryRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	if c.limit > 0 {
		req.Limit = c.limit
	}
	if c.pages > 0 {
		time.Sleep(c.pause)
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	raw, err := c.Client.RequestClassified(ctx, subject, data, timeout)
	if err != nil {
		return nil, fmt.Errorf("page %d: %w", c.pages+1, err)
	}
	c.slowest = max(c.slowest, time.Since(start))
	c.pages++
	var page gtypes.PrefixQueryResponse
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	if len(page.Entities) == 0 && page.NextCursor != "" {
		c.empty++
	}
	if c.remove && c.pages == 2 {
		last := page.Entities[len(page.Entities)-1].ID
		from := sort.SearchStrings(c.all, last) + 1
		for _, id := range c.all[from : from+c.limit] {
			if err := c.deleteEntity(ctx, id); err != nil {
				return nil, err
			}
			c.deleted[id] = true
		}
	}
	return raw, nil
}

func (c *pagedClient) deleteEntity(ctx context.Context, id string) error {
	kv, err := c.js.KeyValue(ctx, "ENTITY_STATES")
	if err != nil {
		return err
	}
	e, err := kv.Get(ctx, id)
	if err != nil {
		return err
	}
	req, err := json.Marshal(gtypes.DeleteEntityRequest{EntityID: id, ExpectedRevision: e.Revision()})
	if err != nil {
		return err
	}
	if _, err := c.Client.RequestClassified(ctx, "graph.mutation.entity.delete", req, 10*time.Second); err != nil {
		return fmt.Errorf("delete %s: %w", id, err)
	}
	return nil
}

func walk(ctx context.Context, js jetstream.JetStream, pause time.Duration, limit int, remove bool) error {
	before, err := values(ctx, js, "ENTITY_STATES")
	if err != nil {
		return err
	}
	nc, err := natsclient.NewClient(os.Getenv("NATS_URL"))
	if err != nil {
		return err
	}
	if err := nc.Connect(ctx); err != nil {
		return err
	}
	defer func() { _ = nc.Close(ctx) }()
	c := &pagedClient{Client: nc, js: js, all: keys(before), pause: pause, limit: limit, remove: remove, deleted: map[string]bool{}}
	prefix := os.Getenv("PREFIX")
	start := time.Now()
	got, truncated, err := prefixlist.All(ctx, c, gtypes.PrefixQueryRequest{Prefix: prefix}, prefix,
		func(string) (bool, error) { return true, nil }, 0)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.ID] = true // All refuses a repeated ID
	}
	missing, unexpected := 0, 0
	for _, id := range c.all {
		if !seen[id] && !c.deleted[id] {
			missing++
		}
	}
	for id := range seen {
		if _, ok := before[id]; !ok || c.deleted[id] {
			unexpected++
		}
	}
	result := map[string]any{
		"stored_before": len(before), "returned": len(got), "deleted_mid_walk": len(c.deleted), "pages": c.pages,
		"empty_pages_with_cursor": c.empty, "missing": missing, "unexpected": unexpected, "truncated": truncated,
		"seconds": time.Since(start).Seconds(), "slowest_page_ms": c.slowest.Milliseconds(),
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return err
	}
	if missing+unexpected > 0 || truncated || (remove && c.empty == 0) {
		return errors.New("the walk did not return exactly the stored entities")
	}
	return nil
}
