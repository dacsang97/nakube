package ui

import (
	"github.com/egoist/mygo/ui"
)

// mygo's Table has no frozen columns, and keeps its sideways scroll to
// itself. A board with Pinned columns is laid out here instead, on the
// parts the Table is made of: a List whose rows are at least as wide as
// the columns (RowWidth) and scroll sideways, with that scroll kept in a
// ScrollState (TrackScroll), and a header going with it (ScrollWith).
// Knowing the scroll as the frame is built, the pinned cells of a row move
// right by as much as the row moved left (Translate), so they stay at the
// table's left edge. The header's are placed absolutely in it, which
// ScrollWith does not move. Both are drawn last and opaque, so the
// columns scrolling under them do not show through.

// pinnedBody is boardBody for a board with Pinned columns: they gather at
// the table's left edge in column order, at their Width, whatever place
// the columns give them, and stay there as the other columns scroll
// sideways. A pane too narrow to show restMin of the other columns beside
// them pins fewer, from the last, so the table never becomes all pinned.
// A click on a header sorts by its column; a press on a cell, pinned or
// not, chooses its row (Cell). The columns are not moved or resized by
// the user.
func pinnedBody(c *ui.Context, t *ui.Theme, b Board) (changed, submitted, search bool) {
	var selected *int
	if b.State != nil {
		selected = b.State.Selected
	}
	rowH := t.Space(8)
	box := ui.Column(c).Grow(1).MinWidth(0).FillHeight().Label("Pinned table")
	scroll := ui.Local(box, "hscroll", func() ui.ScrollState { return ui.ScrollState{} })
	// The pane's width as the last frame laid it out; unknown (0) in the
	// first, which pins every Pinned column. While it moves, as the window
	// or a drawer resizes, each build asks for one more, so the pins end
	// planned for the width the pane comes to rest at.
	room := box.Bounds().W
	if seen := ui.Local(box, "room", func() float32 { return -1 }); *seen != room {
		*seen = room
		c.After(0)
	}
	var pinned, rest []int
	var pinW, restW float32
	for i, col := range b.Columns {
		if col.Pinned && (room == 0 || pinW+col.Width+restMin <= room) {
			pinned = append(pinned, i)
			pinW += col.Width
			continue
		}
		rest = append(rest, i)
		restW += max(col.Width, col.MinWidth, flexMin)
	}
	x := scroll.X
	box.Children(func() {
		head := ui.Row(c).Height(rowH).Shrink(0).AlignItems(ui.Stretch).Clip().Label("Table header")
		head.Children(func() {
			// As wide as the rows: at least the columns, else the pane.
			ui.Row(c).Grow(1).Shrink(0).MinWidth(pinW + restW).AlignItems(ui.Stretch).Children(func() {
				ui.Box(c).Width(pinW).Shrink(0)
				for _, i := range rest {
					headCell(c, t, b, b.Columns[i])
				}
			})
			if len(pinned) > 0 {
				pinnedStrip(c, t, 0, x > 0, pinW, CardFace(t), func() {
					for _, i := range pinned {
						headCell(c, t, b, b.Columns[i])
					}
				})
			}
		})
		ui.Divider(c)
		list := ui.List(c, b.State, b.Rows, func(row int) {
			on := selected != nil && *selected == row
			line := ui.Row(c).MinHeight(rowH).AlignItems(ui.Stretch)
			// The list shades the row under the pointer; the pinned cells
			// take the same face, as they take the chosen row's accent.
			hover := line.Hovered()
			line.Children(func() {
				face := CardFace(t)
				switch {
				case on:
					face = t.Accent
				case hover:
					face = t.SurfaceHover
				}
				// The pinned cells come first in the row, as on screen: a
				// row is named by its cells' text in the order they are
				// built, and the strip, absolute, paints and takes the
				// pointer above the others wherever it is built.
				if len(pinned) > 0 {
					pinnedStrip(c, t, x, x > 0, pinW, face, func() {
						for _, i := range pinned {
							pick := bodyCell(c, b, selected, row, i)
							changed, submitted = changed || pick.Changed, submitted || pick.Activated
						}
					})
				}
				ui.Box(c).Width(pinW).Shrink(0)
				for _, i := range rest {
					pick := bodyCell(c, b, selected, row, i)
					changed, submitted = changed || pick.Changed, submitted || pick.Activated
				}
			})
		}).Grow(1).MinWidth(0).RowWidth(pinW + restW).TrackScroll(scroll)
		head.ScrollWith(list)
		changed = changed || list.Changed()
		submitted = submitted || list.Submitted()
		search = tableKeys(list, b.focus, len(pinned))
	})
	return changed, submitted, search
}

// flexMin is the least width of a column sharing the room, as the
// Table's.
const flexMin = 60

// restMin is the least room a pinned table leaves the other columns.
const restMin = 200

// pinnedStrip lays the pinned cells over the start of a row, shift to the
// right of where the row put them, on an opaque face, with a border at its
// end once columns scroll under it (edge).
func pinnedStrip(c *ui.Context, t *ui.Theme, shift float32, edge bool, width float32, face ui.Color, cells func()) {
	strip := ui.Row(c).Absolute().Left(0).Top(0).Bottom(0).Width(width).AlignItems(ui.Stretch).Background(face).Translate(shift, 0)
	if edge {
		strip.BorderWidth(0, 1, 0, 0).BorderColor(t.Border)
	}
	strip.Children(cells)
}

// cellBox is a cell's box at its column's width, or sharing the room.
func cellBox(c *ui.Context, t *ui.Theme, col Column) ui.Element {
	box := ui.Row(c).Key(col.ID).Padding(t.Space(1.5), t.Space(2.5)).AlignItems(ui.Center).Clip()
	if col.Width > 0 {
		box.Width(col.Width).Shrink(0)
	} else {
		box.Grow(1).Shrink(1).MinWidth(max(col.MinWidth, flexMin))
	}
	switch col.Align {
	case ui.Center:
		box.Justify(ui.Center)
	case ui.End:
		box.Justify(ui.End)
	}
	return box
}

func bodyCell(c *ui.Context, b Board, selected *int, row, i int) CellPick {
	var pick CellPick
	cellBox(c, c.Theme(), b.Columns[i]).Children(func() {
		pick = Cell(c, selected, row, func() {
			if b.Cell != nil {
				b.Cell(c, row, i)
			}
		})
	})
	return pick
}

// headCell is a column's title; a click on a Sortable one sorts the rows
// by it, the other way when it sorts by it already.
func headCell(c *ui.Context, t *ui.Theme, b Board, col Column) {
	box := cellBox(c, t, col)
	var order *ui.SortOrder
	if b.State != nil {
		order = b.State.Sort
	}
	box.Children(func() {
		ui.Text(c, col.Title).SingleLine().FontWeight(600).TextColor(t.TextMuted)
		if order != nil && order.Column == col.ID && col.ID != "" {
			sortArrow(c, t, order.Descending)
		}
	})
	if col.Sortable && order != nil && box.Clicked() {
		if order.Column == col.ID {
			order.Descending = !order.Descending
		} else {
			*order = ui.SortOrder{Column: col.ID}
		}
	}
}

// sortArrow is the Table's: up for ascending, down for descending.
func sortArrow(c *ui.Context, t *ui.Theme, descending bool) {
	ui.Box(c).Size(t.Space(2.5), t.Space(2.5)).Shrink(0).MarginStart(t.Space(1)).Draw(func(p *ui.Painter, r ui.Rect) {
		var path ui.Path
		if descending {
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
		} else {
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.7).LineTo(r.X+r.W*0.5, r.Y+r.H*0.3).LineTo(r.X+r.W*0.9, r.Y+r.H*0.7)
		}
		p.StrokePath(&path, 1.5, t.TextMuted)
	})
}

func pinnedColumns(cols []Column) bool {
	for _, col := range cols {
		if col.Pinned {
			return true
		}
	}
	return false
}

// CardFace is the face of the main content card, which tables sit on:
// pinned cells take it, so the columns scrolling under them stay hidden.
func CardFace(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Surface
	}
	return t.Background
}
