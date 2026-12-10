package golang

import "testing"

// TestInputRecordCoveredBy: a re-link's inputs are covered only when the seed
// read every one of them with the same value and neither walk saw a value
// change under it. A key the seed never read is unknown equivalence; an input
// the seed read and the re-link did not is no concern.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestInputRecordCoveredBy(t *testing.T) {
	seed := func() *InputRecord {
		r := NewInputRecord()
		r.Add("replace\x00.", "true|example.org/engine")
		r.Add("workspace\x00component", "false")
		return r
	}
	cases := []struct {
		name string
		add  map[string]string
		seed func(*InputRecord)
		want bool
		key  string
	}{
		{name: "same values", add: map[string]string{"replace\x00.": "true|example.org/engine"}, want: true},
		{name: "a value differs", add: map[string]string{"replace\x00.": "true|"}, key: "replace\x00."},
		{name: "a key the seed never read", add: map[string]string{"scan\x00api": "false|a.go:1:2;"}, key: "scan\x00api"},
		{name: "the seed saw a value change", add: map[string]string{"replace\x00.": "true|example.org/engine"},
			seed: func(r *InputRecord) { r.Add("workspace\x00component", "true") }, key: "an input changed during a walk"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := seed()
			if tc.seed != nil {
				tc.seed(s)
			}
			r := NewInputRecord()
			for k, v := range tc.add {
				r.Add(k, v)
			}
			ok, key := r.CoveredBy(s)
			if ok != tc.want || (!ok && key != tc.key) {
				t.Fatalf("CoveredBy = %v, %q; want %v, %q", ok, key, tc.want, tc.key)
			}
		})
	}
	conflicted := NewInputRecord()
	conflicted.Add("root", "true|example.org/app")
	conflicted.Add("root", "true|example.org/renamed")
	if ok, _ := conflicted.CoveredBy(seed()); ok {
		t.Fatal("a re-link that read the root module twice with different values was covered")
	}
	if ok, _ := (*InputRecord)(nil).CoveredBy(seed()); ok {
		t.Fatal("a missing record was covered")
	}
}
