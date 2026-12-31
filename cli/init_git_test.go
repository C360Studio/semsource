package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	gitsource "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/internal/testutil"
)

// gitLocation is the part of a written git source that says where the
// repository is.
type gitLocation struct {
	URL, Path, Branch string
	Watch             bool
}

// isolatedRepo creates <base>/widgets as a git repository with one commit,
// with origin set to remote when it is not empty, and makes it the working
// directory. Git reads no user or system configuration for the rest of the
// test, so no URL rewrite changes what detection reports. The test must not
// be parallel.
func isolatedRepo(t *testing.T, remote string) (base, repo string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	base = t.TempDir()
	repo = filepath.Join(base, "widgets")
	testutil.InitGitRepo(t, repo, "main")
	if remote != "" {
		if out, err := exec.Command("git", "-C", repo, "remote", "add", "origin", remote).CombinedOutput(); err != nil {
			t.Fatalf("git remote add: %v\n%s", err, out)
		}
	}
	t.Chdir(repo)
	return base, repo
}

// TestInitQuick_RecordsTheGitSourceByRemoteOrByPath: init records the
// repository it runs in by its origin remote when it has one, and by its
// absolute path when it has none, so the configuration loads and the git
// system slug is the remote's slug or the directory name — never the slug
// of a whole filesystem path, and never one derived from ".".
//
// spec: cli-onboarding / Default init produces sources that actually ingest
func TestInitQuick_RecordsTheGitSourceByRemoteOrByPath(t *testing.T) {
	cases := []struct {
		name     string
		remote   string
		want     func(repo string) gitLocation
		wantSlug string
	}{
		{
			name:     "no remote",
			want:     func(repo string) gitLocation { return gitLocation{Path: repo, Branch: "main", Watch: true} },
			wantSlug: "widgets",
		},
		{
			name:   "https remote",
			remote: "https://git.example.com/acme/widgets.git",
			want: func(string) gitLocation {
				return gitLocation{URL: "https://git.example.com/acme/widgets.git", Branch: "main", Watch: true}
			},
			wantSlug: "git-example-com-acme-widgets",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, repo := isolatedRepo(t, tc.remote)
			cfgPath := filepath.Join(base, "semsource.json")

			term, _ := newTestTerm("")
			if err := InitQuick(term, cfgPath); err != nil {
				t.Fatalf("InitQuick: %v", err)
			}

			src := requireSource(t, loadConfig(t, cfgPath), "git")
			if got, want := (gitLocation{src.URL, src.Path, src.Branch, src.Watch}), tc.want(repo); got != want {
				t.Errorf("git source = %+v, want %+v", got, want)
			}
			if got := gitsource.SystemSlug(src.URL, src.Path, src.BranchSlug); got != tc.wantSlug {
				t.Errorf("git system slug = %q, want %q", got, tc.wantSlug)
			}
		})
	}
}

// TestGitWizard_RecordsALocalRepositoryByPathAndARemoteByURL: a typed local
// path, or the default offered in a repository without a remote, is written
// as an absolute path; a typed remote is written as url only in an accepted
// form, and when input ends after a refused one the wizard returns the refusal
// rather than the default it offered.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestGitWizard_RecordsALocalRepositoryByPathAndARemoteByURL(t *testing.T) {
	const forms = "accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; " +
		"a local repository is registered with path; the answer is not an existing directory either"
	cases := []struct {
		name    string
		typed   string
		want    func(base, repo string) gitLocation
		wantErr string
	}{
		{
			name: "default in a repository without a remote",
			want: func(_, repo string) gitLocation { return gitLocation{Path: repo, Branch: "main", Watch: true} },
		},
		{
			name:  "relative path",
			typed: "../gadgets",
			want: func(base, _ string) gitLocation {
				return gitLocation{Path: filepath.Join(base, "gadgets"), Branch: "main", Watch: true}
			},
		},
		{
			name:  "https remote",
			typed: "https://git.example.com/acme/widgets.git",
			want: func(string, string) gitLocation {
				return gitLocation{URL: "https://git.example.com/acme/widgets.git", Branch: "main", Watch: true}
			},
		},
		{
			name:  "ssh remote",
			typed: "ssh://git@git.example.com/acme/widgets.git",
			want: func(string, string) gitLocation {
				return gitLocation{URL: "ssh://git@git.example.com/acme/widgets.git", Branch: "main", Watch: true}
			},
		},
		{
			name:  "scp-style remote",
			typed: "git@git.example.com:acme/widgets.git",
			want: func(string, string) gitLocation {
				return gitLocation{URL: "git@git.example.com:acme/widgets.git", Branch: "main", Watch: true}
			},
		},
		{
			name:    "plain http remote",
			typed:   "http://git.example.com/acme/widgets.git",
			wantErr: `git url uses the "http" scheme; ` + forms,
		},
		{
			name:    "file url",
			typed:   "file:///srv/widgets.git",
			wantErr: `git url uses the "file" scheme; ` + forms,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, repo := isolatedRepo(t, "")
			if err := os.Mkdir(filepath.Join(base, "gadgets"), 0o755); err != nil {
				t.Fatal(err)
			}
			input := tc.typed + "\n"
			if tc.wantErr == "" {
				input += "\ny\n" // branch, watch
			}
			term, _ := newTestTerm(input)

			entry, err := (&gitWizard{}).Prompts(term)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("Prompts error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Prompts: %v", err)
			}
			if err := entry.Validate(); err != nil {
				t.Fatalf("written entry does not validate: %v", err)
			}
			if got, want := (gitLocation{entry.URL, entry.Path, entry.Branch, entry.Watch}), tc.want(base, repo); got != want {
				t.Errorf("git source = %+v, want %+v", got, want)
			}
		})
	}
}

// TestInit_WritesNothingWhenTheGitWizardRefusesAURL: when input ends after a
// remote typed in a refused form, the interactive init fails with the
// validator's message, and no configuration file is written.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestInit_WritesNothingWhenTheGitWizardRefusesAURL(t *testing.T) {
	base, _ := isolatedRepo(t, "")
	cfgPath := filepath.Join(base, "semsource.json")

	gitIndex := 0
	for i, w := range Wizards() {
		if w.TypeKey() == "git" {
			gitIndex = i + 1
		}
	}
	if gitIndex == 0 {
		t.Fatal("git wizard is not registered")
	}
	input := fmt.Sprintf("testorg\n%d\ndone\nhttp://git.example.com/acme/widgets.git\n", gitIndex)
	term, _ := newTestTerm(input)

	err := Init(term, cfgPath, &ProjectInfo{})
	want := `wizard Git history: git url uses the "http" scheme; accepted forms are https://host/path, ` +
		`ssh://[user@]host/path and git@host:path; a local repository is registered with path; ` +
		`the answer is not an existing directory either`
	if err == nil || err.Error() != want {
		t.Fatalf("Init error = %v, want %q", err, want)
	}
	if _, statErr := os.Stat(cfgPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("config file stat = %v, want it not to exist", statErr)
	}
}

// priorConfig is a configuration file already in place when init runs.
const priorConfig = `{
  "namespace": "prior",
  "sources": [
    {"type": "git", "url": "https://git.example.com/prior/app.git"}
  ]
}
`

// assertPriorConfigKept fails unless the file at path still holds priorConfig
// byte for byte.
func assertPriorConfigKept(t *testing.T, path string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(got) != priorConfig {
		t.Errorf("config file was replaced:\n%s\nwant it unchanged:\n%s", got, priorConfig)
	}
}

// TestInitQuick_WritesNothingForARefusedOrigin: when the repository's origin
// remote is in a form a git source refuses, init --quick fails with the
// validator's message, and a configuration file already in place is left
// byte for byte, even after the operator agreed to overwrite it. The
// password case uses an obviously fake credential, and the message does not
// repeat the URL.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestInitQuick_WritesNothingForARefusedOrigin(t *testing.T) {
	const forms = "accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; " +
		"a local repository is registered with path"
	cases := []struct {
		name, origin, wantErr string
	}{
		{
			name:    "plain http origin",
			origin:  "http://git.example.com/acme/widgets.git",
			wantErr: `config: sources[0]: source type "git": git url uses the "http" scheme; ` + forms,
		},
		{
			name:    "origin with an embedded password",
			origin:  "https://user:fake-password@git.example.com/acme/widgets.git",
			wantErr: `config: sources[0]: source type "git": git url embeds a password; ` + forms,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, _ := isolatedRepo(t, tc.origin)
			cfgPath := filepath.Join(base, "semsource.json")
			if err := os.WriteFile(cfgPath, []byte(priorConfig), 0o644); err != nil {
				t.Fatal(err)
			}

			term, _ := newTestTerm("y\n") // overwrite the existing file
			err := InitQuick(term, cfgPath)
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("InitQuick error = %v, want %q", err, tc.wantErr)
			}
			assertPriorConfigKept(t, cfgPath)
		})
	}
}

// TestInit_WritesNothingWhenTheRepoWizardGivesARefusedURL: when input ends
// after a URL the repo wizard refuses, init fails with the validator's message,
// and the file already in place is left byte for byte.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestInit_WritesNothingWhenTheRepoWizardGivesARefusedURL(t *testing.T) {
	base := t.TempDir()
	cfgPath := filepath.Join(base, "semsource.json")
	if err := os.WriteFile(cfgPath, []byte(priorConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	repoIndex := 0
	for i, w := range Wizards() {
		if w.TypeKey() == "repo" {
			repoIndex = i + 1
		}
	}
	if repoIndex == 0 {
		t.Fatal("repo wizard is not registered")
	}
	// overwrite, namespace, select repo, done, url
	input := fmt.Sprintf("y\ntestorg\n%d\ndone\nhttp://git.example.com/acme/widgets.git\n", repoIndex)
	term, _ := newTestTerm(input)

	err := Init(term, cfgPath, &ProjectInfo{})
	want := `wizard Repository (all-in-one): git url uses the "http" scheme; accepted forms are ` +
		`https://host/path, ssh://[user@]host/path and git@host:path; a local repository is registered with path; ` +
		`the answer is not an existing directory either`
	if err == nil || err.Error() != want {
		t.Fatalf("Init error = %v, want %q", err, want)
	}
	assertPriorConfigKept(t, cfgPath)
}
