package desktop

import (
	"sort"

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
// clears it. The change is saved to catalog.json, mirrored into nsFilter,
// and a fetched list is reloaded, since one namespace is listed
// server-side.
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
	names := make([]string, 0, len(sel))
	for n := range sel {
		names = append(names, n)
	}
	sort.Strings(names)
	if a.catalogNamespaces == nil {
		a.catalogNamespaces = map[string][]string{}
	}
	if len(names) == 0 {
		delete(a.catalogNamespaces, a.current)
	} else {
		a.catalogNamespaces[a.current] = names
	}
	a.nsFilter = cloneNamespaces(sel)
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
