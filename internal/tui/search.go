package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/andremaciel/function-finder/internal/model"
)

// search is the start screen: a filter box over every function in the project.
type search struct {
	input   textinput.Model
	all     []model.Symbol
	matches []model.Symbol
	list    list
}

func newSearch(syms []model.Symbol, query string) search {
	in := textinput.New()
	in.Prompt = "› "
	in.Placeholder = "filter functions, e.g. handlers notify"
	in.SetValue(query)
	in.Focus()
	s := search{input: in, all: syms}
	s.filter()
	return s
}

// update handles a key on the search screen and returns the symbol to open,
// if the key was enter on a match.
func (s *search) update(msg tea.KeyPressMsg) (open *model.Symbol, cmd tea.Cmd) {
	switch msg.String() {
	case "up", "ctrl+p":
		s.list.move(-1, len(s.matches))
	case "down", "ctrl+n":
		s.list.move(1, len(s.matches))
	case "pgup":
		s.list.move(-10, len(s.matches))
	case "pgdown":
		s.list.move(10, len(s.matches))
	case "enter":
		if len(s.matches) > 0 {
			return &s.matches[s.list.cursor], nil
		}
	default:
		before := s.input.Value()
		s.input, cmd = s.input.Update(msg)
		if s.input.Value() != before {
			s.filter()
			s.list = list{}
		}
	}
	return nil, cmd
}

// filter keeps the symbols matching every space-separated term of the query.
// Terms are case-insensitive substrings of "qualified.name path", so
// "handlers notify" and "main.c clamp" both work. Plain substrings are
// predictable in a way fuzzy matching isn't, which matters when you're
// learning a codebase's names.
func (s *search) filter() {
	terms := strings.Fields(strings.ToLower(s.input.Value()))
	s.matches = s.matches[:0]
	for _, sym := range s.all {
		hay := strings.ToLower(sym.Qualified + " " + sym.Loc.Path)
		ok := true
		for _, t := range terms {
			if !strings.Contains(hay, t) {
				ok = false
				break
			}
		}
		if ok {
			s.matches = append(s.matches, sym)
		}
	}
}

func (s *search) view(width, height int) string {
	var b strings.Builder
	b.WriteString(s.input.View() + "\n")
	b.WriteString(faintStyle.Render(fmt.Sprintf("  %d of %d functions", len(s.matches), len(s.all))) + "\n\n")

	// Align the location column to the longest name on screen, capped so one
	// very long name can't push locations off the right edge.
	nameWidth := 0
	for _, sym := range s.matches {
		nameWidth = max(nameWidth, len(sym.Qualified))
	}
	nameWidth = min(nameWidth, width/2)

	rows := make([]string, len(s.matches))
	for i, sym := range s.matches {
		rows[i] = fmt.Sprintf("%-*s  %s", nameWidth, sym.Qualified,
			faintStyle.Render(fmt.Sprintf("%-6s %s:%d", sym.Lang, sym.Loc.Path, sym.Loc.Line)))
	}
	b.WriteString(s.list.render(rows, height-3, width))
	return b.String()
}
