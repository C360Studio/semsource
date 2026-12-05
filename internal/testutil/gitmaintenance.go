package testutil

import (
	"fmt"
	"os"
	"strconv"
)

// DisableGitAutoMaintenance turns off git's automatic maintenance for every
// git process the calling test binary starts afterwards, fixtures and code
// under test alike (#569). Call it from TestMain before any fixture exists.
//
// A fetch otherwise launches `git maintenance run --auto --detach`, which
// takes .git/objects/maintenance.lock before it checks any threshold and
// outlives the fetch, so a test cannot wait for it before t.TempDir removes
// the repository. The setting rides GIT_CONFIG_COUNT (Git 2.31+), appended
// after any entries the environment already carries.
func DisableGitAutoMaintenance() error {
	n := 0
	if s := os.Getenv("GIT_CONFIG_COUNT"); s != "" {
		var err error
		if n, err = strconv.Atoi(s); err != nil || n < 0 {
			return fmt.Errorf("GIT_CONFIG_COUNT=%q is not a count", s)
		}
	}
	for _, kv := range [][2]string{
		{fmt.Sprintf("GIT_CONFIG_KEY_%d", n), "maintenance.auto"},
		{fmt.Sprintf("GIT_CONFIG_VALUE_%d", n), "false"},
		{"GIT_CONFIG_COUNT", strconv.Itoa(n + 1)},
	} {
		if err := os.Setenv(kv[0], kv[1]); err != nil {
			return fmt.Errorf("set %s: %w", kv[0], err)
		}
	}
	return nil
}
