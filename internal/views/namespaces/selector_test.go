package namespaces

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func TestSelectorAllows(t *testing.T) {
	cases := []struct {
		name string
		sel  map[string]bool
		ns   string
		want bool
	}{
		{"nil selects all", nil, "a", true},
		{"empty selects all", map[string]bool{}, "a", true},
		{"only false entries select all", map[string]bool{"a": false}, "b", true},
		{"selected passes", map[string]bool{"a": true}, "a", true},
		{"unselected blocked", map[string]bool{"a": true}, "b", false},
		{"cluster-scoped blocked when filtering", map[string]bool{"a": true}, "", false},
	}
	for _, tc := range cases {
		if got := (Selector{Selected: tc.sel}).Allows(tc.ns); got != tc.want {
			t.Errorf("%s: Allows(%q) = %v, want %v", tc.name, tc.ns, got, tc.want)
		}
	}
}

func selected(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

func TestSelectorLabel(t *testing.T) {
	long := strings.Repeat("a", 40)
	cases := []struct {
		name string
		sel  map[string]bool
		want string
	}{
		{"none", nil, "All namespaces"},
		{"only false entries", map[string]bool{"web": false}, "All namespaces"},
		{"one", selected("default"), "default"},
		{"two sorted", selected("kube-system", "default"), "default, kube-system"},
		{"three counts the rest", selected("web", "default", "kube-system"), "default, kube-system +1"},
		{"five", selected("a", "b", "c", "d", "e"), "a, b +3"},
		{"long name cut", selected(long), strings.Repeat("a", 31) + "…"},
		{"long pair cut before count", selected(long, "b"+long, "c"), strings.Repeat("a", 31) + "… +1"},
	}
	for _, tc := range cases {
		got := (Selector{Selected: tc.sel}).Label()
		if got != tc.want {
			t.Errorf("%s: Label() = %q, want %q", tc.name, got, tc.want)
		}
		if names, _, _ := strings.Cut(got, " +"); utf8.RuneCountInString(names) > labelRunes {
			t.Errorf("%s: label %q longer than %d runes", tc.name, got, labelRunes)
		}
	}
}

// selectorHarness draws a one-line list header holding the selector over a
// "Table top" marker, as resource.Draw lays out a list.
type selectorHarness struct {
	names   []string
	sel     map[string]bool
	open    bool
	query   string
	toggled []string
}

func (h *selectorHarness) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Pods").FontSize(22).Bold()
			DrawSelector(c, t, Selector{
				Names:    h.names,
				Selected: h.sel,
				Open:     &h.open,
				Query:    &h.query,
				OnToggle: func(name string) {
					h.toggled = append(h.toggled, name)
					switch {
					case name == "":
						h.sel = nil
					case h.sel[name]:
						delete(h.sel, name)
					default:
						if h.sel == nil {
							h.sel = map[string]bool{}
						}
						h.sel[name] = true
					}
				},
			})
			ui.Button(c, "Refresh").Shrink(0)
		})
		ui.Text(c, "Table top")
	})
}

func manyNamespaces(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("ns-%03d", i)
	}
	return out
}

func TestSelectorHundredNamespacesStaysOneRow(t *testing.T) {
	empty := &selectorHarness{}
	base := ui.NewTester(empty.view, 1100, 720)
	want, ok := base.Find("Table top")
	if !ok {
		t.Fatal("no table marker")
	}

	h := &selectorHarness{names: manyNamespaces(100)}
	tt := ui.NewTester(h.view, 1100, 720)
	if top, _ := tt.Find("Table top"); top.Y != want.Y {
		t.Fatalf("header grew: table top %v with 100 namespaces, %v with none", top.Y, want.Y)
	}
	if !tt.HasText("All namespaces") || tt.HasText("ns-000") {
		t.Fatalf("closed selector texts %q", tt.Texts())
	}
	if err := tt.Click("Namespace filter"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !h.open {
		t.Fatal("click did not open the popover")
	}
	panel, ok := tt.Find("Namespace list")
	if !ok {
		t.Fatalf("no popover: %q", tt.Texts())
	}
	if panel.H > popoverHeight || panel.W > popoverWidth {
		t.Fatalf("popover %v exceeds %dx%d", panel, popoverWidth, popoverHeight)
	}
	if top, _ := tt.Find("Table top"); top.Y != want.Y {
		t.Fatalf("open popover pushed the table to %v, want %v", top.Y, want.Y)
	}
	first, ok := tt.Find("ns-000")
	if !ok || first.Y+first.H > panel.Y+panel.H {
		t.Fatalf("first namespace %v not inside popover %v", first, panel)
	}
	if last, ok := tt.Find("ns-099"); !ok || last.Y < panel.Y+panel.H {
		t.Fatalf("last namespace %v visible in popover %v: the list does not scroll", last, panel)
	}

	tt.Type("ns-04")
	tt.Frame()
	if h.query != "ns-04" {
		t.Fatalf("search field query %q", h.query)
	}
	if tt.HasText("ns-000") || !tt.HasText("ns-045") {
		t.Fatalf("search did not filter: %q", tt.Texts())
	}
	if err := tt.Click("ns-045"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(h.toggled, []string{"ns-045"}) || !h.sel["ns-045"] {
		t.Fatalf("toggles %v selection %v", h.toggled, h.sel)
	}
	if err := tt.Click("ns-047"); err != nil {
		t.Fatal(err)
	}
	// Eleven rows overflow the popover, so ns-049 sits past its bottom
	// edge by however tall the font makes a row: scroll it into view.
	tt.Scroll(panel.X+panel.W/2, panel.Y+panel.H/2, 0, popoverHeight)
	if r, ok := tt.Find("ns-049"); !ok || r.H == 0 || r.Y+r.H > panel.Y+panel.H {
		t.Fatalf("ns-049 %v not scrolled into popover %v", r, panel)
	}
	if err := tt.Click("ns-049"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("ns-045, ns-047 +1") {
		t.Fatalf("button label after 3 picks: %q", tt.Texts())
	}
	tt.Scroll(panel.X+panel.W/2, panel.Y+panel.H/2, 0, -popoverHeight)

	// The All entry sits above the namespaces in the checklist.
	row, _ := tt.Find("ns-040")
	tt.ClickAt(row.X+row.W/2, row.Y-row.H/2-2)
	tt.Frame()
	if got := h.toggled[len(h.toggled)-1]; got != "" || len(h.sel) != 0 {
		t.Fatalf("All namespaces toggled %q, selection %v", got, h.sel)
	}
	if !tt.HasText("All namespaces") {
		t.Fatalf("label after clearing: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if h.open || tt.HasText("ns-045") {
		t.Fatalf("Escape left the popover open: %v", tt.Texts())
	}
}
