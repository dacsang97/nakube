package logs

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func mustFind(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %v", s, tt.Texts())
	}
	return r
}

func copied(tt *ui.Tester) string {
	tt.Key(ui.Cmd, ui.KeyC)
	return tt.Clipboard()
}

// TestLogDragSelectsAcrossLines pins that a drag from one line's text to
// past the end of another selects those lines' text, and Cmd+C copies it
// a line per line, without the pod column; a double click selects a word.
func TestLogDragSelectsAcrossLines(t *testing.T) {
	lines := []Line{
		{Pod: "web-1", Text: "GET /healthz 200"},
		{Pod: "web-1", Text: "POST /orders 201 created"},
		{Pod: "web-2", Text: "GET /metrics 200"},
		{Pod: "web-2", Text: "shutting down"},
	}
	tt := draw(Page{Pod: "web", Filter: new(string), Follow: new(bool), Lines: lines})
	from := mustFind(t, tt, "POST /orders 201 created")
	to := mustFind(t, tt, "GET /metrics 200")
	tt.Press(from.X+0.5, from.Y+from.H/2)
	tt.Move(from.X+200, to.Y+to.H/2)
	tt.Move(from.X+600, to.Y+to.H/2)
	tt.Release(from.X+600, to.Y+to.H/2)
	if got, want := copied(tt), "POST /orders 201 created\nGET /metrics 200"; got != want {
		t.Fatalf("drag over two lines copied %q, want %q", got, want)
	}

	tt.Advance(time.Second)
	end := mustFind(t, tt, "shutting down")
	x := end.X + 4 // inside "shutting"
	tt.ClickAt(x, end.Y+end.H/2)
	tt.Advance(50 * time.Millisecond)
	tt.ClickAt(x, end.Y+end.H/2)
	if got := copied(tt); got != "shutting" {
		t.Fatalf("double click copied %q, want the word %q", got, "shutting")
	}
}

// TestLogSelectAllCopiesEveryLine pins Cmd+A in the log view: it selects
// every line, and Cmd+C copies them all, those the list did not build
// too.
func TestLogSelectAllCopiesEveryLine(t *testing.T) {
	lines := numbered(400)
	tt := draw(Page{Pod: "p", Filter: new(string), Follow: new(bool), Lines: lines})
	if tt.HasText("L0399.") {
		t.Fatal("the test needs lines the list does not build")
	}
	r := mustFind(t, tt, "L0002.")
	tt.ClickAt(r.X+2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	want := make([]string, len(lines))
	for i, l := range lines {
		want[i] = l.Text
	}
	if got := copied(tt); got != strings.Join(want, "\n") {
		t.Fatalf("Cmd+A, Cmd+C copied %d bytes starting %.40q, want all %d lines", len(got), got, len(lines))
	}
}

// TestLogSelectionHoldsFollow pins that new lines do not scroll a
// selection away while Follow is on: the list holds still until the
// selection is gone, then follows again.
func TestLogSelectionHoldsFollow(t *testing.T) {
	follow := true
	list := &ui.ListState{}
	lines := numbered(200)
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), Page{Pod: "p", Filter: new(string), Follow: &follow, List: list, Lines: lines})
	}, 1000, 500)
	r := mustFind(t, tt, "L0199.")
	tt.Press(r.X+0.5, r.Y+r.H/2)
	tt.Move(r.X+300, r.Y+r.H/2)
	tt.Release(r.X+300, r.Y+r.H/2)
	lines = numbered(260)
	tt.Frame()
	if tt.HasText("L0259.") || !tt.HasText("L0199.") {
		t.Fatalf("new lines scrolled the selection away: %v", tt.Texts())
	}
	if got := copied(tt); got != "L0199." {
		t.Fatalf("selection after new lines copied %q", got)
	}
	tt.Advance(time.Second) // not a double click with the drag
	// A click clears the selection. It lands mid-list: a press within
	// the list's bottom edge, where L0199 sits, scrolls it as a drag
	// selecting past the edge does, and selects again.
	mid := mustFind(t, tt, "L0190.")
	tt.ClickAt(mid.X+0.5, mid.Y+mid.H/2)
	lines = numbered(270)
	tt.Frame()
	tt.Frame()
	if !follow || !tt.HasText("L0269.") {
		t.Fatalf("follow did not resume once the selection was gone: %v", tt.Texts())
	}
}
