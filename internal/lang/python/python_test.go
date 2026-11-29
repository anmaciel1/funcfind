package python

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/andremaciel/function-finder/internal/model"
)

// analyzeSample runs Analyze on a file from testdata/python.
func analyzeSample(t *testing.T, name string) Result {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "python", name))
	if err != nil {
		t.Fatal(err)
	}
	return Analyze(name, src)
}

// refsTo formats the references to the given names, one per line, compact
// enough that a failing diff is readable.
func refsTo(refs []model.RawRef, names ...string) []string {
	var out []string
	for _, r := range refs {
		if !slices.Contains(names, r.Name) {
			continue
		}
		out = append(out, fmt.Sprintf("%d %s %s in %s", r.Loc.Line, r.Name, kindOf(r), r.Enclosing))
	}
	return out
}

// kindOf formats a reference's kind with its detail and qualifier, e.g.
// "callback argument [run] via h".
func kindOf(r model.RawRef) string {
	s := string(r.Kind)
	if r.Detail != "" {
		s += " [" + r.Detail + "]"
	}
	if r.Qualifier != "" {
		s += " via " + r.Qualifier
	}
	return s
}

func TestModuleName(t *testing.T) {
	tests := map[string]string{
		"main.py":          "main",
		"app/models.py":    "app.models",
		"app/__init__.py":  "app",
		"src/app/a/b/c.py": "src.app.a.b.c",
	}
	for in, want := range tests {
		if got := ModuleName(in); got != want {
			t.Errorf("ModuleName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestKinds checks classification on one-line programs that reference f.
func TestKinds(t *testing.T) {
	tests := []struct {
		src  string
		want string // "" means f must not be reported at all
	}{
		{"f()", "call"},
		{"(f)()", "call"},
		{"g(f)", "callback argument [g]"},
		{"Thread(target=f)", "callback argument [Thread(target=)]"},
		{"x = f", "assigned [x]"},
		{"def h():\n    return f", "returned"},
		{"[f]", "in collection"},
		{"{'a': f}", "in collection"},
		{"@f\ndef h(): pass", "decorator"},
		{"@f(1)\ndef h(): pass", "decorator"},
		{"if f is None: pass", "used as value"},
		{"obj.f()", "call via obj"},
		{"a.b.f()", "call via a.b"},
		// Bindings, not uses.
		{"f = 1", ""},
		{"self.f = 1", ""},
		{"def h(f): pass", ""},
		{"def h(f=1): pass", ""},
		{"for f in x: pass", ""},
		{"a, f = x", ""},
		{"g(f=1)", ""},
		{"import f", ""},
		{"from m import f", ""},
		{"def f(): pass", ""},
	}
	for _, tt := range tests {
		var got []string
		for _, r := range Analyze("t.py", []byte(tt.src)).Refs {
			if r.Name == "f" {
				got = append(got, kindOf(r))
			}
		}
		var want []string
		if tt.want != "" {
			want = []string{tt.want}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", tt.src, got, want)
		}
	}
}

func TestDefinitions(t *testing.T) {
	tests := []struct {
		file string
		want []string
	}{
		{"app/models.py", []string{
			"app.models.Base.save 5-7",
			"app.models.Base.validate 9-10",
			"app.models.User.validate 14-15",
			"app.models.User.promote 17-19",
		}},
		{"app/registry.py", []string{
			"app.registry.route 4-9",
			"app.registry.route.wrap 6-8",
		}},
		{"app/handlers.py", []string{
			`app.handlers.list_users 8-9 @route("/users")`,
			"app.handlers.notify 12-13",
			"app.handlers.start 16-20",
			"app.handlers.get_hook 23-24",
			"app.handlers.make_user 27-28",
		}},
		{"main.py", []string{"main.main 5-8", "main.run 11-12"}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			var got []string
			for _, d := range analyzeSample(t, tt.file).Defs {
				s := fmt.Sprintf("%s %d-%d", d.Qualified, d.Loc.Line, d.EndLine)
				for _, dec := range d.Decorators {
					s += " @" + dec
				}
				got = append(got, s)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("defs:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestClasses(t *testing.T) {
	got := analyzeSample(t, "app/models.py").Classes
	want := []Class{
		{Qualified: "app.models.Base"},
		{Qualified: "app.models.User", Bases: []string{"Base"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("classes = %+v, want %+v", got, want)
	}
}

func TestImports(t *testing.T) {
	tests := []struct {
		file string
		want []Import
	}{
		// `from . import models` inside a package's __init__ means the package itself.
		{"app/__init__.py", []Import{{Local: "models", Module: "app", Name: "models"}}},
		{"app/handlers.py", []Import{
			{Local: "threading", Module: "threading"},
			{Local: "User", Module: "app.models", Name: "User"},
			{Local: "route", Module: "app.registry", Name: "route"},
		}},
		{"main.py", []Import{
			{Local: "h", Module: "app.handlers"},
			{Local: "Account", Module: "app.models", Name: "User"},
		}},
	}
	for _, tt := range tests {
		if got := analyzeSample(t, tt.file).Imports; !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s imports:\n got %+v\nwant %+v", tt.file, got, tt.want)
		}
	}
}

func TestRelativeAndWildcardImports(t *testing.T) {
	src := []byte("from ..util import a\nfrom .sub.mod import b as c\nfrom ... import d\nfrom os.path import *\n")
	got := Analyze("pkg/inner/mod.py", src).Imports
	want := []Import{
		{Local: "a", Module: "pkg.util", Name: "a"},
		{Local: "c", Module: "pkg.inner.sub.mod", Name: "b"},
		{Local: "d", Module: "", Name: "d"}, // beyond the top package: clamped
		{Local: "*", Module: "os.path", Name: "*"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("imports:\n got %+v\nwant %+v", got, want)
	}
}

func TestReferences(t *testing.T) {
	tests := []struct {
		file  string
		names []string
		want  []string
	}{
		{"app/handlers.py", []string{"route", "validate", "notify", "start"}, []string{
			"7 route decorator in ",
			"9 validate call via u in app.handlers.list_users",
			"17 notify callback argument [threading.Thread(target=)] in app.handlers.start",
			"18 notify in collection in app.handlers.start",
			// t.start() is a thread's method, not app.handlers.start; the
			// qualifier lets the index tell them apart.
			"19 start call via t in app.handlers.start",
			"24 notify returned in app.handlers.get_hook",
		}},
		{"main.py", []string{"start", "promote", "run", "list_users", "main"}, []string{
			"6 start call via h in main.main",
			"7 promote call via Account() in main.main",
			"8 run call in main.main",
			"8 list_users callback argument [run] via h in main.main",
			"16 main call in __main__",
		}},
		{"app/registry.py", []string{"wrap"}, []string{
			"9 wrap returned in app.registry.route",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			got := refsTo(analyzeSample(t, tt.file).Refs, tt.names...)
			if !slices.Equal(got, tt.want) {
				t.Errorf("refs:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestSelfRefsCarryClass(t *testing.T) {
	var got []string
	for _, r := range analyzeSample(t, "app/models.py").Refs {
		if r.Qualifier == "self" && (r.Name == "validate" || r.Name == "save") {
			got = append(got, fmt.Sprintf("%d %s %s", r.Loc.Line, r.Name, r.Class))
		}
	}
	want := []string{"6 validate app.models.Base", "18 save app.models.User"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
