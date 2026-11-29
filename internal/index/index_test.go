package index

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/andremaciel/function-finder/internal/model"
	"github.com/andremaciel/function-finder/internal/scan"
)

func build(t *testing.T, root string) *Index {
	t.Helper()
	files, err := scan.Walk(root)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := Build(root, files)
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func sample(lang string) string {
	return filepath.Join("..", "..", "testdata", lang)
}

// one returns the single symbol matching query, failing otherwise.
func one(t *testing.T, ix *Index, query string) model.Symbol {
	t.Helper()
	got := ix.Find(query)
	if len(got) != 1 {
		t.Fatalf("Find(%q) = %d symbols, want 1", query, len(got))
	}
	return got[0]
}

// refLines formats references compactly: "path:line kind [detail] (possible)".
func refLines(refs []model.Ref) []string {
	var out []string
	for _, r := range refs {
		s := fmt.Sprintf("%s:%d %s", r.Loc.Path, r.Loc.Line, r.Kind)
		if r.Detail != "" {
			s += " [" + r.Detail + "]"
		}
		if r.Confidence == model.Possible {
			s += " (possible)"
		}
		out = append(out, s)
	}
	return out
}

func TestResolveC(t *testing.T) {
	ix := build(t, sample("c"))
	tests := []struct {
		query string
		want  []string
	}{
		// Each static clamp only sees calls from its own file.
		{"util.c:clamp", []string{"util.c:13 call", "util.c:13 call"}},
		{"main.c:clamp", []string{"main.c:12 call"}},
		{"compare_ints", []string{"main.c:29 returned", "main.c:41 callback argument [qsort]"}},
		{"factorial", []string{"main.c:22 call", "main.c:35 assigned [fn]", "main.c:39 function pointer"}},
		{"file_read", []string{"main.c:16 struct initializer [.read]"}},
		// The LOG() macro call on line 42 is invisible; only the direct call counts.
		{"log_msg", []string{"main.c:43 call"}},
		// static inline in a header, called from a .c file.
		{"square", []string{"main.c:44 call"}},
		{"dup_name", nil},
	}
	for _, tt := range tests {
		got := refLines(ix.Refs(one(t, ix, tt.query)))
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.query, got, tt.want)
		}
	}
}

func TestCDeclarations(t *testing.T) {
	ix := build(t, sample("c"))
	decls := ix.Declarations(one(t, ix, "compare_ints"))
	if len(decls) != 1 || decls[0].Loc.Path != "util.h" || decls[0].Loc.Line != 9 {
		t.Errorf("compare_ints declarations = %+v, want util.h:9", decls)
	}
	if got := ix.Declarations(one(t, ix, "main.c:clamp")); len(got) != 0 {
		t.Errorf("static clamp has no prototype, got %+v", got)
	}
}

// Two global definitions of one name: only the build decides which is linked.
func TestCDuplicateGlobals(t *testing.T) {
	root := t.TempDir()
	write(t, root, "posix/io.c", "int open_file(void) { return 1; }\n")
	write(t, root, "win/io.c", "int open_file(void) { return 2; }\n")
	write(t, root, "main.c", "int main(void) { return open_file(); }\n")
	ix := build(t, root)

	syms := ix.Find("open_file")
	if len(syms) != 2 {
		t.Fatalf("want 2 definitions, got %d", len(syms))
	}
	for _, s := range syms {
		if got := refLines(ix.Refs(s)); !slices.Equal(got, []string{"main.c:1 call (possible)"}) {
			t.Errorf("%s: got %q", s.Loc.Path, got)
		}
	}
}

func TestResolvePython(t *testing.T) {
	ix := build(t, sample("python"))
	tests := []struct {
		query string
		want  []string
	}{
		// Through `from app.handlers import notify`, and local uses in its module.
		{"notify", []string{
			"app/handlers.py:17 callback argument [threading.Thread(target=)]",
			"app/handlers.py:18 in collection",
			"app/handlers.py:24 returned",
			"tests/test_handlers.py:5 call",
		}},
		// h.start() via `import app.handlers as h`; t.start() on a Thread is not ours.
		{"app.handlers.start", []string{"main.py:6 call"}},
		{"list_users", []string{"main.py:8 callback argument [run]"}},
		// Relative import `from .registry import route`.
		{"route", []string{"app/handlers.py:7 decorator"}},
		// Nested function, found through the enclosing function's scope.
		{"route.wrap", []string{"app/registry.py:9 returned"}},
		// self.save() in User finds the inherited Base.save.
		{"Base.save", []string{"app/models.py:18 call"}},
		// self.validate() in Base is exact for Base.validate and possible for
		// the User override; u.validate() has an unknown receiver.
		{"Base.validate", []string{"app/handlers.py:9 call (possible)", "app/models.py:6 call"}},
		{"User.validate", []string{"app/handlers.py:9 call (possible)", "app/models.py:6 call (possible)"}},
		// Account().promote(): the receiver is an expression, so name match only.
		{"promote", []string{"main.py:7 call (possible)"}},
		{"main.main", []string{"main.py:16 call"}},
	}
	for _, tt := range tests {
		got := refLines(ix.Refs(one(t, ix, tt.query)))
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.query, got, tt.want)
		}
	}
}

// A src/ layout makes module names ("src.app.util") differ from import
// names ("app.util"); suffix matching bridges the two.
func TestPythonSrcLayout(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/app/util.py", "def helper():\n    pass\n")
	write(t, root, "src/app/cli.py", "import app.util\nfrom app.util import helper as h\n\napp.util.helper()\nh()\n")
	ix := build(t, root)

	got := refLines(ix.Refs(one(t, ix, "helper")))
	want := []string{"src/app/cli.py:4 call", "src/app/cli.py:5 call"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPythonScopes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "m.py", `def helper():
    pass


class C:
    def helper(self):
        pass

    def run(self):
        helper()
        self.helper()
        C.helper(self)
`)
	ix := build(t, root)
	// A bare helper() in a method skips the class body: it's the module function.
	if got := refLines(ix.Refs(one(t, ix, "m.helper"))); !slices.Equal(got, []string{"m.py:10 call"}) {
		t.Errorf("m.helper: got %q", got)
	}
	want := []string{"m.py:11 call", "m.py:12 call"}
	if got := refLines(ix.Refs(one(t, ix, "C.helper"))); !slices.Equal(got, want) {
		t.Errorf("C.helper: got %q, want %q", got, want)
	}
}

func TestFind(t *testing.T) {
	cix, pyix := build(t, sample("c")), build(t, sample("python"))
	tests := []struct {
		ix    *Index
		query string
		want  int
	}{
		{cix, "clamp", 2},
		{cix, "main.c:clamp", 1},
		{cix, "util.c:clamp", 1},
		{cix, "nope", 0},
		{pyix, "validate", 2},
		{pyix, "User.validate", 1},
		{pyix, "app.models.User.validate", 1},
		{pyix, "models.py:validate", 2},
		{pyix, "app/models.py:User.validate", 1},
		{pyix, "start", 1},         // t.start isn't a definition
		{pyix, "dels.validate", 0}, // suffixes match whole components only
	}
	for _, tt := range tests {
		if got := tt.ix.Find(tt.query); len(got) != tt.want {
			t.Errorf("Find(%q) = %d results, want %d", tt.query, len(got), tt.want)
		}
	}
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
