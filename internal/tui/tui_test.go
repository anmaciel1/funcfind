package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/andremaciel/function-finder/internal/index"
	"github.com/andremaciel/function-finder/internal/scan"
)

// These tests drive the model the way Bubble Tea does: messages in through
// Update, text out through View. Styling is stripped before comparing.

func build(t *testing.T, root string) *index.Index {
	t.Helper()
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

func sample(lang string) string { return filepath.Join("..", "..", "testdata", lang) }

// start builds a model for root and gives it a 160x30 terminal, wide enough
// that no row in these tests is truncated.
func start(t *testing.T, root, query string) Model {
	t.Helper()
	m := New(build(t, root), root, query, false)
	return update(m, tea.WindowSizeMsg{Width: 160, Height: 30})
}

func update(m Model, msg tea.Msg) Model {
	next, _ := m.Update(msg)
	return next.(Model)
}

// press sends keys: names like "enter" and "down", or text typed a rune at a time.
func press(m Model, keys ...string) Model {
	special := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	}
	for _, k := range keys {
		if code, ok := special[k]; ok {
			m = update(m, tea.KeyPressMsg{Code: code})
			continue
		}
		for _, r := range k {
			m = update(m, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return m
}

func screenText(m Model) string { return ansi.Strip(m.View().Content) }

func mustContain(t *testing.T, m Model, want ...string) {
	t.Helper()
	got := screenText(m)
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("screen is missing %q:\n%s", w, got)
		}
	}
}

func mustNotContain(t *testing.T, m Model, unwanted ...string) {
	t.Helper()
	got := screenText(m)
	for _, w := range unwanted {
		if strings.Contains(got, w) {
			t.Errorf("screen shouldn't contain %q:\n%s", w, got)
		}
	}
}

func TestSearchFiltersAndOpens(t *testing.T) {
	m := start(t, sample("python"), "")
	mustContain(t, m, "14 of 14 functions")

	// Terms match anywhere in "qualified.name path", in any order, and all
	// must match: "handlers" alone would also match tests/test_handlers.py.
	m = press(m, "notify handlers")
	mustContain(t, m, "2 of 14 functions", "app.handlers.notify", "tests.test_handlers.test_notify")
	m = press(m, " app")
	mustContain(t, m, "1 of 14 functions", "app.handlers.notify")
	mustNotContain(t, m, "test_notify")

	m = press(m, "enter")
	if m.screen != detailScreen {
		t.Fatal("enter didn't open the match")
	}
	mustContain(t, m, "app.handlers.notify", "1 Definition", "def notify():", "12 │")
}

func TestQueryOpensDirectlyAndLoadsHistory(t *testing.T) {
	m := start(t, sample("python"), "notify")
	if m.screen != detailScreen {
		t.Fatal("an unambiguous query should open the detail screen")
	}
	m = press(m, "4")
	mustContain(t, m, "Loading history…")

	// Run the background command Init returned, as Bubble Tea would.
	m = update(m, m.Init()())
	mustContain(t, m, "(introduced)")
}

func TestAmbiguousQueryStaysOnSearch(t *testing.T) {
	m := start(t, sample("python"), "validate")
	if m.screen != searchScreen {
		t.Fatal("an ambiguous query should stay on search")
	}
	mustContain(t, m, "2 of 14 functions")
}

func TestReferencesTab(t *testing.T) {
	m := press(start(t, sample("python"), "notify"), "2")
	mustContain(t, m,
		"callback argument (1)",
		"app/handlers.py:17", "in app.handlers.start [threading.Thread(target=)]",
		"call (1)", "tests/test_handlers.py:5")
}

func TestCallersTabExpandsAndCollapses(t *testing.T) {
	m := press(start(t, sample("python"), "notify"), "3")
	mustContain(t, m, "▸ app.handlers.start", "● test")
	mustNotContain(t, m, "main.main")

	m = press(m, "enter") // expand start
	mustContain(t, m, "▾ app.handlers.start", "main.main  ← call main.py:6")

	m = press(m, "down", "right") // expand main.main
	mustContain(t, m, `if __name__ == "__main__" in main.py`, "● script entry point")

	m = press(m, "left", "left") // collapse main.main, then jump to its parent
	mustNotContain(t, m, `if __name__ == "__main__" in main.py`)
	if m.detail.lists[tabCallers].cursor != 0 {
		t.Errorf("second left should move to the parent, cursor = %d", m.detail.lists[tabCallers].cursor)
	}
}

func TestCallersRecursion(t *testing.T) {
	m := press(start(t, sample("c"), "factorial"), "3")
	mustContain(t, m, "factorial  ← call main.c:22  (recursive)", "● program entry point")
}

func TestExactToggle(t *testing.T) {
	m := press(start(t, sample("python"), "Base.validate"), "2")
	mustContain(t, m, "? app/handlers.py:9")
	m = press(m, "e")
	mustNotContain(t, m, "app/handlers.py:9")
	mustContain(t, m, "app/models.py:6", "e show possible")
}

func TestBackToSearchAndQuit(t *testing.T) {
	m := press(start(t, sample("python"), "notify"), "esc")
	if m.screen != searchScreen {
		t.Fatal("esc should return to search")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); cmd == nil || cmd() != tea.Quit() {
		t.Error("esc on search should quit")
	}
}

func TestHistoryOutsideGit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "m.c"), []byte("int f(void) { return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := start(t, root, "f")
	m = update(press(m, "4"), m.Init()())
	mustContain(t, m, "No history: not a git repository.")
}

func TestListScrollsAndTruncates(t *testing.T) {
	rows := make([]string, 50)
	for i := range rows {
		rows[i] = strings.Repeat("x", 200)
	}
	var l list
	l.move(40, len(rows))
	out := l.render(rows, 10, 30)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 10 {
		t.Fatalf("rendered %d lines, want 10", len(lines))
	}
	if l.offset != 31 {
		t.Errorf("offset = %d, want 31 so the cursor (40) is on the last visible line", l.offset)
	}
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > 30 {
			t.Errorf("line is %d wide, want <= 30", w)
		}
	}
}

func TestNarrowTerminal(t *testing.T) {
	m := update(start(t, sample("python"), "notify"), tea.WindowSizeMsg{Width: 40, Height: 12})
	for _, line := range strings.Split(screenText(m), "\n") {
		if w := ansi.StringWidth(line); w > 40 {
			t.Errorf("line is %d wide in a 40-column terminal: %q", w, line)
		}
	}
}
