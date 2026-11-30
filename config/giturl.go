package config

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// gitURLForms names the remote forms ValidateGitURL accepts. Every refusal
// repeats it so an operator can correct the entry from the message alone.
const gitURLForms = "accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; " +
	"a local repository is registered with path"

// ValidateGitURL refuses a git remote unless it is https://host/path,
// ssh://[user@]host/path or git@host:path with a host that begins with a
// letter or digit. Everything else is refused before it can reach git: a
// value beginning with a hyphen, which git would parse as an option; a
// schemeless value or a filesystem path, which git reads as a local
// repository and which would so escape source_roots; plain http and git://,
// which carry no transport security; a URL embedding a password, which
// would be replicated into component configuration and logged; and a URL
// holding a control character, whitespace or an invisible formatting
// character (a no-break space, a zero-width space, a bidirectional override),
// which makes two distinct repositories look identical in a configuration, a
// log line and the checkout directory their names fold to; an https path
// writes a space as %20. The error never echoes the URL for the same reason.
func ValidateGitURL(rawURL string) error {
	if reason := gitURLRefusal(rawURL); reason != "" {
		return fmt.Errorf("git url %s; %s", reason, gitURLForms)
	}
	return nil
}

// gitURLRefusal returns why rawURL is refused, or "" when it is accepted.
func gitURLRefusal(rawURL string) string {
	switch {
	case rawURL == "":
		return "is empty"
	case strings.HasPrefix(rawURL, "-"):
		return "begins with a hyphen"
	case strings.ContainsFunc(rawURL, unicode.IsControl):
		return "contains a control character"
	case strings.ContainsFunc(rawURL, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) }):
		return "contains whitespace or an invisible formatting character"
	}
	if rest, ok := strings.CutPrefix(rawURL, "git@"); ok && !strings.Contains(rawURL, "://") {
		// git reads "user@host:path" as ssh only while no slash precedes the
		// colon; with one it is a local path, so the host is a strict name.
		host, path, found := strings.Cut(rest, ":")
		if !found || path == "" || !validGitHost(host) {
			return "is not a valid git@host:path address"
		}
		return ""
	}
	u, err := url.Parse(rawURL)
	switch {
	case err != nil:
		return "cannot be parsed"
	case u.Scheme == "":
		return "has no scheme"
	case u.Scheme != "https" && u.Scheme != "ssh":
		return fmt.Sprintf("uses the %q scheme", u.Scheme)
	case !validGitHost(u.Hostname()):
		return "has no valid host"
	case strings.Trim(u.Path, "/") == "":
		return "has no repository path"
	}
	if _, hasPassword := u.User.Password(); hasPassword {
		return "embeds a password"
	}
	return ""
}

// validGitHost reports whether host is a plain DNS name or IPv4 address:
// letters, digits, dots, hyphens and underscores, beginning with a letter or
// digit so that no transport can read it as an option.
func validGitHost(host string) bool {
	if host == "" || !isASCIIAlnum(rune(host[0])) {
		return false
	}
	return !strings.ContainsFunc(host, func(r rune) bool {
		return !isASCIIAlnum(r) && r != '.' && r != '-' && r != '_'
	})
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
