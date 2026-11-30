// Package python extracts function definitions, classes, imports and
// references from Python source using tree-sitter.
//
// Python names are resolved at runtime, so this package records what the
// source says and leaves the guessing to the index: an import tells the index
// what `h.start()` can mean, a class's bases tell it where `self.save()` may
// be defined. Everything here is per file and purely syntactic.
package python

import (
	"fmt"
	"path"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tsp "github.com/tree-sitter/tree-sitter-python/bindings/go"

	"github.com/anmaciel1/function-finder/internal/model"
)

var language = sitter.NewLanguage(tsp.Language())

// MainGuard is the Enclosing value of references made under
// `if __name__ == "__main__":`, so callers can treat that block as an entry
// point rather than as ordinary module-level code.
const MainGuard = "__main__"

// Import is one name bound by an import statement.
type Import struct {
	// Local is the name the file uses: "h" for `import app.handlers as h`,
	// "app.handlers" for `import app.handlers`, "g" for `from m import f as g`.
	Local string
	// Module is the absolute dotted module; relative imports are resolved
	// against the file's package.
	Module string
	// Name is the imported attribute for `from m import name`, "" for a
	// plain `import m`, and "*" for a wildcard import.
	Name string
}

// Class is a class definition. It is recorded so the index can follow
// self.method() into base classes.
type Class struct {
	Qualified string
	// Bases are the superclass expressions as written, e.g. "Base" or
	// "models.Base"; the index resolves them like any other name.
	Bases []string
}

// Result is everything Analyze extracts from one file.
type Result struct {
	// Module is the file's dotted module name, e.g. "app.models".
	Module  string
	Defs    []model.Symbol
	Refs    []model.RawRef
	Imports []Import
	Classes []Class
}

// Analyze parses one Python file. path must be relative to the project root,
// because the module name, and with it every qualified name, comes from it.
//
// Refs holds every identifier used as a value or callee, most of which are
// variables; the index keeps only those that resolve to a known function.
func Analyze(filePath string, src []byte) Result {
	parser := sitter.NewParser()
	defer parser.Close()
	parser.SetLanguage(language)
	tree := parser.Parse(src, nil)
	defer tree.Close()

	a := &analyzer{
		path:   filePath,
		src:    src,
		lines:  strings.Split(string(src), "\n"),
		isInit: path.Base(filePath) == "__init__.py",
		res:    Result{Module: ModuleName(filePath)},
	}
	a.walk(tree.RootNode(), scope{prefix: a.res.Module})
	return a.res
}

// ModuleName turns a root-relative path into a dotted module name:
// "app/models.py" → "app.models", "app/__init__.py" → "app".
//
// Projects with a src/ layout get "src.app.models"; the index matches
// imports against module-name suffixes to cover that case.
func ModuleName(filePath string) string {
	p := strings.TrimSuffix(filePath, ".py")
	p = strings.TrimSuffix(p, "/__init__")
	return strings.ReplaceAll(p, "/", ".")
}

type analyzer struct {
	path   string
	src    []byte
	lines  []string
	isInit bool
	res    Result
}

// scope is the lexical context while walking.
type scope struct {
	prefix    string // qualified name of the innermost module, class or function
	enclosing string // innermost function, "" at module or class level
	class     string // innermost class, so self.x() can be tied to it
}

func (a *analyzer) walk(n *sitter.Node, s scope) {
	switch n.Kind() {
	case "function_definition":
		name := a.text(n.ChildByFieldName("name"))
		q := s.prefix + "." + name
		a.res.Defs = append(a.res.Defs, a.symbol(n, name, q))
		s.prefix, s.enclosing = q, q
	case "class_definition":
		q := s.prefix + "." + a.text(n.ChildByFieldName("name"))
		a.res.Classes = append(a.res.Classes, Class{Qualified: q, Bases: a.bases(n)})
		s.prefix, s.class = q, q
	case "import_statement", "import_from_statement":
		a.imports(n)
		return
	case "if_statement":
		if s.enclosing == "" && a.isMainGuard(n.ChildByFieldName("condition")) {
			body := s
			body.enclosing = MainGuard
			a.walk(n.ChildByFieldName("consequence"), body)
			for _, alt := range fieldChildren(n, "alternative") {
				a.walk(&alt, s)
			}
			return
		}
	case "identifier":
		a.reference(n, s)
		return
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		a.walk(n.NamedChild(i), s)
	}
}

func (a *analyzer) symbol(n *sitter.Node, name, qualified string) model.Symbol {
	sym := model.Symbol{
		Lang:      model.Python,
		Name:      name,
		Qualified: qualified,
		Loc:       a.loc(n),
		EndLine:   int(n.EndPosition().Row) + 1,
	}
	// Decorators are siblings of the def, inside a decorated_definition.
	if p := n.Parent(); p != nil && p.Kind() == "decorated_definition" {
		for i := uint(0); i < p.NamedChildCount(); i++ {
			if d := p.NamedChild(i); d.Kind() == "decorator" {
				sym.Decorators = append(sym.Decorators, strings.TrimPrefix(a.text(d), "@"))
			}
		}
	}
	return sym
}

func (a *analyzer) bases(class *sitter.Node) []string {
	args := class.ChildByFieldName("superclasses")
	if args == nil {
		return nil
	}
	var bases []string
	for i := uint(0); i < args.NamedChildCount(); i++ {
		// Skip keyword arguments such as metaclass=ABCMeta.
		if b := args.NamedChild(i); b.Kind() != "keyword_argument" {
			bases = append(bases, a.text(b))
		}
	}
	return bases
}

// reference records identifier n if it is a use. For `obj.name`, the
// reference is to "name" with qualifier "obj", and its context is that of
// the whole attribute expression.
func (a *analyzer) reference(n *sitter.Node, s scope) {
	target, qualifier := n, ""
	if p := n.Parent(); p != nil && p.Kind() == "attribute" && is(p.ChildByFieldName("attribute"), n) {
		target, qualifier = p, a.text(p.ChildByFieldName("object"))
	}
	if !isReference(target) {
		return
	}
	kind, detail := a.classify(target)
	loc := a.loc(n)
	a.res.Refs = append(a.res.Refs, model.RawRef{
		Name:      a.text(n),
		Qualifier: qualifier,
		Class:     s.class,
		Ref: model.Ref{
			Kind:      kind,
			Loc:       loc,
			Enclosing: s.enclosing,
			Detail:    detail,
			Snippet:   strings.TrimSpace(a.lines[loc.Line-1]),
		},
	})
}

// bindingParents are node kinds whose identifiers are always names being
// bound (parameters, unpacking targets, global declarations), never uses.
var bindingParents = map[string]bool{
	"parameters":               true,
	"lambda_parameters":        true,
	"typed_parameter":          true,
	"list_splat_pattern":       true,
	"dictionary_splat_pattern": true,
	"pattern_list":             true,
	"tuple_pattern":            true,
	"as_pattern_target":        true,
	"global_statement":         true,
	"nonlocal_statement":       true,
}

// isReference reports whether n (an identifier or attribute) is a use rather
// than a name being bound. `x = ...`, `for x in`, `def x`, `f(x=...)` and
// parameters all bind; `self.x = ...` binds an attribute. Import statements
// never reach here: walk handles them separately.
func isReference(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil || bindingParents[p.Kind()] {
		return false
	}
	for _, field := range []string{"name", "left"} {
		if is(p.ChildByFieldName(field), n) {
			return false
		}
	}
	return true
}

// classify decides how n is used from its nearest meaningful ancestor.
// Parentheses are looked through: `(f)()` is a call.
func (a *analyzer) classify(n *sitter.Node) (model.RefKind, string) {
	child, p := n, n.Parent()
	for p != nil && p.Kind() == "parenthesized_expression" {
		child, p = p, p.Parent()
	}
	if p == nil {
		return model.Value, ""
	}

	switch p.Kind() {
	case "call":
		if is(p.ChildByFieldName("function"), child) {
			// @route("/x") calls route to build the decorator; for someone
			// tracing route, "decorator" says more than "call".
			if gp := p.Parent(); gp != nil && gp.Kind() == "decorator" {
				return model.Decorator, ""
			}
			return model.Call, ""
		}
	case "decorator":
		return model.Decorator, ""
	case "argument_list":
		if call := p.Parent(); call != nil && call.Kind() == "call" {
			return model.Callback, a.text(call.ChildByFieldName("function"))
		}
	case "keyword_argument":
		// threading.Thread(target=f): the keyword says what f is for.
		if args := p.Parent(); args != nil && is(p.ChildByFieldName("value"), child) &&
			args.Parent() != nil && args.Parent().Kind() == "call" {
			call := args.Parent()
			return model.Callback, fmt.Sprintf("%s(%s=)",
				a.text(call.ChildByFieldName("function")), a.text(p.ChildByFieldName("name")))
		}
	case "assignment":
		if is(p.ChildByFieldName("right"), child) {
			return model.Assigned, a.text(p.ChildByFieldName("left"))
		}
	case "return_statement":
		return model.Returned, ""
	case "list", "tuple", "set":
		return model.Collection, ""
	case "pair":
		if is(p.ChildByFieldName("value"), child) {
			return model.Collection, ""
		}
	}
	return model.Value, ""
}

func (a *analyzer) imports(n *sitter.Node) {
	from, isFrom := "", n.Kind() == "import_from_statement"
	if isFrom {
		m := n.ChildByFieldName("module_name")
		from = a.text(m)
		if m.Kind() == "relative_import" {
			from = a.absolute(m)
		}
		// The wildcard isn't in the "name" field.
		for i := uint(0); i < n.NamedChildCount(); i++ {
			if n.NamedChild(i).Kind() == "wildcard_import" {
				a.res.Imports = append(a.res.Imports, Import{Local: "*", Module: from, Name: "*"})
			}
		}
	}

	for _, name := range fieldChildren(n, "name") {
		imported, local := a.text(&name), a.text(&name)
		if name.Kind() == "aliased_import" {
			imported = a.text(name.ChildByFieldName("name"))
			local = a.text(name.ChildByFieldName("alias"))
		}
		if !isFrom {
			a.res.Imports = append(a.res.Imports, Import{Local: local, Module: imported})
		} else {
			a.res.Imports = append(a.res.Imports, Import{Local: local, Module: from, Name: imported})
		}
	}
}

// absolute resolves a relative import ("..utils") against this file's
// package. One dot is the current package; each extra dot goes up one level.
func (a *analyzer) absolute(rel *sitter.Node) string {
	pkg := strings.Split(a.res.Module, ".")
	if !a.isInit { // a module's package is its parent; __init__.py *is* the package
		pkg = pkg[:len(pkg)-1]
	}
	dots, name := 0, ""
	for i := uint(0); i < rel.NamedChildCount(); i++ {
		switch c := rel.NamedChild(i); c.Kind() {
		case "import_prefix":
			dots = len(a.text(c))
		case "dotted_name":
			name = a.text(c)
		}
	}
	up := min(dots-1, len(pkg)) // too many dots is an import error in Python; clamp
	parts := pkg[:len(pkg)-up]
	if name != "" {
		parts = append(parts, name)
	}
	return strings.Join(parts, ".")
}

// isMainGuard matches `__name__ == "__main__"` in either quote style and
// operand order.
func (a *analyzer) isMainGuard(cond *sitter.Node) bool {
	t := strings.NewReplacer(" ", "", "'", `"`).Replace(a.text(cond))
	return t == `__name__=="__main__"` || t == `"__main__"==__name__`
}

func (a *analyzer) loc(n *sitter.Node) model.Location {
	p := n.StartPosition()
	return model.Location{Path: a.path, Line: int(p.Row) + 1, Col: int(p.Column) + 1}
}

func (a *analyzer) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(a.src)
}

// fieldChildren returns all children of n in the given field.
func fieldChildren(n *sitter.Node, field string) []sitter.Node {
	cursor := n.Walk()
	defer cursor.Close()
	return n.ChildrenByFieldName(field, cursor)
}

// is reports whether a and b are the same node; either may be nil.
func is(a, b *sitter.Node) bool {
	return a != nil && b != nil && a.Id() == b.Id()
}
