package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// dragText presses at the start of the paragraph at r, whose text starts
// inset from its left, drags to x and lets go there.
func dragText(tt *ui.Tester, r ui.Rect, inset, x float32) {
	y := r.Y + 8
	tt.Press(r.X+inset+0.5, y)
	tt.Move((r.X+inset+x)/2, y)
	tt.Move(x, y)
	tt.Release(x, y)
}

// doubleClick double-clicks at x, y, as two presses in quick succession.
func doubleClick(tt *ui.Tester, x, y float32) {
	tt.ClickAt(x, y)
	tt.Advance(50 * time.Millisecond)
	tt.ClickAt(x, y)
}

func copied(tt *ui.Tester) string {
	tt.Key(ui.Cmd, ui.KeyC)
	return tt.Clipboard()
}

// TestPropsTextSelectsAndCopies pins that a properties table's values and
// code chips are text the user selects and copies inside a Selectable
// region, as the drawer is: a drag selects from where it starts to where
// it ends, a double click a word, and Cmd+C copies what is selected.
func TestPropsTextSelectsAndCopies(t *testing.T) {
	const value = "registry.example.com/platform/checkout-service and more words to wrap"
	const chip = "kubectl.kubernetes.io/restartedAt"
	var valueW, chipW float32
	tt := ui.NewTester(func(c *ui.Context) {
		th := c.Theme()
		valueW, _ = c.MeasureText(0, ui.Span{Text: "registry.example"})
		chipW, _ = c.MeasureText(0, ui.Span{Text: "kubectl.kubernetes", Font: "monospace", Size: 12})
		ui.Column(c).Selectable().Padding(16).Children(func() {
			Props(c, th, []Prop{
				{Key: "Image", Value: value},
				{Key: "Annotations", Codes: []string{chip}},
			}, DensityMedium)
		})
	}, 520, 400)

	r := mustFind(t, tt, value)
	dragText(tt, r, 0, r.X+valueW+0.5)
	if got := copied(tt); got != "registry.example" {
		t.Fatalf("drag over the value copied %q, want %q", got, "registry.example")
	}

	tt.Advance(time.Second)
	doubleClick(tt, r.X+valueW+12, r.Y+8) // inside "com"
	if got := copied(tt); got != "com" {
		t.Fatalf("double click copied %q, want the word %q", got, "com")
	}

	tt.Advance(time.Second)
	code := mustFind(t, tt, "Code "+chip)
	dragText(tt, code, 8, code.X+8+chipW+0.5)
	if got := copied(tt); got != "kubectl.kubernetes" {
		t.Fatalf("drag over the code chip copied %q, want %q", got, "kubectl.kubernetes")
	}
}

// TestCellSelectsTextAndStillChoosesRow pins kit.Cell in a board: a drag
// in a cell selects its text, which Cmd+C copies, while the press still
// chooses the row; a double click selects a word and activates the row;
// a plain click on another row chooses it, and the keys still move the
// choice from there.
func TestCellSelectsTextAndStillChoosesRow(t *testing.T) {
	sel := -1
	state := &ui.ListState{Selected: &sel}
	rows := []string{"alpha-one", "bravo two words", "charlie-three"}
	var changed, submitted int
	var bravoW float32
	tt := ui.NewTester(func(c *ui.Context) {
		bravoW, _ = c.MeasureText(0, ui.Span{Text: "bravo t"})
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

	r := mustFind(t, tt, "bravo two words")
	dragText(tt, r, 0, r.X+bravoW+0.5)
	if sel != 1 || changed != 1 || submitted != 0 {
		t.Fatalf("drag in a cell: sel %d changed %d submitted %d, want the row chosen", sel, changed, submitted)
	}
	if got := copied(tt); got != "bravo t" {
		t.Fatalf("drag in a cell copied %q, want %q", got, "bravo t")
	}

	tt.Advance(time.Second)
	doubleClick(tt, r.X+bravoW+8, r.Y+r.H/2) // inside "two"
	if got := copied(tt); got != "two" {
		t.Fatalf("double click in a cell copied %q, want the word %q", got, "two")
	}
	if sel != 1 || changed != 1 || submitted == 0 {
		t.Fatalf("double click on the chosen row: sel %d changed %d submitted %d, want an activation", sel, changed, submitted)
	}

	tt.Advance(time.Second)
	if err := tt.Click("charlie-three"); err != nil {
		t.Fatal(err)
	}
	if sel != 2 || changed != 2 {
		t.Fatalf("plain click on another row: sel %d changed %d", sel, changed)
	}
	tt.Key(0, ui.KeyUp)
	if sel != 1 {
		t.Fatalf("Up after a click left the choice on row %d, want 1", sel)
	}
	tt.SetClipboard("kept")
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "kept" {
		t.Fatalf("Cmd+C with no text selected wrote %q, want the clipboard kept", got)
	}
}

func mustFind(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %v", s, tt.Texts())
	}
	return r
}
