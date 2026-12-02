package nodes

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	kit "github.com/dacsang97/nakube/internal/ui"
)

func TestDrawShowsStatusRoleAndUnknownUsage(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	node := readyNode("cp", now)
	node.Labels = map[string]string{"node-role.kubernetes.io/control-plane": ""}
	node.Status.Allocatable = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
	page := Build([]*corev1.Node{node}, nil, "", All, ColName, false, now)
	query := ""
	filter := All
	selected := 0
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), page, &query, &filter, &ui.ListState{Selected: &selected}, false)
	}, 1100, 700)
	for _, want := range []string{"Nodes", "cp", "Ready", "control-plane", "CPU", "—"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestRowClickChangesSelection(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	page := Build([]*corev1.Node{readyNode("cp", now)}, nil, "", All, ColName, false, now)
	query := ""
	filter := All
	selected := -1
	state := &ui.ListState{Selected: &selected}
	var selection kit.Selection
	tt := ui.NewTester(func(c *ui.Context) {
		selection = Draw(c, c.Theme(), page, &query, &filter, state, false)
	}, 1100, 700)
	if err := tt.Click("cp"); err != nil {
		t.Fatal(err)
	}
	if !selection.Valid || selected != 0 {
		t.Fatalf("row selection not reported: %+v selected %d", selection, selected)
	}
}

func TestDrawLoadingSkipsEmpty(t *testing.T) {
	query := ""
	filter := All
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), Page{}, &query, &filter, &ui.ListState{}, true)
	}, 800, 600)
	if tt.HasText("None") || !tt.HasText("Nodes") || !tt.HasText("Status") {
		t.Fatalf("loading %v", tt.Texts())
	}
}

// The Status column shows each node's badges on its own row: green Ready,
// red NotReady, and the amber Cordoned beside Ready, with the cordon
// marker leading the cordoned node's name.
func TestTableShowsReadinessAndCordonBadges(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	held := readyNode("b-held", now)
	held.Spec.Unschedulable = true
	down := readyNode("c-down", now)
	down.Status.Conditions[0].Status = corev1.ConditionFalse
	page := Build([]*corev1.Node{readyNode("a-ok", now), held, down}, nil, "", All, ColName, false, now)
	wantBadges := map[string][]kit.Chip{
		"a-ok":   {{Text: "Ready", Tone: kit.ToneOK}},
		"b-held": {{Text: "Ready", Tone: kit.ToneOK}, CordonedBadge},
		"c-down": {{Text: "NotReady", Tone: kit.ToneBad}},
	}
	for _, row := range page.Rows {
		if !slices.Equal(row.Badges, wantBadges[row.Name]) {
			t.Fatalf("%s badges %+v, want %+v", row.Name, row.Badges, wantBadges[row.Name])
		}
	}
	query, filter, selected := "", All, -1
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), page, &query, &filter, &ui.ListState{Selected: &selected}, false)
	}, 1200, 500)
	rowOf := func(name string) ui.Rect {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no row %q in %v", name, tt.Texts())
		}
		return r
	}
	sameRow := func(a, b ui.Rect) bool { return a.Y+a.H/2 > b.Y-2 && a.Y+a.H/2 < b.Y+b.H+2 }
	// "Cordoned" is also the filter's label, so find the badge by its
	// amber ink in each row's Status cell.
	status := rowOf("Status")
	amber := kit.ToneWarn.Color(ui.LightTheme())
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1200
	inked := func(name string) int {
		r := rowOf(name)
		n := 0
		for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
			for x := int(status.X * scale); x < int((status.X+168)*scale); x++ {
				cr, cg, cb, _ := img.At(x, y).RGBA()
				if near(cr>>8, uint32(amber.R)) && near(cg>>8, uint32(amber.G)) && near(cb>>8, uint32(amber.B)) {
					n++
				}
			}
		}
		return n
	}
	if inked("b-held") == 0 || inked("a-ok") != 0 || inked("c-down") != 0 {
		t.Fatalf("amber Cordoned ink by row: a-ok %d, b-held %d, c-down %d", inked("a-ok"), inked("b-held"), inked("c-down"))
	}
	if !sameRow(rowOf("NotReady"), rowOf("c-down")) {
		t.Fatal("NotReady is not on c-down's row")
	}
	marker := rowOf("Cordoned marker")
	if name := rowOf("b-held"); !sameRow(marker, name) || marker.X > name.X {
		t.Fatalf("cordon marker %v does not lead b-held %v", marker, name)
	}
	if countText(tt, "Cordoned marker") != 1 {
		t.Fatal("a schedulable node has the cordon marker")
	}
}

func near(a, b uint32) bool {
	d := int(a) - int(b)
	return d > -20 && d < 20
}

func countText(tt *ui.Tester, s string) int {
	n := 0
	for _, text := range tt.Texts() {
		if text == s {
			n++
		}
	}
	return n
}

// Name and Status stay at the table's left edge, header and rows, however
// far the other columns scroll; a press on a pinned cell still chooses its
// row. At 860px a node's row fits without scrolling at all.
func TestNameAndStatusStayPinnedWhileScrolling(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	held := readyNode("b-held", now)
	held.Spec.Unschedulable = true
	page := Build([]*corev1.Node{readyNode("a-ok", now), held}, nil, "", All, ColName, false, now)
	query, filter, selected := "", All, -1
	draw := func(c *ui.Context) {
		Draw(c, c.Theme(), page, &query, &filter, &ui.ListState{Selected: &selected, Sort: &ui.SortOrder{Column: ColName}}, false)
	}

	wide := ui.NewTester(draw, 860, 400)
	if age, ok := wide.Find("Age"); !ok || age.X+age.W > 860 {
		t.Fatalf("at 860px the table overflows: Age at %v", age)
	}

	tt := ui.NewTester(draw, 600, 400)
	table, ok := tt.Find("Pinned table")
	if !ok {
		t.Fatalf("no pinned table in %v", tt.Texts())
	}
	rolesBefore, _ := tt.Find("Roles")
	row, _ := tt.Find("b-held")
	tt.Scroll(row.X+300, row.Y, 4000, 0)
	tt.Frame()
	if roles, _ := tt.Find("Roles"); roles.X >= rolesBefore.X {
		t.Fatalf("the table did not scroll: Roles at %v, was %v", roles, rolesBefore)
	}
	if cond, ok := tt.Find("SchedulingDisabled"); !ok || cond.X+cond.W > 600 {
		t.Fatalf("scrolled fully right, Conditions should show: %v", cond)
	}
	pinW := float32(136 + 152)
	for _, s := range []string{"Name", "Status", "b-held", "a-ok"} {
		r, ok := tt.Find(s)
		if !ok || r.X < table.X || r.X+r.W > table.X+pinW {
			t.Fatalf("%q at %v left the pinned %vpx at %v", s, r, pinW, table.X)
		}
	}
	amber := kit.ToneWarn.Color(ui.LightTheme())
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 600
	row, _ = tt.Find("b-held")
	inked := 0
	for y := int(row.Y * scale); y < int((row.Y+row.H)*scale); y++ {
		for x := int(table.X * scale); x < int((table.X+250)*scale); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			if near(cr>>8, uint32(amber.R)) && near(cg>>8, uint32(amber.G)) && near(cb>>8, uint32(amber.B)) {
				inked++
			}
		}
	}
	if inked == 0 {
		t.Fatal("no amber Cordoned badge in the first 250px of the scrolled row")
	}
	if err := tt.Click("a-ok"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if selected != page.indexOf("a-ok") {
		t.Fatalf("a press on the pinned name chose row %d", selected)
	}
}

func (p Page) indexOf(name string) int {
	for i, row := range p.Rows {
		if row.Name == name {
			return i
		}
	}
	return -1
}
