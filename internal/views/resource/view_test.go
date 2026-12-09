package resource

import (
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

func TestLoadingDrawsSkeleton(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), List{
			Title:    "Pods",
			Loading:  true,
			Columns:  []string{"Namespace", "Name", "Phase"},
			Selected: new(int),
		})
	}, 800, 600)
	if !tt.HasText("Pods") || !tt.HasText("Namespace") || !tt.HasText("Phase") {
		t.Fatalf("skeleton lost the table chrome %v", tt.Texts())
	}
	if tt.HasText("None") {
		t.Fatalf("loading list drew the empty state %v", tt.Texts())
	}
}

func TestEmptyStaysEmpty(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), List{Title: "Pods", Empty: "None"})
	}, 800, 600)
	if !tt.HasText("None") {
		t.Fatal("settled empty list hid its copy")
	}
}

func TestHeaderActionsAreSeparatedFromBodyActions(t *testing.T) {
	edit, remove := HeaderActions("Pod")
	if edit != "yaml" || remove != "delete" {
		t.Fatalf("pod header actions = %q, %q", edit, remove)
	}
	if got := BodyActions("Pod"); !slices.Equal(got, []string{"logs", "exec", "forward", "evict"}) {
		t.Fatalf("pod body actions = %v", got)
	}
	edit, remove = HeaderActions("Release")
	if edit != "" || remove != "uninstall" {
		t.Fatalf("release header actions = %q, %q", edit, remove)
	}
	if got := BodyActions("Release"); !slices.Equal(got, []string{"upgrade"}) {
		t.Fatalf("release body actions = %v", got)
	}
}

func TestActionBarFitsAllowedActionsAtWidthBoundary(t *testing.T) {
	width := float32(68) // two 26px controls and the 16px destructive gap
	allowed := true
	var calls []string
	tt := ui.NewTester(func(c *ui.Context) {
		ActionBar(c, c.Theme(), List{
			Rows:     []Row{{Kind: "Pod", Name: "web"}},
			Allow:    func(action string) bool { return allowed && (action == "logs" || action == "delete") },
			OnAction: func(_ int, action string) { calls = append(calls, action) },
		}, 0, width)
	}, 400, 200)
	logs, logsOK := tt.Find("Logs")
	del, deleteOK := tt.Find("Delete")
	if !logsOK || !deleteOK || del.X < logs.X+logs.W || del.X+del.W > logs.X+width {
		t.Fatalf("allowed actions did not fit inline: Logs=%v Delete=%v", logs, del)
	}
	width--
	tt.Frame()
	if _, found := tt.Find("Delete"); found {
		t.Fatal("Delete still inline below the fit threshold")
	}
	if err := tt.Click("More actions"); err != nil {
		t.Fatal(err)
	}
	if _, found := tt.Find("Exec"); found {
		t.Fatal("disallowed Exec appeared in More")
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"delete"}) {
		t.Fatalf("overflow invoked %v, want only delete once", calls)
	}
	allowed = false
	tt.Frame()
	if _, found := tt.Find("More actions"); found {
		t.Fatal("empty action set rendered More")
	}
	if _, found := tt.Find("Logs"); found {
		t.Fatal("empty action set rendered Logs")
	}
}

func TestFilterMatchesAnyCellCaseInsensitively(t *testing.T) {
	rows := []Row{
		{Name: "web-1", Cells: []string{"default", "web-1", "Running"}},
		{Name: "db-0", Cells: []string{"data", "db-0", "Pending"}},
		{Name: "job", Cells: []string{"default", "job", "Succeeded"}},
	}
	cases := []struct {
		query string
		want  []int
	}{
		{"", []int{0, 1, 2}},
		{"   ", []int{0, 1, 2}},
		{"WEB", []int{0}},
		{"pending", []int{1}},
		{"default", []int{0, 2}},
		{"zzz", []int{}},
	}
	for _, tc := range cases {
		if got := Filter(rows, tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("Filter(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
}

func filterList(query string, refresh func()) List {
	return List{
		Title:     "Pods",
		Columns:   []string{"Name", "Phase"},
		Selected:  new(int),
		Query:     &query,
		OnRefresh: refresh,
		Rows: []Row{
			{Name: "web-1", Cells: []string{"web-1", "Running"}},
			{Name: "db-0", Cells: []string{"db-0", "Pending"}},
		},
	}
}

func TestQueryFiltersRenderedRows(t *testing.T) {
	list := filterList("DB", nil)
	var sel kit.Selection
	tt := ui.NewTester(func(c *ui.Context) { sel = Draw(c, c.Theme(), list) }, 800, 600)
	if !tt.HasText("db-0") || tt.HasText("web-1") {
		t.Fatalf("filter not applied %v", tt.Texts())
	}
	if !sel.Valid || sel.Index != 1 {
		t.Fatalf("selection should map to the original row: %+v", sel)
	}
	if tt.HasText("Refresh") {
		t.Fatal("refresh button drawn without OnRefresh")
	}
}

func TestQueryWithoutMatchesSaysSo(t *testing.T) {
	list := filterList("nothing", nil)
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), list) }, 800, 600)
	if !tt.HasText("No matches") || tt.HasText("web-1") {
		t.Fatalf("got %v", tt.Texts())
	}
}

func TestRefreshButtonCallsBack(t *testing.T) {
	n := 0
	list := filterList("", func() { n++ })
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), list) }, 800, 600)
	if err := tt.Click("Refresh"); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("OnRefresh called %d times", n)
	}
}

func TestColumnWidthsStayStableThroughFilteringAndLiveUpdates(t *testing.T) {
	list := List{
		Title:   "Devices",
		Columns: []string{"Name", "Namespace", "Revision"},
		Query:   new(string),
		Rows:    []Row{{Name: "web", Cells: []string{"web", "short", "1"}}},
	}
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), list) }, 960, 400)
	x := func(name string) float32 {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.W == 0 {
			t.Fatalf("missing %s column: %v", name, tt.Texts())
		}
		return r.X
	}
	namespace, revision := x("Namespace"), x("Revision")
	const long = "a-very-long-shared-prefix-for-a-long-running-workload-that-was-created-later"
	list.Rows = append(list.Rows, Row{Name: long, Cells: []string{long, long, "100000000"}})
	tt.Frame()
	if x("Namespace") != namespace || x("Revision") != revision {
		t.Fatal("new live rows resized the table")
	}
	*list.Query = long
	tt.Frame()
	if tt.HasText("web") || x("Namespace") != namespace || x("Revision") != revision {
		t.Fatal("filtering changed the column widths or retained a hidden row")
	}
	list.Columns = []string{"Name", "Namespace", "Status"}
	tt.Frame()
	if x("Namespace") <= namespace {
		t.Fatal("new column structure did not remeasure")
	}
}

func TestUnavailableLiveUpdatesDoesNotHideRefreshOrRows(t *testing.T) {
	clicks := 0
	list := filterList("", func() { clicks++ })
	list.LiveUnavailable = true
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), list) }, 800, 600)
	if !tt.HasText("Live updates unavailable") || !tt.HasText("web-1") {
		t.Fatalf("missing live-watch status or existing rows: %v", tt.Texts())
	}
	if err := tt.Click("Refresh"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("manual Refresh ran %d times", clicks)
	}
}

var podColumns = []string{"Namespace", "Name", "Status", "Ready", "Restarts", "CPU", "Memory", "Age"}

func drawPods(width int) *ui.Tester {
	sel := 0
	rows := []Row{{Name: "web-1", Cells: []string{"default", "web-1", "Running", "1/1", "0", "3m", "40Mi", "5d"}}}
	return ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), List{Title: "Pods", Columns: podColumns, Rows: rows, Selected: &sel})
	}, width, 400)
}

func TestNarrowTableScrollsSidewaysToLastColumn(t *testing.T) {
	// At this width Name cannot be pinned without crowding the scrollable
	// columns, so the table scrolls in definition order.
	const width = 380
	tt := drawPods(width)
	first, ok := tt.Find("Namespace")
	if !ok || first.X >= 16 {
		t.Fatalf("Namespace header at %v ok=%v, want at the left edge after dropping the pin", first, ok)
	}
	if age, ok := tt.Find("Age"); ok && age.W > 0 && age.X < width {
		t.Fatalf("last column visible before scrolling: %v", age)
	}
	tt.Scroll(200, 100, 2000, 0)
	if !tt.HasText("0.003") || tt.HasText("3m") {
		t.Fatalf("CPU quantity was not rendered in decimal cores: %v", tt.Texts())
	}
	age, ok := tt.Find("Age")
	if !ok || age.W == 0 || age.X+age.W > width {
		t.Fatalf("last column not visible after scrolling right: %v ok=%v", age, ok)
	}
	if ns, _ := tt.Find("Namespace"); ns.W > 0 && ns.X+ns.W > 0 {
		t.Fatalf("Namespace did not scroll away: %v", ns)
	}
	if cell, ok := tt.Find("5d"); !ok || math.Abs(float64(cell.X-age.X)) > 0.5 {
		t.Fatalf("rows lost sync with header: header %v cell %v", age, cell)
	}
}

func TestPinnedNameStaysAtTheLeftEdgeWhenScrolled(t *testing.T) {
	tt := drawPods(640)
	before, ok := tt.Find("Name")
	if !ok || before.X >= 16 {
		t.Fatalf("pinned Name header at %v ok=%v, want at the left edge", before, ok)
	}
	cellBefore, ok := tt.Find("web-1")
	if !ok || cellBefore.X >= 16 {
		t.Fatalf("pinned Name cell at %v ok=%v, want at the left edge", cellBefore, ok)
	}
	tt.Scroll(200, 100, 100, 0)
	after, ok := tt.Find("Name")
	if !ok || after.X != before.X {
		t.Fatalf("pinned Name header moved to %v from %v", after, before)
	}
	cellAfter, ok := tt.Find("web-1")
	if !ok || cellAfter.X != cellBefore.X {
		t.Fatalf("pinned Name cell moved to %v from %v", cellAfter, cellBefore)
	}
	// Namespace, not pinned, scrolled left under the pin.
	ns, ok := tt.Find("Namespace")
	if !ok || ns.X >= 230 {
		t.Fatalf("Namespace did not scroll: %v ok=%v", ns, ok)
	}
}

func TestPodsColumnsFitAt1100WithoutScrolling(t *testing.T) {
	tt := drawPods(1100)
	for _, title := range podColumns {
		r, ok := tt.Find(title)
		if !ok || r.W == 0 || r.X+r.W > 1100 {
			t.Fatalf("column %s clipped: %v ok=%v", title, r, ok)
		}
	}
	tt.Scroll(300, 100, 2000, 0)
	if name, _ := tt.Find("Name"); name.X >= 16 || name.W == 0 {
		t.Fatalf("table scrolled although it fits: %v", name)
	}
}

func TestEveryActionHasALucideIcon(t *testing.T) {
	for action := range actionIcons {
		icon := kit.Icon(ActionIcon(action))
		if icon == nil {
			t.Fatalf("action %q has no Lucide icon %q", action, ActionIcon(action))
		}
		if w, h := icon.Size(); w != 24 || h != 24 {
			t.Fatalf("action %q icon is %v×%v, want Lucide's 24×24", action, w, h)
		}
	}
}

// A Services list wraps a list of IPs or ports only between its items:
// no IP or port is broken across lines, "<none>" reads as a dash, and
// kubectl's "44h" reads as the app's "1d".
func TestServicesTableBreaksOnlyBetweenItems(t *testing.T) {
	cols := []string{"Namespace", "Name", "Type", "Cluster-IP", "External-IP", "Port(s)", "Age"}
	rows := []Row{{Name: "kube-dns", Cells: []string{"kube-system", "kube-dns", "ClusterIP", "10.96.0.10,192.168.194.208", "<none>", "53/UDP,53/TCP,9153/TCP", "44h"}}}
	sel := 0
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), List{Title: "Services", Columns: cols, Rows: rows, Selected: &sel})
	}, 820, 400)
	line, ok := tt.Find("kube-dns")
	if !ok {
		t.Fatalf("no kube-dns in %v", tt.Texts())
	}
	for _, token := range []string{"10.96.0.10,", "192.168.194.208", "53/UDP,", "53/TCP,", "9153/TCP"} {
		r, ok := tt.Find(token)
		if !ok {
			t.Fatalf("no whole %q in %v", token, tt.Texts())
		}
		if r.H > line.H+1 {
			t.Fatalf("%q is %vpx tall, more than a line (%v): broken inside", token, r.H, line.H)
		}
	}
	if !tt.HasText("—") || tt.HasText("<none>") {
		t.Fatalf("<none> not shown as a dash: %v", tt.Texts())
	}
	if !slices.Contains(tt.Texts(), "1d") || tt.HasText("44h") {
		t.Fatalf("age not in the app's format: %v", tt.Texts())
	}
	head, _ := tt.Find("Age")
	if c, ok := tt.Find("1d"); !ok || math.Abs(float64(c.X-head.X)) > 0.5 {
		t.Fatalf("age %v not left-aligned under its header %v", c, head)
	}
}
