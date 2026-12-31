package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// spec: entity-identity-safety / Sources that would share an entity-ID system are refused
func TestURLSourcesOfOneNameAreRefused(t *testing.T) {
	const first, second = "https://example.com/page?id=1", "https://example.com/page?id=2"
	namesBoth := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("a second page under the first page's component name was admitted")
		}
		for _, want := range []string{first, second} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not name %q", err, want)
			}
		}
	}
	term, _ := newTestTerm("")
	cfgPath := filepath.Join(t.TempDir(), "semsource.json")

	writeSourcesConfig(t, cfgPath, []config.SourceEntry{{Type: "url", URLs: []string{first}}, {Type: "url", URLs: []string{second}}})
	namesBoth(t, Validate(context.Background(), term, cfgPath))

	// A clash of another kind already in the file does not block a url add.
	writeSourcesConfig(t, cfgPath, []config.SourceEntry{
		{Type: "url", URLs: []string{first}},
		{Type: "docs", Paths: []string{"/r/a"}, Project: "h"},
		{Type: "docs", Paths: []string{"/r/b"}, Project: "h"},
	})
	before := readFile(t, cfgPath)
	namesBoth(t, Add(term, cfgPath, []string{"url", "--urls", second}))
	if after := readFile(t, cfgPath); after != before {
		t.Errorf("the config file changed despite the refusal:\n%s", after)
	}
	if err := Add(term, cfgPath, []string{"url", "--urls", "https://example.com/other"}); err != nil {
		t.Fatalf("unrelated add refused: %v", err)
	}

	// The way through the refusal names: both pages in one source.
	writeSourcesConfig(t, cfgPath, []config.SourceEntry{{Type: "url", URLs: []string{first, second}}})
	if err := Validate(context.Background(), term, cfgPath); err != nil {
		t.Fatalf("one source listing both pages refused: %v", err)
	}
}
