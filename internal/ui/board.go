package ui

import "github.com/egoist/mygo/ui"

// Column is one board column. Width 0 shares the room the fixed columns leave.
// ID is the sort key; it must stay stable when a screen reorders columns.
type Column struct {
	ID, Title       string
	Width, MinWidth float32
	Sortable        bool
	Align           ui.Align
}

// Selection reports the current table row and what the user did to it
// this frame. Changed is a new choice. Submitted is the chosen row
// activated without a new choice: a click on it again (ChosenCell), a
// double click, or Enter (the table's Submitted).
type Selection struct {
	Index     int
	Valid     bool
	Changed   bool
	Submitted bool
}

// ChosenCell builds a table cell with content. In the row already chosen
// it also takes the click, which the table reports only when it changes
// the choice, and reports it: a screen opens that row again. Other rows
// are built bare, so a click on them still chooses them.
func ChosenCell(c *ui.Context, chosen bool, content func()) bool {
	if !chosen {
		content()
		return false
	}
	cell := ui.Box(c).FillWidth().MinWidth(0)
	cell.Children(content)
	return cell.Clicked()
}

// Board is a searchable resource list. Screens own row semantics and render
// selected details in the shell panel. A nil Query hides the field. A nil
// Filter, or no Filters, hides the switch. Tools, when non-nil, draws extra
// controls, as the namespace selector, at the start of the toolbar row.
type Board struct {
	Title   string
	Count   string
	Err     string
	Notice  string
	Empty   string
	Loading bool
	Query   *string
	Hint    string
	Filters []string
	Filter  *int
	Columns []Column
	Rows    int
	State   *ui.ListState
	Cell    func(c *ui.Context, row, col int)
	Tools   func()
}

// DrawBoard paints a board. It does not load, search, or sort the rows.
func DrawBoard(c *ui.Context, t *ui.Theme, b Board) Selection {
	changed, submitted := false, false
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, b.Title).FontSize(22).Bold()
			if b.Count != "" {
				ui.Text(c, b.Count).TextColor(t.TextMuted)
			}
		})
		if b.Query != nil || (len(b.Filters) > 0 && b.Filter != nil) || b.Tools != nil {
			toolbar(c, b)
		}
		switch {
		case b.Err != "" && b.Rows == 0 && !b.Loading:
			ui.Text(c, b.Err).TextColor(t.Danger)
		case b.Loading && b.Rows == 0:
			boardSkeleton(c, t, b.Columns)
		case b.Rows == 0:
			note(c, t, b)
			text := b.Empty
			if text == "" {
				text = "None"
			}
			ui.Text(c, text).TextColor(t.TextMuted)
		default:
			note(c, t, b)
			changed, submitted = boardBody(c, b)
		}
	})
	index := selectedRow(b)
	return Selection{Index: index, Valid: index >= 0, Changed: changed, Submitted: submitted}
}

func toolbar(c *ui.Context, b Board) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if b.Tools != nil {
			b.Tools()
		}
		if b.Query != nil {
			hint := b.Hint
			if hint == "" {
				hint = "Search"
			}
			ui.SearchField(c, b.Query).Grow(1).MinWidth(160).Label(hint)
		}
		if len(b.Filters) > 0 && b.Filter != nil {
			ui.Segmented(c, b.Filter, b.Filters...).Label("Filter")
		}
	})
}

func note(c *ui.Context, t *ui.Theme, b Board) {
	if b.Err != "" {
		ui.Text(c, b.Err).TextColor(t.Danger)
	}
	if b.Notice != "" {
		ui.Text(c, b.Notice).TextColor(t.TextMuted)
	}
}

func boardBody(c *ui.Context, b Board) (changed, submitted bool) {
	activated := false
	table := ui.Table(c, b.State, tableColumns(b.Columns), b.Rows, func(row, col int) {
		if b.Cell == nil {
			return
		}
		chosen := b.State != nil && b.State.Selected != nil && *b.State.Selected == row
		if ChosenCell(c, chosen, func() { b.Cell(c, row, col) }) {
			activated = true
		}
	}).Grow(1).MinWidth(0).FillHeight()
	return table.Changed(), activated || table.Submitted()
}

func selectedRow(b Board) int {
	if b.State == nil || b.State.Selected == nil || b.Rows == 0 {
		return -1
	}
	i := *b.State.Selected
	if i < 0 || i >= b.Rows {
		return -1
	}
	return i
}

func tableColumns(cols []Column) []ui.TableColumn {
	out := make([]ui.TableColumn, len(cols))
	for i, col := range cols {
		out[i] = ui.TableColumn{
			ID:       col.ID,
			Title:    col.Title,
			Width:    col.Width,
			MinWidth: col.MinWidth,
			Sortable: col.Sortable,
			Align:    col.Align,
		}
	}
	return out
}

func boardSkeleton(c *ui.Context, t *ui.Theme, cols []Column) {
	titles := make([]string, len(cols))
	for i, col := range cols {
		titles[i] = col.Title
	}
	if len(titles) == 0 {
		titles = []string{"", "", ""}
	}
	Status(c, "Loading").Children(func() {
		ui.Row(c).Gap(16).Children(func() {
			for _, title := range titles {
				title := title
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					if title != "" {
						ui.Text(c, title).FontSize(12).TextColor(t.TextMuted).NoWrap()
						return
					}
					Bar(c, t, 72, 12)
				})
			}
		})
		for range 6 {
			ui.Row(c).Gap(16).Children(func() {
				for range titles {
					Bar(c, t, 72, 12)
				}
			})
		}
	})
}
