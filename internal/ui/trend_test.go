package ui

import (
	"math"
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

func near(a uint32, b uint32) bool {
	d := int(a) - int(b)
	return d > -24 && d < 24
}
