// Package index joins the per-file output of the language analyzers into a
// project-wide view: every function definition, and every reference resolved
// to the definition(s) it can mean.
//
// Analyzers report every identifier they see because one file can't tell a
// function from a variable. This is where those names are matched against
// the project's definitions, and where anything that doesn't resolve (local
// variables, builtins, library calls) is dropped.
//
// Each resolved reference carries a confidence. Exact means scope rules or
// imports pin the reference to one definition. Possible means it can only be
// matched by name: obj.save() with obj's type unknown, or a C function
// defined in several files that only the build system can choose between.
package index

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/anmaciel1/function-finder/internal/lang/c"
	"github.com/anmaciel1/function-finder/internal/lang/python"
	"github.com/anmaciel1/function-finder/internal/model"
	"github.com/anmaciel1/function-finder/internal/safetext"
	"github.com/anmaciel1/function-finder/internal/scan"
)

// Index is the resolved view of a project.
type Index struct {
	// Symbols are the function definitions, sorted by qualified name, then path.
	Symbols []model.Symbol
	// Skipped lists files whose analysis failed. They are left out rather
	// than failing the whole run, so one odd file in a large codebase
	// doesn't make the tool unusable.
	Skipped []string
	// decls are C prototypes, kept apart so a function isn't listed twice.
	decls  []model.Symbol
	refs   map[string][]model.Ref
	byPath map[string][]model.Symbol
}

// ID identifies a symbol across the index. Qualified names alone can repeat:
// a static C function in two files, or a Python property and its setter.
func ID(s model.Symbol) string {
	return fmt.Sprintf("%s:%s:%s:%d", s.Lang, s.Loc.Path, s.Qualified, s.Loc.Line)
}

// Build reads and analyzes files (as returned by scan.Walk under root) and
// resolves every reference. Files are read one at a time; analysis is fast
// enough that parallelism can wait until a real project shows it's needed.
func Build(root string, files []scan.File) (*Index, error) {
	ix := &Index{refs: map[string][]model.Ref{}}
	var cDefs []model.Symbol
	var cRefs []model.RawRef
	var pyFiles []python.Result

	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil {
			return nil, err
		}
		// Every name, snippet and decorator shown later is cut from src.
		safetext.Bytes(src)
		ok := safely(func() {
			switch f.Lang {
			case model.C:
				defs, refs := c.Analyze(f.Path, src)
				for _, d := range defs {
					if d.Declaration {
						ix.decls = append(ix.decls, d)
					} else {
						cDefs = append(cDefs, d)
					}
				}
				cRefs = append(cRefs, refs...)
			case model.Python:
				pyFiles = append(pyFiles, python.Analyze(f.Path, src))
			}
		})
		if !ok {
			ix.Skipped = append(ix.Skipped, f.Path)
		}
	}

	ix.Symbols = cDefs
	for _, f := range pyFiles {
		ix.Symbols = append(ix.Symbols, f.Defs...)
	}
	ix.resolveC(cDefs, cRefs)
	ix.resolvePython(pyFiles)

	slices.SortFunc(ix.Symbols, func(a, b model.Symbol) int {
		return cmp.Or(cmp.Compare(a.Qualified, b.Qualified), cmp.Compare(a.Loc.Path, b.Loc.Path))
	})
	ix.byPath = map[string][]model.Symbol{}
	for _, s := range ix.Symbols {
		ix.byPath[s.Loc.Path] = append(ix.byPath[s.Loc.Path], s)
	}
	for _, refs := range ix.refs {
		slices.SortFunc(refs, func(a, b model.Ref) int {
			return cmp.Or(cmp.Compare(a.Loc.Path, b.Loc.Path),
				cmp.Compare(a.Loc.Line, b.Loc.Line), cmp.Compare(a.Loc.Col, b.Loc.Col))
		})
	}
	return ix, nil
}

// safely runs fn and reports whether it finished without panicking. An
// analyzer panic means a bug on syntax we haven't seen; it shouldn't cost
// the user every other file. fn only appends to slices after its analyzer
// returns, so a panic leaves nothing half-added.
func safely(fn func()) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	fn()
	return true
}

// Refs returns the references to s in file and line order.
func (ix *Index) Refs(s model.Symbol) []model.Ref {
	return ix.refs[ID(s)]
}

// Declarations returns the C prototypes of s: those in any file for a global
// function, only those in its own file for a static one.
func (ix *Index) Declarations(s model.Symbol) []model.Symbol {
	var out []model.Symbol
	for _, d := range ix.decls {
		if d.Name == s.Name && (!s.Static || d.Loc.Path == s.Loc.Path) {
			out = append(out, d)
		}
	}
	return out
}

// Containing returns the function definition that reference r sits in, or
// nil for code outside any function (C file scope, Python module level or
// __main__ block). Enclosing alone isn't enough: a Python property and its
// setter share a qualified name, so the line range picks the right one.
func (ix *Index) Containing(r model.Ref) *model.Symbol {
	for _, s := range ix.byPath[r.Loc.Path] {
		if s.Qualified == r.Enclosing && s.Loc.Line <= r.Loc.Line && r.Loc.Line <= s.EndLine {
			return &s
		}
	}
	return nil
}

func (ix *Index) add(to model.Symbol, ref model.Ref, conf model.Confidence) {
	ref.Confidence = conf
	id := ID(to)
	ix.refs[id] = append(ix.refs[id], ref)
}
