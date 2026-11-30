package config_test

import (
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// TestValidateGitURL: exactly the three remote forms are accepted, and each
// refused class fails with an error that names the accepted forms, so an
// operator can correct the entry from the message alone. The refusal never
// echoes the URL, which may carry a password.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestValidateGitURL(t *testing.T) {
	const forms = "accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; " +
		"a local repository is registered with path"

	accepted := []string{
		"https://github.com/acme/widgets.git",
		"ssh://git@github.com/acme/widgets.git",
		"git@github.com:acme/widgets.git",
	}
	for _, u := range accepted {
		if err := config.ValidateGitURL(u); err != nil {
			t.Errorf("ValidateGitURL(%q) = %v, want nil", u, err)
		}
	}

	refused := []struct {
		name string
		url  string
		want string
	}{
		{"empty", "", "git url is empty; " + forms},
		{"begins with a hyphen", "-acme", "git url begins with a hyphen; " + forms},
		{"no scheme", "github.com/acme/widgets", "git url has no scheme; " + forms},
		{"local path", "/srv/git/widgets.git", "git url has no scheme; " + forms},
		{"file scheme", "file:///srv/git/widgets.git", `git url uses the "file" scheme; ` + forms},
		{"plain http", "http://github.com/acme/widgets.git", `git url uses the "http" scheme; ` + forms},
		{"git protocol", "git://github.com/acme/widgets.git", `git url uses the "git" scheme; ` + forms},
		{"embedded password", "https://alice:secret@github.com/acme/widgets.git", "git url embeds a password; " + forms},
		{"https host begins with a hyphen", "https://-host/acme/widgets.git", "git url has no valid host; " + forms},
		{"ssh host begins with a hyphen", "ssh://-host/acme/widgets.git", "git url has no valid host; " + forms},
		{"https without a repository path", "https://github.com/", "git url has no repository path; " + forms},
		{"unparseable port", "https://github.com:port/acme/widgets.git", "git url cannot be parsed; " + forms},
		{"scp host begins with a hyphen", "git@-host:acme/widgets.git", "git url is not a valid git@host:path address; " + forms},
		{"scp with a slash before the colon", "git@host/acme:widgets.git", "git url is not a valid git@host:path address; " + forms},
		{"scp without a path", "git@github.com:", "git url is not a valid git@host:path address; " + forms},
		{"control character", "git@github.com:acme/widgets.git\n", "git url contains a control character; " + forms},
		{"C1 control character", "https://github.com/acme/widgets\u0085", "git url contains a control character; " + forms},
		{"space in the path", "https://github.com/acme/my widgets.git", "git url contains whitespace or an invisible formatting character; " + forms},
		{"space in an scp path", "git@github.com:acme/my widgets.git", "git url contains whitespace or an invisible formatting character; " + forms},
		{"no-break space", "https://github.com/acme/widgets ", "git url contains whitespace or an invisible formatting character; " + forms},
		{"zero-width space", "https://github.com/acme/wid​gets.git", "git url contains whitespace or an invisible formatting character; " + forms},
		{"bidirectional override", "https://github.com/acme/‮stegdiw.git", "git url contains whitespace or an invisible formatting character; " + forms},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			err := config.ValidateGitURL(tc.url)
			if err == nil {
				t.Fatalf("ValidateGitURL(%q) = nil, want a refusal", tc.url)
			}
			if err.Error() != tc.want {
				t.Fatalf("ValidateGitURL(%q) error\n got: %s\nwant: %s", tc.url, err, tc.want)
			}
		})
	}
}

// TestLoadConfig_RefusesASchemelessGitURL: a semsource.json whose git source
// URL has no scheme, as the README example once showed, no longer loads, and
// the error names the accepted forms.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfig_RefusesASchemelessGitURL(t *testing.T) {
	const input = `{"namespace": "acme", "sources": [{"type": "git", "url": "example.com/acme/widgets"}]}`
	const want = `config: sources[0]: source type "git": git url has no scheme; ` +
		"accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; " +
		"a local repository is registered with path"

	_, err := config.LoadConfigFromReader(strings.NewReader(input))
	if err == nil || err.Error() != want {
		t.Fatalf("LoadConfigFromReader error\n got: %v\nwant: %s", err, want)
	}
}

// TestLoadConfig_AcceptsTheThreeGitURLForms: each accepted remote form loads
// as a git and as a repo source.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestLoadConfig_AcceptsTheThreeGitURLForms(t *testing.T) {
	const input = `{"namespace": "acme", "sources": [
		{"type": "git", "url": "https://github.com/acme/widgets.git"},
		{"type": "git", "url": "ssh://git@github.com/acme/widgets.git"},
		{"type": "repo", "url": "git@github.com:acme/widgets.git"}
	]}`
	if _, err := config.LoadConfigFromReader(strings.NewReader(input)); err != nil {
		t.Fatalf("LoadConfigFromReader: %v", err)
	}
}
