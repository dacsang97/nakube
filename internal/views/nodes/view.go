package nodes

import (
	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

const (
	colName = iota
	colStatus
	colRoles
	colCPU
	colMemory
	colVersion
	colConditions
	colTaints
	colAge
)

// Draw paints the node list. It does not load it.
func Draw(c *ui.Context, t *ui.Theme, page Page, query *string, filter *int, state *ui.ListState, loading bool) kit.Selection {
	empty := "No nodes"
	if page.Total > 0 && len(page.Rows) == 0 {
		empty = "No matches"
	}
	return kit.DrawBoard(c, t, kit.Board{
		Title:   "Nodes",
		Count:   kit.Count(len(page.Rows), page.Total),
		Empty:   empty,
		Loading: loading,
		Query:   query,
		Hint:    "Search nodes",
		Filters: Filters(),
		Filter:  filter,
		Columns: columns(),
		Rows:    len(page.Rows),
		State:   state,
		Cell: func(c *ui.Context, row, col int) {
			cell(c, t, page.Rows[row], col, kit.Chosen(state, row, col))
		},
	})
}

// columns lead with the node's identity and state, pinned so they show
// however far the table scrolls sideways. The rest share the room down to
// widths that fit a single node's row in an 860px pane.
func columns() []kit.Column {
	return []kit.Column{
		{ID: ColName, Title: "Name", Width: 136, Sortable: true, Pinned: true},
		{ID: ColStatus, Title: "Status", Width: 152, Sortable: true, Pinned: true},
		{ID: ColRoles, Title: "Roles", MinWidth: 64, Sortable: true},
		{ID: ColCPU, Title: "CPU", MinWidth: 56, Sortable: true},
		{ID: ColMemory, Title: "Memory", MinWidth: 56, Sortable: true},
		{ID: ColVersion, Title: "Version", MinWidth: 56, Sortable: true},
		{ID: ColConditions, Title: "Conditions", MinWidth: 184, Sortable: true},
		{ID: ColTaints, Title: "Taints", Width: 60, Align: ui.End, Sortable: true},
		{ID: ColAge, Title: "Age", Width: 52, Align: ui.End, Sortable: true},
	}
}

func cell(c *ui.Context, t *ui.Theme, row Row, col int, on bool) {
	switch col {
	case colStatus:
		kit.Chips(c, t, row.Badges, on)
	case colName:
		nameCell(c, t, row, on)
	case colRoles:
		kit.Line(c, t, row.Roles, kit.ToneNone, on)
	case colCPU:
		kit.UsageBar(c, t, row.CPU, row.CPUMax, row.CPUKnown, row.CPUTip, on)
	case colMemory:
		kit.UsageBar(c, t, row.Mem, row.MemMax, row.MemKnown, row.MemTip, on)
	case colVersion:
		kit.Line(c, t, row.Version, kit.ToneNone, on)
	case colConditions:
		kit.Chips(c, t, row.Conditions, on)
	case colTaints:
		kit.Line(c, t, row.Taints, kit.ToneMuted, on)
	case colAge:
		kit.Line(c, t, row.Age, kit.ToneMuted, on)
	}
}

// nameCell is the node's name, led by an amber ban icon when it is
// cordoned, so the state shows with the Status column scrolled away.
func nameCell(c *ui.Context, t *ui.Theme, row Row, on bool) {
	if !row.Cordoned {
		kit.Line(c, t, row.Name, kit.ToneNone, on)
		return
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
		ink := kit.ToneWarn.Color(t)
		if on {
			ink = t.AccentText
		}
		ui.Icon(c, kit.Icon(CordonedBadge.Icon)).Size(12, 12).Shrink(0).TextColor(ink).Label("Cordoned marker").Tooltip(CordonedTip)
		kit.Line(c, t, row.Name, kit.ToneNone, on)
	})
}
