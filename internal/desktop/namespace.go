package desktop

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"github.com/dacsang97/nakube/internal/views/namespaces"
)

// The namespace selection belongs to the kube context: it is persisted in
// catalog.json (catalogNamespaces) and mirrored into nsFilter, so every tab
// of one context filters the same way and a context switch restores that
// context's own selection.

// namespaceSelectionLocked is the open context's selected namespaces; empty
// means all. Callers hold a.mu.
func (a *App) namespaceSelectionLocked() map[string]bool {
	names := a.catalogNamespaces[a.current]
	if len(names) == 0 {
		return nil
	}
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

// namespaceAllowsLocked reports whether a row in namespace passes the
// filter. Cluster-scoped rows (namespace "") always pass.
func (a *App) namespaceAllowsLocked(namespace string) bool {
	if namespace == "" {
		return true
	}
	return namespaces.Selector{Selected: a.namespaceSelectionLocked()}.Allows(namespace)
}

// singleNamespaceLocked is the one selected namespace, or "" when none or
// several are selected.
func (a *App) singleNamespaceLocked() string {
	names := a.catalogNamespaces[a.current]
	if len(names) != 1 {
		return ""
	}
	return names[0]
}

// filterRowsLocked drops rows outside the namespace selection.
func (a *App) filterRowsLocked(rows []listRow) []listRow {
	sel := a.namespaceSelectionLocked()
	if len(sel) == 0 {
		return rows
	}
	out := make([]listRow, 0, len(rows))
	for _, row := range rows {
		if row.Namespace == "" || sel[row.Namespace] {
			out = append(out, row)
		}
	}
	return out
}

// filterEventsLocked keeps events whose namespace is selected; events of
// cluster-scoped objects (no namespace) always stay.
func (a *App) filterEventsLocked(items []*corev1.Event) []*corev1.Event {
	sel := a.namespaceSelectionLocked()
	if len(sel) == 0 {
		return items
	}
	out := items[:0:0]
	for _, ev := range items {
		if ev.Namespace == "" || sel[ev.Namespace] {
			out = append(out, ev)
		}
	}
	return out
}

// toggleNamespace flips one namespace in the open context's selection; ""
// clears it.
func (a *App) toggleNamespace(name string) {
	a.mu.Lock()
	sel := a.namespaceSelectionLocked()
	switch {
	case name == "":
		sel = nil
	case sel[name]:
		delete(sel, name)
	default:
		if sel == nil {
			sel = map[string]bool{}
		}
		sel[name] = true
	}
	a.mu.Unlock()
	a.setNamespaces(sel)
}

// setNamespaces makes sel the open context's selection; empty is all. It is
// saved to catalog.json, mirrored into nsFilter, and a fetched list is
// reloaded, since one namespace is listed server-side.
func (a *App) setNamespaces(sel map[string]bool) {
	names := make([]string, 0, len(sel))
	for n, on := range sel {
		if on {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	a.mu.Lock()
	if a.catalogNamespaces == nil {
		a.catalogNamespaces = map[string][]string{}
	}
	if len(names) == 0 {
		delete(a.catalogNamespaces, a.current)
	} else {
		a.catalogNamespaces[a.current] = names
	}
	a.nsFilter = a.namespaceSelectionLocked()
	a.row = -1
	a.listKey = ""
	selected := a.selected
	a.mu.Unlock()
	if err := a.saveCatalog(); err != nil {
		a.setErr(publicError(err))
	}
	if !isLive(selected) {
		a.loadList(selected)
	}
	a.invalidate()
}

// namespaceSelector returns the list header's namespace dropdown, drawn
// by the list in its header row. Its open state and search text are per tab.
func (a *App) namespaceSelector(c *ui.Context, t *ui.Theme) func() {
	a.mu.Lock()
	names := make([]string, 0, len(a.namespaces))
	for name := range a.namespaces {
		names = append(names, name)
	}
	sel := a.namespaceSelectionLocked()
	a.mu.Unlock()
	sort.Strings(names)
	return func() {
		namespaces.DrawSelector(c, t, namespaces.Selector{
			Names:    names,
			Selected: sel,
			OnToggle: a.toggleNamespace,
			Open:     &a.nsOpen,
			Query:    &a.nsQuery,
		})
	}
}

// namespacePaletteItems lists AllLabel then the namespaces, sorted by name
// and filtered by the palette's query; an empty query keeps them all.
func (a *App) namespacePaletteItems() []string {
	a.mu.Lock()
	all := make([]string, 0, len(a.namespaces)+1)
	all = append(all, namespaces.AllLabel)
	for name := range a.namespaces {
		if name != "" {
			all = append(all, name)
		}
	}
	a.mu.Unlock()
	sort.Strings(all[1:])
	q := strings.ToLower(strings.TrimSpace(a.nsPaletteQuery))
	if q == "" {
		return all
	}
	out := make([]string, 0, len(all))
	for _, name := range all {
		if strings.Contains(strings.ToLower(name), q) {
			out = append(out, name)
		}
	}
	return out
}

// pickNamespace is the palette's choice: that namespace alone, or every
// namespace for AllLabel. The palette closes.
func (a *App) pickNamespace(name string) {
	a.nsPaletteOpen = false
	a.nsPaletteQuery = ""
	if name == namespaces.AllLabel {
		a.setNamespaces(nil)
		return
	}
	a.setNamespaces(map[string]bool{name: true})
}

// namespacePaletteShown reports a screen the Cmd/Ctrl+P namespace palette
// works on: one whose rows follow the namespace selection.
func (a *App) namespacePaletteShown() bool {
	selected := a.Selected()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.namespaceFilteredLocked(selected)
}

// drawNamespacePalette is the Cmd/Ctrl+P quick switch: a search field over
// the namespaces. Enter picks the first match; Escape or a click outside
// closes it, as the modal does. The row of the current single selection,
// or All namespaces with none, is marked.
func (a *App) drawNamespacePalette(c *ui.Context, t *ui.Theme) {
	if !a.nsPaletteOpen || !a.namespacePaletteShown() {
		return
	}
	items := a.namespacePaletteItems()
	a.mu.Lock()
	current := a.singleNamespaceLocked()
	if len(a.namespaceSelectionLocked()) == 0 {
		current = namespaces.AllLabel
	}
	a.mu.Unlock()
	ui.Modal(c, &a.nsPaletteOpen, func() {
		ui.Column(c).Width(320).Padding(12).Gap(8).Children(func() {
			ui.Row(c).Children(func() {
				search := ui.TextInput(c, &a.nsPaletteQuery).Label("Namespace search").Placeholder("Namespace").Grow(1).AutoFocus()
				if search.Submitted() && len(items) > 0 {
					a.pickNamespace(items[0])
				}
			})
			ui.Scroll(c).MaxHeight(280).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					for _, name := range items {
						row := ui.Row(c).Height(40).Padding(0, 8).Radius(4).AlignItems(ui.Center).Label(name)
						if name == current {
							row.Background(t.SurfacePressed)
						} else if row.Hovered() {
							row.Background(t.SurfaceHover)
						}
						row.Children(func() {
							ui.Text(c, name).SingleLine()
						})
						if row.Clicked() {
							a.pickNamespace(name)
						}
					}
					if len(items) == 0 {
						ui.Text(c, "No matches").TextColor(t.TextMuted).Padding(8)
					}
				})
			})
		})
	})
}
