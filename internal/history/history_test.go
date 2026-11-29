package history

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	out := "\x1eabc123\x1fAda\x1f2026-11-29\x1fFix: off by one\n\ndiff --git a/m.c b/m.c\n@@ -1 +1 @@\n-x\n+y\n" +
		"\x1edef456\x1fBob\x1f2026-11-28\x1fAdd m.c\n\ndiff --git a/m.c b/m.c\n+x\n"
	got := parse(out)
	want := []Commit{
		{"abc123", "Ada", "2026-11-29", "Fix: off by one", "diff --git a/m.c b/m.c\n@@ -1 +1 @@\n-x\n+y"},
		{"def456", "Bob", "2026-11-28", "Add m.c", "diff --git a/m.c b/m.c\n+x"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parse:\n got %+v\nwant %+v", got, want)
	}
	if got := parse(""); got != nil {
		t.Errorf("parse(\"\") = %+v, want nil", got)
	}
}

// repo is a throwaway git repository. Commits are made with a fixed
// identity, and the user's global config (signing, hooks) is ignored.
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	r := &repo{t, t.TempDir()}
	r.git("init", "-q")
	return r
}

func (r *repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_AUTHOR_DATE=2026-01-02T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-02T00:00:00Z")
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r *repo) commit(file, content, msg string) {
	r.t.Helper()
	r.write(file, content)
	r.git("add", file)
	r.git("commit", "-q", "-m", msg)
}

func (r *repo) write(file, content string) {
	r.t.Helper()
	p := filepath.Join(r.dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func subjects(commits []Commit) []string {
	var s []string
	for _, c := range commits {
		s = append(s, c.Subject)
	}
	return s
}

func TestLog(t *testing.T) {
	r := newRepo(t)
	r.commit("src/m.c", "int f(void)\n{\n\treturn 1;\n}\n\nint g(void) { return 0; }\n", "add f and g")
	r.commit("src/m.c", "int f(void)\n{\n\treturn 2;\n}\n\nint g(void) { return 0; }\n", "change f")
	r.commit("src/m.c", "int f(void)\n{\n\treturn 2;\n}\n\nint g(void) { return 9; }\n", "change g only")
	// Lines added above f: -L must still follow f, now at lines 3-6.
	r.commit("src/m.c", "#include <x.h>\n\nint f(void)\n{\n\treturn 2;\n}\n\nint g(void) { return 9; }\n", "add include")

	got, err := Log(r.dir, "src/m.c", 3, 6)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"change f", "add f and g"}; !reflect.DeepEqual(subjects(got), want) {
		t.Errorf("commits = %q, want %q", subjects(got), want)
	}
	if p := got[0].Patch; !strings.Contains(p, "-\treturn 1;") || !strings.Contains(p, "+\treturn 2;") {
		t.Errorf("patch of %q doesn't show the change:\n%s", got[0].Subject, p)
	}
	if got[0].Author != "Test" || got[0].Date != "2026-01-02" || len(got[0].Hash) != 40 {
		t.Errorf("metadata = %+v", got[0])
	}

	// Paths are relative to root, which may be a subdirectory of the repo.
	sub, err := Log(filepath.Join(r.dir, "src"), "m.c", 3, 6)
	if err != nil || len(sub) != 2 {
		t.Errorf("from subdirectory: %d commits, err %v; want 2", len(sub), err)
	}
}

func TestDirty(t *testing.T) {
	r := newRepo(t)
	r.commit("m.py", "def f():\n    pass\n", "add f")
	if Dirty(r.dir, "m.py") {
		t.Error("clean file reported dirty")
	}
	r.write("m.py", "# moved\ndef f():\n    pass\n")
	if !Dirty(r.dir, "m.py") {
		t.Error("edited file not reported dirty")
	}
}

func TestErrors(t *testing.T) {
	if _, err := Log(t.TempDir(), "m.c", 1, 2); !errors.Is(err, ErrNotRepo) {
		t.Errorf("outside a repo: err = %v, want ErrNotRepo", err)
	}

	r := newRepo(t)
	r.commit("a.c", "int a;\n", "add a")
	r.write("new.c", "int f(void) { return 1; }\n")
	if _, err := Log(r.dir, "new.c", 1, 1); !errors.Is(err, ErrNotCommitted) {
		t.Errorf("uncommitted file: err = %v, want ErrNotCommitted", err)
	}
}
