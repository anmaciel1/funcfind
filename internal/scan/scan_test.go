package scan

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/andremaciel/function-finder/internal/model"
)

func TestWalk(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{
		"main.c",
		"include/util.h",
		"app/server.py",
		"README.md",                  // wrong extension
		".git/hooks/pre-commit.py",   // skipped dir
		".venv/lib/site.py",          // skipped dir
		"app/__pycache__/server.py",  // skipped dir
		"node_modules/pkg/binding.c", // skipped dir
	} {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Walk(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []File{
		{"app/server.py", model.Python},
		{"include/util.h", model.C},
		{"main.c", model.C},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Walk() = %v, want %v", got, want)
	}
}

func TestWalkMissingRoot(t *testing.T) {
	if _, err := Walk(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("expected an error for a missing root")
	}
}

func TestWalkFileRoot(t *testing.T) {
	file := filepath.Join(t.TempDir(), "main.c")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Walk(file); err == nil {
		t.Error("expected an error when root is a file")
	}
}
