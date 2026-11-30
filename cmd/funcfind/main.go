// Command funcfind helps you find your way around an unfamiliar C or Python
// codebase by tracing a single function: where it is defined, every place it
// is referenced (including callbacks, function pointers and decorators), the
// chain of callers that reaches it, and its git history.
//
// Usage:
//
//	funcfind [flags] [path] [query]
//
// path defaults to the current directory. Without a query funcfind opens a
// search screen.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anmaciel1/function-finder/internal/callers"
	"github.com/anmaciel1/function-finder/internal/index"
	"github.com/anmaciel1/function-finder/internal/scan"
	"github.com/anmaciel1/function-finder/internal/tui"
)

const usage = `funcfind traces a function through a C or Python codebase.

Usage:
  funcfind [flags] [path] [query]

Query forms:
  name | file.c:name | module.name | module.Class.method | Class.method

Flags:
`

// limits is appended to --help so users know what static analysis can't see.
const limits = `
Limits:
  C macros are not expanded: calls written inside a macro body are missed.
  Python dynamic dispatch (getattr, monkey-patching) cannot be followed;
  obj.method() with an unknown obj is reported as a "possible" match.
`

func main() {
	fs := flag.NewFlagSet("funcfind", flag.ExitOnError)
	exact := fs.Bool("exact", false, "hide matches resolved by name only")
	depth := fs.Int("depth", 8, "caller-chain depth limit")
	printMode := fs.Bool("print", false, "print results as text instead of opening the TUI")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
		fmt.Fprint(fs.Output(), limits)
	}

	args := parseInterspersed(fs, os.Args[1:])
	if len(args) > 2 {
		fs.Usage()
		os.Exit(2)
	}
	root, query := ".", ""
	if len(args) > 0 {
		root = args[0]
	}
	if len(args) > 1 {
		query = args[1]
	}

	if err := run(root, query, *exact, *depth, *printMode); err != nil {
		if err != errAmbiguous {
			fmt.Fprintln(os.Stderr, "funcfind:", err)
		}
		os.Exit(1)
	}
}

// parseInterspersed lets flags appear before or after positional arguments
// (`funcfind src parse --print`). The standard flag package stops at the
// first positional argument, so we parse, take one positional, and repeat.
func parseInterspersed(fs *flag.FlagSet, args []string) []string {
	var positional []string
	for {
		fs.Parse(args) // ExitOnError: never returns an error
		if fs.NArg() == 0 {
			return positional
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// run is the program body: scan, index, then open the TUI or print the
// function the query names.
func run(root, query string, exact bool, depth int, printMode bool) error {
	files, err := scan.Walk(root)
	if err != nil {
		return err
	}
	ix, err := index.Build(root, files)
	if err != nil {
		return err
	}
	if n := len(ix.Skipped); n > 0 {
		fmt.Fprintf(os.Stderr, "funcfind: skipped %d file(s) that could not be analyzed: %s\n",
			n, strings.Join(ix.Skipped, ", "))
	}
	if !printMode {
		return tui.Run(ix, root, query, exact)
	}
	if query == "" {
		printList(os.Stdout, ix.Symbols)
		return nil
	}

	matches := ix.Find(query)
	switch len(matches) {
	case 0:
		return fmt.Errorf("no function matches %q", query)
	case 1:
		printSymbol(os.Stdout, ix, matches[0], exact)
		printCallers(os.Stdout, callers.Tree(ix, matches[0], depth, exact), depth)
		printHistory(os.Stdout, root, matches[0])
		return nil
	}
	fmt.Fprintf(os.Stderr, "%q matches %d functions; use a qualified name or file:name:\n\n", query, len(matches))
	printList(os.Stderr, matches)
	return errAmbiguous
}

// errAmbiguous is returned after the matches have been listed, so main
// exits non-zero without repeating a message.
var errAmbiguous = errors.New("")
