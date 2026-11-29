package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/andremaciel/function-finder/internal/callers"
	"github.com/andremaciel/function-finder/internal/history"
	"github.com/andremaciel/function-finder/internal/index"
	"github.com/andremaciel/function-finder/internal/lang/python"
	"github.com/andremaciel/function-finder/internal/model"
)

// printList prints one line per symbol; used for the full listing and for
// ambiguous queries.
func printList(w io.Writer, syms []model.Symbol) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, s := range syms {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", s.Qualified, s.Lang, where(s))
	}
	tw.Flush()
}

// printSymbol prints a function's definition and its references grouped by
// kind. With exactOnly, name-only matches are left out.
func printSymbol(w io.Writer, ix *index.Index, s model.Symbol, exactOnly bool) {
	fmt.Fprintf(w, "%s  (%s)  %s\n", s.Qualified, s.Lang, where(s))
	for _, d := range ix.Declarations(s) {
		fmt.Fprintf(w, "  declared at %s:%d\n", d.Loc.Path, d.Loc.Line)
	}
	for _, d := range s.Decorators {
		fmt.Fprintf(w, "  decorated with @%s\n", d)
	}

	var refs []model.Ref
	possible := 0
	for _, r := range ix.Refs(s) {
		if r.Confidence == model.Possible {
			if exactOnly {
				continue
			}
			possible++
		}
		refs = append(refs, r)
	}

	fmt.Fprintf(w, "\nReferences: %d", len(refs))
	if possible > 0 {
		fmt.Fprintf(w, " (%d possible, marked ?)", possible)
	}
	fmt.Fprintln(w)
	if len(refs) == 0 {
		return
	}

	// Group by kind, kinds in order of first appearance, so the output
	// reads top to bottom like the code.
	var kinds []model.RefKind
	byKind := map[model.RefKind][]model.Ref{}
	for _, r := range refs {
		if byKind[r.Kind] == nil {
			kinds = append(kinds, r.Kind)
		}
		byKind[r.Kind] = append(byKind[r.Kind], r)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, k := range kinds {
		fmt.Fprintf(tw, "\n  %s\n", k)
		for _, r := range byKind[k] {
			mark := " "
			if r.Confidence == model.Possible {
				mark = "?"
			}
			detail := ""
			if r.Detail != "" {
				detail = "[" + r.Detail + "]"
			}
			fmt.Fprintf(tw, "  %s %s:%d\t%s\t%s\t%s\n",
				mark, r.Loc.Path, r.Loc.Line, enclosing(s.Lang, r.Enclosing), detail, r.Snippet)
		}
	}
	tw.Flush()
}

func where(s model.Symbol) string {
	return fmt.Sprintf("%s:%d-%d", s.Loc.Path, s.Loc.Line, s.EndLine)
}

// enclosing describes where a reference sits, naming module-level code
// explicitly instead of showing an empty column.
func enclosing(lang model.Lang, fn string) string {
	switch {
	case fn == python.MainGuard && lang == model.Python:
		return `in if __name__ == "__main__"`
	case fn == "" && lang == model.Python:
		return "at module level"
	case fn == "":
		return "at file scope"
	}
	return "in " + fn
}

// printCallers draws the caller tree under the function's details:
//
//	├─ app.handlers.start  ← callback argument [threading.Thread(target=)] app/handlers.py:17, +1 more
//	│  └─ main.main  ← call main.py:6
//
// ● marks an entry point, ? a caller matched by name only.
func printCallers(w io.Writer, root *callers.Node, depth int) {
	fmt.Fprintf(w, "\nCallers (up to %d levels)\n", depth)
	if root.Entry != "" {
		fmt.Fprintf(w, "  ● %s\n", root.Entry)
	}
	if root.Stop != "" {
		fmt.Fprintf(w, "  (%s)\n", root.Stop)
	}

	var walk func(n *callers.Node, prefix string, last bool)
	walk = func(n *callers.Node, prefix string, last bool) {
		branch, indent := "├─ ", "│  "
		if last {
			branch, indent = "└─ ", "   "
		}
		mark := ""
		if n.Possible() {
			mark = "? "
		}
		fmt.Fprintf(w, "%s%s%s%s  ← %s", prefix, branch, mark, n.Name(), edges(n.Refs))
		if n.Entry != "" {
			fmt.Fprintf(w, "  ● %s", n.Entry)
		}
		if n.Stop != "" {
			fmt.Fprintf(w, "  (%s)", n.Stop)
		}
		fmt.Fprintln(w)
		for i, c := range n.Callers {
			walk(c, prefix+indent, i == len(n.Callers)-1)
		}
	}
	for i, c := range root.Callers {
		walk(c, "  ", i == len(root.Callers)-1)
	}
}

// edges summarizes how a caller references the function: the first two
// references in full, then a count, to keep one line per caller.
func edges(refs []model.Ref) string {
	var parts []string
	for _, r := range refs[:min(2, len(refs))] {
		s := string(r.Kind)
		if r.Detail != "" {
			s += " [" + r.Detail + "]"
		}
		parts = append(parts, fmt.Sprintf("%s %s:%d", s, r.Loc.Path, r.Loc.Line))
	}
	if len(refs) > 2 {
		parts = append(parts, fmt.Sprintf("+%d more", len(refs)-2))
	}
	return strings.Join(parts, ", ")
}

// printHistory lists the commits that changed s, newest first, marking the
// one that introduced it. Patches are left to the TUI; they're too long to
// read in a terminal dump.
func printHistory(w io.Writer, root string, s model.Symbol) {
	commits, err := history.Log(root, s.Loc.Path, s.Loc.Line, s.EndLine)
	switch {
	case errors.Is(err, history.ErrNotRepo), errors.Is(err, history.ErrNotCommitted):
		fmt.Fprintf(w, "\nHistory: none (%v)\n", err)
		return
	case err != nil:
		fmt.Fprintf(w, "\nHistory: unavailable: %v\n", err)
		return
	}

	plural := "s"
	if len(commits) == 1 {
		plural = ""
	}
	fmt.Fprintf(w, "\nHistory: %d commit%s\n", len(commits), plural)
	if history.Dirty(root, s.Loc.Path) {
		fmt.Fprintf(w, "  note: %s has uncommitted changes; if lines above the function moved, this history may be for the wrong lines\n", s.Loc.Path)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for i, c := range commits {
		note := ""
		if i == len(commits)-1 {
			note = "(introduced)"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", c.Date, c.Hash[:8], c.Author, c.Subject, note)
	}
	tw.Flush()
}
