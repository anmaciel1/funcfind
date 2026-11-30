package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// list is a cursor over a slice of rendered rows, plus the scroll offset that
// keeps the cursor on screen. Every screen in the TUI is a list of rows, so
// this one type gives them all the same keys and scrolling.
type list struct {
	cursor, offset int
}

// move shifts the cursor by delta, clamped to n rows.
func (l *list) move(delta, n int) {
	l.cursor = max(0, min(l.cursor+delta, n-1))
}

// render draws the visible window of rows, height lines tall, each cut to
// width so long lines never wrap and push the layout around. The cursor row
// gets a marker.
func (l *list) render(rows []string, height, width int) string {
	if len(rows) == 0 || height <= 0 {
		return ""
	}
	l.cursor = max(0, min(l.cursor, len(rows)-1))
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+height {
		l.offset = l.cursor - height + 1
	}

	var b strings.Builder
	for i := l.offset; i < min(len(rows), l.offset+height); i++ {
		marker := "  "
		if i == l.cursor {
			marker = cursorStyle.Render("▌ ")
		}
		// Truncate works on styled text: it skips escape codes when counting.
		b.WriteString(ansi.Truncate(marker+rows[i], width, "…"))
		b.WriteString("\n")
	}
	return b.String()
}
