package ui

import (
	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"
)

// Column is one board column. Width 0 shares the room the fixed columns leave.
// ID is the sort key; it must stay stable when a screen reorders columns.
type Column struct {
	ID, Title       string
	Width, MinWidth float32
	Sortable        bool
	// Pinned keeps the column at the table's left edge while the others
	// scroll sideways under it, as the name and status of a row, so they
	// always show. Pinned columns gather at the edge in column order,
	// ahead of the rest whatever their place, and have a Width
	// (pinnedBody).
	Pinned bool
}

// Selection reports the current table row and what the user did to it
// this frame. Changed is a new choice. Submitted is the chosen row
// activated without a new choice: a press on it again (Cell), a double
// click, or Enter (the table's Submitted).
type Selection struct {
	Index     int
	Valid     bool
	Changed   bool
	Submitted bool
}

// CellPick is what a press in a Cell did to its table's choice, reported
// in the frame the press brings.
type CellPick struct {
	// Changed: the press chose the cell's row.
	Changed bool
	// Activated: the press was on the row already chosen, or the second
	// of a double click.
	Activated bool
}

// Cell builds a table cell whose text the user can select and copy, as
// in a page: a drag selects across the cell, a double click a word, and
// Cmd+C (Ctrl+C), Edit › Copy or the context menu copies the selection.
// The table's row would otherwise own the text, as a control does, and
// take every press. A press in the cell still chooses the row when
// selected, the table's ListState.Selected, is set: *selected becomes row
// (Changed), or, with row chosen already, the press activates it
// (Activated), as a click on it again or a double click would. A nil
// selected only makes the text selectable.
func Cell(c *ui.Context, selected *int, row int, content func()) CellPick {
	box := ui.Box(c).FillWidth().MinWidth(0).Selectable()
	var pick CellPick
	if selected != nil {
		press := ui.Local(box, "press", func() int { return 0 })
		if clicks := *press; clicks > 0 {
			*press = 0
			pick.Changed = *selected != row
			pick.Activated = !pick.Changed || clicks > 1
			*selected = row
		}
		// The press goes on to the text, which starts a selection there;
		// the next frame applies the choice.
		box.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
				*press = max(ev.Clicks, 1)
			}
			return false
		})
		if *selected == row {
			// The chosen row is in the accent color, where the theme's
			// highlight would not show.
			box.SelectionColor(ui.RGBA(255, 255, 255, 0.35))
		}
	}
	box.Children(content)
	return pick
}

// Board is a searchable resource list. Screens own row semantics and render
// selected details in the shell panel. A nil Query hides the field. A nil
// Filter, or no Filters, hides the switch. Tools, when non-nil, draws extra
// controls, as the namespace selector, at the start of the toolbar row.
type Board struct {
	Title           string
	Count           string
	Err             string
	Notice          string
	Empty           string
	Loading         bool
	LiveUnavailable bool
	Query           *string
	Hint            string
	Filters         []string
	Filter          *int
	Columns         []Column
	Rows            int
	State           *ui.ListState
	Cell            func(c *ui.Context, row, col int)
	Tools           func()
	// OnRefresh, when non-nil, shows a Refresh button; OnCreate a
	// "+ Create" one, at the end of the header row.
	OnRefresh func()
	OnCreate  func()
	// focus is the keyboard's requests to this board this build: its
	// search field (FocusSearch, "/"), its table (FocusTable), or the
	// focus nowhere as the board began to build (tableKeys).
	focus boardFocus
}

// boardFocus is what a board is asked to do with the keyboard focus.
type boardFocus struct {
	search, table, lost bool
}

type boardFocusKey struct{}

// focusRequests are the window's requests to the board it shows, kept on
// its root until a board takes them or DropFocusRequests.
func focusRequests(c *ui.Context) *boardFocus {
	return ui.Local(c.Root(), boardFocusKey{}, func() boardFocus { return boardFocus{} })
}

// FocusSearch asks the board the window builds next to move the keyboard
// focus to its search field, as Cmd+F does.
func FocusSearch(c *ui.Context) { focusRequests(c).search = true }

// FocusTable asks the board the window builds next to move the keyboard
// focus to its table, as closing the drawer beside it does.
func FocusTable(c *ui.Context) { focusRequests(c).table = true }

// DropFocusRequests forgets the requests no board took in this build, as
// on a screen without one, so that the next board does not take the
// focus later.
func DropFocusRequests(c *ui.Context) { *focusRequests(c) = boardFocus{} }

// ListFocus applies the board's keyboard behavior to a custom list layout.
// Create it on the list's stable container before building its controls.
type ListFocus struct {
	query *bool
	focus boardFocus
}

// TakeListFocus consumes the current window's requests for this list.
func TakeListFocus(c *ui.Context, list ui.Element, searchable bool) ListFocus {
	req := focusRequests(c)
	focus := *req
	*req = boardFocus{}
	focus.lost = !c.Root().FocusWithin()
	var query *bool
	if searchable {
		// The table asks after the search field has built, for next frame.
		query = ui.Local(list, "focus-search", func() bool { return false })
		*query = *query || focus.search
	}
	return ListFocus{query: query, focus: focus}
}

// SearchField applies a pending search shortcut to the field.
func (f ListFocus) SearchField(field ui.Element) {
	focusSearchField(f.query, field)
}

// Table restores focus or listens for "/" from the table.
func (f ListFocus) Table(c *ui.Context, table ui.Element) {
	f.afterTable(c, tableKeys(table, f.focus, 0))
}

func (f ListFocus) afterTable(c *ui.Context, search bool) {
	if search && f.query != nil {
		*f.query = true
		c.After(0)
	}
}

func focusSearchField(request *bool, field ui.Element) {
	if request != nil && *request {
		*request = false
		field.Focus().ScrollIntoView()
	}
}

// DrawBoard paints a board. It does not load, search, or sort the rows.
func DrawBoard(c *ui.Context, t *ui.Theme, b Board) Selection {
	changed, submitted, search := false, false, false
	board := ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Gap(12)
	focus := TakeListFocus(c, board, b.Query != nil)
	b.focus = focus.focus
	board.Children(func() {
		DrawHeader(c, t, Header{
			Title: b.Title, Count: b.Count, Tools: b.Tools, Query: b.Query, Hint: b.Hint,
			Filters: b.Filters, Filter: b.Filter, OnRefresh: b.OnRefresh, OnCreate: b.OnCreate,
			FocusQuery: focus.query,
		})
		if b.LiveUnavailable {
			ui.Text(c, "Live updates unavailable").FontSize(12).TextColor(t.TextMuted)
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
			if pinnedColumns(b.Columns) {
				changed, submitted, search = pinnedBody(c, t, b)
			} else {
				changed, submitted, search = boardBody(c, b)
			}
		}
	})
	focus.afterTable(c, search)
	index := selectedRow(b)
	return Selection{Index: index, Valid: index >= 0, Changed: changed, Submitted: submitted}
}

// Header is the row heading every list, the same on each screen: the
// title with its row count, the screen's Tools (the namespace selector),
// the search field, the Filters switch, Refresh and "+ Create". Nil and
// empty parts are left out.
type Header struct {
	Title, Count string
	Tools        func()
	Query        *string
	Hint         string
	Filters      []string
	Filter       *int
	OnRefresh    func()
	OnCreate     func()
	// FocusQuery, set, moves the keyboard focus to the search field once.
	FocusQuery *bool
}

// Header widths: the least the search field and the tools (a namespace
// selector) shrink to, the room they ask for when there is plenty, an
// icon button's width, and a labeled button's inset around its text.
const (
	searchMin   = 120
	toolsLeast  = 120
	toolsRoom   = 200
	searchRoom  = 200
	iconButton  = 32
	headerGap   = 8
	buttonInset = 24
)

// DrawHeader paints a list's header row. The title never shrinks; the
// tools and the search field shrink to toolsLeast and searchMin. Where the
// row, as the last frame laid it out, has no room for every part at its
// ease, Refresh and Create become icon buttons named by tooltips and the
// Filters switch moves to a row below; where even that does not fit, the
// controls take a line of their own under the title. No control is cut
// off.
func DrawHeader(c *ui.Context, t *ui.Theme, h Header) {
	box := ui.Column(c).Gap(headerGap).MinWidth(0).Label("List header")
	room := box.Bounds().W
	if seen := ui.Local(box, "room", func() float32 { return 0 }); *seen != room {
		*seen = room
		c.After(0)
	}
	need, least, controlsLeast := headerNeed(c, t, h)
	compact := room > 0 && room < need
	// stacked: not even the compact row fits, so the controls take a line
	// of their own under the title.
	stacked := room > 0 && room < least
	filters := len(h.Filters) > 0 && h.Filter != nil
	title := func() {
		ui.Row(c).Gap(headerGap).AlignItems(ui.Baseline).Shrink(0).Children(func() {
			ui.Text(c, h.Title).FontSize(22).Bold().SingleLine()
			if h.Count != "" {
				ui.Text(c, h.Count).TextColor(t.TextMuted).SingleLine()
			}
		})
	}
	controls := func() {
		if h.Tools != nil {
			h.Tools()
		}
		if h.Query != nil {
			hint := h.Hint
			if hint == "" {
				hint = "Search"
			}
			field := ui.SearchField(c, h.Query).Grow(1).Shrink(1).MinWidth(searchMin).Label(hint)
			focusSearchField(h.FocusQuery, field)
		} else {
			ui.Box(c).Grow(1)
		}
		if filters && !compact {
			ui.Segmented(c, h.Filter, h.Filters...).Shrink(0).Label("Filter")
		}
		if h.OnRefresh != nil && headerButton(c, t, lucide.RefreshCw, "Refresh", "Refresh", compact).Clicked() {
			h.OnRefresh()
		}
		if h.OnCreate != nil && headerButton(c, t, lucide.Plus, "+ Create", "Create", compact).Clicked() {
			h.OnCreate()
		}
	}
	box.Children(func() {
		if stacked {
			title()
			// The controls share their line, each shrunk toward its least,
			// and wrap only where even that does not fit.
			line := ui.Row(c).Gap(headerGap).AlignItems(ui.Center).MinWidth(0)
			if room < controlsLeast {
				line.Wrap()
			}
			line.Children(controls)
		} else {
			ui.Row(c).Gap(headerGap).AlignItems(ui.Center).MinWidth(0).Children(func() {
				title()
				controls()
			})
		}
		if filters && compact {
			ui.Segmented(c, h.Filter, h.Filters...).AlignSelf(ui.Start).Label("Filter")
		}
	})
}

// headerButton is a labeled button, or in a compact header its icon named
// by tip.
func headerButton(c *ui.Context, t *ui.Theme, icon, label, tip string, compact bool) ui.Element {
	if !compact {
		return ui.Button(c, label).Shrink(0)
	}
	return ActionButton(c, t, Icon(icon), label, false, false).Tooltip(tip)
}

// headerNeed is the width the header row takes with every part at its
// ease (labeled buttons, the filter switch inline); least, the width it
// takes compact: the tools and search at their least, icon buttons,
// the filters on a line of their own.
func headerNeed(c *ui.Context, t *ui.Theme, h Header) (need, least, controls float32) {
	text := func(s string, size float32, weight int) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return w
	}
	size := t.FontSize
	need = text(h.Title, 22, 700)
	if h.Count != "" {
		need += headerGap + text(h.Count, size, 0)
	}
	title := need
	least = need
	if h.Tools != nil {
		need += headerGap + toolsRoom
		least += headerGap + toolsLeast
	}
	if h.Query != nil {
		need += headerGap + searchRoom
		least += headerGap + searchMin
	}
	if len(h.Filters) > 0 && h.Filter != nil {
		for _, f := range h.Filters {
			need += text(f, size, 0) + buttonInset
		}
		need += headerGap
	}
	if h.OnRefresh != nil {
		need += headerGap + text("Refresh", size, 0) + buttonInset
		least += headerGap + iconButton
	}
	if h.OnCreate != nil {
		need += headerGap + text("+ Create", size, 0) + buttonInset
		least += headerGap + iconButton
	}
	// controls is least without the title: the controls' line when they
	// stack under it.
	return need, least, least - title - headerGap
}

func note(c *ui.Context, t *ui.Theme, b Board) {
	if b.Err != "" {
		ui.Text(c, b.Err).TextColor(t.Danger)
	}
	if b.Notice != "" {
		ui.Text(c, b.Notice).TextColor(t.TextMuted)
	}
}

func boardBody(c *ui.Context, b Board) (changed, submitted, search bool) {
	var selected *int
	if b.State != nil {
		selected = b.State.Selected
	}
	// mygo's Table reports Changed for a sortable header's click as for a
	// new choice; only the choice is the board's. Compare the selection
	// around the build to tell them apart.
	before := -2
	if selected != nil {
		before = *selected
	}
	table := ui.Table(c, b.State, tableColumns(b.Columns), b.Rows, func(row, col int) {
		if b.Cell == nil {
			return
		}
		pick := Cell(c, selected, row, func() { b.Cell(c, row, col) })
		changed = changed || pick.Changed
		submitted = submitted || pick.Activated
	}).Grow(1).MinWidth(0).FillHeight()
	if selected != nil && *selected == before {
		return changed, submitted || table.Submitted(), tableKeys(table, b.focus, 0)
	}
	return changed || table.Changed(), submitted || table.Submitted(), tableKeys(table, b.focus, 0)
}

// tableKeys keeps the keyboard on a board's table. "/" there asks for the
// search field (search), and FocusTable has the table take the focus, as
// the drawer closing does, whose buttons had it. A Cell takes the focus
// when pressed, for its text; when the pins change, as a drawer opening
// narrows the pane, it moves between the pinned strip and its row as
// another element, and the focus would go nowhere with the one gone: the
// table takes it back, so the arrows and Enter go on choosing rows.
// focus.lost is sampled before the board's header builds, whose popovers
// take the focus outside the window's root.
func tableKeys(table ui.Element, focus boardFocus, pins int) (search bool) {
	type held struct {
		within, moved bool
		pins          int
	}
	h := ui.Local(table, "focus-held", func() held { return held{pins: pins} })
	within := table.FocusWithin()
	if focus.table || h.within && !within && h.moved && focus.lost {
		table.Focus()
		within = true
	}
	h.within, h.moved, h.pins = within, h.pins != pins, pins
	return table.Shortcut(0, ui.KeySlash)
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
		}
	}
	return out
}

func boardSkeleton(c *ui.Context, t *ui.Theme, cols []Column) {
	columns := tableColumns(cols)
	if len(columns) == 0 {
		columns = []ui.TableColumn{{}, {}, {}}
	}
	for i := range columns {
		columns[i].Sortable = false
	}
	Status(c, "Loading").MinHeight(0).Children(func() {
		ui.Table(c, nil, columns, 6, func(_, _ int) {
			Bar(c, t, 0, 12)
		}).Grow(1).MinWidth(0).FillHeight()
	})
}
