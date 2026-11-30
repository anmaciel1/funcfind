package tui

import (
	"strings"

	"github.com/andremaciel/function-finder/internal/callers"
	"github.com/andremaciel/function-finder/internal/index"
	"github.com/andremaciel/function-finder/internal/model"
)

// callerTree is the Callers tab: the same upward tree as --print, but each
// level is loaded only when the user expands it. A widely used helper can
// have thousands of transitive callers; nobody reads them all, so we never
// compute them all.
type callerTree struct {
	ix      *index.Index
	exact   bool
	subject string // ID of the function whose callers are shown
	roots   []*cnode
}

// cnode is one caller in the tree.
type cnode struct {
	callers.Caller
	entry     string
	parent    *cnode
	depth     int
	children  []*cnode
	loaded    bool // children have been looked up (there may be none)
	open      bool
	recursive bool // the caller is already on the path to the root
}

func newCallerTree(ix *index.Index, sym model.Symbol, exact bool) *callerTree {
	t := &callerTree{ix: ix, exact: exact, subject: index.ID(sym)}
	t.roots = t.load(sym, nil)
	return t
}

func (t *callerTree) load(sym model.Symbol, parent *cnode) []*cnode {
	depth := 0
	if parent != nil {
		depth = parent.depth + 1
	}
	var out []*cnode
	for _, c := range callers.Of(t.ix, sym, t.exact) {
		n := &cnode{Caller: c, entry: callers.Entry(c), parent: parent, depth: depth}
		n.recursive = c.Symbol != nil && t.onPath(index.ID(*c.Symbol), parent)
		out = append(out, n)
	}
	return out
}

// onPath reports whether the function id is the tree's subject or one of
// the nodes from parent up to the root, i.e. expanding it would loop.
func (t *callerTree) onPath(id string, parent *cnode) bool {
	if id == t.subject {
		return true
	}
	for p := parent; p != nil; p = p.parent {
		if p.Symbol != nil && index.ID(*p.Symbol) == id {
			return true
		}
	}
	return false
}

// expandable reports whether n can be opened: it must be a function (code
// outside functions has no callers) that isn't a repeat of one above it.
func (n *cnode) expandable() bool {
	return n.Symbol != nil && !n.recursive && !(n.loaded && len(n.children) == 0)
}

func (t *callerTree) expand(n *cnode) {
	if n.Symbol == nil || n.recursive {
		return
	}
	if !n.loaded {
		n.children = t.load(*n.Symbol, n)
		n.loaded = true
	}
	n.open = len(n.children) > 0
}

// visible flattens the open part of the tree into display order.
func (t *callerTree) visible() []*cnode {
	var out []*cnode
	var walk func([]*cnode)
	walk = func(ns []*cnode) {
		for _, n := range ns {
			out = append(out, n)
			if n.open {
				walk(n.children)
			}
		}
	}
	walk(t.roots)
	return out
}

func (n *cnode) row() string {
	icon := "  "
	switch {
	case n.open:
		icon = "▾ "
	case n.expandable():
		icon = "▸ "
	}
	var b strings.Builder
	b.WriteString(strings.Repeat("  ", n.depth) + icon)
	if n.Possible() {
		b.WriteString(possibleStyle.Render("? "))
	}
	b.WriteString(n.Name() + "  " + faintStyle.Render("← "+n.Via()))
	if n.entry != "" {
		b.WriteString("  " + entryStyle.Render("● "+n.entry))
	}
	switch {
	case n.recursive:
		b.WriteString(faintStyle.Render("  (recursive)"))
	case n.loaded && len(n.children) == 0 && n.entry == "":
		b.WriteString(faintStyle.Render("  (no callers found)"))
	}
	return b.String()
}
