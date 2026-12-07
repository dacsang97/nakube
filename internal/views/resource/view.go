package resource

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Row is one table row. Kind chooses the action buttons.
type Row struct {
	Kind  string
	Name  string
	Cells []string
}

// List is a generic resource table plus the actions for the selected row.
type List struct {
	Title    string
	Err      string
	Notice   string
	Empty    string
	Loading  bool
	Columns  []string
	Rows     []Row
	Selected *int
	// State, when non-nil, is the table's list state: it carries the sort
	// the header clicks write, the column layout the user gives the table,
	// and the row keys the selection follows across re-sorts, exactly as
	// the inspect screens' — the caller keeps it per tab. Nil draws with a
	// throwaway state whose sort clicks go nowhere.
	State    *ui.ListState
	OnAction func(index int, action string)
	// Query, when non-nil, shows a search box that filters Rows by any cell
	// (and name) text, case-insensitively; while filtering, Selected is a
	// position among the visible rows and Draw reports the matching index into
	// Rows. OnRefresh, when non-nil, shows a
	// Refresh button in the header.
	Query     *string
	OnRefresh func()
	// OnCreate, when non-nil, shows a "+ Create" button beside Refresh.
	OnCreate func()
	// Tools, when non-nil, draws extra controls, as the namespace selector,
	// in the header row after the title.
	Tools func()
	// Allow, when non-nil, hides body actions it returns false for (an RBAC
	// denial). Nil shows every action.
	Allow func(action string) bool
	// Icons resolves an icon name from ActionIcon. Nil, or a nil icon,
	// draws that action's label instead.
	Icons func(name string) *ui.SVG
}

// Filter returns the indexes into list.Rows whose name or any cell contains
// query, ignoring case. A blank query keeps every row.
func Filter(rows []Row, query string) []int {
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(rows))
	for i, row := range rows {
		if query == "" || rowMatches(row, query) {
			out = append(out, i)
		}
	}
	return out
}

func rowMatches(row Row, query string) bool {
	if strings.Contains(strings.ToLower(row.Name), query) {
		return true
	}
	for _, cell := range row.Cells {
		if strings.Contains(strings.ToLower(cell), query) {
			return true
		}
	}
	return false
}

// Draw paints the list on the shared board (kit.DrawBoard): its header,
// then the table. It does not load it. The rows show in Visible's order:
// the query's matches sorted as the state's sort says, so the caller
// resolving a selection must order them the same way.
func Draw(c *ui.Context, t *ui.Theme, list List) kit.Selection {
	query := ""
	if list.Query != nil {
		query = *list.Query
	}
	state := list.State
	if state == nil {
		state = &ui.ListState{Selected: list.Selected}
	}
	var order ui.SortOrder
	if state.Sort != nil {
		order = *state.Sort
	}
	// shown maps table rows to list.Rows.
	shown := Visible(list.Columns, list.Rows, query, order)
	empty := list.Empty
	if strings.TrimSpace(query) != "" && len(shown) == 0 && len(list.Rows) > 0 {
		empty = "No matches"
	}
	count := len(shown)
	rowAt := func(row int) int {
		return shown[row]
	}
	board := kit.Board{
		Title:     list.Title,
		Err:       list.Err,
		Notice:    list.Notice,
		Empty:     empty,
		Loading:   list.Loading,
		Query:     list.Query,
		Tools:     list.Tools,
		OnRefresh: list.OnRefresh,
		OnCreate:  list.OnCreate,
		Columns:   columns(c, t, list, rowAt, count),
		Rows:      count,
		State:     state,
		Cell: func(c *ui.Context, row, col int) {
			cells := list.Rows[rowAt(row)].Cells
			if col < len(cells) {
				cell(c, t, list.Columns[col], cells[col], kit.Chosen(state, row, col))
			}
		},
	}
	if len(list.Rows) > 0 || !list.Loading {
		board.Count = kit.Count(count, len(list.Rows))
	}
	if list.State == nil && list.Selected == nil {
		board.State = nil
	}
	sel := kit.DrawBoard(c, t, board)
	if sel.Valid {
		// Selected is a position in the filtered table; report the row it is.
		sel.Index = rowAt(sel.Index)
	}
	return sel
}

// ActionBar paints every allowed action of the row's kind for the details
// drawer's header, as Lens's top-right icons, in Actions' order and its
// groups: inspect (Logs, Exec), change in the cluster, Edit (the "yaml"
// action), then the destructive ones in red. GroupGap separates the
// groups, WideGap the destructive one. The label is each icon's tooltip.
// It draws nothing when no action is allowed.
func ActionBar(c *ui.Context, t *ui.Theme, list List, index int) {
	if index < 0 || index >= len(list.Rows) {
		return
	}
	names := Allowed(Actions(list.Rows[index].Kind), list.Allow)
	if len(names) == 0 {
		return
	}
	const gap = 4
	ui.Row(c).Gap(gap).Wrap().AlignItems(ui.Center).MinWidth(0).Label("Actions").Children(func() {
		for i, action := range names {
			if i > 0 && actionGroup(action) != actionGroup(names[i-1]) {
				// The row's gap sits on both sides of the spacer.
				space := GroupGap
				if actionGroup(action) == groupDestroy {
					space = WideGap
				}
				ui.Box(c).Width(space - 2*gap).Height(1).Shrink(0)
			}
			var icon *ui.SVG
			if list.Icons != nil {
				icon = list.Icons(ActionIcon(action))
			}
			label := actionLabel(action)
			if action == "yaml" {
				label = "Edit"
			}
			b := kit.ActionButton(c, t, icon, label, Destructive(action), false)
			if tip, ok := actionTips[action]; ok {
				b.Tooltip(tip)
			}
			if b.Clicked() && list.OnAction != nil {
				list.OnAction(index, action)
			}
		}
	})
}

// Allowed keeps the actions allow accepts; a nil allow keeps all.
func Allowed(names []string, allow func(string) bool) []string {
	if allow == nil {
		return names
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if allow(name) {
			out = append(out, name)
		}
	}
	return out
}

// HeaderActions returns the action IDs promoted to the shared detail header.
func HeaderActions(kind string) (edit, remove string) {
	for _, action := range Actions(kind) {
		switch action {
		case "yaml":
			edit = action
		case "delete", "uninstall":
			remove = action
		}
	}
	return edit, remove
}

// BodyActions returns actions that need controls or context in the panel body.
func BodyActions(kind string) []string {
	edit, remove := HeaderActions(kind)
	names := Actions(kind)
	body := make([]string, 0, len(names))
	for _, action := range names {
		if action != edit && action != remove {
			body = append(body, action)
		}
	}
	return body
}

// actionIcons are the Lucide icons of the actions.
var actionIcons = map[string]string{
	"logs":      lucide.ScrollText,
	"exec":      lucide.Terminal,
	"yaml":      lucide.Pencil,
	"forward":   lucide.ArrowLeftRight,
	"delete":    lucide.Trash,
	"scale":     lucide.Scale,
	"restart":   lucide.RotateCw,
	"sync":      lucide.RefreshCw,
	"upgrade":   lucide.CircleArrowUp,
	"rollback":  lucide.RotateCcwClock,
	"uninstall": lucide.PackageX,
	"stop":      lucide.Square,
	"cordon":    lucide.Ban,
	"uncordon":  lucide.CircleCheck,
	"drain":     lucide.LogOut,
	"evict":     lucide.DoorOpen,
	"trigger":   lucide.Zap,
	"suspend":   lucide.Pause,
	"resume":    lucide.Play,
}

// ActionIcon is the icon name an action's button shows, "" for an unknown
// id.
func ActionIcon(action string) string {
	return actionIcons[action]
}

// Destructive marks actions drawn in the danger colour.
func Destructive(action string) bool {
	switch action {
	case "delete", "uninstall", "drain", "evict":
		return true
	default:
		return false
	}
}

// GroupGap separates the groups of a header's actions; WideGap sets the
// destructive group, and the utilities after it, further apart.
const (
	GroupGap float32 = 12
	WideGap  float32 = 16
)

// The groups of actionOrder, left to right.
const (
	groupInspect = iota
	groupMutate
	groupEdit
	groupDestroy
)

// actionOrder is the one order every kind's actions take, Lens's: look
// (logs, exec), change in the cluster, edit, then destroy.
var actionOrder = []string{
	"logs", "exec",
	"forward", "scale", "restart", "trigger", "suspend", "resume", "cordon", "uncordon", "drain", "sync", "rollback", "upgrade", "stop",
	"yaml",
	"evict", "delete", "uninstall",
}

func actionGroup(action string) int {
	switch action {
	case "logs", "exec":
		return groupInspect
	case "yaml":
		return groupEdit
	case "evict", "delete", "uninstall":
		return groupDestroy
	default:
		return groupMutate
	}
}

// Actions lists the action ids for a kind in actionOrder. Helm releases
// and port-forwards are not API objects, so they have no YAML or delete.
func Actions(kind string) []string {
	var names []string
	switch kind {
	case "Pod":
		names = []string{"logs", "exec", "yaml", "forward", "evict", "delete"}
	case "Deployment", "StatefulSet", "ReplicaSet":
		names = []string{"yaml", "logs", "scale", "restart", "delete"}
	case "DaemonSet":
		names = []string{"yaml", "logs", "restart", "delete"}
	case "Job":
		names = []string{"yaml", "logs", "delete"}
	case "CronJob":
		names = []string{"logs", "trigger", "suspend", "resume", "yaml", "delete"}
	case "Node":
		names = []string{"yaml", "cordon", "uncordon", "drain"}
	case "Service":
		names = []string{"yaml", "forward", "delete"}
	case "Application":
		names = []string{"sync", "rollback", "yaml", "delete"}
	case "Release":
		// Rollback lives in the Helm history panel.
		names = []string{"upgrade", "uninstall"}
	case "Forward":
		names = []string{"stop"}
	case "":
		return nil
	default:
		names = []string{"yaml", "delete"}
	}
	slices.SortStableFunc(names, func(a, b string) int {
		return slices.Index(actionOrder, a) - slices.Index(actionOrder, b)
	})
	return names
}

var actionLabels = map[string]string{
	"logs":      "Logs",
	"exec":      "Exec",
	"yaml":      "YAML",
	"forward":   "Forward",
	"delete":    "Delete",
	"scale":     "Scale",
	"restart":   "Restart",
	"sync":      "Sync",
	"upgrade":   "Upgrade",
	"rollback":  "Rollback",
	"uninstall": "Uninstall",
	"stop":      "Stop",
	"cordon":    "Cordon",
	"uncordon":  "Uncordon",
	"drain":     "Drain",
	"evict":     "Evict",
	"trigger":   "Trigger now",
	"suspend":   "Suspend",
	"resume":    "Resume",
}

// Label is an action's button text; ok is false for an unknown id.
func Label(action string) (string, bool) {
	label, ok := actionLabels[action]
	return label, ok
}

// actionTips explain, on hover, the actions whose names alone say little.
var actionTips = map[string]string{
	"cordon":   "Cordon: mark node unschedulable — new pods won't be scheduled here",
	"uncordon": "Uncordon: mark node schedulable — new pods may be scheduled here again",
	"drain":    "Drain: cordon the node and evict its pods",
}

func actionLabel(action string) string {
	if label, ok := Label(action); ok {
		return label
	}
	return action
}

// cellPad is a table cell's padding on each side, as the Table lays it.
const cellPad = 10

// columns sizes the table's columns from what they show: each shares the
// room the pane leaves, down to its longest unbreakable token (a name, an
// IP, a port) and its title, so no value wraps inside a token; past
// maxColumn a token ends in an ellipsis. Where even the least widths do
// not fit, the table scrolls sideways. Numbers and ages align right.
func columns(c *ui.Context, t *ui.Theme, list List, rowAt func(int) int, count int) []kit.Column {
	out := make([]kit.Column, len(list.Columns))
	size := t.FontSize
	measure := func(s string, weight int) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return w
	}
	for col, title := range list.Columns {
		longest, numeric := "", count > 0
		for row := range min(count, sampleRows) {
			cells := list.Rows[rowAt(row)].Cells
			if col >= len(cells) {
				continue
			}
			value := display(title, cells[col])
			if value != dash && !isNumber(value) && !isAge(title) {
				numeric = false
			}
			for _, token := range tokens(title, value) {
				if len([]rune(token)) > len([]rune(longest)) {
					longest = token
				}
			}
		}
		least := max(measure(title, 600), measure(longest, 0)) + 2*cellPad
		out[col] = kit.Column{ID: title, Title: title, MinWidth: min(least, maxColumn), Sortable: true}
		if numeric || isAge(title) {
			out[col].Align = ui.End
		}
		if title == "Name" {
			// The Name column pins at the table's left edge, as the Pods
			// board's, at the width of the longest name shown, bounded as
			// theirs. Pinned columns need a Width (pinnedBody).
			out[col].Pinned = true
			out[col].Width = min(max(least, pinNameMin), pinNameMax)
		}
	}
	return out
}

// The pinned Name column's width bounds, the Pods board's.
const (
	pinNameMin float32 = 220
	pinNameMax float32 = 400
)

// sampleRows bounds how many rows columns reads to size them; maxColumn is
// the widest a column asks to be for its longest token.
const (
	sampleRows         = 500
	maxColumn  float32 = 320
)
