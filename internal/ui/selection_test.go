package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestBoardReportsChoiceAndActivation(t *testing.T) {
	sel := -1
	state := &ui.ListState{Selected: &sel}
	var changed, submitted int
	rows := []string{"r0", "r1", "r2"}
	tt := ui.NewTester(func(c *ui.Context) {
		s := DrawBoard(c, c.Theme(), Board{
			Title:   "Things",
			Columns: []Column{{ID: "name", Title: "Name"}},
			Rows:    len(rows),
			State:   state,
			Cell:    func(c *ui.Context, row, col int) { ui.Text(c, rows[row]) },
		})
		if s.Changed {
			changed++
		}
		if s.Submitted {
			submitted++
		}
	}, 500, 400)
	if err := tt.Click("r1"); err != nil {
		t.Fatal(err)
	}
	if sel != 1 || changed != 1 || submitted != 0 {
		t.Fatalf("first click: sel %d changed %d submitted %d", sel, changed, submitted)
	}
	// The chosen row again, well after the first click (not a double
	// click): no new choice, an activation.
	tt.Advance(time.Second)
	if err := tt.Click("r1"); err != nil {
		t.Fatal(err)
	}
	if sel != 1 || changed != 1 || submitted != 1 {
		t.Fatalf("click on the chosen row: sel %d changed %d submitted %d", sel, changed, submitted)
	}
	tt.Key(0, ui.KeyEnter)
	if sel != 1 || changed != 1 || submitted != 2 {
		t.Fatalf("Enter: sel %d changed %d submitted %d", sel, changed, submitted)
	}
	// Another row is still a plain new choice.
	if err := tt.Click("r2"); err != nil {
		t.Fatal(err)
	}
	if sel != 2 || changed != 2 || submitted != 2 {
		t.Fatalf("another row: sel %d changed %d submitted %d", sel, changed, submitted)
	}
}
