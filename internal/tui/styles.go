package tui

import "charm.land/lipgloss/v2"

// Colors are ANSI palette indexes rather than hex values, so they follow the
// user's terminal theme in both light and dark mode.
var (
	accent   = lipgloss.Color("4") // blue
	positive = lipgloss.Color("2") // green
	warning  = lipgloss.Color("3") // yellow

	titleStyle    = lipgloss.NewStyle().Bold(true)
	faintStyle    = lipgloss.NewStyle().Faint(true)
	cursorStyle   = lipgloss.NewStyle().Foreground(accent).Bold(true)
	tabStyle      = lipgloss.NewStyle().Padding(0, 1)
	activeTab     = tabStyle.Foreground(accent).Bold(true).Underline(true)
	entryStyle    = lipgloss.NewStyle().Foreground(positive)
	possibleStyle = lipgloss.NewStyle().Foreground(warning)
	headingStyle  = lipgloss.NewStyle().Foreground(accent)
)
