package desktop

import (
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/events"
	"github.com/dacsang97/nakube/internal/views/namespaces"
	"github.com/dacsang97/nakube/internal/views/nodes"
	"github.com/dacsang97/nakube/internal/views/pods"
	"github.com/dacsang97/nakube/internal/views/workloads"
)

func inspectScreen(id string) bool {
	switch id {
	case "nodes", "namespaces", "events", "pods":
		return true
	default:
		return false
	}
}

func (a *App) drawInspect(c *ui.Context, t *ui.Theme, id string) {
	switch id {
	case "nodes":
		a.drawNodes(c, t)
	case "namespaces":
		a.drawNamespaces(c, t)
	case "events":
		a.drawEvents(c, t)
	case "pods":
		a.drawPods(c, t)
	}
}

func (a *App) drawNodes(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	items := nodeSlice(a.nodes)
	usage := a.usage
	loading := a.errText == "" && !a.kindReady("Node") && len(items) == 0
	a.mu.Unlock()
	a.prepareInspect("nodes")
	page := nodes.Build(items, nodeSamples(usage), a.listQuery, a.listFilter, a.listSort.Column, a.listSort.Descending, time.Now())
	keys := make([]string, len(page.Rows))
	for i, row := range page.Rows {
		keys[i] = row.Key
	}
	a.bindList("nodes", keys)
	selection := nodes.Draw(c, t, page, &a.listQuery, &a.listFilter, &a.listState, loading)
	if selection.Valid && (selection.Changed || selection.Submitted) {
		a.openResource(page.Rows[selection.Index].Identity)
	}
	a.finishInspect("nodes", keys)
}

func (a *App) drawNamespaces(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	items := namespaceSlice(a.namespaces)
	loading := a.errText == "" && !a.kindReady("Namespace") && len(items) == 0
	a.mu.Unlock()
	a.prepareInspect("namespaces")
	page := namespaces.Build(items, a.listQuery, a.listFilter, a.listSort.Column, a.listSort.Descending, time.Now())
	keys := make([]string, len(page.Rows))
	for i, row := range page.Rows {
		keys[i] = row.Key
	}
	a.bindList("namespaces", keys)
	selection := namespaces.Draw(c, t, page, &a.listQuery, &a.listFilter, &a.listState, loading, a.OpenCreate)
	if selection.Valid && (selection.Changed || selection.Submitted) {
		a.openResource(page.Rows[selection.Index].Identity)
	}
	a.finishInspect("namespaces", keys)
}

func (a *App) drawEvents(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	items := a.filterEventsLocked(eventSlice(a.events))
	loading := a.errText == "" && !a.kindReady("Event") && len(items) == 0
	a.mu.Unlock()
	a.prepareInspect("events")
	page := events.Build(items, a.listQuery, a.listSort.Column, a.listSort.Descending, time.Now())
	page.Empty = a.emptyListText("events")
	keys := make([]string, len(page.Rows))
	for i, row := range page.Rows {
		keys[i] = row.Key
	}
	a.bindList("events", keys)
	selection := events.Draw(c, t, page, a.namespaceSelector(c, t), &a.listQuery, &a.listState, loading)
	if selection.Valid && (selection.Changed || selection.Submitted) {
		a.openResource(page.Rows[selection.Index].Identity)
	}
	a.finishInspect("events", keys)
}

func (a *App) prepareInspect(id string) {
	if a.listSort.Column == "" {
		switch id {
		case "events":
			a.listSort = ui.SortOrder{Column: events.ColAge, Descending: true}
		case "namespaces":
			a.listSort = ui.SortOrder{Column: namespaces.ColName}
		case "pods":
			a.listSort = ui.SortOrder{Column: pods.ColName}
		case "workloads":
			a.listSort = ui.SortOrder{Column: workloads.ColKind}
			a.row = -1
		default:
			a.listSort = ui.SortOrder{Column: nodes.ColName}
		}
	}
}

func (a *App) bindList(screen string, keys []string) {
	if len(a.listColumns.Order) == 0 && len(a.listColumns.Widths) == 0 {
		a.listColumns = cloneLayout(a.columnLayouts()[screen])
	}
	a.row = kit.Place(a.row, a.listKey, keys)
	a.listState.Selected = &a.row
	a.listState.Sort = &a.listSort
	a.listState.Columns = cloneLayout(a.listColumns)
	a.listState.KeepOffset = true
	a.listState.RoundRows = true
	a.listState.Key = func(i int) any {
		if i < 0 || i >= len(keys) {
			return i
		}
		return keys[i]
	}
}

func (a *App) finishInspect(screen string, keys []string) {
	next := a.listState.Columns
	if !slices.Equal(a.listColumns.Order, next.Order) || !maps.Equal(a.listColumns.Widths, next.Widths) {
		a.listColumns = cloneLayout(next)
		layouts := a.columnLayouts()
		layouts[screen] = a.listColumns
		if path, err := columnLayoutsPath(); err == nil {
			_ = writeColumnLayouts(path, layouts)
		}
	}
	if a.row >= 0 && a.row < len(keys) {
		a.listKey = keys[a.row]
		return
	}
	a.listKey = ""
}

func cloneLayout(layout ui.TableLayout) ui.TableLayout {
	out := ui.TableLayout{Order: append([]string(nil), layout.Order...)}
	if len(layout.Widths) == 0 {
		return out
	}
	out.Widths = make(map[string]float32, len(layout.Widths))
	for id, width := range layout.Widths {
		out.Widths[id] = width
	}
	return out
}

func nodeSlice(items map[string]*corev1.Node) []*corev1.Node {
	out := make([]*corev1.Node, 0, len(items))
	for _, item := range items {
		if item != nil {
			out = append(out, item)
		}
	}
	return out
}

func namespaceSlice(items map[string]*corev1.Namespace) []*corev1.Namespace {
	out := make([]*corev1.Namespace, 0, len(items))
	for _, item := range items {
		if item != nil {
			out = append(out, item)
		}
	}
	return out
}

func eventSlice(items map[string]*corev1.Event) []*corev1.Event {
	out := make([]*corev1.Event, 0, len(items))
	for _, item := range items {
		if item != nil {
			out = append(out, item)
		}
	}
	return out
}

func nodeSamples(usage cluster.Usage) map[string]nodes.Sample {
	if !usage.Available {
		return nil
	}
	out := make(map[string]nodes.Sample, len(usage.Nodes))
	for _, item := range usage.Nodes {
		out[item.Name] = nodes.Sample{CPUMilli: item.CPUMilli, MemoryBytes: item.MemoryBytes}
	}
	return out
}

// podsOnNode lists the watched pods scheduled on node, by namespace and name.
func podsOnNode(pods map[string]*corev1.Pod, node string) []nodes.PodOnNode {
	var out []nodes.PodOnNode
	for _, pod := range pods {
		if pod == nil || pod.Spec.NodeName != node {
			continue
		}
		out = append(out, nodes.PodOnNode{Namespace: pod.Namespace, Name: pod.Name, Phase: string(pod.Status.Phase), Ready: readyCount(pod)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out
}
