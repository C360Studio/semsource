package graph

import (
	"encoding/json"
	"slices"

	"github.com/c360studio/semengine/message"

	sourcevocab "github.com/c360studio/semsource/source/vocabulary"
)

// KeyframeListing reads the keyframes a video's latest extraction yielded
// from the video's triples, as stored or as published: the referenced
// keyframe IDs, sorted, and ok when the extraction succeeded and the stored
// references are its listing. video-source and the staleness pass both read a
// listing through it, so they agree on what a video lists (entity-staleness,
// D5).
//
// A stream write replaces the stored set of each predicate it carries, so a
// successful extraction that yields no keyframe carries no reference and
// replaces none: the references an earlier write left stay stored. The
// keyframe count, carried by every write, is the authority: a count of zero
// is an empty listing whatever references remain, and a count that differs
// from a non-empty reference set is no listing at all.
func KeyframeListing(triples []message.Triple) (refs []string, ok bool) {
	status, count := "", -1
	refs = []string{}
	for _, tr := range triples {
		switch tr.Predicate {
		case sourcevocab.MediaKeyframeExtraction:
			status, _ = tr.Object.(string)
		case sourcevocab.MediaKeyframeCount:
			count = tripleCount(tr.Object)
		case sourcevocab.MediaKeyframe:
			if id, isString := tr.Object.(string); isString && id != "" {
				refs = append(refs, id)
			}
		}
	}
	switch {
	case status != sourcevocab.KeyframeExtractionOK:
		return nil, false
	case count == 0:
		return []string{}, true
	case count != len(refs):
		return nil, false
	}
	slices.Sort(refs)
	return refs, true
}

// tripleCount reads a count object: an int as published, a float64 or a
// json.Number once it has crossed JSON. Anything else is -1.
func tripleCount(object any) int {
	switch v := object.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n)
		}
	}
	return -1
}
