package index

import (
	"path"

	"github.com/andremaciel/function-finder/internal/model"
)

// resolveC links C references to definitions.
//
// C has a single global namespace for functions plus per-file statics. A
// name means, in order:
//  1. a static function defined in the same file;
//  2. a global function: exact if there is one definition, possible if there
//     are several (per-platform files, test doubles), since only the build
//     decides which one is linked;
//  3. a static function defined in a header. `static inline` helpers in
//     headers are copied into every file that includes them, so they are
//     visible far from where they are defined. We don't follow #include, so
//     this is exact only when one header defines the name.
//
// Local variables that share a function's name are not detected and will
// show up as references; it's rare enough to accept.
func (ix *Index) resolveC(defs []model.Symbol, refs []model.RawRef) {
	type fileName struct{ path, name string }
	statics := map[fileName]model.Symbol{}
	globals := map[string][]model.Symbol{}
	headerStatics := map[string][]model.Symbol{}
	for _, d := range defs {
		switch {
		case !d.Static:
			globals[d.Name] = append(globals[d.Name], d)
		case path.Ext(d.Loc.Path) == ".h":
			headerStatics[d.Name] = append(headerStatics[d.Name], d)
			// A header's own uses of the function resolve like any file's.
			statics[fileName{d.Loc.Path, d.Name}] = d
		default:
			statics[fileName{d.Loc.Path, d.Name}] = d
		}
	}

	for _, r := range refs {
		if d, ok := statics[fileName{r.Loc.Path, r.Name}]; ok {
			ix.add(d, r.Ref, model.Exact)
			continue
		}
		targets := globals[r.Name]
		if len(targets) == 0 {
			targets = headerStatics[r.Name]
		}
		conf := model.Exact
		if len(targets) > 1 {
			conf = model.Possible
		}
		for _, d := range targets {
			ix.add(d, r.Ref, conf)
		}
	}
}
