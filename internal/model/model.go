// Package model holds the types shared by every stage of funcfind:
// scanning, language analysis, indexing and presentation.
//
// It has no logic of its own so that the analyzers, the index and the UI can
// all depend on it without depending on each other.
package model

// Lang is a source language funcfind can analyze.
type Lang string

const (
	C      Lang = "c"
	Python Lang = "python"
)

// Location is a position in a source file. Path is relative to the scanned
// root so that output stays short and git commands can use it directly.
// Line and Col are 1-based, matching what editors and compilers print.
type Location struct {
	Path string
	Line int
	Col  int
}

// Symbol is a function definition (or, in C, a prototype declaration).
type Symbol struct {
	Lang Lang
	// Name is the bare identifier, e.g. "parse".
	Name string
	// Qualified is the name a user would type to pick this symbol out:
	// "pkg.mod.Class.parse" in Python, the bare name in C.
	Qualified string
	Loc       Location
	// EndLine is the last line of the definition; used for git history.
	EndLine int
	// Static marks a C function with internal linkage (visible only in its file).
	Static bool
	// Declaration marks a C prototype rather than a definition.
	Declaration bool
	// Decorators are a Python function's decorators as written, without the
	// "@", e.g. `route("/users")`. They often mean a framework calls it.
	Decorators []string
}

// RefKind says how a function is referenced at a site. Calls are the common
// case; the rest are the ways a function gets reached indirectly, which is
// usually what makes an unfamiliar codebase hard to follow.
type RefKind string

const (
	Call        RefKind = "call"
	Pointer     RefKind = "function pointer" // C: &f or f used as a value
	Callback    RefKind = "callback argument"
	Initializer RefKind = "struct initializer" // C: .read = my_read
	Assigned    RefKind = "assigned"
	Returned    RefKind = "returned"
	Decorator   RefKind = "decorator"     // Python: @f
	Collection  RefKind = "in collection" // Python: {"x": f}, [f, g]
	Value       RefKind = "used as value" // Python: any other non-call use
)

// Confidence says how sure the resolver is that a reference points at a symbol.
type Confidence string

const (
	// Exact: resolved through scope rules or imports.
	Exact Confidence = "exact"
	// Possible: matched by name only, e.g. obj.method() with obj's type unknown.
	Possible Confidence = "possible"
)

// Ref is one place where a function is referenced.
type Ref struct {
	Kind RefKind
	Loc  Location
	// Enclosing is the Qualified name of the function containing the reference,
	// or "" for file/module level code.
	Enclosing string
	// Detail adds context to Kind, e.g. the receiving function for a callback
	// ("qsort") or the decorator expression.
	Detail string
	// Snippet is the trimmed source line, for display.
	Snippet    string
	Confidence Confidence
}

// RawRef is a reference as an analyzer sees it in one file, before the index
// knows which function (if any) the name refers to. Analyzers don't know the
// project's full set of functions, so they report every candidate identifier
// and the index discards names that don't resolve.
type RawRef struct {
	Name string
	// Qualifier is the receiver or module the name was accessed through,
	// e.g. "self" or "os.path" in Python. Always "" for C.
	Qualifier string
	// Class is the qualified name of the Python class the reference sits in,
	// which is what self.x() and cls.x() refer to. "" outside a class and in C.
	Class string
	// Ref carries the site; Confidence is left empty until resolution.
	Ref
}
