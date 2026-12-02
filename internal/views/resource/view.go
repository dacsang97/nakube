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

// Draw paints the list. It does not load it.
func Draw(c *ui.Context, t *ui.Theme, list List) kit.Selection {
	if list.Query == nil && list.OnRefresh == nil && list.OnCreate == nil && list.Tools == nil {
		ui.Text(c, list.Title).FontSize(22).Bold()
	} else {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, list.Title).FontSize(22).Bold().Shrink(0)
			if list.Tools != nil {
				list.Tools()
			}
			if list.Query != nil {
				ui.SearchField(c, list.Query).Grow(1).MinWidth(160).Label("Search")
			}
			if list.OnRefresh != nil && ui.Button(c, "Refresh").Shrink(0).Clicked() {
				list.OnRefresh()
			}
			if list.OnCreate != nil && ui.Button(c, "+ Create").Shrink(0).Clicked() {
				list.OnCreate()
			}
		})
	}
	// shown maps table rows to list.Rows; nil means every row, in order.
	var shown []int
	if list.Query != nil && strings.TrimSpace(*list.Query) != "" {
		shown = Filter(list.Rows, *list.Query)
		if len(shown) == 0 && len(list.Rows) > 0 && list.Err == "" && list.Notice == "" {
			ui.Text(c, "No matches").TextColor(t.TextMuted)
			return kit.Selection{Index: -1}
		}
	}
	switch {
	case list.Err != "":
		ui.Text(c, list.Err).TextColor(t.Danger)
	case list.Notice != "":
		ui.Text(c, list.Notice).TextColor(t.TextMuted)
	case list.Loading && len(list.Rows) == 0:
		tableSkeleton(c, t, list.Columns)
	case len(list.Rows) == 0:
		text := list.Empty
		if text == "" {
			text = "None"
		}
		ui.Text(c, text).TextColor(t.TextMuted)
	}
	if len(list.Rows) == 0 || list.Selected == nil {
		return kit.Selection{Index: -1}
	}
	count := len(list.Rows)
	if shown != nil {
		count = len(shown)
	}
	var table ui.Element
	changed, activated := false, false
	// MinWidth(0) lets this box shrink below the columns' total, so the
	// table scrolls sideways (header with it) instead of widening the page.
	ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Fill().Children(func() {
		table = ui.Table(c, &ui.ListState{Selected: list.Selected}, columns(list.Columns), count, func(row, col int) {
			i := row
			if shown != nil {
				i = shown[row]
			}
			pick := kit.Cell(c, list.Selected, row, func() { ui.Text(c, list.Rows[i].Cells[col]) })
			changed = changed || pick.Changed
			activated = activated || pick.Activated
		}).Fill()
	})
	index := *list.Selected
	valid := index >= 0 && index < count
	if shown != nil && valid {
		// Selected is a position in the filtered table; report the row it is.
		index = shown[index]
	}
	return kit.Selection{Index: index, Valid: valid, Changed: changed || table.Changed(), Submitted: activated || table.Submitted()}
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

// Buttons paints the actions for a kind as icon buttons, labeled when d is
// wide. The caller owns the selected row.
func Buttons(c *ui.Context, t *ui.Theme, kind string, icons func(string) *ui.SVG, d kit.Density, on func(string)) {
	actionButtons(c, t, Actions(kind), icons, d, on)
}

func actionButtons(c *ui.Context, t *ui.Theme, names []string, icons func(string) *ui.SVG, d kit.Density, on func(string)) {
	if len(names) == 0 {
		return
	}
	kit.ActionGrid(c).Children(func() {
		for _, action := range names {
			var icon *ui.SVG
			if icons != nil {
				icon = icons(ActionIcon(action))
			}
			b := kit.ActionButton(c, t, icon, actionLabel(action), Destructive(action), d == kit.DensityWide)
			if b.Clicked() && on != nil {
				on(action)
			}
		}
	})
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

// columns sizes the table. Columns with a known short value have a fixed
// width; Name and the last column share the room left, so the common case
// fits without scrolling. Their MinWidth keeps header text whole: when even
// the minimums do not fit, the table scrolls sideways instead.
func columns(titles []string) []ui.TableColumn {
	out := make([]ui.TableColumn, len(titles))
	for i, title := range titles {
		width := columnWidth(title)
		col := ui.TableColumn{Title: title, Width: width}
		if title == "Name" || i == len(titles)-1 {
			col.Width, col.MinWidth = 0, width
		}
		out[i] = col
	}
	return out
}

func columnWidth(title string) float32 {
	switch title {
	case "Name":
		return 180
	case "Message", "Chart":
		return 220
	case "Namespace":
		return 130
	case "Age", "Ready", "CPU":
		return 70
	case "Status", "Restarts", "Memory", "Phase", "Sync", "Health", "Local", "Remote", "Revision":
		return 90
	}
	return 120
}

func tableSkeleton(c *ui.Context, t *ui.Theme, titles []string) {
	cols := titles
	if len(cols) == 0 {
		cols = []string{"", "", "", ""}
	}
	kit.Status(c, "Loading").Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			for i, title := range cols {
				headerCell(c, t, title, i)
			}
		})
		for range 6 {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				for col := range cols {
					kit.Bar(c, t, barWidth(col), 12)
				}
			})
		}
	})
}

func headerCell(c *ui.Context, t *ui.Theme, title string, col int) {
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(12).TextColor(t.TextMuted).NoWrap()
			return
		}
		kit.Bar(c, t, barWidth(col), 12)
	})
}

func barWidth(col int) float32 {
	if col == 1 {
		return 140
	}
	return 72
}
