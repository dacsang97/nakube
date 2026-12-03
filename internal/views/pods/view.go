package pods

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Column positions, in the order columns returns them.
const (
	colName = iota
	colNamespace
	colContainers
	colCPU
	colMemory
	colRestarts
	colOwner
	colNode
	colQoS
	colAge
	colStatus
)

// Draw paints the pod list. onOpen follows a Controlled By or Node link in
// table row row to that object (a Node's namespace is ""). tools, when non-nil, draws extra
// toolbar controls, as the namespace selector; onCreate, when non-nil, shows
// "+ Create".
func Draw(c *ui.Context, t *ui.Theme, page Page, tools func(), query *string, state *ui.ListState, loading bool, now time.Time, onOpen func(row int, kind, namespace, name string), onCreate func()) kit.Selection {
	empty := page.Empty
	if empty == "" {
		empty = "No pods"
	}
	if page.Total > 0 && len(page.Rows) == 0 {
		empty = "No matches"
	}
	return kit.DrawBoard(c, t, kit.Board{
		Title:    "Pods",
		Count:    kit.Count(len(page.Rows), page.Total),
		Empty:    empty,
		Loading:  loading,
		Query:    query,
		Tools:    tools,
		OnCreate: onCreate,
		Hint:     "Search pods",
		Columns:  columns(c, t, page),
		Rows:     len(page.Rows),
		State:    state,
		Cell: func(c *ui.Context, row, col int) {
			var open func(kind, namespace, name string)
			if onOpen != nil {
				open = func(kind, namespace, name string) { onOpen(row, kind, namespace, name) }
			}
			cell(c, t, page.Rows[row], col, kit.Chosen(state, row, col), now, open)
		},
	})
}

// columns are the Pods table's. The pinned Name column is as wide as the
// longest name shown, between nameMin and nameMax, so names are not cut
// where there is room for them.
func columns(c *ui.Context, t *ui.Theme, page Page) []kit.Column {
	longest := ""
	for _, row := range page.Rows {
		if len(row.Name) > len(longest) {
			longest = row.Name
		}
	}
	w, _ := c.MeasureText(0, ui.Span{Text: longest, Size: t.FontSize})
	name := min(max(w+2*cellPad+2, nameMin), nameMax)
	return []kit.Column{
		{ID: ColName, Title: "Name", Width: name, Sortable: true, Pinned: true},
		{ID: ColNamespace, Title: "Namespace", Width: 120, Sortable: true},
		{ID: ColContainers, Title: "Containers", Width: 96},
		{ID: ColCPU, Title: "CPU", Width: 84, Align: ui.End, Sortable: true},
		{ID: ColMemory, Title: "Memory", Width: 84, Align: ui.End, Sortable: true},
		{ID: ColRestarts, Title: "Restarts", Width: 84, Align: ui.End, Sortable: true},
		{ID: ColOwner, Title: "Controlled By", Width: 110, Sortable: true},
		{ID: ColNode, Title: "Node", MinWidth: 120, Sortable: true},
		{ID: ColQoS, Title: "QoS", Width: 96, Sortable: true},
		{ID: ColAge, Title: "Age", Width: 56, Align: ui.End, Sortable: true},
		{ID: ColStatus, Title: "Status", Width: 120, Sortable: true},
	}
}

// Name column bounds, and a cell's padding on each side.
const (
	nameMin float32 = 220
	nameMax float32 = 400
	cellPad float32 = 10
	// linkOverflow is how far a link's hit area reaches past the row,
	// above and below.
	linkOverflow = 9
)

func cell(c *ui.Context, t *ui.Theme, row Row, col int, on bool, now time.Time, onOpen func(kind, namespace, name string)) {
	switch col {
	case colName:
		kit.Line(c, t, row.Name, kit.ToneNone, on)
	case colNamespace:
		kit.Line(c, t, row.Namespace, kit.ToneNone, on)
	case colContainers:
		containerDots(c, t, row.Dots)
	case colCPU:
		usage(c, t, row.Known, kit.CPUText(row.CPU), on)
	case colMemory:
		usage(c, t, row.Known, kit.ByteText(int64(row.Mem)), on)
	case colRestarts:
		tone := kit.ToneNone
		if row.Restarts > 0 {
			tone = kit.ToneWarn
		}
		kit.Line(c, t, strconv.Itoa(int(row.Restarts)), tone, on)
	case colOwner:
		link(c, t, row.Owner.Kind, row.Owner.Kind+" "+row.Owner.Name, row.Owner.Linked && onOpen != nil, on, func() {
			onOpen(row.Owner.Kind, row.Namespace, row.Owner.Name)
		})
	case colNode:
		link(c, t, row.Node, row.Node, row.Node != "" && onOpen != nil, on, func() {
			onOpen("Node", "", row.Node)
		})
	case colQoS:
		kit.Line(c, t, row.QoS, kit.ToneNone, on)
	case colAge:
		kit.Line(c, t, kit.Age(row.Created, now), kit.ToneMuted, on)
	case colStatus:
		kit.Line(c, t, row.Status, row.StatusTone, on)
	}
}

// usage is N/A when metrics-server has no reading, never a zero.
func usage(c *ui.Context, t *ui.Theme, known bool, text string, on bool) {
	if !known {
		kit.Line(c, t, "N/A", kit.ToneMuted, on)
		return
	}
	kit.Line(c, t, text, kit.ToneNone, on)
}

// containerDots draws a square per container. Init containers are hollow,
// so the app containers stand out.
func containerDots(c *ui.Context, t *ui.Theme, dots []Dot) {
	ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(3).AlignItems(ui.Center).Children(func() {
		for _, d := range dots {
			color := dotColor(t, d.State)
			box := ui.Box(c).Size(8, 8).Radius(1).Shrink(0).Tooltip(d.Text).Label(d.Text)
			if d.Init {
				box.Border(1.5, color)
			} else {
				box.Background(color)
			}
		}
	})
}

func dotColor(t *ui.Theme, state DotState) ui.Color {
	switch state {
	case DotReady:
		return t.Success
	case DotRunning, DotWaiting:
		return t.Warning
	case DotFailed:
		return t.Danger
	default:
		return t.TextMuted
	}
}

// link is text that opens its object. Unlinked, or with no open, it is
// plain text.
func link(c *ui.Context, t *ui.Theme, text, tip string, linked, on bool, open func()) {
	if !linked {
		kit.Line(c, t, text, kit.ToneNone, on)
		return
	}
	// The hit area stays 40px tall for an easy press, but a negative
	// margin lets it overflow the row, which keeps the table's 34px rows.
	e := ui.ButtonBase(c).Role(ui.RoleButton).Grow(1).Shrink(1).MinWidth(40).MinHeight(40).Margin(-linkOverflow, 0).
		Justify(ui.Start).Padding(1).Radius(4).Border(1, ui.Transparent).Tooltip(tip).Label("Open " + tip)
	color := t.Accent
	if on {
		color = t.AccentText
	} else if e.Hovered() {
		color = t.AccentHover
	}
	e.Children(func() {
		ui.Text(c, text).SingleLine().TextColor(color)
	})
	// The link opens on the press, not the release: the press also chooses
	// the row (kit.Cell), which opens the drawer and narrows the table, so
	// by the release the link may have moved from under the pointer. The
	// press lands in the next frame, after the row's choice, so the linked
	// object opens over the pod.
	pressed := ui.Local(e, "press", func() bool { return false })
	e.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			*pressed = true
		}
		return false
	})
	// The table owns Enter for row submission; the focused link must
	// claim it more narrowly. Register both keys on every frame.
	enter, space := e.Shortcut(0, ui.KeyEnter), e.Shortcut(0, ui.KeySpace)
	if *pressed || enter || space {
		*pressed = false
		open()
	}
}
