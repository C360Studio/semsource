package doclink

import (
	"slices"
	"testing"
)

// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestParseMention(t *testing.T) {
	tests := []struct {
		in   string
		want Ref
	}{
		{"id//NewController", Ref{Name: "NewController", Quals: []string{}}},
		{"id//Start()", Ref{Name: "Start", Quals: []string{}}},
		{"id//natsclient.Client", Ref{Name: "Client", Quals: []string{"natsclient"}}},
		{"id//a.b.Name", Ref{Name: "Name", Quals: []string{"b", "a"}}},
		{"id//(*T).M", Ref{Name: "M", Quals: []string{"T"}, Recv: true}},
		{"id//(*T).M()", Ref{Name: "M", Quals: []string{"T"}, Recv: true}},
		{"processor/supersession", Ref{Path: "processor/supersession"}},
		{"processor/supersession/", Ref{Path: "processor/supersession"}},
		{"pkg/x.go", Ref{Path: "pkg/x.go"}},
		{"docker-compose.yml", Ref{Path: "docker-compose.yml"}},
		{"id//main.go", Ref{Name: "go", Quals: []string{"main"}}},
		// A bare identifier form predates D2's spelling: its kind is unknown.
		{"main.go", Ref{}},
		{"Start", Ref{}},
		{"a.b.Name", Ref{}},
		{"id//pkg/x.go", Ref{}},
		// A file named with backticks is an explicit path, never a symbol.
		{"`Start", Ref{Path: "`Start"}},
		{"`Start`", Ref{Path: "`Start`"}},
		{"./main.go", Ref{Path: "main.go"}},
		{"./Start", Ref{Path: "Start"}},
		{"./x", Ref{Path: "x"}},
		{"./..", Ref{}},
	}
	for _, tt := range tests {
		got := ParseMention(tt.in)
		if got.Name != tt.want.Name || got.Path != tt.want.Path || got.Recv != tt.want.Recv || !slices.Equal(got.Quals, tt.want.Quals) {
			t.Errorf("ParseMention(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}
