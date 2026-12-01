package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/config"
)

func init() {
	RegisterSourceWizard(&gitWizard{})
}

type gitWizard struct{}

func (w *gitWizard) Name() string              { return "Git history" }
func (w *gitWizard) TypeKey() string           { return "git" }
func (w *gitWizard) Description() string       { return "commits, authors, branches" }
func (w *gitWizard) Available() (bool, string) { return true, "" }

func (w *gitWizard) Prompts(term *Term) (*config.SourceEntry, error) {
	term.Header("Git history source")

	// Default to a RESOLVABLE identity for the current repo: the origin
	// remote, else the absolute path — never "." (see localRepoPath).
	defaultLocation := ""
	if _, err := os.Stat(".git"); err == nil {
		if defaultLocation = detectGitRemote("."); defaultLocation == "" {
			defaultLocation = localRepoPath()
		}
	}

	var location string
	for location == "" {
		location = term.Prompt("Repository path or URL", defaultLocation)
		if location == "" {
			term.Info("  A repository path or URL is required.")
		}
	}

	entry := &config.SourceEntry{Type: "git"}
	if strings.Contains(location, "://") || strings.Contains(location, "@") {
		// A remote is written only in a form the configuration accepts.
		if err := config.ValidateGitURL(location); err != nil {
			return nil, err
		}
		entry.URL = location
	} else {
		// A local repository is read in place. The path is absolute so the
		// system slug is its directory name whatever the daemon's working
		// directory.
		abs, err := filepath.Abs(location)
		if err != nil {
			return nil, fmt.Errorf("repository path %q: %w", location, err)
		}
		entry.Path = abs
	}
	entry.Branch = term.Prompt("Branch to track", "main")
	entry.Watch = term.Confirm("Watch for new commits?", true)
	return entry, nil
}
