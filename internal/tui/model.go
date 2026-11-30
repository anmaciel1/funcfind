// Package tui is funcfind's interactive terminal interface, built on Bubble
// Tea. It has two screens: a search box over every function in the project,
// and a detail view for one function with Definition, References, Callers
// and History tabs.
//
// Bubble Tea follows the Elm architecture: Model holds all state, Update
// turns a message (a key press, a window resize, a finished background job)
// into a new state, and View renders the state as a string. Nothing else
// mutates state, which keeps a UI with background loading easy to reason about.
package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/andremaciel/function-finder/internal/index"
	"github.com/andremaciel/function-finder/internal/model"
)

type screen int

const (
	searchScreen screen = iota
	detailScreen
)

// Model is the whole TUI state.
type Model struct {
	ix     *index.Index
	root   string
	exact  bool
	screen screen
	search search
	detail detail
	// width and height are the terminal size, from tea.WindowSizeMsg. They
	// start with a reasonable default so the first frame isn't empty.
	width, height int
	initCmd       tea.Cmd
}

// New returns the starting model. A query that names exactly one function
// opens it directly; otherwise the search screen starts filtered by it.
func New(ix *index.Index, root, query string, exact bool) Model {
	m := Model{ix: ix, root: root, exact: exact, width: 80, height: 24}
	m.search = newSearch(ix.Symbols, query)
	if query != "" {
		if found := ix.Find(query); len(found) == 1 {
			m.initCmd = m.open(found[0])
		}
	}
	return m
}

// open shows sym on the detail screen and returns the command that loads
// its history in the background.
func (m *Model) open(sym model.Symbol) tea.Cmd {
	var cmd tea.Cmd
	m.detail, cmd = newDetail(m.ix, m.root, sym, m.exact)
	m.screen = detailScreen
	return cmd
}

// Run starts the TUI and blocks until the user quits.
func Run(ix *index.Index, root, query string, exact bool) error {
	_, err := tea.NewProgram(New(ix, root, query, exact)).Run()
	return err
}

// Init returns the first command: loading history when New opened a
// function straight away.
func (m Model) Init() tea.Cmd { return m.initCmd }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.search.input.SetWidth(msg.Width - 4)
	case historyMsg:
		m.detail.setHistory(msg)
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

// key handles keys that work everywhere, then hands the rest to the screen.
func (m Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	body := m.bodyHeight()

	if m.screen == searchScreen {
		if msg.String() == "esc" {
			return m, tea.Quit
		}
		open, cmd := m.search.update(msg)
		if open != nil {
			return m, m.open(*open)
		}
		return m, cmd
	}

	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "esc", "/":
		m.screen = searchScreen
		return m, nil
	case "e":
		// Toggle hiding name-only matches. The caller tree is rebuilt
		// because which callers exist depends on it.
		m.exact = !m.exact
		m.detail.tree = newCallerTree(m.ix, m.detail.sym, m.exact)
		m.detail.lists[tabReferences], m.detail.lists[tabCallers] = list{}, list{}
		return m, nil
	}
	m.detail.update(msg, m.ix, body)
	return m, nil
}

// bodyHeight is the space left for a screen's rows after the help line.
func (m Model) bodyHeight() int {
	return max(1, m.height-2)
}

func (m Model) View() tea.View {
	var body, help string
	switch m.screen {
	case searchScreen:
		body = m.search.view(m.width, m.bodyHeight())
		help = "type to filter · ↑/↓ move · enter open · esc quit"
	case detailScreen:
		body = m.detail.view(m.ix, m.width, m.bodyHeight())
		help = "tab/1-4 switch · ↑/↓ move · enter/→ expand · ← collapse · e "
		if m.exact {
			help += "show possible"
		} else {
			help += "exact only"
		}
		help += " · / search · q quit"
	}

	// Pad the body so the help line always sits on the last row.
	if pad := m.bodyHeight() - strings.Count(body, "\n"); pad > 0 {
		body += strings.Repeat("\n", pad)
	}
	v := tea.NewView(body + "\n" + faintStyle.Render(ansi.Truncate(help, m.width, "…")))
	// The alternate screen gives the TUI the whole terminal and restores
	// the user's scrollback when it exits, like less or vim.
	v.AltScreen = true
	return v
}
