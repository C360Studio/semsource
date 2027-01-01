//go:build qualification

// passages prints, per source, how many stored passages lie past their
// document's current passage count and how many of those are marked stale.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	source "github.com/c360studio/semsource/source/vocabulary"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	nc, err := nats.Connect(os.Getenv("NATS_URL"))
	must(err)
	defer nc.Close()
	js, err := jetstream.New(nc)
	must(err)
	kv, err := js.KeyValue(ctx, "ENTITY_STATES")
	must(err)
	w, err := kv.WatchAll(ctx, jetstream.IgnoreDeletes())
	must(err)
	type passage struct {
		id, doc string
		index   float64
		stale   bool
	}
	counts := map[string]float64{}
	var passages []passage
	types := map[string]int{}
	total := 0
	for {
		var e jetstream.KeyValueEntry
		open := true
		select {
		case e, open = <-w.Updates():
		case <-ctx.Done():
			must(ctx.Err())
		}
		if !open {
			must(errors.New("the watch closed before every entity was read"))
		}
		if e == nil { // every stored entity has been read
			break
		}
		var s gtypes.EntityState
		must(json.Unmarshal(e.Value(), &s))
		total++
		seg := strings.SplitN(e.Key(), ".", 6)
		types[seg[2]+"/"+seg[3]+"."+seg[4]]++
		var path string
		idx, count, stale := -1.0, -1.0, false
		for _, t := range s.Triples {
			switch t.Predicate {
			case source.DocFilePath:
				path, _ = t.Object.(string)
			case source.DocChunkIndex:
				idx, _ = t.Object.(float64)
			case source.DocChunkCount:
				count, _ = t.Object.(float64)
			case source.EntityLifecycleStale:
				stale = true
			}
		}
		doc := seg[2] + "|" + path
		if count >= 0 {
			counts[doc] = count
		}
		if idx >= 0 {
			passages = append(passages, passage{e.Key(), doc, idx, stale})
		}
	}
	type row struct{ Passages, Past, PastStale, CurrentStale, NoParent int }
	out := map[string]*row{}
	var past []string
	for _, p := range passages {
		sys := strings.SplitN(p.doc, "|", 2)[0]
		r := out[sys]
		if r == nil {
			r = &row{}
			out[sys] = r
		}
		r.Passages++
		n, ok := counts[p.doc]
		switch {
		case !ok:
			r.NoParent++
		case p.index >= n:
			r.Past++
			past = append(past, p.id)
			if p.stale {
				r.PastStale++
			}
		case p.stale:
			r.CurrentStale++
		}
	}
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"entities": total, "docs": out, "types": types, "past_ids": past}))
}
