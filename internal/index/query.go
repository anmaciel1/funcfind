package index

import (
	"strings"

	"github.com/andremaciel/function-finder/internal/model"
)

// Find returns the definitions matching a user query. Query forms:
//
//	name                  every function with that name
//	Class.method          dotted suffix of a qualified name
//	app.models.User.save  a full qualified name
//	main.c:clamp          a function defined in a file; the file may be a
//	app/models.py:save    path suffix, and the name may be dotted
//
// More than one result means the query is ambiguous; callers should list
// the matches and ask for a more specific query.
func (ix *Index) Find(query string) []model.Symbol {
	file, name, inFile := strings.Cut(query, ":")
	if !inFile {
		name = query
	}
	var out []model.Symbol
	for _, s := range ix.Symbols {
		if inFile && s.Loc.Path != file && !strings.HasSuffix(s.Loc.Path, "/"+file) {
			continue
		}
		if s.Qualified == name || strings.HasSuffix(s.Qualified, "."+name) {
			out = append(out, s)
		}
	}
	return out
}
