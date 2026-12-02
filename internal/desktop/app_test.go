package desktop

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/argo"
	"github.com/dacsang97/nakube/internal/views/overview"
)

func TestSidebarOmitsDiagramAndFlux(t *testing.T) {
	ids := SidebarIDs()
	if len(ids) == 0 {
		t.Fatal("empty sidebar")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "resource-diagram" || id == "flux" || strings.Contains(id, "flux") {
			t.Fatalf("forbidden sidebar id %s", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
	}
	for _, want := range []string{"overview", "pods", "helm", "argo-applications", "istio-virtualservices"} {
		if !seen[want] {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestMetricsCardNotFound(t *testing.T) {
	err := apierrors.NewNotFound(schema.GroupResource{Group: "metrics.k8s.io", Resource: "nodes"}, "nodes")
	missing := overview.From(nil, nil, nil, cluster.Usage{}, err, time.Now())
	if missing.CPU != "metrics unavailable" || missing.Memory != "metrics unavailable" {
		t.Fatalf("card text %+v", missing)
	}
	got := overview.From(nil, nil, nil, cluster.Usage{Available: true, CPUMilli: 12}, nil, time.Now())
	if got.CPU != "12m" {
		t.Fatalf("available card = %q", got.CPU)
	}
}

func TestNoteUsageNotFoundDoesNotInventNumber(t *testing.T) {
	a := New(cluster.NewSession())
	err := apierrors.NewNotFound(schema.GroupResource{Group: "metrics.k8s.io", Resource: "nodes"}, "nodes")
	a.noteUsage(cluster.Usage{}, err)
	o := overview.From(nil, nil, nil, a.usage, a.usageErr, time.Now())
	if o.CPU != "metrics unavailable" || o.Memory != "metrics unavailable" {
		t.Fatalf("cpu=%q memory=%q", o.CPU, o.Memory)
	}
	if strings.Contains(o.CPU, "0m") || strings.Contains(o.Memory, "0") {
		t.Fatalf("invented a number: %+v", o)
	}
	if len(a.samples) != 0 {
		t.Fatal("a missing API still recorded a sample")
	}
}

func TestStartWatchReleasesTheLock(t *testing.T) {
	a := New(cluster.NewSession())
	done := make(chan struct{})
	go func() {
		a.startWatch(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("startWatch blocked while holding the app lock")
	}
	if !a.mu.TryLock() {
		t.Fatal("app lock still held after startWatch")
	}
	released := a.watchCancel != nil || a.errText != ""
	a.mu.Unlock()
	if !released {
		t.Fatal("startWatch neither opened a watch nor recorded an error")
	}
}

func TestConfirmIgnoresLaterSelection(t *testing.T) {
	a := New(cluster.NewSession())
	a.OpenConfirm("Pod", "ns", "web-0", "delete")
	a.mu.Lock()
	a.selected = "pods"
	a.mu.Unlock()
	got, ok := a.ConfirmIdentity()
	if !ok || got.Name != "web-0" || got.Namespace != "ns" || got.Kind != "Pod" {
		t.Fatalf("confirm retargeted: %+v ok=%v", got, ok)
	}
}

func TestWatchFoldKeepsCopy(t *testing.T) {
	a := New(cluster.NewSession())
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "ns"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: pod})
	pod.Status.Phase = corev1.PodFailed
	a.mu.Lock()
	got := a.pods["ns/web"]
	a.mu.Unlock()
	if got == nil || got.Status.Phase != corev1.PodRunning {
		t.Fatal("fold stored the live object")
	}
}

func TestWorkloadsPageUsesWatchedResources(t *testing.T) {
	a := New(cluster.NewSession())
	a.current = "dev"
	a.router.Push("/workloads")
	replicas := int32(2)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "prod"},
		Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
		Status:     appsv1.DeploymentStatus{ReadyReplicas: 1},
	}
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Deployment", Object: deployment})
	deployment.Status.ReadyReplicas = 2

	tt := ui.NewTester(a.view, 1280, 900)
	for _, want := range []string{"Overall readiness", "Health by kind", "Inventory", "Deployment", "web", "Active"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q, texts %q", want, tt.Texts())
		}
	}
	stored, ok := a.workloadObjects["Deployment/prod/web"].(*appsv1.Deployment)
	if !ok || stored.Status.ReadyReplicas != 1 {
		t.Fatalf("workload watch stored %#v", stored)
	}
}

// besideMain reports whether r is a card right of the main content card,
// as tall as it.
func besideMain(t *testing.T, tt *ui.Tester, r ui.Rect) bool {
	t.Helper()
	main, ok := tt.Find("Main content panel")
	if !ok {
		t.Fatal("no main content panel")
	}
	return r.X-main.X-main.W == shellGap && r.Y == main.Y && r.H == main.H
}

func TestWorkloadRowOpensDrawerBesideList(t *testing.T) {
	a := New(cluster.NewSession())
	a.current = "dev"
	a.router.Push("/workloads")
	replicas := int32(2)
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Deployment", Object: &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "prod"},
		Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
		Status:     appsv1.DeploymentStatus{ReadyReplicas: 1},
	}})

	tt := ui.NewTester(a.view, 1280, 900)
	if _, ok := tt.Find("Resource details"); ok {
		t.Fatal("drawer opened without a row selection")
	}
	if err := tt.Click("web"); err != nil {
		t.Fatal(err)
	}
	drawer, ok := tt.Find("Resource details")
	if !ok || !besideMain(t, tt, drawer) {
		t.Fatalf("drawer %v is not a card beside the list: %v", drawer, tt.Texts())
	}
	if !tt.HasText("Inventory") {
		t.Fatal("the workloads list is gone under the drawer")
	}
	if countText(tt, "Deployment: web") != 1 {
		t.Fatalf("the title is not the drawer's alone: %v", tt.Texts())
	}
	sideHeader, mainHeader, drawerHeader := mustFind(t, tt, "Sidebar header"), mustFind(t, tt, "Main header"), mustFind(t, tt, "Detail header")
	if drawerHeader.Y != mainHeader.Y || drawerHeader.Y != sideHeader.Y {
		t.Fatalf("shell headers are not aligned: side=%+v main=%+v drawer=%+v", sideHeader, mainHeader, drawerHeader)
	}
	for _, want := range []string{"Edit", "Delete", "Close details"} {
		mustFind(t, tt, want)
	}
	// The title copies the name.
	if err := tt.Click("Deployment: web"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "web" {
		t.Fatalf("workload copy wrote %q", got)
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	confirm := a.confirm
	a.mu.Unlock()
	if confirm == nil || confirm.Action != "delete" || confirm.Kind != "Deployment" || confirm.Name != "web" {
		t.Fatalf("delete dispatched %#v", confirm)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Resource details"); ok || !tt.HasText("Inventory") {
		t.Fatalf("X did not close the drawer: %v", tt.Texts())
	}
}

func TestInspectRowsOpenDrawerBesideList(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name, route, click, title, detail string
		noRemove                          bool // nodes are drained, not deleted
		setup                             func(*App)
	}{
		{
			name: "node", route: "/nodes", click: "cp", title: "Node: cp", detail: "Test Linux", noRemove: true,
			setup: func(a *App) {
				a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Node", Object: &corev1.Node{
					ObjectMeta: metav1.ObjectMeta{Name: "cp", CreationTimestamp: metav1.NewTime(now.Add(-time.Hour))},
					Status: corev1.NodeStatus{
						Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
						NodeInfo:   corev1.NodeSystemInfo{OSImage: "Test Linux"},
					},
				}})
			},
		},
		{
			name: "namespace", route: "/namespaces", click: "team", title: "Namespace: team", detail: "app=shop",
			setup: func(a *App) {
				a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Namespace", Object: &corev1.Namespace{
					ObjectMeta: metav1.ObjectMeta{Name: "team", Labels: map[string]string{"app": "shop"}},
					Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
				}})
			},
		},
		{
			name: "event", route: "/events", click: "Pod/api", title: "Event: api.1", detail: "secret-token was not found",
			setup: func(a *App) {
				a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Event", Object: &corev1.Event{
					ObjectMeta:     metav1.ObjectMeta{Name: "api.1", Namespace: "prod"},
					Type:           corev1.EventTypeWarning,
					Reason:         "Failed",
					Message:        "secret-token was not found",
					InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "api", Namespace: "prod"},
				}})
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a := New(cluster.NewSession())
			a.current = "dev"
			a.router.Push(test.route)
			test.setup(a)
			tt := ui.NewTester(a.view, 1280, 900)
			if _, ok := tt.Find("Resource details"); ok {
				t.Fatal("detail opened without a row selection")
			}
			if err := tt.Click(test.click); err != nil {
				t.Fatal(err)
			}
			drawer, ok := tt.Find("Resource details")
			if !ok || !besideMain(t, tt, drawer) {
				t.Fatalf("drawer %v is not beside the list: %v", drawer, tt.Texts())
			}
			if !tt.HasText(test.title) || !tt.HasText(test.detail) {
				t.Fatalf("missing %q or %q in %v", test.title, test.detail, tt.Texts())
			}
			for _, want := range []string{"Edit", "Delete", "Close details"} {
				if want == "Delete" && test.noRemove {
					if _, ok := tt.Find(want); ok {
						t.Fatalf("%s header offers Delete", test.name)
					}
					continue
				}
				if _, ok := tt.Find(want); !ok {
					t.Fatalf("%s header missing %q", test.name, want)
				}
			}
		})
	}
}

func TestArgoResourcesUseSharedShellPanel(t *testing.T) {
	a := New(cluster.NewSession())
	a.row = -1
	var action string
	page := argo.Page{
		ID:       "argo-applications",
		Context:  "dev",
		Selected: &a.row,
		Apps: []argo.App{{
			Namespace:   "argo",
			Name:        "shop",
			Sync:        "OutOfSync",
			Health:      "Degraded",
			Destination: "in-cluster/shop",
		}},
		OnAction: func(_ int, name string) { action = name },
	}
	tt := ui.NewTester(func(c *ui.Context) {
		a.detailPanel = nil
		t := c.Theme()
		ui.Row(c).Fill().Padding(shellGap).Gap(shellGap).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Radius(shellRadius).Clip().Background(kit.CardFace(t)).Border(1, t.Border).Label("Main content panel").Children(func() {
				ui.Column(c).Grow(1).Padding(12, 16).Children(func() {
					selection := argo.Draw(c, t, page)
					title := argo.DetailTitle(page, selection.Index)
					a.offerDetailPanel(selection.Changed, selection.Valid, shellDetailPanel{
						title:    title,
						label:    "Applications details panel",
						copyText: title,
						onEdit: func() {
							page.OnAction(selection.Index, "yaml")
						},
						onRemove: func() {
							page.OnAction(selection.Index, "delete")
						},
						draw: func(c *ui.Context, t *ui.Theme) {
							argo.Detail(c, t, page, selection.Index)
						},
					})
				})
			})
			a.drawDetailPanel(c, t)
		})
	}, 1000, 700)
	if err := tt.Click("shop"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Applications details panel"); !ok {
		t.Fatalf("Argo resource did not open shared panel: %v", tt.Texts())
	}
	for _, want := range []string{"argo/shop", "OutOfSync", "Degraded", "in-cluster/shop"} {
		if !tt.HasText(want) {
			t.Fatalf("Argo detail missing %q in %v", want, tt.Texts())
		}
	}
	for _, want := range []string{"Edit", "Remove", "Close details"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("Argo detail header missing %q", want)
		}
	}
	// The title copies the name.
	if err := tt.Click("argo/shop"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "argo/shop" {
		t.Fatalf("copy wrote %q", got)
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	if action != "yaml" {
		t.Fatalf("edit dispatched %q", action)
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	if action != "delete" {
		t.Fatalf("remove dispatched %q", action)
	}
}

func TestDarkUsesSameSidebar(t *testing.T) {
	ids := SidebarIDs()
	if len(ids) == 0 {
		t.Fatal("empty sidebar")
	}
}

func TestEmptyContextView(t *testing.T) {
	a := New(cluster.NewSession())
	a.errText = "no kube context is configured"
	tt := ui.NewTester(a.view, 1100, 720)
	if !tt.HasText("no kube context is configured") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if !tt.HasText("NaKube") || !tt.HasText("Overview") || !tt.HasText("Workloads") || !tt.HasText("Pods") {
		t.Fatalf("missing menu, texts %q", tt.Texts())
	}
	if !tt.HasText("metrics unavailable") {
		t.Fatalf("missing metrics card, texts %q", tt.Texts())
	}
}

func TestMenuSearchFilters(t *testing.T) {
	a := New(cluster.NewSession())
	a.menuQuery = "virtual"
	tt := ui.NewTester(a.view, 1100, 720)
	if !tt.HasText("VirtualServices") {
		t.Fatalf("missing match, texts %q", tt.Texts())
	}
	if tt.HasText("DaemonSets") || tt.HasText("Workloads") {
		t.Fatalf("unrelated item stayed, texts %q", tt.Texts())
	}
}

func TestCatalogPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// client-go pins the recommended kubeconfig path at init, so HOME alone
	// does not isolate the catalog from the developer's own ~/.kube/config.
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
	a := New(cluster.NewSession())
	a.router.Push("/catalog")
	tt := ui.NewTester(a.view, 1100, 720)
	for _, want := range []string{"Catalog", "Done", "Add file", "Add pasted kubeconfig", "No contexts", "~/.kube"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q, texts %q", want, tt.Texts())
		}
	}
}

func TestSettingsPage(t *testing.T) {
	a := New(cluster.NewSession())
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1100, 720)
	for _, want := range []string{"Settings", "Appearance", "System", "Light", "Dark"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q, texts %q", want, tt.Texts())
		}
	}
	if _, ok := parseAppearance("nope"); ok {
		t.Fatal("accepted an unknown appearance")
	}
	path := t.TempDir() + "/appearance"
	if err := writeAppearance(path, mygo.ThemeDark); err != nil {
		t.Fatal(err)
	}
	if got := readAppearance(path); got != mygo.ThemeDark {
		t.Fatalf("read %s", got)
	}
}

func TestSidebarIcons(t *testing.T) {
	seen := map[*ui.SVG]bool{}
	for _, id := range SidebarIDs() {
		icon := IconFor(id)
		if icon == nil {
			t.Fatalf("%s has no icon", id)
		}
		w, h := icon.Size()
		if w != 24 || h != 24 {
			t.Fatalf("%s icon size %v,%v", id, w, h)
		}
		seen[icon] = true
	}
	if len(seen) < 20 {
		t.Fatalf("only %d distinct icons", len(seen))
	}
	if kit.Icon(lucide.Plus) == nil {
		t.Fatal("the rail has no plus icon")
	}
}

func TestSidebarScrolls(t *testing.T) {
	a := New(cluster.NewSession())
	a.router = ui.NewRouter("/istio-virtualservices")
	tt := ui.NewTester(a.view, 400, 240)
	before, ok := tt.Find("RequestAuthentications")
	if !ok {
		t.Fatalf("missing item, texts %q", tt.Texts())
	}
	if before.Y+before.H <= 240 {
		t.Fatalf("item already in view at %v", before)
	}
	tt.Scroll(140, 160, 0, 800)
	tt.Frame()
	after, _ := tt.Find("RequestAuthentications")
	if after.Y >= before.Y-1 {
		t.Fatalf("sidebar did not scroll: before %v after %v", before, after)
	}
}

func TestPublicErrorHidesToken(t *testing.T) {
	got := publicError(errString("bearer token abc"))
	if strings.Contains(got, "abc") || strings.Contains(strings.ToLower(got), "token") {
		t.Fatalf("leaked token: %q", got)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
