package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPinnedColumnGeometry(t *testing.T) {
	cols := []Column{
		{ID: "name", Title: "Name", Pinned: true, Width: 110},
		{ID: "status", Title: "Status", Pinned: true, Width: 100},
		{ID: "kind", Title: "Kind", Width: 150},
		{ID: "extra", Title: "Extra", Width: 150},
	}
	selected := -1
	state := ui.ListState{Selected: &selected}
	tt := ui.NewTester(func(c *ui.Context) {
		pinnedBody(c, c.Theme(), Board{Columns: cols, Rows: 1, State: &state, Cell: func(c *ui.Context, _, col int) {
			ui.Text(c, "row "+cols[col].ID)
		}})
	}, 460, 240)
	find := func(text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing %q", text)
		}
		return r
	}
	assertOrder := func(titles ...string) {
		t.Helper()
		for i := 1; i < len(titles); i++ {
			if left, right := find(titles[i-1]).X, find(titles[i]).X; left >= right {
				t.Fatalf("%s at %v is not before %s at %v", titles[i-1], left, titles[i], right)
			}
		}
	}
	assertOrder("Name", "Status", "Kind", "Extra")
	state.Columns.Order = []string{"renamed", "extra", "name", "extra"}
	tt.Frame()
	assertOrder("Name", "Status", "Extra", "Kind")

	tt.Press(20, 16)
	tt.Move(90, 16)
	tt.Release(90, 16)
	assertOrder("Status", "Name", "Extra", "Kind")
	if !slices.Equal(state.Columns.Order, []string{"extra", "status", "name", "kind"}) {
		t.Fatalf("drop kept stale IDs: %v", state.Columns.Order)
	}
	extraBefore, nameBefore := find("Extra").X, find("Name").X
	tt.Scroll(330, 54, 40, 0)
	tt.Frame()
	if find("Name").X != nameBefore || find("Extra").X >= extraBefore {
		t.Fatal("pinned and scrolling headers did not move independently")
	}
	for _, col := range cols {
		if h, row := find(col.Title), find("row "+col.ID); h.X != row.X {
			t.Fatalf("%s: scrolled header x=%v, row text x=%v", col.ID, h.X, row.X)
		}
	}
	if err := tt.Click("row name"); err != nil || selected != 0 {
		t.Fatalf("pinned row selection = %d (%v)", selected, err)
	}

	tt.Press(208, 16)
	tt.Move(90, 16)
	tt.Release(90, 16)
	if got := state.Columns.Widths["name"]; got != flexMin {
		t.Fatalf("minimum Name width = %v, want %v", got, flexMin)
	}
	tt.Scroll(300, 54, -1000, 0)
	tt.SetSize(325, 240) // Only Status now fits with restMin.
	tt.Frame()
	assertOrder("Status", "Extra", "Name", "Kind")
	if got := find("Extra").X - find("Status").X; got != 100 {
		t.Fatalf("demoted Name still occupies the pinned strip: %v", got)
	}
}
