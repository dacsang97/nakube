package ui

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// Sample is one real sample in a history. OK false is a gap, not a zero.
type Sample struct {
	At    time.Time
	Value float64
	OK    bool
}

func clock(at time.Time, span time.Duration) string {
	if span <= 6*time.Hour {
		return at.Format("15:04")
	}
	return at.Format("Jan 2 15:04")
}

const (
	// trendHeight is the plot's height: Lens's detail charts are about as
	// tall, two of them fitting above the fold of a details drawer.
	trendHeight = 110
	// While the readings cover less than 1/trendMinCover of the window, or
	// there is a single one, the plot says it is still collecting rather
	// than looking like a mostly blank chart.
	trendMinCover = 5
)

// Trend is a Lens metrics chart: a legend square with name and latest
// value, then one line over a soft area fill across start..end, with the
// scale's top and bottom labelled small at the right and the window's
// start and "now" below. Readings join their neighbours by straight lines
// however sparse or irregular they come; a sample that is not OK is left
// out, so the line runs across it rather than dropping to zero. hi is the
// value at the top of the plot, rounded up to a round number. While the
// readings have only just begun (trendMinCover), the plot also says, over
// the stretch of the window they do not reach yet, how much of it they
// cover. Without readings in the window it draws nothing.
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
	note := collecting(xs, span)
	fill := ui.RGBA(color.R, color.G, color.B, 0.18)
	grid := Track(t)
	label := func(s string) ui.Element {
		return ui.Text(c, s).NoWrap().TextColor(t.TextMuted).FontSize(11).FontFeatures("tnum")
	}
	ui.Column(c).Gap(6).MinWidth(0).AlignSelf(ui.Stretch).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(10, 10).Radius(2).Shrink(0).Background(color)
			ui.Text(c, name).FontSize(12).TextColor(t.TextMuted).SingleLine()
			ui.Text(c, format(last.Value)).FontSize(12).Bold().FontFeatures("tnum").SingleLine()
		})
		chart.Plot(c, chart.Axes{
			Right: []chart.Tick{{At: 1, Label: format(hi)}, {At: 0, Label: format(0)}},
			Label: func(_ chart.Side, tick chart.Tick) { label(tick.Label) },
		}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				for _, f := range []float32{0, 0.5, 1} {
					y := chart.Y(r, f)
					p.Line(r.X, y, r.X+r.W, y, 1, grid)
				}
				if len(xs) == 1 {
					p.FillPath((&ui.Path{}).Circle(chart.X(r, xs[0]), chart.Y(r, ys[0]), 3), color)
					return
				}
				p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveLinear), fill)
				p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, color)
			})
			if note != "" {
				// Over the stretch before the first reading, so the note
				// never covers the line, and centred in the top half,
				// between grid lines rather than struck through by one.
				ui.Column(c).Absolute().Left(0).Top(0).WidthPercent(100*xs[0]).HeightPercent(50).
					Padding(0, 8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, note).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
				})
			}
		}).Height(trendHeight).Gap(6).Label(name + " chart")
		// The window's ends, kept inside the chart's width rather than
		// centred on the plot's edges.
		ui.Row(c).MinWidth(0).Children(func() {
			label(clock(start, span))
			ui.Box(c).Grow(1)
			label("now")
		})
	})
}

// collecting is what a plot whose readings have only just begun says over
// itself, "" once they cover a fifth of the window: how much they cover so
// far. xs are the readings' places in the window, oldest first.
func collecting(xs []float32, span time.Duration) string {
	if len(xs) == 1 {
		return "Collecting metrics — first reading"
	}
	// Whole seconds, so float32 places do not leave a fifth a hair short.
	covered := time.Duration(float64(span) * float64(1-xs[0])).Round(time.Second)
	if covered*trendMinCover >= span {
		return ""
	}
	return "Collecting metrics — " + spanText(covered) + " of " + spanText(span)
}

// spanText is a duration as the collecting note says it: "40 s", "3 min",
// "1 h", the number and unit joined by a no-break space so a narrow plot
// never wraps between them.
func spanText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "\u00a0s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "\u00a0min"
	default:
		return strconv.FormatFloat(d.Hours(), 'f', -1, 64) + "\u00a0h"
	}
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
