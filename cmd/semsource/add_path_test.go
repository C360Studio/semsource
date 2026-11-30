package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/config"
)

// TestAddCmd_RegistersALocalRepositoryByPath: `semsource add git` and
// `semsource add repo` take --path for a local repository, as the README
// says. The entry records the directory's absolute path and no url, and the
// configuration still loads. Exactly one of --url and --path is required;
// otherwise the command fails and the file is left as it was.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestAddCmd_RegistersALocalRepositoryByPath(t *testing.T) {
	for _, kind := range []string{"git", "repo"} {
		t.Run(kind, func(t *testing.T) {
			addFixture(t)
			dir, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := addCmd([]string{kind, "--path", "./ws"}); err != nil {
				t.Fatalf("add %s --path ./ws: %v", kind, err)
			}
			cfg, err := config.LoadConfig("semsource.json")
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.Sources[len(cfg.Sources)-1]
			if got.Type != kind || got.Path != filepath.Join(dir, "ws") || got.URL != "" {
				t.Errorf("add %s --path ./ws wrote %+v, want path %q and no url", kind, got, filepath.Join(dir, "ws"))
			}
		})
	}
}

// TestAddCmd_RequiresExactlyOneOfURLAndPath: a git or repo source given both
// --url and --path, or neither, is refused and nothing is written.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestAddCmd_RequiresExactlyOneOfURLAndPath(t *testing.T) {
	for _, kind := range []string{"git", "repo"} {
		for _, args := range [][]string{
			{kind},
			{kind, "--url", "https://git.example.com/acme/widgets.git", "--path", "./ws"},
		} {
			original := addFixture(t)
			err := addCmd(args)
			want := kind + " source requires exactly one of --url and --path"
			if err == nil || err.Error() != want {
				t.Errorf("add %v error = %v, want %q", args, err, want)
			}
			if got, readErr := os.ReadFile("semsource.json"); readErr != nil || string(got) != original {
				t.Errorf("add %v changed the config file to %q (read error %v)", args, got, readErr)
			}
		}
	}
}
