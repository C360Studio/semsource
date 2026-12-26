package cfgfile_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/handler/cfgfile"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// ParseDockerfile reads FROM as Docker does: continued lines joined, flags
// and stage aliases dropped, image names holding a build argument skipped
// (#890). Expected images are written by hand from Docker's FROM syntax
// (FROM [--platform=<p>] <image> [AS <name>]); every case gave a junk or
// missing image on main.
// spec: config-dependency-extraction / Dockerfile base images are read from each FROM instruction's image reference
func TestParseDockerfile_FromShapes(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          []string
	}{
		{"platform flag",
			"FROM --platform=$BUILDPLATFORM golang:1.23 AS build\nFROM gcr.io/distroless/static\n",
			[]string{"golang:1.23", "gcr.io/distroless/static"}},
		{"earlier stage alias, any case",
			"FROM golang:1.23 AS Build\nFROM build AS test\nFROM TEST\nFROM alpine:3.20\n",
			[]string{"golang:1.23", "alpine:3.20"}},
		{"lowercase as",
			"from golang:1.23 as build\nfrom build\n",
			[]string{"golang:1.23"}},
		{"continuation with an interleaved comment and blank line",
			"FROM \\\n# the toolchain\n\n  golang:1.23 \\\n  AS build\nFROM build\n",
			[]string{"golang:1.23"}},
		{"backslash is not a continuation under escape=`",
			"# escape=`\nFROM mcr.microsoft.com/windows/servercore:ltsc2022 `\n  AS base\nRUN dir C:\\\nFROM base\n",
			[]string{"mcr.microsoft.com/windows/servercore:ltsc2022"}},
		{"escape directive after a comment is just a comment",
			"# a comment\n# escape=`\nFROM \\\n  alpine:3.20\n",
			[]string{"alpine:3.20"}},
		{"build arguments: tag kept verbatim, image name skipped",
			"ARG GO_VERSION=1.23\nARG BASE=alpine:3.20\nFROM golang:${GO_VERSION} AS build\nFROM golang:${GO_VERSION:-1.23}\nFROM ${BASE}\nFROM ${REGISTRY}/team/app:1.0\nFROM $BASE\n",
			[]string{"golang:${GO_VERSION}", "golang:${GO_VERSION:-1.23}"}},
		{"file ends inside a continuation",
			"FROM \\\n  alpine:3.20 \\",
			[]string{"alpine:3.20"}},
		{"doubled escape ends the instruction, a single one joins",
			"FROM mcr.microsoft.com/windows/servercore:ltsc2022 \\\n  AS build\nCOPY app.exe C:\\\\\nFROM mcr.microsoft.com/windows/nanoserver:ltsc2022\n",
			[]string{"mcr.microsoft.com/windows/servercore:ltsc2022", "mcr.microsoft.com/windows/nanoserver:ltsc2022"}},
		{"doubled backtick ends the instruction under escape=`",
			"# escape=`\nFROM alpine:3.20 `\n  AS build\nRUN echo ``\nFROM busybox\n",
			[]string{"alpine:3.20", "busybox"}},
		{"byte order mark before the first FROM",
			"\ufeffFROM alpine:3.20 AS build\nFROM busybox\n",
			[]string{"alpine:3.20", "busybox"}},
		{"byte order mark before an escape directive",
			"\ufeff# escape=`\nFROM alpine:3.20 `\n  AS build\nRUN dir C:\\\nFROM busybox\n",
			[]string{"alpine:3.20", "busybox"}},
		{"continued EXPOSE does not hide a later FROM",
			"FROM golang:1.23 AS build\nEXPOSE 80 \\\n  443\nFROM alpine:3.20\n",
			[]string{"golang:1.23", "alpine:3.20"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := cfgfile.ParseDockerfile([]byte(tc.content))
			if err != nil {
				t.Fatalf("ParseDockerfile: %v", err)
			}
			if !slices.Equal(r.BaseImages, tc.want) {
				t.Errorf("BaseImages = %q, want %q", r.BaseImages, tc.want)
			}
		})
	}
}

// A FROM that is not [--name=value ...] <image> [AS <name>], or a line too
// long for the scanner, fails the parse instead of yielding a shorter list
// (#890, #421).
// spec: config-dependency-extraction / Dockerfile base images are read from each FROM instruction's image reference
func TestParseDockerfile_MalformedFromFails(t *testing.T) {
	for name, content := range map[string]string{
		"no image":          "FROM\n",
		"flag without =":    "FROM --platform alpine\n",
		"flag without name": "FROM --=x alpine\n",
		"flag empty value":  "FROM --platform= alpine\n",
		"tag as a token":    "FROM golang:1.23\nFROM alpine 3.20\n",
		"AS without a name": "FROM alpine AS\n",
		"extra token":       "FROM alpine AS b c\n",
		"over-long line":    "FROM alpine:3.20\nRUN echo " + strings.Repeat("x", 70*1024) + "\nFROM golang:1.23\n",
	} {
		t.Run(name, func(t *testing.T) {
			if r, err := cfgfile.ParseDockerfile([]byte(content)); err == nil {
				t.Errorf("ParseDockerfile = %q, want an error", r.BaseImages)
			}
		})
	}
	// Positive control: the over-long case's file parses once the line fits.
	if r, err := cfgfile.ParseDockerfile([]byte("FROM alpine:3.20\nRUN echo x\nFROM golang:1.23\n")); err != nil || len(r.BaseImages) != 2 {
		t.Errorf("control: images %v, err %v; want two images, no error", r, err)
	}
}

// Editing FROM golang:1.23 to a tag variable with a fallback keeps the
// golang entity's ID, updates its reference and keeps it in the manifest's
// listing, so it is not marked declaration_removed; a flag on the line does
// not move the ID either (#890 judge ruling, round 1 on PR #897).
// spec: config-dependency-extraction / Dockerfile base images are read from each FROM instruction's image reference
func TestIngestEntityStates_DockerfileTagVariableKeepsTheImage(t *testing.T) {
	// golang-d754ed9f-dd2c0eb6: hash("golang")-hash("Dockerfile"), pinned by
	// TestIngestEntityStates_ImageTagsDoNotSplitAnImage.
	const idTail = ".config.image.golang-d754ed9f-dd2c0eb6"
	root := t.TempDir()
	image := func(content, ref string) string {
		t.Helper()
		writeTree(t, root, map[string]string{"Dockerfile": content})
		manifest, rest := manifestStates(t, ingestTree(t, root))
		images := titledStates(rest, "image", "golang")
		if len(images) != 1 {
			t.Fatalf("%q: want one image titled golang, got %d of %d states", content, len(images), len(rest))
		}
		if !strings.HasSuffix(images[0].ID, idTail) {
			t.Errorf("%q: ID = %s, want one ending %s", content, images[0].ID, idTail)
		}
		if got := tripleValues(images[0], source.ConfigImageName); !slices.Equal(got, []any{ref}) {
			t.Errorf("%q: references = %v, want [%s]", content, got, ref)
		}
		if !slices.Contains(tripleValues(manifest, source.ConfigDeclares), any(images[0].ID)) {
			t.Errorf("%q: manifest does not declare %s, so it would go stale", content, images[0].ID)
		}
		return images[0].ID
	}
	before := image("FROM golang:1.23\n", "golang:1.23")
	if after := image("FROM golang:${GO_VERSION:-1.23}\n", "golang:${GO_VERSION:-1.23}"); after != before {
		t.Errorf("tag-variable edit moved the ID: %s -> %s", before, after)
	}
	if flagged := image("FROM --platform=$BUILDPLATFORM golang:1.23 AS build\n", "golang:1.23"); flagged != before {
		t.Errorf("platform flag moved the ID: %s -> %s", before, flagged)
	}
}

// A malformed edit publishes nothing for the file, so the last listing, and
// with it the live golang image, stands (#421 D1).
// spec: config-dependency-extraction / Dockerfile base images are read from each FROM instruction's image reference
func TestIngestEntityStates_MalformedDockerfileEditPublishesNothing(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"Dockerfile": "FROM golang:1.23\n"})
	if _, rest := manifestStates(t, ingestTree(t, root)); len(titledStates(rest, "image", "golang")) != 1 {
		t.Fatal("control: golang image missing before the edit")
	}
	writeTree(t, root, map[string]string{"Dockerfile": "FROM golang:1.23\nFROM alpine 3.20\n"})
	if states := ingestTree(t, root); len(states) != 0 {
		t.Errorf("malformed Dockerfile produced %d states, want none", len(states))
	}
}

// A doubled escape at a line's end and a UTF-8 byte order mark are ordinary
// Windows Dockerfile spellings; the edit into either keeps both images in the
// manifest's listing under their original IDs, so neither goes stale
// (#890 review round 1 on PR #897; BuildKit parses two FROMs in each).
// spec: config-dependency-extraction / Dockerfile base images are read from each FROM instruction's image reference
func TestIngestEntityStates_DockerfileWindowsSpellingsKeepTheListing(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"doubled backslash destination",
			"FROM mcr.microsoft.com/windows/servercore:ltsc2022 AS build\nCOPY app.exe C:/\nFROM mcr.microsoft.com/windows/nanoserver:ltsc2022\nCOPY --from=build C:/app.exe C:/app.exe\n",
			"FROM mcr.microsoft.com/windows/servercore:ltsc2022 AS build\nCOPY app.exe C:\\\\\nFROM mcr.microsoft.com/windows/nanoserver:ltsc2022\nCOPY --from=build C:/app.exe C:/app.exe\n"},
		{"byte order mark",
			"FROM alpine:3.20 AS build\nFROM busybox\nCOPY --from=build /etc/alpine-release /\n",
			"\ufeffFROM alpine:3.20 AS build\nFROM busybox\nCOPY --from=build /etc/alpine-release /\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			declares := func(content string) []any {
				t.Helper()
				writeTree(t, root, map[string]string{"Dockerfile": content})
				manifest, _ := manifestStates(t, ingestTree(t, root))
				got := tripleValues(manifest, source.ConfigDeclares)
				slices.SortFunc(got, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
				return got
			}
			before := declares(tc.before)
			if len(before) != 2 {
				t.Fatalf("control: before declares %v, want two images", before)
			}
			if after := declares(tc.after); !slices.Equal(after, before) {
				t.Errorf("edit changed the listing: %v -> %v", before, after)
			}
		})
	}
}
