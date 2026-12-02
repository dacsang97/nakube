package resource

import (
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

var podColumns = []string{"Namespace", "Name", "Status", "Ready", "Restarts", "CPU", "Memory", "Age"}

func drawPods(width int) *ui.Tester {
	sel := 0
	rows := []Row{{Name: "web-1", Cells: []string{"default", "web-1", "Running", "1/1", "0", "3m", "40Mi", "5d"}}}
	return ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), List{Title: "Pods", Columns: podColumns, Rows: rows, Selected: &sel})
	}, width, 400)
}

func TestNarrowTableScrollsSidewaysToLastColumn(t *testing.T) {
	tt := drawPods(600)
	first, ok := tt.Find("Namespace")
	if !ok || first.X >= 16 {
		t.Fatalf("first column header at %v ok=%v, want at the left edge", first, ok)
	}
	if age, ok := tt.Find("Age"); ok && age.W > 0 {
		t.Fatalf("last column visible before scrolling: %v", age)
	}
	tt.Scroll(300, 100, 2000, 0)
	age, ok := tt.Find("Age")
	if !ok || age.W == 0 || age.X+age.W > 600 {
		t.Fatalf("last column not visible after scrolling right: %v ok=%v", age, ok)
	}
	if ns, _ := tt.Find("Namespace"); ns.W > 0 {
		t.Fatalf("first column did not scroll away: %v", ns)
	}
	if cell, ok := tt.Find("5d"); !ok || cell.X != age.X {
		t.Fatalf("rows lost sync with header: header %v cell %v", age, cell)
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
	if ns, _ := tt.Find("Namespace"); ns.X >= 16 || ns.W == 0 {
		t.Fatalf("table scrolled although it fits: %v", ns)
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
