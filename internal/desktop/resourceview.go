package desktop

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/events"
	"github.com/dacsang97/nakube/internal/views/helm"
	"github.com/dacsang97/nakube/internal/views/namespaces"
	"github.com/dacsang97/nakube/internal/views/nodes"
	"github.com/dacsang97/nakube/internal/views/overview"
	"github.com/dacsang97/nakube/internal/views/resource"
)

// The details drawer is Lens's: a click on a row opens the object in a
// resizable card right of the list, which stays as it is. The drawer is
// one scrolling page of sections (Metrics, Properties, Containers, …,
// Events, then Related). A link in it opens another object in the same
// drawer; "<" in its header, or Escape, goes back, and its X closes it,
// leaving the list's selection. The history is per editor tab.

// relatedMax bounds a list of related pods.
const relatedMax = 20

func navTitle(id cluster.Identity) string {
	if id.Kind == "" {
		return id.Name
	}
	return id.Kind + ": " + id.Name
}

// navTop is the object the front tab's drawer shows, if it shows one.
func (a *App) navTop() (cluster.Identity, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.nav) == 0 {
		return cluster.Identity{}, false
	}
	return a.nav[len(a.nav)-1], true
}

// openResource opens id in the drawer. A click in a list starts a fresh
// history.
func (a *App) openResource(id cluster.Identity) {
	a.mu.Lock()
	a.nav = []cluster.Identity{id}
	a.enterLocked(id)
	a.mu.Unlock()
	a.invalidate()
}

// pushResource opens id over the object shown, so Back returns to it.
func (a *App) pushResource(id cluster.Identity) {
	a.mu.Lock()
	if n := len(a.nav); n == 0 || a.nav[n-1] != id {
		a.nav = append(a.nav, id)
	}
	a.enterLocked(id)
	a.mu.Unlock()
	a.invalidate()
}

// enterLocked readies what the drawer reads for id: fresh Services, and
// the scale input at the workload's replicas. Callers hold a.mu.
func (a *App) enterLocked(id cluster.Identity) {
	a.forgetServicesLocked(id.Namespace)
	if replicas, ok := specReplicas(a.workloadObjects[id.Kind+"/"+id.Namespace+"/"+id.Name]); ok {
		a.scaleTo = strconv.Itoa(int(replicas))
	}
	a.stashLocked()
}

func specReplicas(obj runtime.Object) (int32, bool) {
	var r *int32
	switch o := obj.(type) {
	case *appsv1.Deployment:
		r = o.Spec.Replicas
	case *appsv1.StatefulSet:
		r = o.Spec.Replicas
	case *appsv1.ReplicaSet:
		r = o.Spec.Replicas
	default:
		return 0, false
	}
	if r == nil {
		return 1, true
	}
	return *r, true
}

// navBack shows the previous object, or closes the drawer after the first.
func (a *App) navBack() {
	a.mu.Lock()
	if n := len(a.nav); n > 0 {
		a.nav = a.nav[:n-1]
	}
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
}

// navClear closes the drawer; the list keeps its selection.
func (a *App) navClear() {
	a.mu.Lock()
	a.nav = nil
	a.stashLocked()
	a.mu.Unlock()
}

// dropNavFor takes id off the top of tab owner's history once it is gone
// (deleted, evicted, uninstalled), so the drawer does not show a dead
// object.
func (a *App) dropNavFor(owner string, id cluster.Identity) {
	a.mu.Lock()
	defer a.mu.Unlock()
	drop := func(nav []cluster.Identity) []cluster.Identity {
		if n := len(nav); n > 0 && nav[n-1].Kind == id.Kind && nav[n-1].Namespace == id.Namespace && nav[n-1].Name == id.Name {
			return nav[:n-1]
		}
		return nav
	}
	if b := a.bodies[owner]; b != nil {
		b.nav = drop(b.nav)
	}
	if a.active == owner {
		a.nav = drop(a.nav)
	}
}

// identityFor names an object by kind. ok is false for a kind no screen
// lists: it can be shown, not opened.
func identityFor(kind, namespace, name string) (cluster.Identity, bool) {
	id := cluster.Identity{Kind: kind, Namespace: namespace, Name: name}
	switch kind {
	case "Node":
		id.GVR, id.Namespace = schema.GroupVersionResource{Version: "v1", Resource: "nodes"}, ""
		return id, true
	case "Namespace":
		id.GVR, id.Namespace = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}, ""
		return id, true
	case "Event":
		id.GVR = schema.GroupVersionResource{Version: "v1", Resource: "events"}
		return id, true
	}
	screen := kindScreen(kind)
	if screen == "" {
		return id, false
	}
	if k := workloadKind(screen); k.Kind != "" {
		id.GVR = k.GVR
		return id, true
	}
	if k, ok := LookupKind(screen); ok {
		id.GVR = k.GVR
		if k.Cluster {
			id.Namespace = ""
		}
		return id, true
	}
	return id, false
}

func mustIdentity(kind, namespace, name string) cluster.Identity {
	id, _ := identityFor(kind, namespace, name)
	return id
}

// navRow is the list row of id, from the tab's list or the list of its
// kind, unfiltered; a related object that no loaded list shows gets a row
// of its identity alone (found is false).
func (a *App) navRow(screen string, id cluster.Identity) (row listRow, cols []string, found bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range []string{screen, kindScreen(id.Kind)} {
		var rows []listRow
		switch {
		case s == "":
			continue
		case isLive(s):
			cols, rows = a.liveRowsLocked(s)
		case a.listID == s:
			cols, rows = a.listCols, a.listRows
		}
		for _, r := range rows {
			if r.Name == id.Name && r.Namespace == id.Namespace && (r.Identity.Kind == id.Kind || r.Identity.Kind == "") {
				return r, cols, true
			}
		}
	}
	return listRow{Namespace: id.Namespace, Name: id.Name, Identity: id}, nil, false
}

// drawResourceDrawer draws the front tab's drawer beside screen's list.
func (a *App) drawResourceDrawer(c *ui.Context, t *ui.Theme, screen string) {
	id, ok := a.navTop()
	if !ok {
		return
	}
	a.mu.Lock()
	confirmOpen := a.confirm != nil && a.confirm.Open
	depth := len(a.nav)
	a.mu.Unlock()
	if !confirmOpen && (c.Shortcut(0, ui.KeyEscape) || c.Shortcut(ui.Alt, ui.KeyLeft)) {
		a.navBack()
		return
	}
	row, cols, found := a.navRow(screen, id)
	width := a.detailPanelWidth(c)
	d := detailDensity(width)
	rightPanel(c, t, "Resource details", width).Children(func() {
		ui.Row(c).Shrink(0).MinHeight(sideTitleH).Padding(4, 8, 4, 8).Gap(4).AlignItems(ui.Center).Wrap().Background(tabInactive(t)).Label("Detail header").Children(func() {
			ui.Row(c).Grow(1).MinWidth(120).Gap(4).AlignItems(ui.Center).Children(func() {
				if depth > 1 && panelHeaderButton(c, t, "Back", lucide.ChevronLeft, false).Clicked() {
					a.navBack()
				}
				a.copyTitle(c, t, navTitle(id), id.Name, "drawer\x00"+navTitle(id)+"\x00"+id.Namespace)
			})
			// The object's actions in their groups (resource.ActionBar), then
			// Close at the far right.
			ui.Row(c).Gap(resource.WideGap).AlignItems(ui.Center).MinWidth(0).Children(func() {
				resource.ActionBar(c, t, a.detailList(row), 0)
				if panelHeaderButton(c, t, "Close details", lucide.X, false).Clicked() {
					a.navClear()
				}
			})
		})
		pad := kit.SectionPadding(d)
		// The drawer's text is one selection, as a Lens details page.
		ui.Scroll(c).Grow(1).FillHeight().Selectable().Label("Detail content").Children(func() {
			ui.Column(c).Padding(pad).Gap(18).MinWidth(0).Children(func() {
				a.drawDetailPage(c, t, id, row, cols, found, d)
			})
		})
		a.detailResize(c, width)
	})
}

// detailList is the one-row list the header's actions act on.
func (a *App) detailList(row listRow) resource.List {
	return resource.List{
		Rows:  []resource.Row{{Kind: row.Identity.Kind, Name: row.Name}},
		Icons: kit.Icon,
		Allow: func(action string) bool { return a.actionApplies(row.Identity, action) && a.actionAllowed(row, action) },
		OnAction: func(_ int, action string) {
			switch action {
			case "upgrade":
				// The upgrade form sits under the release list.
				a.navClear()
			case "forward":
				if port, ok := a.firstPort(row.Identity); ok {
					a.forwardLocal, a.forwardRemote = port, port
				}
			}
			a.runAction(row, action)
		},
	}
}

// actionApplies drops an action the object's state makes moot: a cordoned
// node offers Uncordon, not Cordon, and a schedulable node the reverse.
func (a *App) actionApplies(id cluster.Identity, action string) bool {
	if id.Kind != "Node" || (action != "cordon" && action != "uncordon") {
		return true
	}
	cordoned := a.nodeCordoned(id.Name)
	return cordoned == (action == "uncordon")
}

// nodeCordoned reports the watched node's spec.unschedulable; an unknown
// node is not cordoned.
func (a *App) nodeCordoned(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := a.nodes[name]
	return n != nil && n.Spec.Unschedulable
}

// firstPort is the port a Forward from the header uses: a pod's first
// container port, a Service's first target port.
func (a *App) firstPort(id cluster.Identity) (string, bool) {
	switch id.Kind {
	case "Pod":
		if pod := a.podFor(id.Namespace, id.Name); pod != nil {
			for _, ctr := range pod.Spec.Containers {
				for _, p := range ctr.Ports {
					return strconv.Itoa(int(p.ContainerPort)), true
				}
			}
		}
	case "Service":
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.detailKey == detailKeyOf(id) && a.detailObject != nil {
			ports, _, _ := unstructured.NestedSlice(a.detailObject.Object, "spec", "ports")
			for _, p := range ports {
				if m, ok := p.(map[string]any); ok {
					if target := portText(m["targetPort"]); target != "" {
						if _, err := strconv.Atoi(target); err == nil {
							return target, true
						}
					}
					if port := portText(m["port"]); port != "" {
						return port, true
					}
				}
			}
		}
	}
	return "", false
}

// drawDetailPage is the drawer's one page of sections for id's kind.
func (a *App) drawDetailPage(c *ui.Context, t *ui.Theme, id cluster.Identity, row listRow, cols []string, found bool, d kit.Density) {
	now := time.Now()
	switch {
	case id.Kind == "Pod":
		pod := a.podFor(id.Namespace, id.Name)
		if pod == nil {
			a.drawMissing(c, t, id, rowFacts(cols, row, found, false), d)
			break
		}
		a.drawPodMetrics(c, t, id)
		kit.Heading(c, t, "Properties")
		kit.Props(c, t, a.podProps(pod, now), d)
		a.drawPodContainers(c, t, id.Namespace, id.Name)
		a.drawPodConditions(c, t, pod, d)
		if lines := tolerationLines(pod.Spec.Tolerations); len(lines) > 0 {
			kit.Heading(c, t, "Tolerations")
			kit.Codes(c, t, lines)
		}
	case id.Kind == "Node", id.Kind == "Namespace", id.Kind == "Event":
		detail, ok := a.inspectDetail(id, now)
		if !ok {
			a.drawMissing(c, t, id, nil, d)
			break
		}
		kit.Heading(c, t, "Properties")
		kit.DetailBody(c, t, detail, nil, d)
		a.drawPodsSection(c, t, id)
	case id.Kind == "Release":
		rev := 0
		if found && len(row.Cells) > 3 {
			rev, _ = strconv.Atoi(row.Cells[3])
		}
		a.ensureHelmDetail(id.Namespace, id.Name, rev)
		kit.Heading(c, t, "Properties")
		kit.Facts(c, t, rowFacts(cols, row, found, false), d)
		a.drawReleaseSections(c, t, id, d)
		return
	case id.Kind == "Forward":
		kit.Heading(c, t, "Properties")
		kit.Facts(c, t, rowFacts(cols, row, found, false), d)
		return
	default:
		a.ensureDetail(id)
		a.mu.Lock()
		var props []kit.Prop
		if meta := a.metaLocked(id); meta != nil {
			props = a.metaProps(meta, now)
		}
		a.mu.Unlock()
		for _, f := range rowFacts(cols, row, found, len(props) > 0) {
			props = append(props, kit.Prop{Key: f.Label, Value: f.Value, Tone: f.Tone})
		}
		if len(props) == 0 {
			props = []kit.Prop{{Key: "Name", Value: id.Name}, {Key: "Namespace", Value: id.Namespace}}
		}
		switch {
		case isWorkloadKind(id.Kind):
			props = append(props, a.workloadProps(id)...)
		case fetchedKind(id.Kind) && id.Kind != "ConfigMap" && id.Kind != "Secret":
			props = append(props, a.objectProps(id)...)
		}
		kit.Heading(c, t, "Properties")
		kit.Props(c, t, props, d)
		switch {
		case isWorkloadKind(id.Kind):
			a.drawWorkloadDetail(c, t, id.Kind, id.Namespace, id.Name)
			a.drawPodsSection(c, t, id)
		case id.Kind == "ConfigMap":
			a.drawConfigSection(c, t, id)
		case id.Kind == "Secret":
			a.drawSecretSection(c, t, id)
		case fetchedKind(id.Kind):
			a.drawObjectSection(c, t, id)
			a.drawPodsSection(c, t, id)
		}
	}
	a.drawObjectEvents(c, t, id)
	a.drawRelated(c, t, id)
}

// drawMissing is the page of an object the watch does not hold (yet, or
// any more): what the list row knew, and a note.
func (a *App) drawMissing(c *ui.Context, t *ui.Theme, id cluster.Identity, facts []kit.Fact, d kit.Density) {
	if len(facts) > 0 {
		kit.Heading(c, t, "Properties")
		kit.Facts(c, t, facts, d)
	}
	a.mu.Lock()
	settled := a.watchSettled
	a.mu.Unlock()
	text := "Loading…"
	if settled {
		text = id.Kind + " " + id.Name + " is not in the cluster."
	}
	ui.Text(c, text).TextColor(t.TextMuted)
}

// rowFacts are a list row's cells as facts. skipMeta leaves out what the
// object's metadata already shows.
func rowFacts(cols []string, row listRow, found, skipMeta bool) []kit.Fact {
	if !found {
		return nil
	}
	out := make([]kit.Fact, 0, len(cols))
	for i, col := range cols {
		if i >= len(row.Cells) {
			break
		}
		if skipMeta && (col == "Name" || col == "Namespace" || col == "Age") {
			continue
		}
		out = append(out, kit.Fact{Label: col, Value: row.Cells[i]})
	}
	return out
}

// expander is the open state of one disclosure row, kept for the window.
func (a *App) expander(id cluster.Identity, row string) *bool {
	key := detailKeyOf(id) + "/" + row
	if a.expanded == nil {
		a.expanded = map[string]*bool{}
	}
	open := a.expanded[key]
	if open == nil {
		open = new(bool)
		a.expanded[key] = open
	}
	return open
}

// mapItems lists a map as sorted "k=v" items.
func mapItems(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// countProp is a disclosure row of items: "8 Labels", or "None".
func (a *App) countProp(id cluster.Identity, key, noun string, items []string) kit.Prop {
	if len(items) == 0 {
		return kit.Prop{Key: key, Value: "None", Tone: kit.ToneMuted}
	}
	return kit.Prop{Key: key, Value: strconv.Itoa(len(items)) + " " + noun, Items: items, Open: a.expander(id, key)}
}

// linkProp is a row whose value opens an object, after plain text.
func (a *App) linkProp(key, before string, target cluster.Identity) kit.Prop {
	p := kit.Prop{Key: key, Before: before, Value: target.Name}
	if _, ok := identityFor(target.Kind, target.Namespace, target.Name); ok && target.Name != "" {
		p.Link = func() { a.pushResource(target) }
	}
	return p
}

// metaProps are the rows every object has, in Lens's order: Created, Name,
// Namespace (a link), Labels and Annotations (disclosures), Controlled By
// (a link).
func (a *App) metaProps(obj metav1.Object, now time.Time) []kit.Prop {
	id := cluster.Identity{Namespace: obj.GetNamespace(), Name: obj.GetName()}
	if r, ok := obj.(runtime.Object); ok {
		id.Kind = r.GetObjectKind().GroupVersionKind().Kind
	}
	props := []kit.Prop{
		{Key: "Created", Value: createdText(obj.GetCreationTimestamp().Time, now)},
		{Key: "Name", Value: obj.GetName()},
	}
	if ns := obj.GetNamespace(); ns != "" {
		props = append(props, a.linkProp("Namespace", "", mustIdentity("Namespace", "", ns)))
	}
	props = append(props,
		a.countProp(id, "Labels", "Labels", mapItems(obj.GetLabels())),
		a.countProp(id, "Annotations", "Annotations", mapItems(obj.GetAnnotations())),
	)
	if ref := metav1.GetControllerOfNoCopy(obj); ref != nil {
		props = append(props, a.linkProp("Controlled By", ref.Kind, mustIdentity(ref.Kind, obj.GetNamespace(), ref.Name)))
	}
	if by := obj.GetLabels()["app.kubernetes.io/managed-by"]; by != "" {
		props = append(props, kit.Prop{Key: "Managed by", Value: by})
	}
	return props
}

func createdText(when, now time.Time) string {
	if when.IsZero() {
		return ""
	}
	return kit.Age(when, now) + " ago (" + when.Format("2006-01-02 15:04") + ")"
}

// statusTone colors a status word: running and ready green, waiting and
// pending amber, failures red.
func statusTone(status string) kit.Tone {
	s := strings.ToLower(status)
	switch {
	case strings.HasPrefix(s, "running"), s == "active", s == "ready", s == "bound", s == "deployed", s == "true":
		return kit.ToneOK
	case s == "succeeded", s == "completed":
		return kit.ToneMuted
	case strings.Contains(s, "pending"), strings.HasPrefix(s, "waiting"), strings.Contains(s, "containercreating"), s == "terminating", strings.HasPrefix(s, "init:") && !strings.Contains(s, "err"):
		return kit.ToneWarn
	case strings.Contains(s, "err"), strings.Contains(s, "fail"), strings.Contains(s, "backoff"), strings.Contains(s, "oomkilled"), strings.HasPrefix(s, "terminated"), s == "false", s == "unknown":
		return kit.ToneBad
	default:
		return kit.ToneNone
	}
}

// podProps are a pod's Properties: the metadata rows, then Service
// Account, Status, Node (a link), Pod IP, QoS and Restarts.
func (a *App) podProps(pod *corev1.Pod, now time.Time) []kit.Prop {
	id := cluster.Identity{Kind: "Pod", Namespace: pod.Namespace, Name: pod.Name}
	props := []kit.Prop{
		{Key: "Created", Value: createdText(pod.CreationTimestamp.Time, now)},
		{Key: "Name", Value: pod.Name},
		a.linkProp("Namespace", "", mustIdentity("Namespace", "", pod.Namespace)),
		a.countProp(id, "Labels", "Labels", mapItems(pod.Labels)),
		a.countProp(id, "Annotations", "Annotations", mapItems(pod.Annotations)),
	}
	if ref := metav1.GetControllerOfNoCopy(pod); ref != nil {
		props = append(props, a.linkProp("Controlled By", ref.Kind, mustIdentity(ref.Kind, pod.Namespace, ref.Name)))
	}
	if by := pod.Labels["app.kubernetes.io/managed-by"]; by != "" {
		props = append(props, kit.Prop{Key: "Managed by", Value: by})
	}
	status := podStatusReason(pod)
	props = append(props,
		kit.Prop{Key: "Service Account", Value: pod.Spec.ServiceAccountName},
		kit.Prop{Key: "Status", Value: status, Tone: statusTone(status)},
	)
	if pod.Spec.NodeName != "" {
		node := a.linkProp("Node", "", mustIdentity("Node", "", pod.Spec.NodeName))
		if a.nodeCordoned(pod.Spec.NodeName) {
			node.After = func(c *ui.Context, t *ui.Theme) { kit.Chips(c, t, []kit.Chip{nodes.CordonedBadge}, false) }
		}
		props = append(props, node)
	} else {
		props = append(props, kit.Prop{Key: "Node"})
	}
	props = append(props,
		kit.Prop{Key: "Pod IP", Value: pod.Status.PodIP},
		kit.Prop{Key: "QoS Class", Value: string(pod.Status.QOSClass)},
		kit.Prop{Key: "Restarts", Value: strconv.Itoa(int(podRestarts(pod)))},
	)
	return props
}

// drawPodConditions is a pod's Conditions, each a row of its status.
func (a *App) drawPodConditions(c *ui.Context, t *ui.Theme, pod *corev1.Pod, d kit.Density) {
	if len(pod.Status.Conditions) == 0 {
		return
	}
	kit.Heading(c, t, "Conditions")
	rows := make([]kit.Prop, len(pod.Status.Conditions))
	for i, cond := range pod.Status.Conditions {
		rows[i] = kit.Prop{Key: string(cond.Type), Value: string(cond.Status), Tone: statusTone(string(cond.Status))}
	}
	kit.Props(c, t, rows, d)
}

// podSample is one pod's metrics reading.
type podSample struct {
	At          time.Time
	CPUMilli    int64
	MemoryBytes int64
}

// podHistoryKeep is how long pod readings are kept: the longest range the
// drawer's Metrics offer.
const podHistoryKeep = time.Hour

// metricsRanges are the drawer's metric time ranges.
var metricsRanges = []overview.Window{
	{Label: "5m", Dur: 5 * time.Minute},
	{Label: "15m", Dur: 15 * time.Minute},
	{Label: "1h", Dur: time.Hour},
}

// notePodUsageLocked records each pod's reading and drops those older than
// podHistoryKeep. Callers hold a.mu.
func (a *App) notePodUsageLocked(usage cluster.Usage, now time.Time) {
	if a.podHistory == nil {
		a.podHistory = map[string][]podSample{}
	}
	for _, p := range usage.Pods {
		key := p.Namespace + "/" + p.Name
		a.podHistory[key] = append(a.podHistory[key], podSample{At: now, CPUMilli: p.CPUMilli, MemoryBytes: p.MemoryBytes})
	}
	cut := now.Add(-podHistoryKeep)
	for key, samples := range a.podHistory {
		i := 0
		for i < len(samples) && samples[i].At.Before(cut) {
			i++
		}
		switch {
		case i == len(samples):
			delete(a.podHistory, key)
		case i > 0:
			a.podHistory[key] = append([]podSample(nil), samples[i:]...)
		}
	}
}

// drawPodMetrics is the pod's Metrics: CPU and memory over the chosen
// range once there are readings to chart, else the latest reading.
func (a *App) drawPodMetrics(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	a.mu.Lock()
	history := append([]podSample(nil), a.podHistory[id.Namespace+"/"+id.Name]...)
	usage := podUsageMap(a.usage)
	a.mu.Unlock()
	kit.Heading(c, t, "Metrics")
	if len(history) < 2 {
		if _, ok := usage[id.Namespace+"/"+id.Name]; !ok {
			ui.Text(c, "Metrics are not available for this pod.").TextColor(t.TextMuted)
			return
		}
		cpu, mem := podUsageCells(usage, id.Namespace, id.Name)
		ui.Text(c, "CPU "+cpu+" · Memory "+mem)
		return
	}
	labels := make([]string, len(metricsRanges))
	for i, w := range metricsRanges {
		labels[i] = w.Label
	}
	ui.Segmented(c, &a.metricsRange, labels...).Label("Metrics range")
	rng := metricsRanges[min(max(a.metricsRange, 0), len(metricsRanges)-1)]
	end := time.Now()
	start := end.Add(-rng.Dur)
	colors := kit.Colors()
	for _, m := range []struct {
		name   string
		legend string
		color  ui.Color
		format func(float64) string
		value  func(podSample) float64
	}{
		{"CPU", "CPU Usage", colors.CPU, overview.FormatMilli, func(s podSample) float64 { return float64(s.CPUMilli) }},
		{"Memory", "Memory", colors.Memory, overview.FormatBytes, func(s podSample) float64 { return float64(s.MemoryBytes) }},
	} {
		var samples []kit.Sample
		hi := 1.0
		for _, s := range history {
			if s.At.Before(start) {
				continue
			}
			v := m.value(s)
			samples = append(samples, kit.Sample{At: s.At, Value: v, OK: true})
			hi = max(hi, v)
		}
		ui.Column(c).Gap(4).MinWidth(0).Label(m.name + " chart").Children(func() {
			if len(samples) == 0 {
				ui.Text(c, m.name+": no readings in this range").TextColor(t.TextMuted)
				return
			}
			kit.Trend(c, t, m.legend, start, end, samples, hi*1.15, m.color, m.format)
		})
	}
}

// metaLocked is the object behind id from the watch or the fetched
// detail, nil when neither has it. Callers hold a.mu.
func (a *App) metaLocked(id cluster.Identity) metav1.Object {
	key := id.Namespace + "/" + id.Name
	switch id.Kind {
	case "Pod":
		if p := a.pods[key]; p != nil {
			return p
		}
	case "Node":
		if n := a.nodes[id.Name]; n != nil {
			return n
		}
	case "Namespace":
		if n := a.namespaces[id.Name]; n != nil {
			return n
		}
	case "Event":
		if ev := a.events[key]; ev != nil {
			return ev
		}
	}
	if isWorkloadKind(id.Kind) {
		if obj := a.workloadObjects[id.Kind+"/"+key]; obj != nil {
			if m, err := metaOf(obj); err == nil {
				return m
			}
		}
		return nil
	}
	if a.detailKey == detailKeyOf(id) && a.detailObject != nil {
		return a.detailObject
	}
	return nil
}

// inspectDetail is a node's, namespace's or event's detail as its own
// screen builds it.
func (a *App) inspectDetail(id cluster.Identity, now time.Time) (kit.Detail, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch id.Kind {
	case "Node":
		if n := a.nodes[id.Name]; n != nil {
			page := nodes.Build([]*corev1.Node{n}, nodeSamples(a.usage), "", 0, "", false, now)
			if len(page.Rows) == 1 {
				return page.Rows[0].Detail, true
			}
		}
	case "Namespace":
		if n := a.namespaces[id.Name]; n != nil {
			page := namespaces.Build([]*corev1.Namespace{n}, "", 0, "", false, now)
			if len(page.Rows) == 1 {
				return page.Rows[0].Detail, true
			}
		}
	case "Event":
		if ev := a.events[id.Namespace+"/"+id.Name]; ev != nil {
			page := events.Build([]*corev1.Event{ev}, "", "", false, now)
			if len(page.Rows) == 1 {
				return page.Rows[0].Detail, true
			}
		}
	}
	return kit.Detail{}, false
}

// drawPodsSection is the Pods a workload owns, a Service selects or a node
// runs: each a link with its phase and readiness.
func (a *App) drawPodsSection(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	pods, ok := a.relatedPods(id)
	if !ok {
		return
	}
	kit.Heading(c, t, "Pods")
	if id.Kind == "Node" && a.nodeCordoned(id.Name) {
		kit.Chips(c, t, []kit.Chip{nodes.CordonedBadge}, false)
	}
	if len(pods) == 0 {
		ui.Text(c, "None").TextColor(t.TextMuted)
		return
	}
	ui.Column(c).MinWidth(0).Label("Pods list").Children(func() {
		for i, p := range pods {
			if i == relatedMax {
				ui.Text(c, "+"+strconv.Itoa(len(pods)-relatedMax)+" more").TextColor(t.TextMuted).Padding(6, 0)
				break
			}
			pod := a.podFor(p.Namespace, p.Name)
			ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Padding(6, 0).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					kit.Link(c, t, p.Name, func() { a.pushResource(mustIdentity("Pod", p.Namespace, p.Name)) })
				})
				if pod != nil {
					status := podStatusReason(pod)
					ui.Text(c, status).FontSize(12).TextColor(statusTone(status).Color(t)).Shrink(0)
					ui.Text(c, readyCount(pod)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
				}
			})
		}
	})
}

// drawRelated is the last section, which Lens does not have: the
// controller chain, the Services that select the object's pods, an
// event's object. Nothing related draws nothing; Services read off the UI
// thread and join once they arrive.
func (a *App) drawRelated(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	type group struct {
		title string
		ids   []cluster.Identity
		label func(cluster.Identity) string
	}
	kindName := func(x cluster.Identity) string { return x.Kind + " " + x.Name }
	plain := func(x cluster.Identity) string { return x.Name }
	var groups []group
	if chain := a.ownerChain(id); len(chain) > 0 {
		groups = append(groups, group{"Controlled by", chain, kindName})
	}
	if id.Kind == "Event" {
		a.mu.Lock()
		ev := a.events[id.Namespace+"/"+id.Name]
		a.mu.Unlock()
		if ev != nil && ev.InvolvedObject.Name != "" {
			ref := ev.InvolvedObject
			groups = append(groups, group{"Involved object", []cluster.Identity{mustIdentity(ref.Kind, ref.Namespace, ref.Name)}, kindName})
		}
	}
	var svcErr string
	if labels, ok := a.podLabels(id); ok {
		set := a.servicesFor(id.Namespace)
		svcErr = set.err
		var svcs []cluster.Identity
		for _, svc := range set.items {
			if selects(svc.Selector, labels) {
				svcs = append(svcs, mustIdentity("Service", id.Namespace, svc.Name))
			}
		}
		if len(svcs) > 0 {
			groups = append(groups, group{"Services", svcs, plain})
		}
	}
	if len(groups) == 0 {
		return
	}
	kit.Heading(c, t, "Related")
	ui.Column(c).Gap(10).MinWidth(0).Label("Related resources").Children(func() {
		for _, g := range groups {
			ui.Column(c).Gap(2).MinWidth(0).Label(g.title).Children(func() {
				ui.Text(c, strings.ToUpper(g.title)).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
				for _, x := range g.ids {
					a.navLink(c, t, g.label(x), x)
				}
			})
		}
		if svcErr != "" {
			ui.Text(c, svcErr).TextColor(t.Danger)
		}
	})
}

// navLink opens id over the shown object; a kind no screen lists reads as
// plain text.
func (a *App) navLink(c *ui.Context, t *ui.Theme, label string, id cluster.Identity) {
	if _, ok := identityFor(id.Kind, id.Namespace, id.Name); !ok {
		ui.Text(c, label)
		return
	}
	kit.Link(c, t, label, func() { a.pushResource(id) }).Tooltip("Open " + navTitle(id))
}

// ownerChain walks controller references up from id through the watch
// (and the fetched object): a pod's ReplicaSet, then its Deployment.
func (a *App) ownerChain(id cluster.Identity) []cluster.Identity {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []cluster.Identity
	obj := a.metaLocked(id)
	for range 4 {
		if obj == nil {
			break
		}
		ref := metav1.GetControllerOfNoCopy(obj)
		if ref == nil {
			break
		}
		owner := mustIdentity(ref.Kind, obj.GetNamespace(), ref.Name)
		out = append(out, owner)
		obj = a.metaLocked(owner)
	}
	return out
}

// relatedPods are the pods a workload owns, a Service selects, or a node
// runs. ok is false for a kind with no pods.
func (a *App) relatedPods(id cluster.Identity) ([]cluster.Identity, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []cluster.Identity
	switch {
	case isWorkloadKind(id.Kind):
		for _, p := range workloadDetail(a.workloadObjects, id.Kind, id.Namespace, id.Name).Pods {
			out = append(out, cluster.Identity{Kind: "Pod", Namespace: p.Namespace, Name: p.Name})
		}
	case id.Kind == "Node":
		for _, p := range podsOnNode(a.pods, id.Name) {
			out = append(out, cluster.Identity{Kind: "Pod", Namespace: p.Namespace, Name: p.Name})
		}
	case id.Kind == "Service":
		if a.detailKey != detailKeyOf(id) || a.detailObject == nil {
			return nil, true
		}
		sel, _, _ := unstructured.NestedStringMap(a.detailObject.Object, "spec", "selector")
		if len(sel) == 0 {
			return nil, true
		}
		for _, p := range a.pods {
			if p != nil && p.Namespace == id.Namespace && selects(sel, p.Labels) {
				out = append(out, cluster.Identity{Kind: "Pod", Namespace: p.Namespace, Name: p.Name})
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	default:
		return nil, false
	}
	return out, true
}

// podLabels are the labels the pods of id carry, for the services that
// select them: a pod's own, a workload's pod template's. ok is false for
// any other kind.
func (a *App) podLabels(id cluster.Identity) (map[string]string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id.Kind == "Pod" {
		if p := a.pods[id.Namespace+"/"+id.Name]; p != nil {
			return p.Labels, true
		}
		return nil, true
	}
	if !isWorkloadKind(id.Kind) || id.Kind == "CronJob" {
		return nil, false
	}
	return templateLabels(a.workloadObjects[id.Kind+"/"+id.Namespace+"/"+id.Name]), true
}

func templateLabels(obj runtime.Object) map[string]string {
	switch o := obj.(type) {
	case *appsv1.Deployment:
		return o.Spec.Template.Labels
	case *appsv1.StatefulSet:
		return o.Spec.Template.Labels
	case *appsv1.DaemonSet:
		return o.Spec.Template.Labels
	case *appsv1.ReplicaSet:
		return o.Spec.Template.Labels
	case *batchv1.Job:
		return o.Spec.Template.Labels
	default:
		return nil
	}
}

// selects reports whether a Service selector picks labels; an empty
// selector picks nothing, as for a Service with manual endpoints.
func selects(selector, labels map[string]string) bool {
	if len(selector) == 0 || len(labels) == 0 {
		return false
	}
	for k, v := range selector {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// serviceRef is a Service and the pod labels it selects.
type serviceRef struct {
	Name     string
	Selector map[string]string
}

// serviceSet is one namespace's Services as one read found them.
type serviceSet struct {
	items []serviceRef
	err   string
	done  bool
}

// listServices reads a namespace's Services. Tests replace it.
var listServices = func(ctx context.Context, s *cluster.Session, namespace string) ([]serviceRef, error) {
	cs, err := s.Clientset()
	if err != nil {
		return nil, err
	}
	list, err := cs.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]serviceRef, 0, len(list.Items))
	for _, svc := range list.Items {
		out = append(out, serviceRef{Name: svc.Name, Selector: svc.Spec.Selector})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (a *App) servicesKeyLocked(namespace string) string { return a.current + "/" + namespace }

// forgetServicesLocked drops a namespace's Services, so the next object
// opened in it reads them fresh. Callers hold a.mu.
func (a *App) forgetServicesLocked(namespace string) {
	delete(a.services, a.servicesKeyLocked(namespace))
}

// servicesFor is a namespace's Services, read once off the UI thread.
func (a *App) servicesFor(namespace string) serviceSet {
	a.mu.Lock()
	key := a.servicesKeyLocked(namespace)
	if set := a.services[key]; set != nil {
		out := *set
		a.mu.Unlock()
		return out
	}
	if a.services == nil {
		a.services = map[string]*serviceSet{}
	}
	set := &serviceSet{}
	a.services[key] = set
	a.mu.Unlock()
	if a.session == nil {
		a.mu.Lock()
		set.done, set.err = true, "no cluster session"
		a.mu.Unlock()
		return *set
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), detailTimeout)
		defer cancel()
		items, err := listServices(ctx, a.session, namespace)
		a.mu.Lock()
		set.done, set.items = true, items
		if err != nil {
			set.err = "services: " + publicError(err)
		}
		a.mu.Unlock()
		a.invalidate()
	}()
	return serviceSet{}
}

// objectUIDLocked is the UID of the object behind id, "" when unknown.
// Callers hold a.mu.
func (a *App) objectUIDLocked(id cluster.Identity) types.UID {
	if m := a.metaLocked(id); m != nil {
		return m.GetUID()
	}
	return ""
}

// drawObjectEvents is the page's Events section, latest first.
func (a *App) drawObjectEvents(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	a.mu.Lock()
	uid := a.objectUIDLocked(id)
	a.mu.Unlock()
	a.drawEventsSection(c, t, id.Kind, id.Namespace, id.Name, uid)
}

// helmSnapshot copies the loaded release detail for one draw.
func (a *App) helmSnapshot() (history []helm.Revision, detail helm.ReleaseDetail, loading bool, errText string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history = make([]helm.Revision, len(a.helmHistory))
	for i, r := range a.helmHistory {
		updated := ""
		if !r.Updated.IsZero() {
			updated = r.Updated.Format("2006-01-02 15:04")
		}
		history[i] = helm.Revision{Revision: r.Revision, Updated: updated, Status: r.Status, Chart: r.Chart, AppVersion: r.AppVersion, Description: r.Description}
	}
	if d := a.helmDetail; d != nil {
		detail = helm.ReleaseDetail{Notes: d.Notes, Manifest: d.Manifest, Values: d.Values}
	}
	return history, detail, a.helmDetailLoading, a.helmDetailErr
}

func helmStatus(c *ui.Context, t *ui.Theme, loading bool, errText string) {
	if errText != "" {
		ui.Text(c, errText).TextColor(t.Danger)
	}
	if loading {
		ui.Text(c, "Loading release…").TextColor(t.TextMuted)
	}
}

// drawReleaseSections are a release's Notes, History, and its Values and
// Manifest as disclosures.
func (a *App) drawReleaseSections(c *ui.Context, t *ui.Theme, id cluster.Identity, d kit.Density) {
	history, detail, loading, errText := a.helmSnapshot()
	helmStatus(c, t, loading, errText)
	if detail.Notes != "" {
		kit.Heading(c, t, "Notes")
		kit.Code(c, t, detail.Notes)
	}
	helm.DrawHistory(c, t, helm.History{
		Revisions:  history,
		OnRollback: func(rev int) { a.AskHelmRollback(id.Namespace, id.Name, rev) },
	})
	kit.Heading(c, t, "Configuration")
	kit.Props(c, t, []kit.Prop{
		a.textProp(id, "Values", detail.Values),
		a.textProp(id, "Manifest", detail.Manifest),
	}, d)
}

// textProp is a disclosure of a long text, its line count the summary.
func (a *App) textProp(id cluster.Identity, key, text string) kit.Prop {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return kit.Prop{Key: key, Value: "None", Tone: kit.ToneMuted}
	}
	lines := strings.Count(text, "\n") + 1
	return kit.Prop{Key: key, Value: strconv.Itoa(lines) + " lines", Items: []string{text}, Open: a.expander(id, key)}
}
