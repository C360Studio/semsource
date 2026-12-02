package git_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/internal/entitypub"
)

// runGit runs git in dir with a fixed identity and returns its trimmed output.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test User", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commitFiles writes each named file (content "v<n>") and commits them all.
func commitFiles(t *testing.T, dir, subject string, names []string, n int) {
	t.Helper()
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(fmt.Sprintf("v%d\n", n)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", subject)
}

// newRepo initialises an empty repository at t.TempDir()/name.
func newRepo(t *testing.T, name string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q", "-b", "main")
	return dir
}

// numbered returns count file names f0000.txt, f0001.txt, ...
func numbered(count int) []string {
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf("f%04d.txt", i)
	}
	return names
}

// commitView is what one commit entity says about the paths it changed.
type commitView struct {
	state   *handler.EntityState
	sha     string
	touches []string
	omitted []string
	author  bool
}

// commitsBySubject ingests path and returns each commit entity by subject.
func commitsBySubject(t *testing.T, path string) map[string]commitView {
	t.Helper()
	h := githandler.New(githandler.Config{Authority: testAuthority("acme")})
	states, err := h.IngestEntityStates(context.Background(), &srcCfg{typ: "git", path: path}, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates(%s): %v", path, err)
	}
	out := make(map[string]commitView)
	for _, s := range states {
		if findPredicate(s.Triples, "source.git.commit-sha") == nil {
			continue
		}
		v := commitView{state: s}
		var subject string
		for _, tr := range s.Triples {
			switch tr.Predicate {
			case "source.git.commit-sha":
				v.sha = tr.Object.(string)
			case "source.git.commit-subject":
				subject = tr.Object.(string)
			case "source.git.commit-touches":
				v.touches = append(v.touches, tr.Object.(string))
			case "source.git.commit-touches-omitted":
				v.omitted = append(v.omitted, tr.Object.(string))
			case "source.git.commit-authored-by":
				v.author = true
			}
		}
		sort.Strings(v.touches)
		out[subject] = v
	}
	return out
}

// TestIngest_ShallowBoundaryCommitClaimsNoTouches: git lists a shallow
// boundary's whole tree as changed, because its parent is not in the clone
// (#523). The commit stays, with no touches and the shallow-boundary marker.
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestIngest_ShallowBoundaryCommitClaimsNoTouches(t *testing.T) {
	src := newRepo(t, "upstream")
	commitFiles(t, src, "add a", []string{"a.txt"}, 1)
	commitFiles(t, src, "add b", []string{"b.txt"}, 1)
	commitFiles(t, src, "add c", []string{"c.txt"}, 1)
	head := runGit(t, src, "rev-parse", "HEAD")

	// Premise: the full repository lists c.txt alone for the third commit.
	full := commitsBySubject(t, src)
	if got := full["add c"]; len(got.omitted) != 0 || strings.Join(got.touches, ",") != "c.txt" {
		t.Fatalf("full clone: add c touches %v omitted %v, want [c.txt] and no marker", got.touches, got.omitted)
	}

	base := t.TempDir()
	clone := filepath.Join(base, "clone")
	runGit(t, base, "clone", "-q", "--depth", "1", "file://"+src, clone)
	// Premise: plain git names the whole tree for the boundary commit.
	if got := runGit(t, clone, "log", "--format=", "--name-only"); got != "a.txt\nb.txt\nc.txt" {
		t.Fatalf("premise: depth-1 log lists %q, want the whole tree", got)
	}
	wt := filepath.Join(base, "wt")
	runGit(t, clone, "worktree", "add", "-q", wt)

	for _, path := range []string{clone, wt} {
		commits := commitsBySubject(t, path)
		if len(commits) != 1 {
			t.Fatalf("%s: %d commit entities, want 1", path, len(commits))
		}
		got, ok := commits["add c"]
		if !ok {
			t.Fatalf("%s: no commit with subject %q", path, "add c")
		}
		if len(got.touches) != 0 {
			t.Errorf("%s: touches %v, want none", path, got.touches)
		}
		if strings.Join(got.omitted, ",") != "shallow-boundary" {
			t.Errorf("%s: commit-touches-omitted %v, want exactly [shallow-boundary]", path, got.omitted)
		}
		if got.sha != head {
			t.Errorf("%s: commit-sha %q, want %q", path, got.sha, head)
		}
		if !got.author {
			t.Errorf("%s: no authored-by triple", path)
		}
	}

	// A boundary whose tree is over the count bound is still marked
	// shallow-boundary: that reason wins over size.
	big := newRepo(t, "big")
	commitFiles(t, big, "seed tree", numbered(1001), 1)
	commitFiles(t, big, "edit one", []string{"f0000.txt"}, 2)
	bigClone := filepath.Join(t.TempDir(), "bigclone")
	runGit(t, base, "clone", "-q", "--depth", "1", "file://"+big, bigClone)
	got := commitsBySubject(t, bigClone)["edit one"]
	if len(got.touches) != 0 || strings.Join(got.omitted, ",") != "shallow-boundary" {
		t.Errorf("1,001-file boundary: touches %d, omitted %v; want 0 and exactly [shallow-boundary]", len(got.touches), got.omitted)
	}
}

// TestIngest_CommitTouchesBound: a commit over 1,000 changed paths carries
// none and is marked over-limit, so its entity fits one publish; at exactly
// 1,000 it keeps the complete set; ordinary commits, a genuine root included,
// are unchanged.
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestIngest_CommitTouchesBound(t *testing.T) {
	// Display configuration must not change what a commit lists: with
	// log.showRoot off, git log shows no root diff unless asked (--root), and
	// with renames detected it names only a rename's new path.
	ordinary := newRepo(t, "ordinary")
	runGit(t, ordinary, "config", "log.showRoot", "false")
	runGit(t, ordinary, "config", "diff.renames", "true")
	commitFiles(t, ordinary, "root", []string{"a.go", "b.go"}, 1)
	commitFiles(t, ordinary, "edit a", []string{"a.go"}, 2)
	runGit(t, ordinary, "mv", "b.go", "c.go")
	runGit(t, ordinary, "commit", "-q", "-m", "rename b")
	commits := commitsBySubject(t, ordinary)
	if got := commits["root"]; strings.Join(got.touches, ",") != "a.go,b.go" || len(got.omitted) != 0 {
		t.Errorf("genuine root: touches %v omitted %v, want [a.go b.go] and no marker", got.touches, got.omitted)
	}
	if got := commits["edit a"]; strings.Join(got.touches, ",") != "a.go" || len(got.omitted) != 0 {
		t.Errorf("edit a: touches %v omitted %v, want [a.go] and no marker", got.touches, got.omitted)
	}
	if got := commits["rename b"]; strings.Join(got.touches, ",") != "b.go,c.go" || len(got.omitted) != 0 {
		t.Errorf("rename b: touches %v omitted %v, want [b.go c.go] and no marker", got.touches, got.omitted)
	}

	// A gitlink is a changed path even where diff.ignoreSubmodules hides it.
	sub := newRepo(t, "superproject")
	runGit(t, sub, "config", "diff.ignoreSubmodules", "all")
	commitFiles(t, sub, "root", []string{"README"}, 1)
	runGit(t, sub, "update-index", "--add", "--cacheinfo", "160000,"+runGit(t, sub, "rev-parse", "HEAD")+",module")
	runGit(t, sub, "commit", "-q", "-m", "add module")
	if got := commitsBySubject(t, sub)["add module"]; strings.Join(got.touches, ",") != "module" || len(got.omitted) != 0 {
		t.Errorf("add module: touches %v omitted %v, want [module] and no marker", got.touches, got.omitted)
	}

	over := newRepo(t, "over")
	commitFiles(t, over, "root", []string{"README"}, 1)
	commitFiles(t, over, "vendor", numbered(1001), 1)
	got := commitsBySubject(t, over)["vendor"]
	if len(got.touches) != 0 || strings.Join(got.omitted, ",") != "over-limit" {
		t.Errorf("1,001 files: touches %d, omitted %v; want 0 and exactly [over-limit]", len(got.touches), got.omitted)
	}
	payload, err := entitypub.PayloadFromState(got.state)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(message.NewBaseMessage(graph.EntityType, payload, "semsource"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) >= 1048576 {
		t.Errorf("1,001-file commit message is %d bytes, want under 1,048,576", len(data))
	}

	at := newRepo(t, "at")
	commitFiles(t, at, "root", []string{"README"}, 1)
	commitFiles(t, at, "vendor", numbered(1000), 1)
	got = commitsBySubject(t, at)["vendor"]
	if len(got.omitted) != 0 {
		t.Errorf("1,000 files: omitted %v, want no marker", got.omitted)
	}
	if want := numbered(1000); strings.Join(got.touches, ",") != strings.Join(want, ",") {
		t.Errorf("1,000 files: %d touches, want exactly f0000.txt..f0999.txt", len(got.touches))
	}
}

// TestIngest_CommitTouchesCountRawPaths: the bounds and the published paths
// are the bytes git stores, not its quoted, trimmed display lines (#525
// review). With core.quotePath on, 400 names of 3 digits and 60 x 日 (183
// bytes each, 73,200 in all) display as 725 characters each, 290,000 in all,
// over the byte bound; a file named one space displays as an empty line.
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestIngest_CommitTouchesCountRawPaths(t *testing.T) {
	wide := newRepo(t, "wide")
	runGit(t, wide, "config", "core.quotePath", "true")
	names := make([]string, 400)
	for i := range names {
		names[i] = fmt.Sprintf("%03d", i) + strings.Repeat("日", 60)
	}
	commitFiles(t, wide, "wide names", names, 1)
	got := commitsBySubject(t, wide)["wide names"]
	if len(got.omitted) != 0 || len(got.touches) != 400 {
		t.Fatalf("400 wide names: %d touches, omitted %v; want 400 and no marker", len(got.touches), got.omitted)
	}
	sort.Strings(names)
	for i := range names {
		if got.touches[i] != names[i] {
			t.Fatalf("touch %d = %q, want %q", i, got.touches[i], names[i])
		}
	}

	space := newRepo(t, "space")
	commitFiles(t, space, "root", []string{"README"}, 1)
	commitFiles(t, space, "vendor", append(numbered(1000), " "), 1)
	got = commitsBySubject(t, space)["vendor"]
	if len(got.touches) != 0 || strings.Join(got.omitted, ",") != "over-limit" {
		t.Errorf("1,000 files and one named a space: touches %d, omitted %v; want 0 and exactly [over-limit]", len(got.touches), got.omitted)
	}

	// Names shaped like the walk's own framing are paths, not records.
	odd := newRepo(t, "odd")
	oddNames := []string{" ", "\nlead", "COMMIT 0123456789012345678901234567890123456789", ":100644 100644 x y M"}
	commitFiles(t, odd, "odd names", oddNames, 1)
	commits := commitsBySubject(t, odd)
	if len(commits) != 1 {
		t.Fatalf("odd names: %d commit entities, want 1", len(commits))
	}
	got = commits["odd names"]
	// Published forms (design D5): a name with a control byte is C-quoted;
	// the space and the framing lookalikes are valid UTF-8 and stay as is.
	wantOdd := []string{" ", "\"\\nlead\"", ":100644 100644 x y M", "COMMIT 0123456789012345678901234567890123456789"}
	if fmt.Sprintf("%q", got.touches) != fmt.Sprintf("%q", wantOdd) || len(got.omitted) != 0 {
		t.Errorf("odd names: touches %q omitted %v, want %q and no marker", got.touches, got.omitted, wantOdd)
	}
}

// TestIngest_ShallowBoundaryMovedDuringWalk: a fetch that moves the shallow
// boundary while the history is walked must not pair a whole-tree listing
// with a boundary read from another state (#525 review). A stub git on PATH
// fetches exactly around the first walk: "deepen" unshallows a depth-one
// clone after the walk, "shallow" cuts a full clone to depth one before it,
// and "both" cuts a full clone to depth one before the walk and unshallows it
// after, so a read of the boundary before and after the walk sees a full
// clone both times (round 2).
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestIngest_ShallowBoundaryMovedDuringWalk(t *testing.T) {
	src := newRepo(t, "upstream")
	commitFiles(t, src, "add a", []string{"a.txt"}, 1)
	commitFiles(t, src, "add b", []string{"b.txt"}, 1)
	commitFiles(t, src, "add c", []string{"c.txt"}, 1)
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	// The stub's fetches stand for another process, so they do not inherit
	// the walk's GIT_SHALLOW_FILE.
	stub := "#!/bin/sh\n" +
		"if [ \"$1\" != log ] || [ -e \"$STUB_MARK\" ]; then exec \"$REAL_GIT\" \"$@\"; fi\n" +
		": > \"$STUB_MARK\"\n" +
		"if [ \"$STUB_MODE\" = shallow ] || [ \"$STUB_MODE\" = both ]; then env -u GIT_SHALLOW_FILE \"$REAL_GIT\" -C \"$STUB_DIR\" fetch -q --depth=1 >/dev/null 2>&1 || exit 97; fi\n" +
		"\"$REAL_GIT\" \"$@\"\nrc=$?\n" +
		"if [ \"$STUB_MODE\" = deepen ] || [ \"$STUB_MODE\" = both ]; then env -u GIT_SHALLOW_FILE \"$REAL_GIT\" -C \"$STUB_DIR\" fetch -q --unshallow >/dev/null 2>&1 || exit 97; fi\n" +
		"exit $rc\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		mode, depth  string
		shallowAfter bool
	}{
		{"deepen", "--depth=1", false},
		{"shallow", "--no-local", true},
		{"both", "--no-local", false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			base := t.TempDir()
			clone := filepath.Join(base, "clone")
			runGit(t, base, "clone", "-q", tc.depth, "file://"+src, clone)
			mark := filepath.Join(base, "fetched")
			t.Setenv("REAL_GIT", realGit)
			t.Setenv("STUB_MARK", mark)
			t.Setenv("STUB_MODE", tc.mode)
			t.Setenv("STUB_DIR", clone)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

			got := commitsBySubject(t, clone)["add c"]
			if _, err := os.Stat(mark); err != nil {
				t.Fatalf("premise: the stub never fetched: %v", err)
			}
			if _, err := os.Stat(filepath.Join(clone, ".git", "shallow")); (err == nil) != tc.shallowAfter {
				t.Fatalf("premise: shallow after the stub's fetch = %v, want %v", err == nil, tc.shallowAfter)
			}
			boundary := len(got.touches) == 0 && strings.Join(got.omitted, ",") == "shallow-boundary"
			exact := strings.Join(got.touches, ",") == "c.txt" && len(got.omitted) == 0
			if !boundary && !exact {
				t.Errorf("add c: touches %v omitted %v; want the shallow-boundary marker alone, or exactly [c.txt] and no marker", got.touches, got.omitted)
			}
		})
	}
}

// fastImport writes stream into repo with git fast-import.
func fastImport(t *testing.T, repo, stream string) {
	t.Helper()
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = repo
	cmd.Stdin = strings.NewReader(stream)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
}

// decodedTouches marshals state as the publisher does, decodes the JSON and
// returns the sorted commit-touches objects found anywhere in it.
func decodedTouches(t *testing.T, state *handler.EntityState) []string {
	t.Helper()
	payload, err := entitypub.PayloadFromState(state)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(message.NewBaseMessage(graph.EntityType, payload, "semsource"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	var objects []string
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if v["predicate"] == "source.git.commit-touches" {
				objects = append(objects, v["object"].(string))
				return
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(decoded)
	sort.Strings(objects)
	return objects
}

// TestIngest_NonUTF8NamesStayDistinct: JSON carries only UTF-8, and the
// publisher's encoding turned the names FE and FF into one string, U+FFFD
// (#525 review round 2). A name that is not valid UTF-8, or holds a quote,
// backslash or control byte, is published in git's C-quoted form (design D5),
// so the decoded message keeps every name distinct and recoverable. The tree
// is written with git fast-import, so no file system has to hold the names.
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestIngest_NonUTF8NamesStayDistinct(t *testing.T) {
	repo := newRepo(t, "names")
	// fast-import reads C-quoted paths: "\376" is the byte FE, and
	// "\"\\376\"" is the six characters "\376" with their quotes.
	stream := "commit refs/heads/main\n" +
		"committer Test User <test@example.com> 0 +0000\n" +
		"data 5\nnames\n"
	for _, path := range []string{`"\376"`, `"\377"`, `"\"\\376\""`, `"日本.txt"`, `"a b"`} {
		stream += "M 100644 inline " + path + "\ndata 2\nx\n\n"
	}
	fastImport(t, repo, stream)
	// Premise: git stores the raw bytes.
	if got := runGit(t, repo, "-c", "core.quotePath=true", "ls-tree", "--name-only", "HEAD"); got != `"\"\\376\""`+"\na b\n"+`"\346\227\245\346\234\254.txt"`+"\n"+`"\376"`+"\n"+`"\377"` {
		t.Fatalf("premise: tree lists %q", got)
	}

	state := commitsBySubject(t, repo)["names"].state
	if state == nil {
		t.Fatal("no commit entity with subject \"names\"")
	}
	objects := decodedTouches(t, state)

	want := []string{`"\"\\376\""`, `"\376"`, `"\377"`, "a b", "日本.txt"}
	if fmt.Sprintf("%q", objects) != fmt.Sprintf("%q", want) {
		t.Fatalf("decoded touches objects %q, want %q", objects, want)
	}
	// The bounds count the bytes git stores, not the quoted form: 512 names
	// of 512 bytes, each holding a control byte, are exactly 262,144 bytes
	// raw and more once quoted ("\001" plus the quotes), and keep all 512.
	at := newRepo(t, "at-bound")
	stream = "commit refs/heads/main\ncommitter Test User <test@example.com> 0 +0000\ndata 5\nbound\n"
	for i := 0; i < 512; i++ {
		stream += fmt.Sprintf("M 100644 inline \"%03d\\001%s\"\ndata 2\nx\n\n", i, strings.Repeat("x", 508))
	}
	fastImport(t, at, stream)
	if got := commitsBySubject(t, at)["bound"]; len(got.touches) != 512 || len(got.omitted) != 0 {
		t.Errorf("512 x 512 raw bytes needing quotes: %d touches, omitted %v; want 512 and no marker", len(got.touches), got.omitted)
	}

	for quoted, raw := range map[string]string{`"\376"`: "\xfe", `"\377"`: "\xff", `"\"\\376\""`: `"\376"`} {
		if got, err := strconv.Unquote(quoted); err != nil || got != raw {
			t.Errorf("strconv.Unquote(%s) = %q, %v; want %q", quoted, got, err, raw)
		}
	}
}

// TestIngest_ShallowSnapshotUnderRelativeTempDir: the shallow snapshot is
// handed to a git process running in the source checkout, so its path must
// be absolute. Under a relative TMPDIR, os.CreateTemp returns a name relative
// to SemSource's own working directory, which git could not find there
// (#525 review round 3).
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestIngest_ShallowSnapshotUnderRelativeTempDir(t *testing.T) {
	src := newRepo(t, "upstream")
	commitFiles(t, src, "add a", []string{"a.txt"}, 1)
	commitFiles(t, src, "add b", []string{"b.txt"}, 1)
	base := t.TempDir()
	clone := filepath.Join(base, "clone")
	runGit(t, base, "clone", "-q", "--depth", "1", "file://"+src, clone)

	app := t.TempDir()
	if err := os.Mkdir(filepath.Join(app, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(app)
	t.Setenv("TMPDIR", "tmp")

	got := commitsBySubject(t, clone)["add b"]
	if len(got.touches) != 0 || strings.Join(got.omitted, ",") != "shallow-boundary" {
		t.Errorf("add b: touches %v omitted %v; want none and exactly [shallow-boundary]", got.touches, got.omitted)
	}
}
