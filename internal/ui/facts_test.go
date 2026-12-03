package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFactsAreOneColumnWithFixedKeys(t *testing.T) {
	facts := []Fact{
		{Label: "Namespace", Value: "prod"},
		{Label: "Status", Value: "Running"},
		{Label: "Image", Value: "registry.example.com/team/a-rather-long-image-name:v1.2.3"},
	}
	for _, tc := range []struct {
		d     Density
		width int
	}{{DensityNarrow, 360}, {DensityMedium, 560}, {DensityWide, 1200}} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(16).Gap(8).Children(func() {
				Facts(c, c.Theme(), facts, tc.d)
			})
		}, tc.width, 400)
		ns, _ := tt.Find("Namespace")
		status, _ := tt.Find("Status")
		prod, _ := tt.Find("prod")
		running, _ := tt.Find("Running")
		if status.Y <= ns.Y || status.X != ns.X {
			t.Errorf("density %v: keys are not one column: Namespace %v, Status %v", tc.d, ns, status)
		}
		if prod.X != running.X || prod.X != ns.X+FactKeyWidth(tc.d)+8 {
			t.Errorf("density %v: values do not line up after the %v key column: %v %v", tc.d, FactKeyWidth(tc.d), prod, running)
		}
	}
}

// A long key widens the key column rather than breaking inside a word.
func TestPropsLongKeyStaysWhole(t *testing.T) {
	const key = "PodReadyToStartContainersXYZ12" // 30 characters
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(520).Children(func() {
			Props(c, c.Theme(), []Prop{{Key: "Ready", Value: "True"}, {Key: key, Value: "True"}}, DensityMedium)
		})
	}, 600, 300)
	short, _ := tt.Find("Ready")
	r, ok := tt.Find(key)
	if !ok {
		t.Fatalf("no %q in %v", key, tt.Texts())
	}
	if r.H > short.H+1 {
		t.Fatalf("%q is %vpx tall, more than a line (%v): broken mid-word", key, r.H, short.H)
	}
}
