//go:build e2e

package e2e

import (
	"testing"
	"time"
)

// TestPollRuntimeContext_IncompleteReplyIsNotExclusion: the negative scope
// check must not accept a reply that could have left the runtime passage out
// (#285). Each case serves one incomplete reply that carries the baseline
// control and lacks the runtime body, then a complete baseline-only reply; the
// check must ask a second time. The handle case rejects the runtime passage by
// the handle the positive check captured, even with an empty body.
//
// spec: runtime-configuration / Component configuration changes explicitly require restart
func TestPollRuntimeContext_IncompleteReplyIsNotExclusion(t *testing.T) {
	const answer = "Runtime quasar admission known answer"
	const control = `{"handle":"base","body":"` + runtimeContextControl + `"}`
	complete := `{"contract_version":"2","truncated":false,"nodes":[` + control + `]}`
	for name, first := range map[string]string{
		"failed body read": `{"contract_version":"2","nodes":[` + control + `,{"handle":"other","body_reason":"error"}]}`,
		"runtime handle":   `{"contract_version":"2","nodes":[` + control + `,{"handle":"runtime"}]}`,
		"unhydrated seed":  `{"contract_version":"2","nodes":[` + control + `],"unhydrated":[{"handle":"runtime"}]}`,
		"truncated":        `{"contract_version":"2","truncated":true,"nodes":[` + control + `]}`,
		"damaged entity":   `{"contract_version":"2","damaged_entities":1,"nodes":[` + control + `]}`,
		"bodies unindexed": `{"contract_version":"2","bodies_not_indexed":1,"nodes":[` + control + `]}`,
		"deferred":         `{"contract_version":"2","deferred":true,"nodes":[` + control + `]}`,
		"no control":       `{"contract_version":"2","nodes":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			replies := []string{first, complete}
			calls := 0
			request := func() ([]byte, error) {
				r := replies[min(calls, len(replies)-1)]
				calls++
				return []byte(r), nil
			}
			pollRuntimeContext(t, request, answer, false, []string{"runtime"}, 5*time.Second, time.Millisecond)
			if calls != 2 {
				t.Fatalf("negative check returned after %d requests, want 2 (first reply was incomplete)", calls)
			}
		})
	}
}

// TestPollRuntimeContext_PositiveCapturesHandles: the positive check waits for
// a read runtime body with a handle, and returns that handle for the negative
// check to reject.
//
// spec: runtime-configuration / Component configuration changes explicitly require restart
func TestPollRuntimeContext_PositiveCapturesHandles(t *testing.T) {
	const answer = "Runtime quasar admission known answer"
	const control = `{"handle":"base","body":"` + runtimeContextControl + `"}`
	replies := []string{
		`{"contract_version":"2","nodes":[` + control + `,{"body":"` + answer + `"}]}`,
		`{"contract_version":"2","nodes":[` + control + `,{"handle":"runtime","body":"` + answer + `"}]}`,
	}
	calls := 0
	request := func() ([]byte, error) {
		r := replies[min(calls, len(replies)-1)]
		calls++
		return []byte(r), nil
	}
	got := pollRuntimeContext(t, request, answer, true, nil, 5*time.Second, time.Millisecond)
	if calls != 2 || len(got) != 1 || got[0] != "runtime" {
		t.Fatalf("positive check = %v after %d requests, want [runtime] after 2 (first runtime node had no handle)", got, calls)
	}
}
