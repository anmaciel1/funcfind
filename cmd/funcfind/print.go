package main

import (
	"fmt"
	"io"
	"text/tabwriter"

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
