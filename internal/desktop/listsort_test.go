package desktop

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
)

func listSnapFixture() listSnap {
	row := func(ns, name, ready, age string) listRow {
		return listRow{
			Cells:     []string{ns, name, ready, age},
			Namespace: ns,
			Name:      name,
			Identity:  cluster.Identity{Kind: "ConfigMap", Namespace: ns, Name: name},
		}
	}
	return listSnap{
		columns: []string{"Namespace", "Name", "Ready", "Age"},
		rows: []listRow{
			row("web", "gamma", "2/2", "45h"),
			row("data", "alpha", "1/1", "5m30s"),
			row("web", "beta", "0/2", "2d3h"),
		},
	}
}

func mustY(t *testing.T, tt *ui.Tester, text string) float32 {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q in %v", text, tt.Texts())
	}
	return r.Y
}

func TestGenericListDefaultsToNameAscending(t *testing.T) {
	a := isolatedApp(t)
	snap := listSnapFixture()
	tt := ui.NewTester(func(c *ui.Context) {
		a.drawList(c, c.Theme(), "configmaps", snap)
	}, 1100, 700)
	// The rows were given gamma, alpha, beta; the default sort is Name.
	if !(mustY(t, tt, "alpha") < mustY(t, tt, "beta") && mustY(t, tt, "beta") < mustY(t, tt, "gamma")) {
		t.Fatalf("not sorted by name ascending: alpha %v beta %v gamma %v",
			mustY(t, tt, "alpha"), mustY(t, tt, "beta"), mustY(t, tt, "gamma"))
	}
}

func TestGenericListHeaderSortsAndSelectionFollows(t *testing.T) {
	a := isolatedApp(t)
	snap := listSnapFixture()
	a.listID = "configmaps"
	a.listCols = snap.columns
	a.listRows = snap.rows
	tt := ui.NewTester(func(c *ui.Context) {
		a.drawList(c, c.Theme(), "configmaps", snap)
	}, 1100, 700)
	// Choose beta, then sort differently: the choice must stay beta's.
	a.mu.Lock()
	a.row = 1 // beta, sorted alpha, beta, gamma
	a.mu.Unlock()
	tt.Advance(0) // let bindList/finishInspect record beta's key
	if err := tt.Click("Age"); err != nil {
		t.Fatal(err)
	}
	// Age ascending: 5m30s (alpha) < 45h (gamma) < 2d3h (beta).
	if !(mustY(t, tt, "alpha") < mustY(t, tt, "gamma") && mustY(t, tt, "gamma") < mustY(t, tt, "beta")) {
		t.Fatalf("Age ascending wrong: alpha %v gamma %v beta %v",
			mustY(t, tt, "alpha"), mustY(t, tt, "gamma"), mustY(t, tt, "beta"))
	}
	a.mu.Lock()
	row, ok := a.selectedRowLocked("configmaps")
	a.mu.Unlock()
	if !ok || row.Name != "beta" {
		t.Fatalf("selection after re-sort = %+v ok=%v, want beta", row, ok)
	}
	// Repeating the click reverses the direction.
	if err := tt.Click("Age"); err != nil {
		t.Fatal(err)
	}
	if !(mustY(t, tt, "beta") < mustY(t, tt, "gamma") && mustY(t, tt, "gamma") < mustY(t, tt, "alpha")) {
		t.Fatalf("Age descending wrong: beta %v gamma %v alpha %v",
			mustY(t, tt, "beta"), mustY(t, tt, "gamma"), mustY(t, tt, "alpha"))
	}
	a.mu.Lock()
	row, ok = a.selectedRowLocked("configmaps")
	a.mu.Unlock()
	if !ok || row.Name != "beta" {
		t.Fatalf("selection after descending re-sort = %+v ok=%v, want beta", row, ok)
	}
}

func TestSelectedRowFollowsSortAndQuery(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.listID = "configmaps"
	a.listCols = []string{"Namespace", "Name", "Age"}
	a.listRows = []listRow{
		{Namespace: "web", Name: "gamma", Cells: []string{"web", "gamma", "45h"}, Identity: cluster.Identity{Kind: "ConfigMap", Namespace: "web", Name: "gamma"}},
		{Namespace: "web", Name: "alpha", Cells: []string{"web", "alpha", "5m30s"}, Identity: cluster.Identity{Kind: "ConfigMap", Namespace: "web", Name: "alpha"}},
		{Namespace: "web", Name: "beta", Cells: []string{"web", "beta", "2d3h"}, Identity: cluster.Identity{Kind: "ConfigMap", Namespace: "web", Name: "beta"}},
	}
	// Sorted by age, the visible order is alpha, gamma, beta: position 0
	// is alpha. sortDrawn is the sort the list was last drawn by, as
	// drawList captures it.
	a.listSort = ui.SortOrder{Column: "Age"}
	a.sortDrawn = a.listSort
	a.row = 0
	a.mu.Lock()
	row, ok := a.selectedRowLocked("configmaps")
	a.mu.Unlock()
	if !ok || row.Name != "alpha" {
		t.Fatalf("age-sorted selection = %+v ok=%v, want alpha", row, ok)
	}
	// A query narrows the rows first; positions index the matches, still
	// sorted. "mma" matches gamma alone.
	a.listQuery = "mma"
	a.mu.Lock()
	row, ok = a.selectedRowLocked("configmaps")
	a.mu.Unlock()
	if !ok || row.Name != "gamma" {
		t.Fatalf("queried age-sorted selection = %+v ok=%v, want gamma", row, ok)
	}
	// Descending flips the order the position indexes.
	a.listQuery = ""
	a.row = 2
	a.listSort.Descending = true
	a.sortDrawn = a.listSort
	a.mu.Lock()
	row, ok = a.selectedRowLocked("configmaps")
	a.mu.Unlock()
	if !ok || row.Name != "alpha" {
		t.Fatalf("descending selection at the last position = %+v ok=%v, want alpha", row, ok)
	}
}

func forwardSnapFixture() listSnap {
	row := func(pod string, local uint16) listRow {
		return listRow{
			Cells:     []string{"dev", "web", pod, fmt.Sprintf("%d", local), "80", "running"},
			Namespace: "web",
			Name:      pod,
			Identity:  cluster.Identity{Kind: "Forward", Namespace: "web", Name: pod},
			Forward:   &cluster.Forward{Context: "dev", Namespace: "web", Pod: pod, Local: local, Remote: 80},
		}
	}
	return listSnap{
		columns: []string{"Context", "Namespace", "Pod", "Local", "Remote", "Status"},
		rows:    []listRow{row("zeta", 8081), row("alpha", 8080)},
	}
}

func TestPortForwardsDefaultSortByPodAndSortClickDoesNotOpenDrawer(t *testing.T) {
	a := isolatedApp(t)
	snap := forwardSnapFixture()
	a.listID = "port-forwards"
	a.listCols = snap.columns
	a.listRows = snap.rows
	tt := ui.NewTester(func(c *ui.Context) {
		a.drawList(c, c.Theme(), "port-forwards", snap)
	}, 1100, 700)
	// No Name column: the default order is the pod name.
	if !(mustY(t, tt, "alpha") < mustY(t, tt, "zeta")) {
		t.Fatalf("forwards not sorted by pod: alpha %v zeta %v", mustY(t, tt, "alpha"), mustY(t, tt, "zeta"))
	}
	// A row is chosen without the drawer; a sort click must not open it.
	a.mu.Lock()
	a.row = 0
	a.mu.Unlock()
	if err := tt.Click("Local"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	depth := len(a.nav)
	a.mu.Unlock()
	if depth != 0 {
		t.Fatalf("a sort click opened the drawer (nav depth %d)", depth)
	}
	// Numeric ascending: 8080 (alpha) before 8081 (zeta).
	if !(mustY(t, tt, "alpha") < mustY(t, tt, "zeta")) {
		t.Fatalf("Local ascending wrong: alpha %v zeta %v", mustY(t, tt, "alpha"), mustY(t, tt, "zeta"))
	}
}

func TestSelectionSurvivesReload(t *testing.T) {
	a := isolatedApp(t)
	snap := listSnapFixture()
	a.listID = "configmaps"
	a.listCols = snap.columns
	a.listRows = snap.rows
	state := &ttState{}
	tt := ui.NewTester(func(c *ui.Context) {
		a.drawList(c, c.Theme(), "configmaps", state.snap(snap))
	}, 1100, 700)
	// Choose beta (sorted alpha, beta, gamma); frames record its key.
	a.mu.Lock()
	a.row = 1
	a.mu.Unlock()
	tt.Scroll(200, 100, 0, 1)
	a.mu.Lock()
	key := a.listKey
	a.mu.Unlock()
	if key == "" {
		t.Fatal("the selection key was never recorded")
	}
	// The reload empties the rows while it runs.
	state.loading = true
	tt.Scroll(200, 100, 0, 1)
	a.mu.Lock()
	key = a.listKey
	a.mu.Unlock()
	if key == "" {
		t.Fatal("the loading frames dropped the selection key")
	}
	// Rows back unchanged: the choice resolves beta again.
	state.loading = false
	tt.Scroll(200, 100, 0, 1)
	a.mu.Lock()
	row, ok := a.selectedRowLocked("configmaps")
	a.mu.Unlock()
	if !ok || row.Name != "beta" {
		t.Fatalf("selection after reload = %+v ok=%v, want beta", row, ok)
	}
}

// ttState steers the snap a test's drawList sees frame to frame: loading
// replaces the rows with the loading empty list, as a reload does.
type ttState struct {
	loading bool
}

func (s *ttState) snap(full listSnap) listSnap {
	if s.loading {
		return listSnap{columns: full.columns, loading: true}
	}
	return full
}
