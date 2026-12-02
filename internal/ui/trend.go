package ui

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// Trend is a Lens metrics chart: a legend square with name and latest
// value, then one line over a soft area fill across start..end, with the
// scale's top and bottom labelled at the right and the window's start and
// "now" below. Readings join their neighbours by straight lines however
// sparse or irregular they come; a sample that is not OK is left out, so
// the line runs across it rather than dropping to zero. hi is the value at
// the top of the plot, rounded up to a round number. Without readings in
// the window it draws nothing.
func Trend(c *ui.Context, t *ui.Theme, name string, start, end time.Time, samples []Sample, hi float64, color ui.Color, format func(float64) string) {
	if hi <= 0 {
		hi = 1
	}
	hi = chart.NewLinear(0, hi).Nice(4).Hi
	xs, ys := TrendPoints(start, end, samples, hi)
	if len(xs) == 0 {
		return
	}
	if format == nil {
		format = func(float64) string { return "" }
	}
	var last Sample
	for _, s := range samples {
		if s.OK && (!last.OK || !s.At.Before(last.At)) {
			last = s
		}
	}
	span := end.Sub(start)
	fill := ui.RGBA(color.R, color.G, color.B, 0.22)
	ui.Column(c).Gap(6).MinWidth(0).AlignSelf(ui.Stretch).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(10, 10).Radius(2).Shrink(0).Background(color)
			ui.Text(c, name).FontSize(12).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, format(last.Value)).FontSize(12).Bold().SingleLine()
		})
		chart.Plot(c, chart.Axes{
			Right: []chart.Tick{{At: 1, Label: format(hi)}, {At: 0, Label: format(0)}},
			Label: func(_ chart.Side, tick chart.Tick) {
				ui.Text(c, tick.Label).NoWrap().TextColor(t.TextMuted).FontSize(11)
			},
		}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				for _, f := range []float32{0, 0.5, 1} {
					y := chart.Y(r, f)
					p.Line(r.X, y, r.X+r.W, y, 1, t.Border)
				}
				if len(xs) == 1 {
					p.FillPath((&ui.Path{}).Circle(chart.X(r, xs[0]), chart.Y(r, ys[0]), 3), color)
					return
				}
				p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveLinear), fill)
				p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, color)
			})
		}).Height(132).Gap(6).Label(name + " chart")
		// The window's ends, kept inside the chart's width rather than
		// centred on the plot's edges.
		ui.Row(c).MinWidth(0).Children(func() {
			ui.Text(c, clock(start, span)).NoWrap().TextColor(t.TextMuted).FontSize(11)
			ui.Box(c).Grow(1)
			ui.Text(c, "now").NoWrap().TextColor(t.TextMuted).FontSize(11)
		})
	})
}

// TrendPoints places the OK samples between start and end, oldest first:
// xs are fractions of the window and ys fractions of hi, clamped to the
// plot. Every point is a number, so a line through them is one unbroken
// run.
func TrendPoints(start, end time.Time, samples []Sample, hi float64) (xs, ys []float32) {
	if !end.After(start) {
		return nil, nil
	}
	if hi <= 0 {
		hi = 1
	}
	in := make([]Sample, 0, len(samples))
	for _, s := range samples {
		if s.OK && !s.At.Before(start) && !s.At.After(end) {
			in = append(in, s)
		}
	}
	slices.SortStableFunc(in, func(a, b Sample) int { return a.At.Compare(b.At) })
	span := float64(end.Sub(start))
	xs = make([]float32, len(in))
	ys = make([]float32, len(in))
	for i, s := range in {
		xs[i] = float32(float64(s.At.Sub(start)) / span)
		ys[i] = float32(min(max(s.Value/hi, 0), 1))
	}
	return xs, ys
}
