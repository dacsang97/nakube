package ui

import (
	"maps"
	"slices"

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
// Header clicks sort, drags reorder within the pinned or scrolling strip,
// and trailing-edge drags resize. A cell press chooses its row.
func pinnedBody(c *ui.Context, t *ui.Theme, b Board) (changed, submitted, search bool) {
	var selected *int
	if b.State != nil {
		selected = b.State.Selected
	}
	rowH := t.Space(8)
	box := ui.Column(c).Grow(1).MinWidth(0).FillHeight().Label("Pinned table")
	layout := ui.Local(box, "columns", func() ui.TableLayout { return ui.TableLayout{} })
	if b.State != nil {
		layout = &b.State.Columns
	}
	drag := ui.Local(box, "column-drag", func() pinnedDrag { return pinnedDrag{} })
	if (drag.moving || drag.resizing) && !slices.ContainsFunc(b.Columns, func(col Column) bool {
		return columnID(col) == drag.id
	}) {
		*drag = pinnedDrag{}
	}
	order := pinnedOrder(b.Columns, layout.Order)
	cols := b.Columns
	widths := layout.Widths
	if drag.widths != nil {
		widths = drag.widths
	}
	if len(widths) != 0 {
		cols = slices.Clone(cols)
		for i, col := range cols {
			if w, ok := widths[columnID(col)]; ok {
				cols[i].Width = max(w, col.MinWidth, flexMin)
			}
		}
	}
	heads := make([]ui.Element, len(cols))
	scroll := ui.Local(box, "hscroll", func() ui.ScrollState { return ui.ScrollState{} })
	// The pane's width as the last frame laid it out; unknown (0) in the
	// first, which pins every Pinned column. While it moves, as the window
	// or a drawer resizes, each build asks for one more, so the pins end
	// planned for the width the pane comes to rest at.
	room := box.Bounds().W
	if seen := ui.Local(box, "room", func() float32 { return -1 }); *seen != room {
		*seen = room
		c.Invalidate()
	}
	var pinned, rest []int
	var pinW, restW, budget float32
	for _, i := range order {
		col := cols[i]
		pinWidth := col.Width
		if drag.resizing && drag.id == columnID(col) {
			pinWidth = drag.width // keep the pressed grip in its strip until release
		}
		if col.Pinned && (room == 0 || budget+pinWidth+restMin <= room) {
			pinned = append(pinned, i)
			pinW += col.Width
			budget += pinWidth
			continue
		}
		rest = append(rest, i)
		if col.Width > 0 {
			restW += col.Width
		} else {
			restW += max(col.MinWidth, flexMin)
		}
	}
	x := scroll.X
	box.Children(func() {
		head := ui.Row(c).Height(rowH).Shrink(0).AlignItems(ui.Stretch).Clip().Label("Table header")
		head.Children(func() {
			// As wide as the rows: at least the columns, else the pane.
			ui.Row(c).Grow(1).Shrink(0).MinWidth(pinW + restW).AlignItems(ui.Stretch).Children(func() {
				ui.Box(c).Width(pinW).Shrink(0)
				for _, i := range rest {
					heads[i] = headCell(c, t, b, cols[i])
				}
			})
			if len(pinned) > 0 {
				pinnedStrip(c, t, 0, x > 0, pinW, CardFace(t), func() {
					for _, i := range pinned {
						heads[i] = headCell(c, t, b, cols[i])
					}
				})
			}
			editPinnedColumns(c, t, b, cols, heads, order, pinned, rest, layout, drag)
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
							pick := bodyCell(c, b, cols[i], selected, row, i)
							changed, submitted = changed || pick.Changed, submitted || pick.Activated
						}
					})
				}
				ui.Box(c).Width(pinW).Shrink(0)
				for _, i := range rest {
					pick := bodyCell(c, b, cols[i], selected, row, i)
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
	box := ui.Row(c).Key(columnID(col)).Padding(t.Space(1.5), t.Space(2.5)).AlignItems(ui.Center).Clip()
	if col.Width > 0 {
		box.Width(col.Width).Shrink(0)
	} else {
		box.Grow(1).Shrink(1).MinWidth(max(col.MinWidth, flexMin))
	}
	return box
}

func bodyCell(c *ui.Context, b Board, col Column, selected *int, row, i int) CellPick {
	var pick CellPick
	cellBox(c, c.Theme(), col).Children(func() {
		pick = Cell(c, selected, row, func() {
			if b.Cell != nil {
				b.Cell(c, row, i)
			}
		})
	})
	return pick
}

func headCell(c *ui.Context, t *ui.Theme, b Board, col Column) ui.Element {
	box := cellBox(c, t, col).Role(ui.RoleColumnHeader)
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
	return box
}

func columnID(col Column) string {
	if col.ID != "" {
		return col.ID
	}
	return col.Title
}

func pinnedOrder(cols []Column, ids []string) []int {
	order := make([]int, 0, len(cols))
	for _, id := range ids {
		i := slices.IndexFunc(cols, func(col Column) bool { return columnID(col) == id })
		if i >= 0 && !slices.Contains(order, i) {
			order = append(order, i)
		}
	}
	for i := range cols {
		if !slices.Contains(order, i) {
			order = append(order, i)
		}
	}
	return order
}

type pinnedDrag struct {
	id               string
	dx, width, x     float32
	widths           map[string]float32
	moving, resizing bool
}

func editPinnedColumns(c *ui.Context, t *ui.Theme, b Board, cols []Column, heads []ui.Element, order, pinned, rest []int, layout *ui.TableLayout, drag *pinnedDrag) {
	for _, strip := range [][]int{pinned, rest} {
		for pos, i := range strip {
			col, h := cols[i], heads[i]
			id := columnID(col)
			h.Children(func() {
				edge := ui.Box(c).Absolute().Top(0).Bottom(0).Right(0).Width(6).Cursor(ui.CursorResizeEW)
				if dx, _, held := edge.Dragged(); held {
					if drag.id != id || !drag.resizing {
						*drag = pinnedDrag{id: id, width: h.Bounds().W, resizing: true}
					}
					drag.dx += dx
					if dx != 0 {
						if drag.widths == nil {
							drag.widths = maps.Clone(layout.Widths)
							if drag.widths == nil {
								drag.widths = make(map[string]float32)
							}
							// Hold preceding flex columns still so the grip follows the pointer.
							for _, prev := range strip[:pos] {
								if cols[prev].Width == 0 {
									drag.widths[columnID(cols[prev])] = heads[prev].Bounds().W
								}
							}
						}
						drag.widths[id] = max(drag.width+drag.dx, col.MinWidth, flexMin)
						c.Invalidate()
					}
				}
				edge.Draw(func(p *ui.Painter, r ui.Rect) {
					color := t.Border
					if edge.Hovered() || edge.Pressed() {
						color = t.Accent
					}
					p.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y + r.H/4, W: 1, H: r.H / 2}, color, 0)
				})
				if drag.id == id && drag.resizing && !edge.Pressed() {
					if drag.widths != nil {
						layout.Widths = drag.widths
					}
					*drag = pinnedDrag{}
					c.Invalidate()
				}
			})

			if dx, _, held := h.Dragged(); held {
				if drag.id != id {
					r := h.Bounds()
					*drag = pinnedDrag{id: id, x: r.X, width: r.W}
				}
				drag.dx += dx
				if drag.dx > 4 || drag.dx < -4 {
					drag.moving = true
				}
				if drag.moving {
					h.Translate(drag.dx, 0).Background(t.SurfacePressed)
				}
				continue
			}
			if drag.id == id && drag.moving {
				movePinnedColumn(cols, heads, order, strip, pos, *drag, layout)
				*drag = pinnedDrag{}
				c.Invalidate()
				continue
			}
			if drag.id == id && !drag.resizing {
				*drag = pinnedDrag{}
			}
			if b.State != nil && b.State.Sort != nil && col.Sortable && h.Clicked() {
				sort := b.State.Sort
				if sort.Column == col.ID {
					sort.Descending = !sort.Descending
				} else {
					*sort = ui.SortOrder{Column: col.ID}
				}
			}
		}
	}
}

func movePinnedColumn(cols []Column, heads []ui.Element, order, strip []int, from int, drag pinnedDrag, layout *ui.TableLayout) {
	to := from
	for drag.dx > 0 && to+1 < len(strip) {
		n := heads[strip[to+1]].Bounds()
		if drag.x+drag.width+drag.dx <= n.X+n.W/2 {
			break
		}
		to++
	}
	for drag.dx < 0 && to > 0 {
		n := heads[strip[to-1]].Bounds()
		if drag.x+drag.dx >= n.X+n.W/2 {
			break
		}
		to--
	}
	if to == from {
		return
	}
	start, end := slices.Index(order, strip[from]), slices.Index(order, strip[to])
	id := order[start]
	if start < end {
		copy(order[start:end], order[start+1:end+1])
	} else {
		copy(order[end+1:start+1], order[end:start])
	}
	order[end] = id
	ids := make([]string, len(order))
	for k, i := range order {
		ids[k] = columnID(cols[i])
	}
	layout.Order = ids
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
