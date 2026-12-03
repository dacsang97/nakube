package nodes

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDrawPodsEmptyDrawsNothing(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) { DrawPods(c, c.Theme(), nil) }, 600, 300)
	if tt.HasText("Pods") {
		t.Fatalf("got %v", tt.Texts())
	}
}

func TestDrawPodsRowsAndUnknowns(t *testing.T) {
	pods := []PodOnNode{
		{Namespace: "default", Name: "web-1", Phase: "Running", Ready: "1/1"},
		{Name: "bare"},
		{},
	}
	tt := ui.NewTester(func(c *ui.Context) { DrawPods(c, c.Theme(), pods) }, 800, 300)
	for _, want := range []string{"Pods", "default/web-1", "Running", "1/1", "bare", "—"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestPodName(t *testing.T) {
	cases := map[PodOnNode]string{
		{Namespace: "n", Name: "p"}: "n/p",
		{Name: "p"}:                 "p",
		{Namespace: "n"}:            "—",
	}
	for in, want := range cases {
		if got := podName(in); got != want {
			t.Errorf("%+v = %q, want %q", in, got, want)
		}
	}
}
