package ui

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTrendPointsJoinSparseIrregularSamples(t *testing.T) {
	start := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	samples := []Sample{
		{At: start.Add(50 * time.Minute), Value: 40, OK: true},
		{At: start.Add(-time.Minute), Value: 99, OK: true}, // before the window
		{At: start.Add(6 * time.Minute), Value: 10, OK: true},
		{At: start.Add(20 * time.Minute), Value: 0, OK: false}, // a gap
		{At: start.Add(7 * time.Minute), Value: 200, OK: true}, // above hi
	}
	xs, ys := TrendPoints(start, end, samples, 100)
	wantX := []float32{0.1, 7.0 / 60, 50.0 / 60}
	wantY := []float32{0.1, 1, 0.4}
	if len(xs) != len(wantX) || len(ys) != len(wantY) {
		t.Fatalf("points = %v, %v; want %v, %v", xs, ys, wantX, wantY)
	}
	for i := range xs {
		if math.IsNaN(float64(xs[i])) || math.IsNaN(float64(ys[i])) {
			t.Fatalf("point %d is NaN, which breaks the line: %v, %v", i, xs, ys)
		}
		if math.Abs(float64(xs[i]-wantX[i])) > 1e-4 || math.Abs(float64(ys[i]-wantY[i])) > 1e-4 {
			t.Fatalf("point %d = (%v, %v), want (%v, %v)", i, xs[i], ys[i], wantX[i], wantY[i])
		}
		if i > 0 && xs[i] <= xs[i-1] {
			t.Fatalf("points are not oldest first: %v", xs)
		}
	}
	if xs, _ := TrendPoints(end, start, samples, 100); xs != nil {
		t.Fatalf("an empty window has points: %v", xs)
	}
}

// Two readings far apart draw one line between them: the column halfway
// across, where a bar chart leaves a gap, is painted in the series color.
func TestTrendDrawsAContinuousLine(t *testing.T) {
	start := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	color := ui.Hex("#2f6fed")
	samples := []Sample{
		{At: start.Add(5 * time.Minute), Value: 50, OK: true},
		{At: start.Add(55 * time.Minute), Value: 50, OK: true},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(10).Width(400).Children(func() {
			Trend(c, c.Theme(), "CPU Usage", start, end, samples, 100, color, func(v float64) string { return "v" })
		})
	}, 420, 220)
	plot, ok := tt.Find("CPU Usage chart")
	if !ok {
		t.Fatalf("no plot in %v", tt.Texts())
	}
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 420
	x := int((plot.X + plot.W/2) * scale)
	line := 0
	for y := int(plot.Y * scale); y < int((plot.Y+plot.H)*scale); y++ {
		r, g, b, _ := img.At(x, y).RGBA()
		if near(r>>8, 0x2f) && near(g>>8, 0x6f) && near(b>>8, 0xed) {
			line++
		}
	}
	if line == 0 {
		t.Fatal("nothing of the line halfway between two readings")
	}
}

// Readings that have only just begun say so over the stretch of the window
// they do not reach, beside the line rather than over it; covering a fifth
// of the window, the plot is a plain chart.
func TestTrendSaysWhileCollecting(t *testing.T) {
	end := time.Date(2026, 12, 3, 13, 10, 0, 0, time.UTC)
	start := end.Add(-5 * time.Minute)
	samples := []Sample{{At: end.Add(-30 * time.Second), Value: 4, OK: true}, {At: end, Value: 9, OK: true}}
	draw := func() *ui.Tester {
		return ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(10).Width(400).Children(func() {
				Trend(c, c.Theme(), "CPU Usage", start, end, samples, 10, ui.Hex("#2f6fed"), CPUText)
			})
		}, 420, 220)
	}
	tt := draw()
	const note = "Collecting metrics — 30\u00a0s of 5\u00a0min"
	r, ok := tt.Find(note)
	if !ok {
		t.Fatalf("no %q in %v", note, tt.Texts())
	}
	plot, _ := tt.Find("CPU Usage chart")
	if first := plot.X + plot.W*0.9; r.X+r.W > first {
		t.Fatalf("note %+v reaches the line, which starts at x=%v", r, first)
	}
	if plot.H < 100 || plot.H > 120 {
		t.Fatalf("plot is %v high, want 100–120", plot.H)
	}
	samples = append([]Sample{{At: end.Add(-time.Minute), Value: 2, OK: true}}, samples...)
	if tt := draw(); slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Collecting") }) {
		t.Fatalf("a fifth of the window covered still collecting: %v", tt.Texts())
	}
}

func near(a, b uint32) bool {
	d := int(a) - int(b)
	return d > -24 && d < 24
}
