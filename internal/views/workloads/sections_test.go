package workloads

import (
	"testing"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

func TestFormatSelectorSorted(t *testing.T) {
	cases := []struct {
		in   map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"app": "web"}, "app=web"},
		{map[string]string{"tier": "api", "app": "web"}, "app=web,tier=api"},
	}
	for _, tc := range cases {
		if got := FormatSelector(tc.in); got != tc.want {
			t.Errorf("FormatSelector(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSpecRows(t *testing.T) {
	if specRows(SpecFacts{}) != nil {
		t.Fatal("empty facts produced rows")
	}
	rows := specRows(SpecFacts{Images: []string{"nginx:1"}, Conditions: []string{"Available=True", "odd"}})
	want := []kit.Fact{
		{Label: "Selector"},
		{Label: "Image", Value: "nginx:1"},
		{Label: "Available", Value: "True"},
		{Label: "Condition", Value: "odd"},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows %v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestDrawSpecFactsAndPods(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		DrawSpecFacts(c, c.Theme(), SpecFacts{Selector: "app=web", Images: []string{"nginx:1"}, Conditions: []string{"Available=True"}})
		DrawOwnedPods(c, c.Theme(), []OwnedPod{{Namespace: "default", Name: "web-1", Phase: "Running", Ready: "1/1"}, {Name: "bare"}})
	}, 800, 600)
	for _, want := range []string{"Spec", "app=web", "nginx:1", "Available", "True", "Pods", "default/web-1", "Running · 1/1", "bare", "— · —"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestSectionsEmptyDrawNothing(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		DrawSpecFacts(c, c.Theme(), SpecFacts{})
		DrawOwnedPods(c, c.Theme(), nil)
	}, 600, 300)
	if tt.HasText("Spec") || tt.HasText("Pods") {
		t.Fatalf("got %v", tt.Texts())
	}
}
