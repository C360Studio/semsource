package config_test

import (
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
