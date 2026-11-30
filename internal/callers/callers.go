// Package callers answers "how does execution reach this function?" by
// walking references upward: the functions that reference it, the functions
// that reference those, and so on until an entry point.
//
// Every kind of reference counts as an edge, not only calls. A handler that
// is passed to a router or stored in an ops table is reached through that
// registration, and the edge's kind says so.
//
// Callers can be computed one level at a time (Of), which is what an
// interactive view needs, or as a whole tree to a depth (Tree) for printing.
package callers

import (
	"fmt"
	"path"
	"strings"

	"github.com/andremaciel/function-finder/internal/index"
	"github.com/andremaciel/function-finder/internal/lang/python"
	"github.com/andremaciel/function-finder/internal/model"
)

// Caller is a piece of code that references a function: usually another
// function, but possibly code outside any function, such as a C file-scope
// initializer, Python module-level code or an `if __name__ == "__main__"`
// block.
type Caller struct {
	// Symbol is the calling function, or nil for code outside functions.
	Symbol *model.Symbol
	Lang   model.Lang
	// Path and Scope locate code outside functions: Scope is the reference's
	// Enclosing value ("" or python.MainGuard).
	Path  string
	Scope string
	// Refs are the references from this caller to the function, in file
	// order. One caller can reference a function several times.
	Refs []model.Ref
}

// Name is the caller's display name.
func (c Caller) Name() string {
	switch {
	case c.Symbol != nil:
		return c.Symbol.Qualified
	case c.Scope == python.MainGuard:
		return `if __name__ == "__main__" in ` + c.Path
	case c.Lang == model.Python:
		return "module " + python.ModuleName(c.Path)
	}
	return "file scope of " + c.Path
}

// Possible reports whether every reference from this caller is a name-only
// match, i.e. the caller may not reach the function at all.
func (c Caller) Possible() bool {
	for _, r := range c.Refs {
		if r.Confidence != model.Possible {
			return false
		}
	}
	return len(c.Refs) > 0
}

// Via summarizes how the caller references the function, in one line: the
// first two references in full, then a count.
//
//	callback argument [qsort] main.c:41, +2 more
func (c Caller) Via() string {
	var parts []string
	for _, r := range c.Refs[:min(2, len(c.Refs))] {
		s := string(r.Kind)
		if r.Detail != "" {
			s += " [" + r.Detail + "]"
		}
		parts = append(parts, fmt.Sprintf("%s %s:%d", s, r.Loc.Path, r.Loc.Line))
	}
	if len(c.Refs) > 2 {
		parts = append(parts, fmt.Sprintf("+%d more", len(c.Refs)-2))
	}
	return strings.Join(parts, ", ")
}

// Where describes the code a reference sits in, for display: "in parse",
// or an explicit name for code outside functions rather than a blank.
func Where(lang model.Lang, enclosing string) string {
	switch {
	case enclosing == python.MainGuard && lang == model.Python:
		return `in if __name__ == "__main__"`
	case enclosing == "" && lang == model.Python:
		return "at module level"
	case enclosing == "":
		return "at file scope"
	}
	return "in " + enclosing
}

// Of returns the direct callers of s, in order of their first reference.
// With exactOnly, name-only matches are ignored.
func Of(ix *index.Index, s model.Symbol, exactOnly bool) []Caller {
	var out []Caller
	seen := map[string]int{} // caller key → position in out
	for _, r := range ix.Refs(s) {
		if exactOnly && r.Confidence == model.Possible {
			continue
		}
		c := Caller{Symbol: ix.Containing(r), Lang: s.Lang, Path: r.Loc.Path, Scope: r.Enclosing}
		key := r.Loc.Path + "\x00" + r.Enclosing
		if c.Symbol != nil {
			key = index.ID(*c.Symbol)
		}
		if i, ok := seen[key]; ok {
			out[i].Refs = append(out[i].Refs, r)
			continue
		}
		c.Refs = []model.Ref{r}
		seen[key] = len(out)
		out = append(out, c)
	}
	return out
}

// Entry describes why c is a place where execution can start, or returns ""
// if it isn't one. These are where a caller chain is expected to end.
func Entry(c Caller) string {
	if c.Symbol == nil {
		switch {
		case c.Scope == python.MainGuard:
			return "script entry point"
		case c.Lang == model.Python:
			return "runs when " + python.ModuleName(c.Path) + " is imported"
		}
		// A function stored in a file-scope table is called through that
		// table; following the table's own uses needs data-flow analysis.
		return "stored in file-scope data, called through it"
	}

	s := c.Symbol
	switch s.Lang {
	case model.C:
		if s.Name == "main" {
			return "program entry point"
		}
	case model.Python:
		if strings.HasPrefix(s.Name, "test") && isTestFile(s.Loc.Path) {
			return "test"
		}
		for _, d := range s.Decorators {
			if registers(d) {
				return "decorated with @" + d + ", may be called by a framework"
			}
		}
	}
	return ""
}

// isTestFile matches pytest's default file patterns, which unittest
// projects almost always follow too.
func isTestFile(p string) bool {
	base := path.Base(p)
	return strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py")
}

// registers reports whether a decorator might hand the function to someone
// else to call (a router, a CLI, a task queue). Decorators that only change
// how a method behaves are excluded.
func registers(decorator string) bool {
	name, _, _ := strings.Cut(decorator, "(")
	switch name {
	case "property", "staticmethod", "classmethod", "abstractmethod", "abc.abstractmethod",
		"cached_property", "functools.cached_property", "wraps", "functools.wraps",
		"cache", "functools.cache", "lru_cache", "functools.lru_cache",
		"override", "typing.override", "dataclass", "dataclasses.dataclass":
		return false
	}
	// @name.setter and friends belong to a property.
	return !strings.HasSuffix(name, ".setter") && !strings.HasSuffix(name, ".getter") &&
		!strings.HasSuffix(name, ".deleter")
}

// Node is one caller in a Tree.
type Node struct {
	Caller
	// Callers are the callers of this node's function.
	Callers []*Node
	// Entry is Entry(Caller), set on every node so it can be shown even
	// when the chain carries on past it.
	Entry string
	// Stop says why the tree doesn't continue above this node when it
	// otherwise would: "recursive", "shown above", "depth limit", or
	// "no callers found" for a function that is neither called nor an
	// entry point (called from outside the project, through a macro, or dead).
	Stop string
}

// Tree builds the caller tree of s up to depth levels. The root is s itself.
//
// Each function is expanded once; later appearances are marked "shown
// above". Without that, a function reached from many places would repeat
// its whole subtree, and real projects would print thousands of lines.
func Tree(ix *index.Index, s model.Symbol, depth int, exactOnly bool) *Node {
	root := &Node{Caller: Caller{Symbol: &s, Lang: s.Lang, Path: s.Loc.Path}}
	t := treeBuilder{ix: ix, exactOnly: exactOnly, onPath: map[string]bool{}, expanded: map[string]bool{}}
	t.expand(root, depth)
	return root
}

type treeBuilder struct {
	ix        *index.Index
	exactOnly bool
	onPath    map[string]bool // functions between the root and the current node
	expanded  map[string]bool // functions whose callers are already in the tree
}

func (t *treeBuilder) expand(n *Node, depth int) {
	n.Entry = Entry(n.Caller)
	if n.Symbol == nil {
		return // code outside functions has no callers
	}
	id := index.ID(*n.Symbol)
	switch {
	case t.onPath[id]:
		n.Stop = "recursive"
		return
	case t.expanded[id]:
		n.Stop = "shown above"
		return
	}

	callers := Of(t.ix, *n.Symbol, t.exactOnly)
	switch {
	case len(callers) == 0:
		if n.Entry == "" {
			n.Stop = "no callers found"
		}
		return
	case depth == 0:
		n.Stop = "depth limit"
		return
	}

	t.onPath[id], t.expanded[id] = true, true
	for _, c := range callers {
		child := &Node{Caller: c}
		n.Callers = append(n.Callers, child)
		t.expand(child, depth-1)
	}
	delete(t.onPath, id)
}
