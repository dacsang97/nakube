package desktop

import (
	"maps"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestColumnLayoutSurvivesTabAndRestart(t *testing.T) {
	a := isolatedApp(t)
	const screen = "deployments"
	snap := listSnapFixture()
	draw := func(app *App) *ui.Tester {
		return ui.NewTester(func(c *ui.Context) {
			app.drawList(c, c.Theme(), screen, snap)
		}, 1100, 700)
	}
	find := func(tt *ui.Tester, text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing header %q", text)
		}
		return r
	}
	tt := draw(a)
	ready, age := find(tt, "Ready"), find(tt, "Age")
	y := ready.Y + ready.H/2
	tt.Press(ready.X+3, y)
	tt.Move(age.X+35, y)
	tt.Release(age.X+35, y)
	if find(tt, "Age").X >= find(tt, "Ready").X {
		t.Fatal("drag did not move the Deployment column")
	}
	name, ns := find(tt, "Name"), find(tt, "Namespace")
	x := ns.X - 12 // 10 DIPs of text inset and 2 DIPs inside Name's grip.
	y = name.Y + name.H/2
	tt.Press(x, y)
	tt.Move(x+30, y)
	tt.Release(x+30, y)
	if find(tt, "Namespace").X != ns.X+30 {
		t.Fatal("resizing the pinned Name column did not move Namespace")
	}
	want := cloneLayout(a.listColumns)
	check := func(got ui.TableLayout) {
		t.Helper()
		if !slices.Equal(got.Order, want.Order) || !maps.Equal(got.Widths, want.Widths) {
			t.Fatalf("restored layout %+v, want %+v", got, want)
		}
	}

	deployments, pods := newTabBody(), newTabBody()
	saveInto(a, deployments)
	loadFrom(a, pods)
	a.bindList("pods", nil)
	if len(a.listState.Columns.Order) != 0 || len(a.listState.Columns.Widths) != 0 {
		t.Fatalf("Deployment preferences leaked to Pods: %+v", a.listState.Columns)
	}
	loadFrom(a, deployments)
	a.bindList(screen, nil)
	check(a.listState.Columns)

	restarted := New(cluster.NewSession())
	reopened := draw(restarted)
	check(restarted.listState.Columns)
	if find(reopened, "Age").X >= find(reopened, "Ready").X || find(reopened, "Namespace").X != ns.X+30 {
		t.Fatal("restarted Deployment board did not render its saved layout")
	}
}
