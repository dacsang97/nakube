package helm

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNewestOrdersDescendingWithoutMutating(t *testing.T) {
	in := []Revision{{Revision: 2}, {Revision: 5}, {Revision: 1}}
	got := Newest(in)
	var nums []int
	for _, r := range got {
		nums = append(nums, r.Revision)
	}
	if !slices.Equal(nums, []int{5, 2, 1}) {
		t.Fatalf("order %v", nums)
	}
	if in[0].Revision != 2 {
		t.Fatal("input was reordered")
	}
}

func TestHistoryRendersColumnsAndRollback(t *testing.T) {
	var rolled []int
	h := History{
		Revisions:  []Revision{{Revision: 3, Updated: "now", Status: "deployed", Chart: "demo-0.1.0", AppVersion: "1.0", Description: "Upgrade complete"}},
		OnRollback: func(rev int) { rolled = append(rolled, rev) },
	}
	tt := ui.NewTester(func(c *ui.Context) { DrawHistory(c, c.Theme(), h) }, 1100, 400)
	for _, want := range []string{"Revision", "Updated", "Status", "Chart", "App Version", "Description", "deployed", "demo-0.1.0", "Upgrade complete", "Rollback"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Rollback"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rolled, []int{3}) {
		t.Fatalf("rollback calls %v", rolled)
	}
}

func TestHistoryEmptyAndNoRollbackColumn(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		DrawHistory(c, c.Theme(), History{})
		DrawHistory(c, c.Theme(), History{Revisions: []Revision{{Revision: 1}}})
	}, 1100, 400)
	if tt.HasText("Rollback") || !tt.HasText("—") {
		t.Fatalf("got %v", tt.Texts())
	}
}

func TestReleaseDetailHidesEmptySections(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		DrawReleaseDetail(c, c.Theme(), ReleaseDetail{Notes: "hello notes", Values: "a: 1"})
	}, 800, 400)
	if !tt.HasText("Notes") || !tt.HasText("Values") || !tt.HasText("hello notes") {
		t.Fatalf("got %v", tt.Texts())
	}
	if tt.HasText("Manifest") {
		t.Fatal("empty manifest section drawn")
	}
}
