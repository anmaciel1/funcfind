// Package c extracts function definitions, prototypes and references from C
// source using tree-sitter.
//
// It works on the unpreprocessed source, which is what lets funcfind run on
// code that doesn't build on this machine, and also why macro bodies are
// opaque: a macro's replacement text is not parsed as C.
//
// Analysis is per file and purely syntactic. Which function a name refers to
// (static vs global, duplicate definitions) is decided later by the index.
package c

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tsc "github.com/tree-sitter/tree-sitter-c/bindings/go"

	"github.com/anmaciel1/function-finder/internal/model"
)

var language = sitter.NewLanguage(tsc.Language())

// Analyze parses one C source or header file. path is recorded in every
// returned location and should be relative to the scan root.
//
// defs holds function definitions and prototype declarations. refs holds
// every identifier used as a value or callee, most of which are variables;
// the index keeps only those that name a known function.
func Analyze(path string, src []byte) (defs []model.Symbol, refs []model.RawRef) {
	parser := sitter.NewParser()
	defer parser.Close()
	parser.SetLanguage(language)
	tree := parser.Parse(src, nil)
	defer tree.Close()

	a := &analyzer{path: path, src: src, lines: strings.Split(string(src), "\n")}
	a.walk(tree.RootNode(), "")
	return a.defs, a.refs
}

type analyzer struct {
	path  string
	src   []byte
	lines []string
	defs  []model.Symbol
	refs  []model.RawRef
}

// walk visits n and its descendants. enclosing is the name of the function
// whose body we are in, or "" at file scope.
func (a *analyzer) walk(n *sitter.Node, enclosing string) {
	switch n.Kind() {
	case "function_definition":
		if name := declName(n.ChildByFieldName("declarator"), a.src); name != "" {
			a.defs = append(a.defs, a.symbol(n, name, false))
			enclosing = name
		}
	case "declaration":
		a.prototypes(n)
	case "identifier":
		if isReference(n) {
			a.reference(n, enclosing)
		}
		return
	case "preproc_def", "preproc_function_def":
		// The macro's name is an identifier but not a reference, and its body
		// is unparsed text. Nothing to see inside.
		return
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		a.walk(n.NamedChild(i), enclosing)
	}
}

// prototypes records each function declared by a declaration statement.
// `char *dup(const char *), *upper(char *);` declares two.
func (a *analyzer) prototypes(n *sitter.Node) {
	cursor := n.Walk()
	defer cursor.Close()
	for _, d := range n.ChildrenByFieldName("declarator", cursor) {
		if name := protoName(&d, a.src); name != "" {
			a.defs = append(a.defs, a.symbol(n, name, true))
		}
	}
}

func (a *analyzer) symbol(n *sitter.Node, name string, decl bool) model.Symbol {
	return model.Symbol{
		Lang:        model.C,
		Name:        name,
		Qualified:   name,
		Loc:         a.loc(n),
		EndLine:     int(n.EndPosition().Row) + 1,
		Static:      hasStorageClass(n, "static", a.src),
		Declaration: decl,
	}
}

func (a *analyzer) reference(n *sitter.Node, enclosing string) {
	kind, detail := classify(n, a.src)
	loc := a.loc(n)
	a.refs = append(a.refs, model.RawRef{
		Name: n.Utf8Text(a.src),
		Ref: model.Ref{
			Kind:      kind,
			Loc:       loc,
			Enclosing: enclosing,
			Detail:    detail,
			Snippet:   strings.TrimSpace(a.lines[loc.Line-1]),
		},
	})
}

func (a *analyzer) loc(n *sitter.Node) model.Location {
	p := n.StartPosition()
	return model.Location{Path: a.path, Line: int(p.Row) + 1, Col: int(p.Column) + 1}
}

// isReference reports whether an identifier is a use rather than the name
// being declared. Declared names sit in a "declarator" field (variables,
// parameters, functions) or a "name" field (enumerators, macros).
func isReference(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	for _, field := range []string{"declarator", "name"} {
		if c := p.ChildByFieldName(field); c != nil && c.Id() == n.Id() {
			return false
		}
	}
	return true
}

// classify decides how the identifier n is used, from the nearest ancestor
// that says something about it. `&f` and `(f)` are looked through, so
// `qsort(.., &cmp)` is a callback just like `qsort(.., cmp)`.
func classify(n *sitter.Node, src []byte) (model.RefKind, string) {
	child, addrOf := n, false
	p := n.Parent()
	for p != nil && (p.Kind() == "parenthesized_expression" ||
		p.Kind() == "pointer_expression" && p.ChildByFieldName("operator").Kind() == "&") {
		addrOf = addrOf || p.Kind() == "pointer_expression"
		child, p = p, p.Parent()
	}
	if p == nil {
		return model.Pointer, ""
	}

	switch p.Kind() {
	case "call_expression":
		if is(p.ChildByFieldName("function"), child) && !addrOf {
			return model.Call, ""
		}
	case "argument_list":
		// Argument lists also appear in __attribute__((...)); only a
		// call's arguments make a callback.
		if call := p.Parent(); call != nil && call.Kind() == "call_expression" {
			return model.Callback, text(call.ChildByFieldName("function"), src)
		}
	case "initializer_pair":
		return model.Initializer, text(p.ChildByFieldName("designator"), src)
	case "initializer_list":
		return model.Initializer, ""
	case "init_declarator":
		return model.Assigned, declName(p.ChildByFieldName("declarator"), src)
	case "assignment_expression":
		if is(p.ChildByFieldName("right"), child) {
			return model.Assigned, text(p.ChildByFieldName("left"), src)
		}
	case "return_statement":
		return model.Returned, ""
	}
	return model.Pointer, ""
}

// declName digs the identifier out of a declarator, through any pointer,
// array, function or parenthesized wrappers: `*(*name)(int)` → "name".
func declName(d *sitter.Node, src []byte) string {
	for d != nil {
		switch d.Kind() {
		case "identifier":
			return d.Utf8Text(src)
		case "parenthesized_declarator":
			// The grammar gives the inner declarator no field name here.
			d = d.NamedChild(0)
		default:
			d = d.ChildByFieldName("declarator")
		}
	}
	return ""
}

// protoName returns the function name if declarator d declares a function,
// or "" if it declares a variable. Pointers in the return type are skipped
// (`char *f(void)`), but a function declarator wrapping a parenthesized
// declarator is a function pointer variable (`int (*f)(void)`), not a function.
func protoName(d *sitter.Node, src []byte) string {
	for d != nil && d.Kind() == "pointer_declarator" {
		d = d.ChildByFieldName("declarator")
	}
	if d == nil || d.Kind() != "function_declarator" {
		return ""
	}
	if name := d.ChildByFieldName("declarator"); name.Kind() == "identifier" {
		return name.Utf8Text(src)
	}
	return ""
}

func hasStorageClass(n *sitter.Node, class string, src []byte) bool {
	for i := uint(0); i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if c.Kind() == "storage_class_specifier" && c.Utf8Text(src) == class {
			return true
		}
	}
	return false
}

// text returns n's source, or "" if n is nil. Real code contains shapes the
// sample doesn't, so a field we expect can be missing.
func text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(src)
}

// is reports whether a and b are the same node; either may be nil.
func is(a, b *sitter.Node) bool {
	return a != nil && b != nil && a.Id() == b.Id()
}
