package natstest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const repoRoot = "../.."

func readRepoFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestOneNATSLine holds every place that names a NATS server to the image the
// SemEngine pin tests its own substrate on.
//
// spec: compose-deployment / Shipped images are pinned and identifiable
func TestOneNATSLine(t *testing.T) {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/c360studio/semengine").Output()
	if err != nil {
		t.Fatalf("locate the SemEngine pin: %v", err)
	}
	pin, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "internal/harness/natsfixture/nats-image"))
	if err != nil {
		t.Fatalf("read the NATS image SemEngine tests on (did the pin move the file?): %v", err)
	}
	if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(Image) + `$`).Match(pin) {
		t.Errorf("natstest.Image is %s; the SemEngine pin tests on:\n%s", Image, pin)
	}

	tag, _, _ := strings.Cut(Image, "@")
	reference := regexp.MustCompile(`\bnats:\d{1,2}[.-][\w.-]*(@sha256:[0-9a-f]+)?`)
	for _, path := range []string{
		"docker-compose.yml",
		"deploy/dogfood/compose.yml",
		".github/workflows/ci.yml",
		"cli/wizard.go", // the command SemSource prints; the exact tag is enough to type
		"scripts/setup03a/measure-capacity.py",
		"test/e2e/e2e_test.go",
		"test/setup03a/qualification_test.go",
	} {
		found := reference.FindAllString(readRepoFile(t, path), -1)
		if len(found) == 0 {
			t.Errorf("%s names no NATS image", path)
		}
		for _, got := range found {
			if got != Image && (path != "cli/wizard.go" || got != tag) {
				t.Errorf("%s names %s, want %s", path, got, Image)
			}
		}
	}
}

// TestComposeImagesArePinned covers every profile of every Compose file an
// operator runs. An ${OVERRIDE:-default} is held to its default. A service
// built from the checkout has no image to pin.
//
// spec: compose-deployment / Shipped images are pinned and identifiable
func TestComposeImagesArePinned(t *testing.T) {
	pinned := regexp.MustCompile(`:[\w][\w.-]*@sha256:[0-9a-f]{64}\}?$`)
	for _, path := range []string{
		"docker-compose.yml",
		"docker-compose.ui-dev.yml",
		"deploy/dogfood/compose.yml",
		"deploy/dogfood/semembed.compose.yml",
	} {
		var compose struct {
			Services map[string]struct {
				Image string
				Build any
			}
		}
		if err := yaml.Unmarshal([]byte(readRepoFile(t, path)), &compose); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(compose.Services) == 0 {
			t.Errorf("%s declares no services", path)
		}
		for name, service := range compose.Services {
			if service.Build == nil && !pinned.MatchString(service.Image) {
				t.Errorf("%s: %s runs %q, want a digest pin", path, name, service.Image)
			}
		}
	}
}
