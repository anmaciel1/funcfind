package callers

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andremaciel/function-finder/internal/index"
	"github.com/andremaciel/function-finder/internal/model"
	"github.com/andremaciel/function-finder/internal/scan"
)

func build(t *testing.T, lang string) *index.Index {
	t.Helper()
	root := filepath.Join("..", "..", "testdata", lang)
	files, err := scan.Walk(root)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Build(root, files)
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func find(t *testing.T, ix *index.Index, query string) model.Symbol {
	t.Helper()
	got := ix.Find(query)
	if len(got) != 1 {
		t.Fatalf("Find(%q) = %d symbols, want 1", query, len(got))
	}
	return got[0]
}

// render prints a tree as indented lines:
//
//	name  <kind:line, ...>  {entry}  (stop)
//
// A "?" before the name marks a caller reached only by name-matching.
func render(n *Node) string {
	var b strings.Builder
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		b.WriteString(strings.Repeat("  ", depth))
		if n.Possible() {
			b.WriteString("?")
		}
		b.WriteString(n.Name())
		if len(n.Refs) > 0 {
			var edges []string
			for _, r := range n.Refs {
				edges = append(edges, fmt.Sprintf("%s:%d", r.Kind, r.Loc.Line))
			}
			b.WriteString("  <" + strings.Join(edges, ", ") + ">")
		}
		if n.Entry != "" {
			b.WriteString("  {" + n.Entry + "}")
		}
		if n.Stop != "" {
			b.WriteString("  (" + n.Stop + ")")
		}
		b.WriteString("\n")
		for _, c := range n.Callers {
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return b.String()
}

func TestTree(t *testing.T) {
	cix, pyix := build(t, "c"), build(t, "python")
	tests := []struct {
		name      string
		ix        *index.Index
		query     string
		depth     int
		exactOnly bool
		want      string
	}{
		{
			// Several references from one function are one caller. The tree
			// continues through the callback registration into main.
			name: "python callback and test", ix: pyix, query: "notify", depth: 8,
			want: `app.handlers.notify
  app.handlers.start  <callback argument:17, in collection:18>
    main.main  <call:6>
      if __name__ == "__main__" in main.py  <call:16>  {script entry point}
  app.handlers.get_hook  <returned:24>  (no callers found)
  tests.test_handlers.test_notify  <call:5>  {test}
`,
		},
		{
			name: "python decorator at module level", ix: pyix, query: "route", depth: 8,
			want: `app.registry.route
  module app.handlers  <decorator:7>  {runs when app.handlers is imported}
`,
		},
		{
			// list_users is a registered entry point and also passed to run();
			// the chain carries on past the entry label.
			name: "python possible callers", ix: pyix, query: "Base.validate", depth: 8,
			want: `app.models.Base.validate
  ?app.handlers.list_users  <call:9>  {decorated with @route("/users"), may be called by a framework}
    main.main  <callback argument:8>
      if __name__ == "__main__" in main.py  <call:16>  {script entry point}
  app.models.Base.save  <call:6>
    app.models.User.promote  <call:18>
      ?main.main  <call:7>  (shown above)
`,
		},
		{
			name: "exact only drops name matches", ix: pyix, query: "Base.validate", depth: 8, exactOnly: true,
			want: `app.models.Base.validate
  app.models.Base.save  <call:6>
    app.models.User.promote  <call:18>  (no callers found)
`,
		},
		{
			name: "depth limit", ix: pyix, query: "Base.validate", depth: 1, exactOnly: true,
			want: `app.models.Base.validate
  app.models.Base.save  <call:6>  (depth limit)
`,
		},
		{
			name: "c recursion and pointer uses", ix: cix, query: "factorial", depth: 8,
			want: `factorial
  factorial  <call:22>  (recursive)
  main  <assigned:35, function pointer:39>  {program entry point}
`,
		},
		{
			name: "c ops table", ix: cix, query: "file_read", depth: 8,
			want: `file_read
  file scope of main.c  <struct initializer:16>  {stored in file-scope data, called through it}
`,
		},
		{
			// main appears twice; it has no callers, so there is nothing to
			// mark "shown above".
			name: "c returned then called", ix: cix, query: "compare_ints", depth: 8,
			want: `compare_ints
  pick_compare  <returned:29>
    main  <call:38>  {program entry point}
  main  <callback argument:41>  {program entry point}
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := render(Tree(tt.ix, find(t, tt.ix, tt.query), tt.depth, tt.exactOnly))
			if got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestRegisters(t *testing.T) {
	tests := map[string]bool{
		`route("/users")`: true,
		"app.task":        true,
		"click.command()": true,
		"property":        false,
		"name.setter":     false,
		"lru_cache(256)":  false,
		"staticmethod":    false,
	}
	for dec, want := range tests {
		if got := registers(dec); got != want {
			t.Errorf("registers(%q) = %v, want %v", dec, got, want)
		}
	}
}
