package index

import (
	"strings"

	"github.com/andremaciel/function-finder/internal/lang/python"
	"github.com/andremaciel/function-finder/internal/model"
)

// pyResolver resolves Python references against every definition in the
// project. It approximates Python's runtime name lookup with what the source
// says statically:
//
//   - f()           enclosing function scopes, then the module, then imports
//   - mod.f()       the qualifier is expanded through imports ("h" → "app.handlers")
//   - Class.m()     the same, for a class name
//   - self.m()      the method in the enclosing class or its bases (exact),
//     plus overrides in subclasses (possible: self may be a subclass)
//   - obj.m()       obj's type is unknown: every method named m is possible
type pyResolver struct {
	funcs   map[string][]model.Symbol // qualified name → defs (a property and its setter share one)
	methods map[string][]model.Symbol // bare name → methods of any class
	classes map[string]bool
	bases   map[string][]string // class → resolved project base classes
	subs    map[string][]string // class → direct subclasses
	modules map[string]string   // module name, or unambiguous suffix of one → module name
}

func (ix *Index) resolvePython(files []python.Result) {
	p := &pyResolver{
		funcs:   map[string][]model.Symbol{},
		methods: map[string][]model.Symbol{},
		classes: map[string]bool{},
		bases:   map[string][]string{},
		subs:    map[string][]string{},
		modules: moduleNames(files),
	}
	for _, f := range files {
		for _, c := range f.Classes {
			p.classes[c.Qualified] = true
		}
	}
	for _, f := range files {
		for _, d := range f.Defs {
			p.funcs[d.Qualified] = append(p.funcs[d.Qualified], d)
			if p.classes[parent(d.Qualified)] {
				p.methods[d.Name] = append(p.methods[d.Name], d)
			}
		}
	}
	// Bases can only be resolved once every class is known.
	for _, f := range files {
		for _, c := range f.Classes {
			for _, b := range c.Bases {
				if q := p.class(&f, b); q != "" {
					p.bases[c.Qualified] = append(p.bases[c.Qualified], q)
					p.subs[q] = append(p.subs[q], c.Qualified)
				}
			}
		}
	}

	for _, f := range files {
		for _, r := range f.Refs {
			for _, t := range p.resolve(&f, r) {
				ix.add(t.sym, r.Ref, t.conf)
			}
		}
	}
}

type target struct {
	sym  model.Symbol
	conf model.Confidence
}

func (p *pyResolver) resolve(f *python.Result, r model.RawRef) []target {
	switch {
	case r.Qualifier == "":
		if q := p.lookup(f, r.Enclosing, r.Name); q != "" {
			return all(p.funcs[q], model.Exact)
		}
		return nil
	case (r.Qualifier == "self" || r.Qualifier == "cls") && r.Class != "":
		return p.method(r.Class, r.Name)
	}
	if base, known := p.expand(f, r.Qualifier); known {
		// The qualifier is an imported module or a known class: either the
		// function is there or this isn't a reference to project code
		// (os.path.join, a class attribute that isn't a method).
		return all(p.funcs[base+"."+r.Name], model.Exact)
	}
	return all(p.methods[r.Name], model.Possible)
}

// lookup resolves a bare name used inside enclosing (a qualified function
// name, "" or python.MainGuard for module-level code) and returns the
// qualified name of the function it refers to, or "".
//
// Python's LEGB rule: enclosing function scopes, innermost first, then the
// module. Class bodies are not enclosing scopes for the methods inside them,
// so `def m(self): helper()` does not see a `helper` defined in the class.
func (p *pyResolver) lookup(f *python.Result, enclosing, name string) string {
	if enclosing != "" && enclosing != python.MainGuard {
		for s := enclosing; s != f.Module && s != ""; s = parent(s) {
			if p.classes[s] {
				continue
			}
			if q := s + "." + name; p.funcs[q] != nil {
				return q
			}
		}
	}
	if q := f.Module + "." + name; p.funcs[q] != nil {
		return q
	}
	for _, imp := range f.Imports {
		var q string
		switch {
		case imp.Name == "*":
			q = p.module(imp.Module) + "." + name
		case imp.Local == name && imp.Name != "":
			q = p.module(imp.Module) + "." + imp.Name
		}
		if p.funcs[q] != nil {
			return q
		}
	}
	return ""
}

// expand turns a dotted qualifier into the qualified name it denotes, using
// the file's imports ("h" → "app.handlers", "models.Base" → "app.models.Base")
// or a class defined in the same module. known is false when the qualifier's
// first part isn't something we can name, typically a variable.
func (p *pyResolver) expand(f *python.Result, qualifier string) (expanded string, known bool) {
	// Longest import match wins: with `import app` and `import app.utils`,
	// "app.utils" must come from the second.
	best := -1
	for _, imp := range f.Imports {
		if imp.Name == "*" || len(imp.Local) <= best {
			continue
		}
		if qualifier == imp.Local || strings.HasPrefix(qualifier, imp.Local+".") {
			expanded = p.module(imp.Module)
			if imp.Name != "" {
				expanded += "." + imp.Name
			}
			expanded += qualifier[len(imp.Local):]
			best = len(imp.Local)
		}
	}
	if best >= 0 {
		return expanded, true
	}
	first, rest, _ := strings.Cut(qualifier, ".")
	if q := f.Module + "." + first; p.classes[q] {
		if rest != "" {
			q += "." + rest
		}
		return q, true
	}
	return "", false
}

// class resolves a base-class expression to a project class, or "".
func (p *pyResolver) class(f *python.Result, expr string) string {
	q, known := p.expand(f, expr)
	if !known {
		return ""
	}
	if p.classes[q] {
		return q
	}
	return ""
}

// method resolves self.name / cls.name inside class cls.
func (p *pyResolver) method(cls, name string) []target {
	var out []target
	if def := p.inherited(cls, name, map[string]bool{}); def != "" {
		out = all(p.funcs[def], model.Exact)
	}
	// Code in Base calling self.validate() runs User.validate when self is a
	// User. Overrides are where onboarding surprises live, so list them.
	for _, sub := range p.descendants(cls, map[string]bool{}) {
		out = append(out, all(p.funcs[sub+"."+name], model.Possible)...)
	}
	return out
}

// inherited finds name in cls or its bases, depth-first. That is a
// simplification of Python's MRO that only differs under diamond
// inheritance, where both candidates are plausible anyway.
func (p *pyResolver) inherited(cls, name string, seen map[string]bool) string {
	if seen[cls] {
		return ""
	}
	seen[cls] = true
	if q := cls + "." + name; p.funcs[q] != nil {
		return q
	}
	for _, b := range p.bases[cls] {
		if q := p.inherited(b, name, seen); q != "" {
			return q
		}
	}
	return ""
}

func (p *pyResolver) descendants(cls string, seen map[string]bool) []string {
	var out []string
	for _, s := range p.subs[cls] {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
			out = append(out, p.descendants(s, seen)...)
		}
	}
	return out
}

// module maps an imported module name to a module in the project. With a
// src/ layout the file src/app/models.py is module "src.app.models" but is
// imported as "app.models"; the suffix table bridges that.
func (p *pyResolver) module(name string) string {
	if m, ok := p.modules[name]; ok && m != "" {
		return m
	}
	return name
}

// moduleNames maps every module name to itself, and every dotted suffix of
// one to the module, unless two modules share that suffix.
func moduleNames(files []python.Result) map[string]string {
	m := map[string]string{}
	for _, f := range files {
		m[f.Module] = f.Module
	}
	for _, f := range files {
		parts := strings.Split(f.Module, ".")
		for i := 1; i < len(parts); i++ {
			suffix := strings.Join(parts[i:], ".")
			if prev, ok := m[suffix]; ok && prev != f.Module {
				if prev != suffix { // real modules always keep their own name
					m[suffix] = "" // ambiguous
				}
				continue
			}
			m[suffix] = f.Module
		}
	}
	return m
}

// parent drops the last component of a dotted name.
func parent(q string) string {
	if i := strings.LastIndex(q, "."); i >= 0 {
		return q[:i]
	}
	return ""
}

func all(syms []model.Symbol, conf model.Confidence) []target {
	out := make([]target, len(syms))
	for i, s := range syms {
		out[i] = target{s, conf}
	}
	return out
}
