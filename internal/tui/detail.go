package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/anmaciel1/function-finder/internal/callers"
	"github.com/anmaciel1/function-finder/internal/history"
	"github.com/anmaciel1/function-finder/internal/index"
	"github.com/anmaciel1/function-finder/internal/model"
	"github.com/anmaciel1/function-finder/internal/safetext"
)

type tab int

const (
	tabDefinition tab = iota
	tabReferences
	tabCallers
	tabHistory
	numTabs
)

var tabNames = [numTabs]string{"Definition", "References", "Callers", "History"}

// detail is the screen for one function: a header and four tabs. Each tab
// keeps its own cursor, so switching tabs doesn't lose your place.
type detail struct {
	sym    model.Symbol
	tab    tab
	lists  [numTabs]list
	source []string // the Definition tab's rows, read once on open
	tree   *callerTree

	// History comes from git, which can take a moment on a big repository,
	// so it loads in the background (see loadHistory).
	historyLoaded bool
	commits       []history.Commit
	historyErr    error
	dirty         bool
}

// historyMsg delivers a loadHistory result. id says which function it is
// for, so a slow result for a function the user has left is ignored.
type historyMsg struct {
	id      string
	commits []history.Commit
	err     error
	dirty   bool
}

func newDetail(ix *index.Index, root string, sym model.Symbol, exact bool) (detail, tea.Cmd) {
	d := detail{sym: sym, tree: newCallerTree(ix, sym, exact)}
	d.source = sourceRows(root, sym, ix.Declarations(sym))
	return d, loadHistory(root, sym)
}

func loadHistory(root string, sym model.Symbol) tea.Cmd {
	return func() tea.Msg {
		commits, err := history.Log(root, sym.Loc.Path, sym.Loc.Line, sym.EndLine)
		return historyMsg{
			id:      index.ID(sym),
			commits: commits,
			err:     err,
			dirty:   err == nil && history.Dirty(root, sym.Loc.Path),
		}
	}
}

func (d *detail) setHistory(msg historyMsg) {
	if msg.id != index.ID(d.sym) {
		return
	}
	d.historyLoaded, d.commits, d.historyErr, d.dirty = true, msg.commits, msg.err, msg.dirty
}

// update handles a key on the detail screen. Keys that leave the screen are
// handled by the parent model.
func (d *detail) update(msg tea.KeyPressMsg, ix *index.Index, height int) {
	rows := d.rowCount(ix)
	l := &d.lists[d.tab]
	switch key := msg.String(); key {
	case "tab", "right", "l":
		// On the Callers tab, right/l expand instead of switching tabs.
		if d.tab == tabCallers && key != "tab" {
			d.expand(l.cursor)
			return
		}
		d.tab = (d.tab + 1) % numTabs
	case "shift+tab":
		d.tab = (d.tab + numTabs - 1) % numTabs
	case "1", "2", "3", "4":
		d.tab = tab(key[0] - '1')
	case "up", "k":
		l.move(-1, rows)
	case "down", "j":
		l.move(1, rows)
	case "pgup":
		l.move(-height, rows)
	case "pgdown", "space":
		l.move(height, rows)
	case "home":
		l.cursor = 0
	case "end":
		l.cursor = max(0, rows-1)
	case "enter":
		if d.tab == tabCallers {
			d.expand(l.cursor)
		}
	case "left", "h":
		if d.tab == tabCallers {
			d.collapse(l)
		} else {
			d.tab = (d.tab + numTabs - 1) % numTabs
		}
	}
}

func (d *detail) expand(i int) {
	if vis := d.tree.visible(); i < len(vis) {
		if n := vis[i]; n.open {
			n.open = false
		} else {
			d.tree.expand(n)
		}
	}
}

// collapse closes the node under the cursor or, if it is already closed,
// moves to its parent, the way file trees in editors behave.
func (d *detail) collapse(l *list) {
	vis := d.tree.visible()
	if l.cursor >= len(vis) {
		return
	}
	n := vis[l.cursor]
	if n.open {
		n.open = false
		return
	}
	for i, v := range vis {
		if v == n.parent {
			l.cursor = i
		}
	}
}

func (d *detail) rowCount(ix *index.Index) int {
	switch d.tab {
	case tabDefinition:
		return len(d.source)
	case tabReferences:
		return len(d.referenceRows(ix))
	case tabCallers:
		return len(d.tree.visible())
	}
	return len(d.historyRows())
}

func (d *detail) view(ix *index.Index, width, height int) string {
	var b strings.Builder
	header := titleStyle.Render(d.sym.Qualified) + "  " +
		faintStyle.Render(fmt.Sprintf("%s  %s:%d-%d", d.sym.Lang, d.sym.Loc.Path, d.sym.Loc.Line, d.sym.EndLine))
	b.WriteString(ansi.Truncate(header, width, "…") + "\n")

	tabs := make([]string, numTabs)
	for i, name := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		if tab(i) == d.tab {
			tabs[i] = activeTab.Render(label)
		} else {
			tabs[i] = tabStyle.Render(label)
		}
	}
	b.WriteString(ansi.Truncate(lipgloss.JoinHorizontal(lipgloss.Top, tabs...), width, "…") + "\n\n")

	var rows []string
	switch d.tab {
	case tabDefinition:
		rows = d.source
	case tabReferences:
		rows = d.referenceRows(ix)
	case tabCallers:
		for _, n := range d.tree.visible() {
			rows = append(rows, n.row())
		}
		if len(rows) == 0 {
			rows = []string{faintStyle.Render("No callers found: nothing in the project references this function.")}
		}
	case tabHistory:
		rows = d.historyRows()
	}
	b.WriteString(d.lists[d.tab].render(rows, height-3, width))
	return b.String()
}

// sourceRows is the Definition tab: declarations, decorators, then the
// function's source with line numbers. Comments and decorators directly
// above the definition are included; that's where C functions are documented.
func sourceRows(root string, sym model.Symbol, decls []model.Symbol) []string {
	var rows []string
	for _, d := range decls {
		rows = append(rows, faintStyle.Render(fmt.Sprintf("declared at %s:%d", d.Loc.Path, d.Loc.Line)))
	}
	if len(rows) > 0 {
		rows = append(rows, "")
	}

	src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(sym.Loc.Path)))
	if err != nil {
		return append(rows, fmt.Sprintf("can't read source: %v", err))
	}
	lines := strings.Split(string(safetext.Bytes(src)), "\n")
	start := sym.Loc.Line
	for start > 1 && isPreamble(lines[start-2]) {
		start--
	}
	for n := start; n <= min(sym.EndLine, len(lines)); n++ {
		// Expand tabs: the terminal's tab stops would misalign the gutter.
		code := strings.ReplaceAll(lines[n-1], "\t", "    ")
		rows = append(rows, faintStyle.Render(fmt.Sprintf("%5d │ ", n))+code)
	}
	return rows
}

// isPreamble reports whether a line just above a definition belongs to it:
// a comment or a Python decorator.
func isPreamble(line string) bool {
	t := strings.TrimSpace(line)
	for _, p := range []string{"//", "/*", "*", "#", "@"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// referenceRows is the References tab: references grouped by kind, in order
// of first appearance, with a heading row per kind.
func (d *detail) referenceRows(ix *index.Index) []string {
	var kinds []model.RefKind
	byKind := map[model.RefKind][]model.Ref{}
	for _, r := range ix.Refs(d.sym) {
		if d.tree.exact && r.Confidence == model.Possible {
			continue
		}
		if byKind[r.Kind] == nil {
			kinds = append(kinds, r.Kind)
		}
		byKind[r.Kind] = append(byKind[r.Kind], r)
	}
	if len(kinds) == 0 {
		return []string{faintStyle.Render("No references found.")}
	}

	var rows []string
	for _, k := range kinds {
		rows = append(rows, headingStyle.Render(fmt.Sprintf("%s (%d)", k, len(byKind[k]))))
		for _, r := range byKind[k] {
			mark := "  "
			if r.Confidence == model.Possible {
				mark = possibleStyle.Render("? ")
			}
			detail := ""
			if r.Detail != "" {
				detail = " [" + r.Detail + "]"
			}
			rows = append(rows, fmt.Sprintf("%s%s  %s  %s",
				mark,
				fmt.Sprintf("%s:%d", r.Loc.Path, r.Loc.Line),
				faintStyle.Render(callers.Where(d.sym.Lang, r.Enclosing)+detail),
				r.Snippet))
		}
	}
	return rows
}

func (d *detail) historyRows() []string {
	switch {
	case !d.historyLoaded:
		return []string{faintStyle.Render("Loading history…")}
	case errors.Is(d.historyErr, history.ErrNotRepo), errors.Is(d.historyErr, history.ErrNotCommitted):
		return []string{faintStyle.Render("No history: " + d.historyErr.Error() + ".")}
	case d.historyErr != nil:
		return []string{"History unavailable: " + d.historyErr.Error()}
	case len(d.commits) == 0:
		return []string{faintStyle.Render("No commits touch these lines.")}
	}

	var rows []string
	if d.dirty {
		rows = append(rows, possibleStyle.Render(d.sym.Loc.Path+
			" has uncommitted changes; if lines above the function moved, this history may be for the wrong lines."), "")
	}
	for i, c := range d.commits {
		row := fmt.Sprintf("%s  %s  %-16s %s", faintStyle.Render(c.Date), c.Hash[:8], c.Author, c.Subject)
		if i == len(d.commits)-1 {
			row += "  " + entryStyle.Render("(introduced)")
		}
		rows = append(rows, row)
	}
	return rows
}
