package c

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anmaciel1/function-finder/internal/model"
)

// analyzeSample runs Analyze on a file from testdata/c.
func analyzeSample(t *testing.T, name string) ([]model.Symbol, []model.RawRef) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "c", name))
	if err != nil {
		t.Fatal(err)
	}
	return Analyze(name, src)
}

func TestDefinitions(t *testing.T) {
	// One line per symbol: name, start-end lines, flags. Compact so a failing
	// diff is easy to read.
	format := func(defs []model.Symbol) []string {
		var out []string
		for _, d := range defs {
			s := fmt.Sprintf("%s %d-%d", d.Name, d.Loc.Line, d.EndLine)
			if d.Static {
				s += " static"
			}
			if d.Declaration {
				s += " decl"
			}
			out = append(out, s)
		}
		return out
	}

	tests := []struct {
		file string
		want []string
	}{
		// struct ops fields and the default_reader variable are function
		// pointers, not functions, and must not appear.
		{"util.h", []string{
			"compare_ints 9-9 decl",
			"log_msg 10-10 decl",
			"dup_name 11-11 decl",
			"upper 11-11 decl",
			"square 13-13 static",
		}},
		{"util.c", []string{
			"clamp 6-9 static",
			"compare_ints 11-14",
			"log_msg 16-19",
			"dup_name 21-24",
		}},
		{"main.c", []string{
			"clamp 7-10 static",
			"file_read 12-12 static",
			"file_close 13-13 static",
			"factorial 20-23 static",
			"pick_compare 27-30 static",
			"main 32-45",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			defs, _ := analyzeSample(t, tt.file)
			if got := format(defs); !slices.Equal(got, tt.want) {
				t.Errorf("defs:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestReferences(t *testing.T) {
	_, refs := analyzeSample(t, "main.c")

	// Analyze reports every identifier use; keep only names of functions in
	// the sample, as the index will.
	funcs := []string{"clamp", "file_read", "file_close", "factorial", "pick_compare",
		"compare_ints", "log_msg", "main"}
	var got []string
	for _, r := range refs {
		if slices.Contains(funcs, r.Name) {
			got = append(got, fmt.Sprintf("%d %s %s [%s] in %q", r.Loc.Line, r.Name, r.Kind, r.Detail, r.Enclosing))
		}
	}

	want := []string{
		`12 clamp call [] in "file_read"`,
		`16 file_read struct initializer [.read] in ""`,
		`17 file_close struct initializer [.close] in ""`,
		`22 factorial call [] in "factorial"`,
		`29 compare_ints returned [] in "pick_compare"`,
		`35 factorial assigned [fn] in "main"`,
		`38 pick_compare call [] in "main"`,
		`39 factorial function pointer [] in "main"`,
		`41 compare_ints callback argument [qsort] in "main"`,
		// Line 42, LOG("sorted"), expands to a log_msg call that a parser
		// cannot see. Only the direct call below is found.
		`43 log_msg call [] in "main"`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("refs:\n got %q\nwant %q", got, want)
	}
}

func TestReferenceSnippetAndColumn(t *testing.T) {
	_, refs := analyzeSample(t, "util.c")
	var clamps []model.RawRef
	for _, r := range refs {
		if r.Name == "clamp" {
			clamps = append(clamps, r)
		}
	}
	// Both calls to clamp are on line 13; columns tell them apart.
	if len(clamps) != 2 || clamps[0].Loc.Col == clamps[1].Loc.Col {
		t.Fatalf("want two clamp refs at different columns, got %+v", clamps)
	}
	want := "return clamp(*(const int *)a) - clamp(*(const int *)b);"
	if clamps[0].Snippet != want || clamps[0].Loc.Col != 9 {
		t.Errorf("got snippet %q col %d, want %q col 9", clamps[0].Snippet, clamps[0].Loc.Col, want)
	}
}

func TestBrokenSource(t *testing.T) {
	// tree-sitter recovers from syntax errors; we should still find what's valid.
	defs, _ := Analyze("broken.c", []byte("int ok(void) { return 1; }\nint bad( {\n"))
	if len(defs) == 0 || defs[0].Name != "ok" {
		t.Errorf("want ok() despite the syntax error, got %+v", defs)
	}
}

// Regression: jq's src/jv_alloc.h crashed the analyzer, because the argument
// list of an __attribute__ has no call around it.
func TestAttributeArguments(t *testing.T) {
	src := "__attribute__((warn_unused_result)) void* jv_mem_realloc(void*, size_t);\n"
	defs, refs := Analyze("jv_alloc.h", []byte(src))
	if len(defs) != 1 || defs[0].Name != "jv_mem_realloc" {
		t.Errorf("defs = %+v, want the jv_mem_realloc prototype", defs)
	}
	for _, r := range refs {
		if r.Kind == model.Callback {
			t.Errorf("attribute argument %q reported as a callback", r.Name)
		}
	}
}
