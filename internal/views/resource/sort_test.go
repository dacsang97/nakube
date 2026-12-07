package resource

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

var sortCols = []string{"Namespace", "Name", "CPU", "Memory", "Age"}

func sortRowsFixture() []Row {
	return []Row{
		{Name: "web", Cells: []string{"web", "web", "250m", "128Mi", "45h"}},
		{Name: "db", Cells: []string{"data", "db", "1", "1Gi", "2d3h"}},
		{Name: "cache", Cells: []string{"web", "cache", "100m", "512Ki", "5m30s"}},
		{Name: "api", Cells: []string{"web", "api", "2", "256Mi", "3y"}},
	}
}

func visibleNames(cols []string, rows []Row, query string, order ui.SortOrder) []string {
	var out []string
	for _, i := range Visible(cols, rows, query, order) {
		out = append(out, rows[i].Name)
	}
	return out
}

func TestVisibleSortsNamesCaseInsensitively(t *testing.T) {
	rows := []Row{
		{Name: "beta", Cells: []string{"web", "beta"}},
		{Name: "Alpha", Cells: []string{"web", "Alpha"}},
		{Name: "gamma", Cells: []string{"web", "gamma"}},
	}
	got := visibleNames(sortCols, rows, "", ui.SortOrder{Column: "Name"})
	if !slices.Equal(got, []string{"Alpha", "beta", "gamma"}) {
		t.Fatalf("ascending = %v", got)
	}
	got = visibleNames(sortCols, rows, "", ui.SortOrder{Column: "Name", Descending: true})
	if !slices.Equal(got, []string{"gamma", "beta", "Alpha"}) {
		t.Fatalf("descending = %v", got)
	}
}

func TestVisibleSortsQuantitiesNumerically(t *testing.T) {
	rows := sortRowsFixture()
	got := visibleNames(sortCols, rows, "", ui.SortOrder{Column: "Memory"})
	// 512Ki < 128Mi < 256Mi < 1Gi
	if !slices.Equal(got, []string{"cache", "web", "api", "db"}) {
		t.Fatalf("memory ascending = %v", got)
	}
	got = visibleNames(sortCols, rows, "", ui.SortOrder{Column: "CPU"})
	// 100m < 250m < 1 < 2
	if !slices.Equal(got, []string{"cache", "web", "db", "api"}) {
		t.Fatalf("cpu ascending = %v", got)
	}
}

func TestVisibleSortsAgesChronologically(t *testing.T) {
	rows := sortRowsFixture()
	got := visibleNames(sortCols, rows, "", ui.SortOrder{Column: "Age"})
	// 5m30s < 45h < 2d3h < 3y
	if !slices.Equal(got, []string{"cache", "web", "db", "api"}) {
		t.Fatalf("age ascending = %v", got)
	}
	got = visibleNames(sortCols, rows, "", ui.SortOrder{Column: "Age", Descending: true})
	if !slices.Equal(got, []string{"api", "db", "web", "cache"}) {
		t.Fatalf("age descending = %v", got)
	}
}

func TestVisibleSortsPercentsAndGroupedNumbers(t *testing.T) {
	cols := []string{"Name", "Usage"}
	rows := []Row{
		{Name: "a", Cells: []string{"a", "50%"}},
		{Name: "b", Cells: []string{"b", "9%"}},
		{Name: "c", Cells: []string{"c", "1,024"}},
		{Name: "d", Cells: []string{"d", "256"}},
	}
	got := visibleNames(cols, rows, "", ui.SortOrder{Column: "Usage"})
	if !slices.Equal(got, []string{"b", "a", "d", "c"}) {
		t.Fatalf("usage ascending = %v", got)
	}
}

func TestVisibleMixedTypesCompareTextually(t *testing.T) {
	cols := []string{"Name", "Value"}
	rows := []Row{
		{Name: "num", Cells: []string{"num", "100"}},
		{Name: "word", Cells: []string{"word", "abc"}},
		{Name: "num2", Cells: []string{"num2", "20"}},
	}
	// "20" and "abc" do not both parse, so the column orders as text:
	// "100" < "20" < "abc".
	got := visibleNames(cols, rows, "", ui.SortOrder{Column: "Value"})
	if !slices.Equal(got, []string{"num", "num2", "word"}) {
		t.Fatalf("mixed ascending = %v", got)
	}
}

func TestVisibleTiesBreakByNamespaceThenName(t *testing.T) {
	cols := []string{"Namespace", "Name", "Ready"}
	rows := []Row{
		{Name: "zeta", Cells: []string{"web", "zeta", "1/1"}},
		{Name: "beta", Cells: []string{"web", "beta", "1/1"}},
		{Name: "alpha", Cells: []string{"data", "alpha", "1/1"}},
	}
	got := visibleNames(cols, rows, "", ui.SortOrder{Column: "Ready"})
	if !slices.Equal(got, []string{"alpha", "beta", "zeta"}) {
		t.Fatalf("ties = %v", got)
	}
	// The tie-break does not flip with the direction.
	got = visibleNames(cols, rows, "", ui.SortOrder{Column: "Ready", Descending: true})
	if !slices.Equal(got, []string{"alpha", "beta", "zeta"}) {
		t.Fatalf("descending ties = %v", got)
	}
}

func TestVisibleCombinesFilterAndSort(t *testing.T) {
	rows := sortRowsFixture()
	got := visibleNames(sortCols, rows, "web", ui.SortOrder{Column: "Memory"})
	// db is filtered out; the web rows order by memory.
	if !slices.Equal(got, []string{"cache", "web", "api"}) {
		t.Fatalf("filter+sort = %v", got)
	}
}

func TestVisibleUnknownOrEmptyColumnKeepsOrder(t *testing.T) {
	rows := sortRowsFixture()
	for _, order := range []ui.SortOrder{{}, {Column: "Missing"}} {
		got := visibleNames(sortCols, rows, "", order)
		if !slices.Equal(got, []string{"web", "db", "cache", "api"}) {
			t.Fatalf("order %+v = %v, want the rows' order", order, got)
		}
	}
}

func TestVisibleEmptyAndSingleRow(t *testing.T) {
	if got := Visible(sortCols, nil, "", ui.SortOrder{Column: "Name"}); len(got) != 0 {
		t.Fatalf("empty = %v", got)
	}
	rows := sortRowsFixture()[:1]
	if got := Visible(sortCols, rows, "", ui.SortOrder{Column: "Name"}); !slices.Equal(got, []int{0}) {
		t.Fatalf("single = %v", got)
	}
}

func TestVisibleMissingCellsSortAsEmpty(t *testing.T) {
	cols := []string{"Namespace", "Name", "Note"}
	rows := []Row{
		{Name: "full", Cells: []string{"web", "full", "z"}},
		{Name: "short", Cells: []string{"web", "short"}},
	}
	got := visibleNames(cols, rows, "", ui.SortOrder{Column: "Note"})
	if !slices.Equal(got, []string{"short", "full"}) {
		t.Fatalf("missing cells = %v", got)
	}
}

func TestParseQuantity(t *testing.T) {
	cases := []struct {
		value string
		want  float64
		ok    bool
	}{
		{"42", 42, true},
		{"1,024", 1024, true},
		{"50%", 50, true},
		{"128Mi", 128 * (1 << 20), true},
		{"1Gi", 1 << 30, true},
		{"512Ki", 512 * (1 << 10), true},
		{"250m", 0.25, true},
		{"2k", 2000, true},
		{"3M", 3e6, true},
		{"1.5G", 1.5e9, true},
		{"", 0, false},
		{"—", 0, false},
		{"abc", 0, false},
		{"10.96.0.1", 0, false},
		{"1/1", 0, false},
		{"m", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseQuantity(tc.value)
		if ok != tc.ok || ok && got != tc.want {
			t.Errorf("parseQuantity(%q) = %v, %v; want %v, %v", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseAge(t *testing.T) {
	cases := []struct {
		value string
		want  int64 // seconds
		ok    bool
	}{
		{"45h", 45 * 3600, true},
		{"2d3h", (48 + 3) * 3600, true},
		{"5m30s", 5*60 + 30, true},
		{"3y", 3 * 365 * 24 * 3600, true},
		{"0s", 0, true},
		{"", 0, false},
		{"5", 0, false},
		{"5x", 0, false},
		{"abc", 0, false},
		{"0m", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseAge(tc.value)
		if ok != tc.ok || ok && int64(got.Seconds()) != tc.want {
			t.Errorf("parseAge(%q) = %v, %v; want %vs, %v", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func measureColumns(cols []string, rows []Row) []kit.Column {
	var out []kit.Column
	ui.NewTester(func(c *ui.Context) {
		out = columns(c, c.Theme(), List{Columns: cols, Rows: rows}, func(i int) int { return i }, len(rows))
	}, 800, 600)
	return out
}

func TestColumnsAreSortableAndPinName(t *testing.T) {
	cols := measureColumns(sortCols, sortRowsFixture())
	if len(cols) != len(sortCols) {
		t.Fatalf("columns = %v", cols)
	}
	for i, col := range cols {
		if !col.Sortable {
			t.Errorf("column %s not sortable", col.Title)
		}
		wantPinned := sortCols[i] == "Name"
		if col.Pinned != wantPinned {
			t.Errorf("column %s pinned = %v, want %v", col.Title, col.Pinned, wantPinned)
		}
	}
	name := cols[indexOf(sortCols, "Name")]
	if name.Width < pinNameMin || name.Width > pinNameMax {
		t.Fatalf("pinned name width %v outside [%v, %v]", name.Width, pinNameMin, pinNameMax)
	}
}

func TestColumnsWithoutNamePinNothing(t *testing.T) {
	cols := measureColumns([]string{"Context", "Namespace", "Pod", "Local"}, nil)
	for _, col := range cols {
		if col.Pinned {
			t.Fatalf("column %s pinned without a Name column", col.Title)
		}
		if !col.Sortable {
			t.Fatalf("column %s not sortable", col.Title)
		}
	}
}

func TestHeaderClickSortsAndToggles(t *testing.T) {
	cols := []string{"Namespace", "Name", "Ready"}
	rows := []Row{
		{Name: "zeta", Cells: []string{"web", "zeta", "1/1"}},
		{Name: "beta", Cells: []string{"web", "beta", "0/1"}},
		{Name: "alpha", Cells: []string{"data", "alpha", "1/1"}},
	}
	sel := 0
	state := &ui.ListState{Selected: &sel, Sort: &ui.SortOrder{}}
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), List{Title: "Pods", Columns: cols, Rows: rows, State: state})
	}, 900, 400)
	yOf := func(name string) float32 {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no %s in %v", name, tt.Texts())
		}
		return r.Y
	}
	// No sort yet: the rows keep their order top to bottom.
	if !(yOf("zeta") < yOf("beta") && yOf("beta") < yOf("alpha")) {
		t.Fatalf("unsorted order changed: zeta %v beta %v alpha %v", yOf("zeta"), yOf("beta"), yOf("alpha"))
	}
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	if !(yOf("alpha") < yOf("beta") && yOf("beta") < yOf("zeta")) {
		t.Fatalf("Name ascending wrong: alpha %v beta %v zeta %v", yOf("alpha"), yOf("beta"), yOf("zeta"))
	}
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	if !(yOf("zeta") < yOf("beta") && yOf("beta") < yOf("alpha")) {
		t.Fatalf("Name descending wrong: zeta %v beta %v alpha %v", yOf("zeta"), yOf("beta"), yOf("alpha"))
	}
	// Numeric values order numerically, not textually.
	rows[1].Cells[2] = "0/2"
	if err := tt.Click("Ready"); err != nil {
		t.Fatal(err)
	}
	if !(yOf("beta") < yOf("alpha") && yOf("alpha") < yOf("zeta")) {
		t.Fatalf("Ready ascending wrong: beta %v alpha %v zeta %v", yOf("beta"), yOf("alpha"), yOf("zeta"))
	}
}

func TestParseAgeWithAgoSuffix(t *testing.T) {
	got, ok := parseAge("2m ago")
	if !ok || int64(got.Seconds()) != 120 {
		t.Fatalf(`parseAge("2m ago") = %v, %v`, got, ok)
	}
}

func TestVisibleEmptyValuesSortLastInTypedColumns(t *testing.T) {
	cols := []string{"Name", "CPU"}
	rows := []Row{
		{Name: "full", Cells: []string{"full", "2"}},
		{Name: "none", Cells: []string{"none", "<none>"}},
		{Name: "small", Cells: []string{"small", "1"}},
	}
	got := visibleNames(cols, rows, "", ui.SortOrder{Column: "CPU"})
	if !slices.Equal(got, []string{"small", "full", "none"}) {
		t.Fatalf("ascending = %v, want the missing value last", got)
	}
	got = visibleNames(cols, rows, "", ui.SortOrder{Column: "CPU", Descending: true})
	if !slices.Equal(got, []string{"full", "small", "none"}) {
		t.Fatalf("descending = %v, want the missing value last", got)
	}
}

func TestVisibleCommaListsAreNotNumbers(t *testing.T) {
	cols := []string{"Name", "Ports"}
	rows := []Row{
		{Name: "single", Cells: []string{"single", "2"}},
		{Name: "list", Cells: []string{"list", "1,2"}},
	}
	// "1,2" is a list, not a number: the column is mixed and orders as
	// text, where "1,2" < "2".
	got := visibleNames(cols, rows, "", ui.SortOrder{Column: "Ports"})
	if !slices.Equal(got, []string{"list", "single"}) {
		t.Fatalf("ports = %v", got)
	}
	if _, ok := parseQuantity("1,2"); ok {
		t.Fatal(`parseQuantity("1,2") is not a number`)
	}
	if got, ok := parseQuantity("1,024"); !ok || got != 1024 {
		t.Fatalf(`parseQuantity("1,024") = %v, %v`, got, ok)
	}
	if got, ok := parseQuantity("2T"); !ok || got != 2e12 {
		t.Fatalf(`parseQuantity("2T") = %v, %v`, got, ok)
	}
}
