// Package scan finds the source files funcfind should analyze under a root
// directory, skipping version control, virtualenvs and build output.
package scan

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/anmaciel1/function-finder/internal/model"
	"github.com/anmaciel1/function-finder/internal/safetext"
)

// File is a source file found by Walk.
type File struct {
	// Path is relative to the root passed to Walk.
	Path string
	Lang model.Lang
}

// skipDirs are directory names that never hold project source worth indexing.
// Vendored virtualenvs in particular can be larger than the project itself.
var skipDirs = map[string]bool{
	".git":         true,
	".venv":        true,
	"venv":         true,
	"__pycache__":  true,
	"build":        true,
	"node_modules": true,
}

var langByExt = map[string]model.Lang{
	".c":  model.C,
	".h":  model.C,
	".py": model.Python,
}

// Walk returns every C and Python file under root, sorted by path so results
// are stable between runs.
//
// root must be a directory: references to a function usually live in other
// files, so analyzing a single file would give a misleadingly short answer.
// Narrowing to one file is done with the query instead ("main.c:clamp").
func Walk(root string) ([]File, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is a file; pass the project directory instead, "+
			"and use a query like %s:<function> to pick a function defined in it",
			root, filepath.Base(root))
	}

	var files []File
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		lang, ok := langByExt[filepath.Ext(path)]
		if !ok {
			return nil
		}
		// A name with control characters could inject terminal escapes when
		// printed, and can't be cleaned without losing the path to the file.
		// No real source file is named that way, so leave it out.
		if safetext.HasControl(path) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, File{Path: filepath.ToSlash(rel), Lang: lang})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, err
}
