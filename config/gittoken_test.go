package config_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/config"
)

// TestGitTokenHosts: SEMSOURCE_GIT_TOKEN_HOSTS is a comma-separated host list,
// compared case-insensitively; unset or empty it means github.com, and a value
// that is set replaces that default.
//
// spec: runtime-configuration / The git token is resolved from the environment, never persisted into configuration
func TestGitTokenHosts(t *testing.T) {
	cases := []struct {
		name  string
		value string
		unset bool
		want  []string
	}{
		{name: "unset", unset: true, want: []string{"github.com"}},
		{name: "empty", value: "", want: []string{"github.com"}},
		{name: "only separators", value: " , ,", want: []string{"github.com"}},
		{name: "one host replaces the default", value: "git.example.com", want: []string{"git.example.com"}},
		{name: "list with a port, spaces and case", value: " GHE.example.com:8443 , github.com ,",
			want: []string{"ghe.example.com:8443", "github.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.EnvGitTokenHosts, tc.value)
			if tc.unset {
				if err := os.Unsetenv(config.EnvGitTokenHosts); err != nil {
					t.Fatal(err)
				}
			}
			if got := config.GitTokenHosts(); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("GitTokenHosts() = %q, want %q", got, tc.want)
			}
		})
	}
}
