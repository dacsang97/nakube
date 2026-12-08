package desktop

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

// textWidth is how wide s draws on one line at size and weight.
func textWidth(t *testing.T, s string, size float32, weight int) float32 {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() {
			ui.Text(c, s).FontSize(size).FontWeight(weight).SingleLine().Label("measure")
		})
	}, 2000, 100)
	return mustFind(t, tt, "measure").W
}

// At 1100×720 with the drawer at its default width and three namespaces
// chosen, every control of the list's header stays inside the list, the
// search keeps 120px, and "+ Create" is reachable.
func TestListHeaderFitsBesideDrawer(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1100, 720)
	a.mu.Lock()
	a.catalogNamespaces = map[string][]string{"dev": {"prod", "nakube-test-ns-00", "kube-system"}}
	a.mu.Unlock()
	tt.Frame()
	tt.Frame()
	drawer := mustFind(t, tt, "Resource details")
	header := mustFind(t, tt, "List header")
	right := min(header.X+header.W, drawer.X)
	for _, label := range []string{"Pods", "Namespace filter", "Search pods", "+ Create"} {
		r := mustFind(t, tt, label)
		if r.W <= 0 || r.X+r.W > right+0.5 {
			t.Fatalf("%q at %v ends past the list's right edge %v", label, r, right)
		}
	}
	if search := mustFind(t, tt, "Search pods"); search.W < 120 {
		t.Fatalf("search is %vpx wide, want ≥ 120", search.W)
	}
}

// Eight tabs at 1100 wide: the chosen one is wholly in view, and every
// tab can be reached from the chevron menu, which brings it into view.
func TestTabStripReachesEveryTab(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	screens := []string{"deployments", "replicasets", "daemonsets", "statefulsets", "configmaps", "services", "ingresses", "secrets"}
	for _, s := range screens {
		a.showScreen(s, false)
	}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	strip := mustFind(t, tt, "Main header")
	more := mustFind(t, tt, "All tabs")
	if more.X+more.W > strip.X+strip.W+0.5 {
		t.Fatalf("the tab menu at %v is past the strip %v", more, strip)
	}
	inView := func(screen string) {
		t.Helper()
		r := mustFind(t, tt, "Tab: "+labelFor(screen))
		if r.W <= 0 || r.X < strip.X-0.5 || r.X+r.W > more.X+0.5 {
			t.Fatalf("tab %s at %v is not wholly in view in %v (menu at %v)", screen, r, strip, more)
		}
	}
	inView("secrets")
	if err := tt.Click("All tabs"); err != nil {
		t.Fatal(err)
	}
	texts := tt.Texts()
	for _, s := range screens {
		if n := countOf(texts, labelFor(s)); n < 2 { // the sidebar's, the menu's
			t.Fatalf("tab menu lacks %s: %v", labelFor(s), texts)
		}
	}
	// The first tab opened has scrolled out of view; the menu brings it
	// back: Overview is the menu's first item, Deployments its second.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.tabs.SelectedScreen(); got != "deployments" {
		t.Fatalf("menu chose %q, want deployments", got)
	}
	inView("deployments")
}

func countOf(texts []string, s string) int {
	n := 0
	for _, text := range texts {
		if text == s {
			n++
		}
	}
	return n
}

// Closing the chosen tab chooses its neighbour to the right, else left.
func TestTabCloseSelectsNeighbour(t *testing.T) {
	s := newTabStrip()
	pods, _, _ := s.Show("pods", false)
	nodes, _, _ := s.Show("nodes", false)
	events, _, _ := s.Show("events", false)
	s.Select(nodes)
	// Order: overview, pods, nodes, events; nodes was chosen last.
	if next := s.Close(nodes); next != events {
		t.Fatalf("closing nodes chose %s, want its right neighbour events", next)
	}
	if next := s.Close(events); next != pods {
		t.Fatalf("closing the last tab chose %s, want its left neighbour pods", next)
	}
}

// Long names yield to the toolbar without changing the copied resource name.
func TestDrawerLongTitleAt1100(t *testing.T) {
	const name = "vectorize-ai-worker-rs-ght-app-extremely-long-5d46f8b9c7-x2k4p"
	a, tt := podDetailApp(t, 0, 1100, 720)
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: name, UID: "p25"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}})
	a.navClear()
	a.pushResource(mustIdentity("Pod", "prod", name))
	tt.Frame()
	title := mustFind(t, tt, "Pod: "+name)
	if want := textWidth(t, "Pod: "+name, 13, 650); title.W >= want {
		t.Fatalf("long title did not yield to the toolbar: %v", title)
	}
	first := mustFind(t, tt, "Logs")
	if title.X+title.W > first.X || title.Y+title.H <= first.Y || first.Y+first.H <= title.Y {
		t.Fatalf("title %v does not fit beside actions %v", title, first)
	}
	if err := tt.Click("Pod: " + name); err != nil {
		t.Fatal(err)
	}
	mustFind(t, tt, "Copied")
	if got := tt.Clipboard(); got != name {
		t.Fatalf("clipboard = %q, want %q", got, name)
	}
	if after := mustFind(t, tt, "Pod: "+name); after != title {
		t.Fatalf("title moved from %v to %v on copy", title, after)
	}
}

// Counts read as English: one Label, two Labels.
func TestPluralCounts(t *testing.T) {
	for _, tc := range []struct {
		n    int
		noun string
		want string
	}{{1, "Label", "1 Label"}, {2, "Label", "2 Labels"}, {1, "Environmental Variable", "1 Environmental Variable"}, {3, "Annotation", "3 Annotations"}} {
		if got := plural(tc.n, tc.noun); got != tc.want {
			t.Errorf("plural(%d, %q) = %q, want %q", tc.n, tc.noun, got, tc.want)
		}
	}
}

// detailPage draws id's drawer page alone, at the default drawer width.
func detailPage(a *App, id cluster.Identity, row listRow, cols []string) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(560).Gap(18).Label("Detail content").Children(func() {
			a.drawDetailPage(c, c.Theme(), id, row, cols, row.Name != "", kit.DensityMedium)
		})
	}, 600, 2400)
}

// A Namespace's drawer has Created and Labels as every object's does.
func TestNamespaceDrawerHasCreatedAndLabels(t *testing.T) {
	a := isolatedApp(t)
	a.ensureTabs()
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Namespace", Object: &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "prod", Labels: map[string]string{"team": "web"}, CreationTimestamp: metav1.Now()},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
	}})
	tt := detailPage(a, mustIdentity("Namespace", "", "prod"), listRow{}, nil)
	page := tt.Texts()
	for _, want := range []string{"Created", "Labels", "1 Label", "Status", "Active"} {
		if !slices.Contains(page, want) {
			t.Fatalf("namespace drawer lacks %q: %v", want, page)
		}
	}
}

// A ConfigMap's drawer has Created and Labels, and shows each value whole,
// its lines kept, with no ellipsis or return marks.
func TestConfigMapDrawerShowsMetadataAndWholeValues(t *testing.T) {
	a := isolatedApp(t)
	a.ensureTabs()
	id := cluster.Identity{Kind: "ConfigMap", Namespace: "kube-system", Name: "coredns"}
	corefile := ".:53 {\n    errors\n    health\n    kubernetes cluster.local in-addr.arpa ip6.arpa {\n       pods insecure\n       fallthrough in-addr.arpa ip6.arpa\n    }\n    forward . /etc/resolv.conf\n}\n" + strings.Repeat("# padding line\n", 12)
	a.detailKey = detailKeyOf(id)
	a.detailConfig = &cluster.ConfigData{
		Meta: metav1.ObjectMeta{Name: "coredns", Namespace: "kube-system", Labels: map[string]string{"k8s-app": "kube-dns"}, CreationTimestamp: metav1.Now()},
		Data: map[string]string{"Corefile": corefile},
	}
	row := listRow{Namespace: "kube-system", Name: "coredns", Cells: []string{"kube-system", "coredns", "1", "45h"}, Identity: id}
	tt := detailPage(a, id, row, []string{"Namespace", "Name", "Data", "Age"})
	page := tt.Texts()
	for _, want := range []string{"Created", "Labels", "1 Label", corefile} {
		if !slices.Contains(page, want) {
			t.Fatalf("configmap drawer lacks %q: %v", want, page)
		}
	}
	for _, text := range page {
		if strings.Contains(text, "⏎") || strings.HasSuffix(text, "…") {
			t.Fatalf("a value is cut or marked: %q", text)
		}
	}
}

// A Service's Properties name its type once, though both the list row and
// the fetched object carry it.
func TestServiceDrawerShowsTypeOnce(t *testing.T) {
	a := isolatedApp(t)
	a.ensureTabs()
	id := cluster.Identity{Kind: "Service", Namespace: "kube-system", Name: "kube-dns"}
	a.detailKey = detailKeyOf(id)
	a.detailObject = &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Service",
		"metadata": map[string]any{"name": "kube-dns", "namespace": "kube-system", "creationTimestamp": "2026-01-01T00:00:00Z"},
		"spec": map[string]any{
			"type": "ClusterIP", "clusterIP": "10.96.0.10", "clusterIPs": []any{"10.96.0.10"},
			"ports": []any{map[string]any{"name": "dns", "port": int64(53), "protocol": "UDP"}},
		},
	}}
	row := listRow{
		Namespace: "kube-system", Name: "kube-dns", Identity: id,
		Cells: []string{"kube-system", "kube-dns", "ClusterIP", "10.96.0.10", "<none>", "53/UDP", "45h"},
	}
	tt := detailPage(a, id, row, []string{"Namespace", "Name", "Type", "Cluster-IP", "External-IP", "Port(s)", "Age"})
	n := 0
	for _, text := range tt.Texts() {
		if text == "Type" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("Type shows %d times: %v", n, tt.Texts())
	}
}

// The Settings and Argo CD tabs name their screens.
func TestTabTitlesNameTheirScreens(t *testing.T) {
	if got := labelFor("settings"); got != "Settings" {
		t.Errorf("settings tab = %q", got)
	}
	if got := labelFor("argo"); got != "Argo CD" {
		t.Errorf("argo tab = %q", got)
	}
}

// drawerActions are the pod drawer header's buttons.
var drawerActions = []string{"Logs", "Exec", "Forward", "Edit", "Evict", "Delete", "Close details"}

func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// The copy acknowledgement stays on the title's line and covers none of
// the header's buttons at either window width; the title never moves.
func TestCopiedFeedbackNeverCoversActions(t *testing.T) {
	for _, tc := range []struct {
		w    int
		name string
	}{{1100, "demo-web-5d46f8b9c7-x2k4p"}, {1568, "web-abc-1"}} {
		w, name := tc.w, tc.name
		a, tt := podDetailApp(t, 0, w, 720)
		a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: "demo-web-5d46f8b9c7-x2k4p", UID: "p25"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}})
		a.navClear()
		a.pushResource(mustIdentity("Pod", "prod", name))
		tt.Frame()
		title := mustFind(t, tt, "Pod: "+name)
		closeBtn := mustFind(t, tt, "Close details")
		if closeBtn.Y >= title.Y+title.H || title.Y >= closeBtn.Y+closeBtn.H {
			t.Fatalf("at %d: title %v and Close %v are not on the same line", w, title, closeBtn)
		}
		if err := tt.Click("Pod: " + name); err != nil {
			t.Fatal(err)
		}
		copied := mustFind(t, tt, "Copied")
		if mid := copied.Y + copied.H/2; mid < title.Y || mid > title.Y+title.H {
			t.Fatalf("at %d: Copied %v is off the title's line %v", w, copied, title)
		}
		for _, label := range drawerActions {
			if r := mustFind(t, tt, label); overlaps(r, copied) {
				t.Fatalf("at %d: Copied %v covers %s %v", w, copied, label, r)
			}
		}
		if after := mustFind(t, tt, "Pod: "+name); after != title {
			t.Fatalf("at %d: title moved from %v to %v", w, title, after)
		}
	}
}

// Where the title's line has no room after it, the check takes the
// title's icon slot, and still nothing moves.
func TestCopiedFeedbackFallsBackToIconSlot(t *testing.T) {
	name := "a-very-long-pod-name-that-fills-the-whole-header-line-" + strings.Repeat("x", 30)
	a, tt := podDetailApp(t, 0, 1100, 720)
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: name, UID: "p-long"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}})
	a.navClear()
	a.pushResource(mustIdentity("Pod", "prod", name))
	tt.Frame()
	title := mustFind(t, tt, "Pod: "+name)
	if err := tt.Click("Pod: " + name); err != nil {
		t.Fatal(err)
	}
	copied := mustFind(t, tt, "Copied")
	if copied.X+copied.W > title.X || copied.W > titleIcon+1 {
		t.Fatalf("Copied %v is not the icon slot before the title %v", copied, title)
	}
	if after := mustFind(t, tt, "Pod: "+name); after != title {
		t.Fatalf("title moved from %v to %v", title, after)
	}
}

func TestCopyFeedbackFitsItsRoom(t *testing.T) {
	for _, tc := range []struct {
		free float32
		want copyShown
	}{{200, copyChip}, {74, copyChip}, {60, copyCheck}, {24, copyCheck}, {20, copyInIcon}, {-5, copyInIcon}} {
		if got := copyFeedback(tc.free, 68); got != tc.want {
			t.Errorf("copyFeedback(%v) = %v, want %v", tc.free, got, tc.want)
		}
	}
}

// An empty Events list says where it looked.
func TestEventsEmptySaysWhere(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.seen = map[string]bool{"Event": true}
	a.namespaces["prod"] = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "prod"}}
	a.namespaces["web"] = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "web"}}
	a.router.Push("/events")
	tt := ui.NewTester(a.view, 1280, 720)
	// After the first frame, which loads the saved catalog.
	a.mu.Lock()
	a.catalogNamespaces = map[string][]string{"dev": {"prod"}}
	a.mu.Unlock()
	tt.Frame()
	if !tt.HasText("No events in prod") || slices.Contains(tt.Texts(), "None") {
		t.Fatalf("empty Events: %v", tt.Texts())
	}
}

// The default drawer follows the window: 400 at 1100, leaving the list
// its header on at most two lines, and 560 at 1568. A width the user
// dragged to is kept.
func TestDefaultDrawerWidthFollowsWindow(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1100, 720)
	a.mu.Lock()
	a.catalogNamespaces = map[string][]string{"dev": {"prod", "nakube-test-ns-00", "kube-system"}}
	a.mu.Unlock()
	tt.Frame()
	tt.Frame()
	drawer, list := mustFind(t, tt, "Resource details"), mustFind(t, tt, "Main content panel")
	if drawer.W < 398 || drawer.W > 402 {
		t.Fatalf("default drawer at 1100 is %v wide, want 400", drawer.W)
	}
	if list.W < 390 {
		t.Fatalf("list at 1100 is %v wide beside the drawer", list.W)
	}
	header, create := mustFind(t, tt, "List header"), mustFind(t, tt, "+ Create")
	if header.H > 2*36+8 {
		t.Fatalf("list header is %vpx tall, more than two lines", header.H)
	}
	if create.X+create.W > list.X+list.W {
		t.Fatalf("+ Create %v is past the list %v", create, list)
	}
	_, tt = podDetailApp(t, 0, 1568, 882)
	if w := mustFind(t, tt, "Resource details").W; w != defaultDetailMax {
		t.Fatalf("default drawer at 1568 is %v wide, want %v", w, defaultDetailMax)
	}
	_, tt = podDetailApp(t, 450, 1568, 882)
	if w := mustFind(t, tt, "Resource details").W; w != 450 {
		t.Fatalf("dragged drawer is %v wide, want the 450 it was dragged to", w)
	}
}
