package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// menuNumber returns the 1-based menu position of the wizard for typeKey.
func menuNumber(t *testing.T, typeKey string) int {
	t.Helper()
	for i, w := range Wizards() {
		if w.TypeKey() == typeKey {
			return i + 1
		}
	}
	t.Fatalf("%s wizard is not registered", typeKey)
	return 0
}

// TestWizards_AskAgainForARepositoryLocation: through init and through add,
// the git and repo wizards refuse a remote typed without its scheme, or in a
// refused scheme, or a path with no directory, name the accepted forms, and
// ask again; an existing directory is written as an absolute path even when
// its name holds @.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestWizards_AskAgainForARepositoryLocation(t *testing.T) {
	const remote = "https://git.example.com/acme/widgets.git"
	const forms = "accepted forms are https://host/path, ssh://[user@]host/path and git@host:path"
	cases := []struct {
		name    string
		typed   []string // answers to the location prompt, the last one accepted
		wantURL string
		wantDir string // directory below base expected as path
	}{
		{name: "schemeless remote, then the full URL", typed: []string{"git.example.com/acme/widgets", remote}, wantURL: remote},
		{name: "plain http, then https", typed: []string{"http://git.example.com/acme/widgets.git", remote}, wantURL: remote},
		{name: "missing directory, then an existing one", typed: []string{"../wdgets", "../widgets"}, wantDir: "widgets"},
		{name: "directory holding @", typed: []string{"../me@work"}, wantDir: "me@work"},
	}
	// Answers after the location: git asks branch and watch, repo asks
	// branch, language and watch.
	rest := map[string]string{"git": "\ny\n", "repo": "\n\ny\n"}
	for _, typeKey := range []string{"git", "repo"} {
		for _, entry := range []string{"init", "add"} {
			for _, tc := range cases {
				t.Run(typeKey+"/"+entry+"/"+tc.name, func(t *testing.T) {
					base, _ := isolatedRepo(t, "")
					if err := os.Mkdir(filepath.Join(base, "me@work"), 0o755); err != nil {
						t.Fatal(err)
					}
					cfgPath := filepath.Join(base, "semsource.json")
					answers := strings.Join(tc.typed, "\n") + "\n" + rest[typeKey]
					n := menuNumber(t, typeKey)

					var err error
					var out fmt.Stringer
					if entry == "init" {
						term, buf := newTestTerm(fmt.Sprintf("testorg\n%d\ndone\n%s", n, answers))
						out, err = buf, Init(term, cfgPath, &ProjectInfo{})
					} else {
						prior := `{"namespace": "testorg", "sources": [{"type": "docs", "paths": ["docs/"]}]}`
						if werr := os.WriteFile(cfgPath, []byte(prior), 0o644); werr != nil {
							t.Fatal(werr)
						}
						term, buf := newTestTerm(fmt.Sprintf("%d\n%s", n, answers))
						out, err = buf, Add(term, cfgPath, nil)
					}
					if err != nil {
						t.Fatalf("%s: %v", entry, err)
					}

					src := requireSource(t, loadConfig(t, cfgPath), typeKey)
					wantPath := ""
					if tc.wantDir != "" {
						wantPath = filepath.Join(base, tc.wantDir)
					}
					if src.URL != tc.wantURL || src.Path != wantPath {
						t.Errorf("source url=%q path=%q, want url=%q path=%q", src.URL, src.Path, tc.wantURL, wantPath)
					}
					if got, want := strings.Count(out.String(), forms), len(tc.typed)-1; got != want {
						t.Errorf("accepted forms named %d times, want %d\n%s", got, want, out)
					}
				})
			}
		}
	}
}

// TestWizards_EndOfInputAtTheRepositoryPromptWritesNothing: when input ends at
// the first repository prompt, init and add fail naming the accepted forms and
// leave the configuration file absent or as it was, whether or not the prompt
// offers a valid default. Enter at the same prompt accepts that default.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestWizards_EndOfInputAtTheRepositoryPromptWritesNothing(t *testing.T) {
	const refusal = "git url is empty; accepted forms are https://host/path, ssh://[user@]host/path and git@host:path"
	cases := []struct {
		name, typeKey, typed string
		accepted             bool
	}{
		{name: "git, end of input", typeKey: "git", typed: ""},
		{name: "repo, end of input", typeKey: "repo", typed: ""},
		{name: "git, Enter", typeKey: "git", typed: "\n\ny\n", accepted: true},
	}
	for _, tc := range cases {
		for _, command := range []string{"init", "init over a file", "add"} {
			t.Run(tc.name+"/"+command, func(t *testing.T) {
				base, repo := isolatedRepo(t, "")
				cfgPath := filepath.Join(base, "semsource.json")
				hadFile := command != "init"
				if hadFile {
					if err := os.WriteFile(cfgPath, []byte(priorConfig), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				n := menuNumber(t, tc.typeKey)

				var err error
				switch command {
				case "init":
					term, _ := newTestTerm(fmt.Sprintf("testorg\n%d\ndone\n%s", n, tc.typed))
					err = Init(term, cfgPath, &ProjectInfo{})
				case "init over a file":
					term, _ := newTestTerm(fmt.Sprintf("y\ntestorg\n%d\ndone\n%s", n, tc.typed))
					err = Init(term, cfgPath, &ProjectInfo{})
				case "add":
					term, _ := newTestTerm(fmt.Sprintf("%d\n%s", n, tc.typed))
					err = Add(term, cfgPath, nil)
				}

				if tc.accepted {
					if err != nil {
						t.Fatalf("%s: %v", command, err)
					}
					sources := loadConfig(t, cfgPath).Sources
					if got := sources[len(sources)-1]; got.Type != "git" || got.Path != repo || got.URL != "" {
						t.Errorf("written source = %+v, want git at %s", got, repo)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), refusal) {
					t.Fatalf("%s error = %v, want it to hold %q", command, err, refusal)
				}
				if hadFile {
					assertPriorConfigKept(t, cfgPath)
				} else if _, statErr := os.Stat(cfgPath); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("config file stat = %v, want it not to exist", statErr)
				}
			})
		}
	}
}
