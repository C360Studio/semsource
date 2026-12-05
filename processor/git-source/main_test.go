package gitsource

import (
	"fmt"
	"os"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
)

// TestMain turns off git's automatic maintenance before any fixture exists,
// so no detached `git maintenance` outlives a poll's fetch and writes into a
// workspace t.TempDir is removing (#569).
func TestMain(m *testing.M) {
	if err := testutil.DisableGitAutoMaintenance(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(m.Run())
}
