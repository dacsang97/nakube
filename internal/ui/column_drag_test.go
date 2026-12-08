package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBoardColumnDrag(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		name := "unpinned"
		if pinned {
			name = "pinned"
		}
		t.Run(name, func(t *testing.T) {
			sort := ui.SortOrder{}
			state := ui.ListState{Sort: &sort}
			cols := []Column{
				{ID: "name", Title: "Name", Width: 120, Pinned: pinned},
				{ID: "kind", Title: "Kind", Width: 100, Sortable: true},
				{ID: "size", Title: "Size", Width: 100},
			}
			build := func(c *ui.Context) {
				b := Board{State: &state, Columns: cols, Rows: 1, Cell: func(c *ui.Context, _, col int) {
					ui.Text(c, cols[col].ID)
				}}
				if pinned {
					pinnedBody(c, c.Theme(), b)
				} else {
					boardBody(c, b)
				}
			}
			tt := ui.NewTester(build, 500, 300)
			drag := func(x, dx float32) {
				tt.Press(x, 16)
				tt.Move(x+dx, 16)
				tt.Release(x+dx, 16)
			}
			drag(150, 70)
			if !slices.Equal(state.Columns.Order, []string{"name", "size", "kind"}) || sort.Column != "" {
				t.Fatalf("reorder = %v, sort = %+v", state.Columns.Order, sort)
			}
			drag(318, 35)
			if got := state.Columns.Widths["kind"]; got != 135 {
				t.Fatalf("resized Kind to %v, want 135", got)
			}
			drag(245, 2)
			if sort.Column != "kind" {
				t.Fatalf("sub-threshold press did not sort: %+v", sort)
			}
		})
	}
}
