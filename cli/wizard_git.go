package cli

import (
	"fmt"
	"os"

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

	url, path, err := promptRepository(term, defaultLocation)
	if err != nil {
		return nil, err
	}

	entry := &config.SourceEntry{Type: "git", URL: url, Path: path}
	entry.Branch = term.Prompt("Branch to track", "main")
	entry.Watch = term.Confirm("Watch for new commits?", true)
	return entry, nil
}

// promptRepository asks for a remote URL or a local directory until the answer
// is one or the other, and returns it as url or as an absolute path. Input
// that ends after a refusal returns that refusal: the default the prompt
// offers is not what the operator typed.
func promptRepository(term *Term, defaultVal string) (url, path string, err error) {
	for {
		answer := term.Prompt("Repository path or URL", defaultVal)
		if err != nil && term.ended {
			return "", "", err
		}
		if err = config.ValidateGitURL(answer); err == nil {
			return answer, "", nil
		}
		if info, statErr := os.Stat(answer); statErr == nil && info.IsDir() {
			return repoLocation("repository", "", answer)
		}
		err = fmt.Errorf("%w; the answer is not an existing directory either", err)
		term.Info("  " + err.Error())
	}
}
