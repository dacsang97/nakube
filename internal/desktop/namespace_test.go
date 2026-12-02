package desktop

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

func rowNames(rows []listRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Namespace+"/"+r.Name)
	}
	slices.Sort(out)
	return out
}

func TestNamespaceFilterAppliesToEveryBuilder(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.catalogNamespaces = map[string][]string{"dev": {"web"}}
	for _, ns := range []string{"web", "db"} {
		a.pods[ns+"/p"] = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "p"}}
		a.workloadObjects["Deployment/"+ns+"/d"] = &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "d"}}
	}
	a.listID = "configmaps"
	a.listRows = []listRow{{Namespace: "web", Name: "c"}, {Namespace: "db", Name: "c"}}

	a.mu.Lock()
	pods := a.snapshotLocked("pods").rows
	deps := a.snapshotLocked("deployments").rows
	cms := a.snapshotLocked("configmaps").rows
	objs := a.filterObjectsLocked([]runtime.Object{
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "d"}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "db", Name: "d"}},
	})
	evs := a.filterEventsLocked([]*corev1.Event{
		{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "e1"}},
		{ObjectMeta: metav1.ObjectMeta{Namespace: "db", Name: "e2"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "node-event"}},
	})
	a.mu.Unlock()

	for name, got := range map[string][]listRow{"pods": pods, "deployments": deps, "configmaps": cms} {
		if names := rowNames(got); len(names) != 1 || !strings.HasPrefix(names[0], "web/") {
			t.Errorf("%s rows = %v, want only web", name, names)
		}
	}
	if len(objs) != 1 || len(evs) != 2 || evs[1].Name != "node-event" {
		t.Errorf("workloads=%d events=%v", len(objs), evs)
	}

	// Another context has its own (empty) selection: everything shows.
	a.current = "prod"
	a.mu.Lock()
	all := a.snapshotLocked("pods").rows
	a.mu.Unlock()
	if len(all) != 2 {
		t.Fatalf("prod rows = %v", rowNames(all))
	}
}

func TestClusterScopedListsIgnoreTheFilter(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.catalogNamespaces = map[string][]string{"dev": {"web"}}
	a.listID = "storageclasses"
	a.listRows = []listRow{{Name: "fast"}, {Name: "slow"}}
	a.mu.Lock()
	rows := a.snapshotLocked("storageclasses").rows
	filtered := a.namespaceFilteredLocked("storageclasses")
	single := a.singleNamespaceLocked()
	a.mu.Unlock()
	if len(rows) != 2 || filtered {
		t.Fatalf("cluster-scoped rows = %v filtered=%v", rowNames(rows), filtered)
	}
	if single != "web" {
		t.Fatalf("single namespace = %q", single)
	}
}

func TestToggleNamespacePersistsPerContext(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.toggleNamespace("web")
	a.toggleNamespace("db")
	if got := a.catalogNamespaces["dev"]; !slices.Equal(got, []string{"db", "web"}) {
		t.Fatalf("persisted = %v", got)
	}
	state, err := readCatalog(a.session)
	if err != nil || !slices.Equal(state.Namespaces["dev"], []string{"db", "web"}) {
		t.Fatalf("catalog.json namespaces = %v, %v", state.Namespaces, err)
	}
	a.toggleNamespace("web")
	if got := a.catalogNamespaces["dev"]; !slices.Equal(got, []string{"db"}) {
		t.Fatalf("after untoggle = %v", got)
	}

	// A context switch restores that context's own selection.
	a.current = "prod"
	a.onContextOpened()
	if len(a.nsFilter) != 0 {
		t.Fatalf("prod inherited dev's filter: %v", a.nsFilter)
	}
	a.current = "dev"
	a.onContextOpened()
	if !a.nsFilter["db"] || len(a.nsFilter) != 1 {
		t.Fatalf("dev filter after switch back = %v", a.nsFilter)
	}

	a.toggleNamespace("")
	if _, ok := a.catalogNamespaces["dev"]; ok {
		t.Fatal("clearing left a saved selection")
	}
}

// podsScreen opens the Pods list with pods in web and db, plus n more
// namespaces, at the size of a small laptop window.
func podsScreen(t *testing.T, n int) (*App, *ui.Tester) {
	t.Helper()
	a := isolatedApp(t)
	a.current = "dev"
	names := []string{"web", "db"}
	for i := range n {
		names = append(names, fmt.Sprintf("ns-%03d", i))
	}
	for _, ns := range names {
		a.namespaces[ns] = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}
	}
	a.pods["web/api-0"] = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-0"}}
	a.pods["db/pg-0"] = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "db", Name: "pg-0"}}
	a.router.Push("/pods")
	return a, ui.NewTester(a.view, 1100, 720)
}

func TestPodsNamespaceSelectorKeepsTableVisible(t *testing.T) {
	_, few := podsScreen(t, 0)
	// Rows sort by namespace: db's pod is first.
	want, ok := few.Find("pg-0")
	if !ok {
		t.Fatalf("no pod row: %q", few.Texts())
	}

	a, tt := podsScreen(t, 100)
	row, ok := tt.Find("pg-0")
	if !ok || row.Y != want.Y {
		t.Fatalf("first pod row at %v with 102 namespaces, %v with 2", row, want)
	}
	if !tt.HasText("All namespaces") || tt.HasText("ns-050") {
		t.Fatalf("closed selector texts %q", tt.Texts())
	}

	if err := tt.Click("Namespace filter"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	panel, ok := tt.Find("Namespace list")
	if !ok || panel.H > 320 {
		t.Fatalf("popover %v open=%v", panel, ok)
	}
	// The table shows "web" too, so search down to All plus web and click
	// the checklist's last row.
	tt.Type("web")
	tt.Frame()
	panel, _ = tt.Find("Namespace list")
	tt.ClickAt(panel.X+panel.W/2, panel.Y+panel.H-16)
	tt.Frame()
	if got := a.catalogNamespaces["dev"]; !slices.Equal(got, []string{"web"}) {
		t.Fatalf("selection = %v", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("ns-050") {
		t.Fatal("Escape left the popover open")
	}
	if !tt.HasText("api-0") || tt.HasText("pg-0") {
		t.Fatalf("pods not filtered to web: %q", tt.Texts())
	}
	if row, _ := tt.Find("api-0"); row.Y != want.Y {
		t.Fatalf("filtered first pod row at %v, want %v", row, want)
	}
	if tt.HasText("All namespaces") {
		t.Fatalf("button still reads All namespaces after picking web: %q", tt.Texts())
	}
}
