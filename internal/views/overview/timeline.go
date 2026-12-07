package overview

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// plotBudget is the most points drawn for a run of readings: one per ~6
// logical pixels of a typical chart. Each bucket keeps up to four.
const plotBudget = 120

// CoresText renders millicores as cores. GiBText renders bytes in GiB, or
// MiB below one.
func CoresText(milli float64) string {
	cores := milli / 1000
	switch {
	case cores >= 100:
		return fmt.Sprintf("%.0f cores", cores)
	case cores >= 10:
		return fmt.Sprintf("%.1f cores", cores)
	default:
		return fmt.Sprintf("%.2f cores", cores)
	}
}

// GiBText renders bytes in GiB, or MiB below one.
func GiBText(bytes float64) string {
	gib := bytes / (1 << 30)
	switch {
	case gib >= 100:
		return fmt.Sprintf("%.0f GiB", gib)
	case gib >= 1:
		return fmt.Sprintf("%.1f GiB", gib)
	case bytes >= 1<<20:
		return fmt.Sprintf("%.0f MiB", bytes/(1<<20))
	default:
		return fmt.Sprintf("%.0f B", bytes)
	}
}

func clock(at time.Time, span time.Duration) string {
	if span <= 6*time.Hour {
		return at.Format("15:04")
	}
	return at.Format("Jan 2 15:04")
}

// reduce thins every run of readings to at most budget buckets, keeping
// each bucket's first, lowest, highest, and last reading, so a short spike
// survives a long window. Gaps stay where they are.
func reduce(points []Point, budget int) []Point {
	if budget < 4 {
		budget = 4
	}
	var out []Point
	for i := 0; i < len(points); {
		if !points[i].OK {
			out = append(out, points[i])
			i++
			continue
		}
		j := i
		for j < len(points) && points[j].OK {
			j++
		}
		out = append(out, reduceRun(points[i:j], budget)...)
		i = j
	}
	return out
}

func reduceRun(run []Point, budget int) []Point {
	if len(run) <= budget {
		return run
	}
	buckets := max(1, budget/4)
	first, last := run[0].At, run[len(run)-1].At
	span := last.Sub(first)
	if span <= 0 {
		return run[:1]
	}
	var out []Point
	for i := 0; i < len(run); {
		b := bucketOf(run[i].At, first, span, buckets)
		j := i
		lo, hi := i, i
		for j < len(run) && bucketOf(run[j].At, first, span, buckets) == b {
			if run[j].Value < run[lo].Value {
				lo = j
			}
			if run[j].Value > run[hi].Value {
				hi = j
			}
			j++
		}
		keep := map[int]bool{i: true, j - 1: true, lo: true, hi: true}
		for k := i; k < j; k++ {
			if keep[k] {
				out = append(out, run[k])
			}
		}
		i = j
	}
	return out
}

func bucketOf(at, first time.Time, span time.Duration, budget int) int {
	return min(budget-1, int(float64(at.Sub(first))/float64(span)*float64(budget)))
}

// coverage is how much of the window the valid readings span.
func coverage(points []Point) (covered time.Duration, any bool) {
	var first, last time.Time
	for _, p := range points {
		if !p.OK {
			continue
		}
		if !any {
			first, any = p.At, true
		}
		last = p.At
	}
	return last.Sub(first), any
}

func spanText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d\u00a0s", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%d\u00a0min", int(d/time.Minute))
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", d.Hours()), ".0") + "\u00a0h"
	}
}

// trendPanel is the usage chart with its metric and range controls.
func trendPanel(c *ui.Context, t *ui.Theme, shown Presented, metric, window *string, loadingMetrics bool) {
	colors := kit.Colors()
	color, format, series := colors.CPU, CoresText, shown.CPU
	if shown.Metric == Memory {
		color, format, series = colors.Memory, GiBText, shown.Memory
	}
	tl := shown.Timeline
	panel := kit.Panel(c, t).Grow(1).MinWidth(0)
	hover := ui.Local(panel, "hover", func() int { return -1 })
	key := ui.Local(panel, "key", func() string { return "" })
	if now := fmt.Sprint(shown.Role, shown.Metric, shown.Window.Label, tl.Source, len(tl.Points), len(shown.Nodes)); *key != now {
		*key, *hover = now, -1
	}
	panel.Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, "Usage over time").FontSize(16).Bold().Grow(1)
			chartControls(c, shown, metric, window)
		})
		if _, ok := coverage(tl.Points); !ok {
			switch {
			case loadingMetrics || tl.Loading:
				kit.Status(c, "Loading metrics").Children(func() { kit.Block(c, t, 148, 12) })
			case !shown.MetricsOK:
				ui.Text(c, "metrics unavailable").TextColor(t.TextMuted)
			default:
				ui.Text(c, "No samples in this range").TextColor(t.TextMuted)
			}
			source(c, t, tl, nil)
			return
		}
		plot(c, t, shown, tl, series, color, format, hover)
		latest := math.NaN()
		for _, p := range tl.Points {
			if p.OK {
				latest = p.Value
			}
		}
		ui.Row(c).Gap(16).Wrap().Children(func() {
			for _, item := range []struct {
				color ui.Color
				name  string
				value string
			}{{color, "Usage", format(latest)}, {kit.Colors().Allocatable, "Current allocatable", format(series.Allocatable)}} {
				if item.name != "Usage" && series.Allocatable <= 0 {
					continue
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Shrink(0).Background(item.color)
					ui.Text(c, item.name).FontSize(12).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, item.value).FontSize(12).Bold().FontFeatures("tnum").SingleLine()
				})
			}
		})
		source(c, t, tl, &shown)
	})
}

// source names where the chart's readings come from and how much of the
// window they cover.
func source(c *ui.Context, t *ui.Theme, tl Timeline, shown *Presented) {
	ui.Row(c).Gap(6).Wrap().Children(func() {
		if tl.Source != "" {
			ui.Text(c, tl.Source).FontSize(12).TextColor(t.TextMuted)
		}
		if covered, ok := coverage(tl.Points); ok && tl.Source == SourceLocal {
			span := tl.End.Sub(tl.Start)
			if covered < span-2*PollInterval {
				ui.Text(c, "· "+spanText(covered.Round(time.Second))+" of "+spanText(span)).FontSize(12).TextColor(t.TextMuted)
			}
		}
		if tl.Note != "" {
			ui.Text(c, "· "+tl.Note).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func plot(c *ui.Context, t *ui.Theme, shown Presented, tl Timeline, series Series, color ui.Color, format func(float64) string, hover *int) {
	points := reduce(tl.Points, plotBudget)
	span := tl.End.Sub(tl.Start)
	hi := series.Allocatable
	for _, p := range points {
		if p.OK && p.Value > hi {
			hi = p.Value
		}
	}
	if hi <= 0 {
		hi = 1
	}
	y := chart.NewLinear(0, hi).Nice(4)
	y.Format = format
	yTicks := y.Ticks(4)
	xs := make([]float32, len(points))
	ys := make([]float32, len(points))
	for i, p := range points {
		xs[i] = float32(min(max(float64(p.At.Sub(tl.Start))/float64(span), 0), 1))
		ys[i] = float32(math.NaN())
		if p.OK {
			ys[i] = y.At(p.Value)
		}
	}
	grid := kit.Track(t)
	dash := kit.Colors().Allocatable
	fill := ui.RGBA(color.R, color.G, color.B, 0.18)
	bottom := []chart.Tick{
		{At: 0, Label: clock(tl.Start, span)},
		{At: 0.5, Label: clock(tl.Start.Add(span/2), span)},
		{At: 1, Label: "now"},
	}
	muted := func(s string) {
		ui.Text(c, s).NoWrap().TextColor(t.TextMuted).FontSize(11).FontFeatures("tnum")
	}
	chart.Plot(c, chart.Axes{
		Right: yTicks, Bottom: bottom,
		Label: func(_ chart.Side, tick chart.Tick) { muted(tick.Label) },
	}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, tick := range yTicks {
				gy := chart.Y(r, tick.At)
				p.Line(r.X, gy, r.X+r.W, gy, 1, grid)
			}
			if series.Allocatable > 0 {
				gy := chart.Y(r, y.At(series.Allocatable))
				for x := r.X; x < r.X+r.W; x += 10 {
					p.Line(x, gy, min(x+5, r.X+r.W), gy, 1.5, dash)
				}
			}
			p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveLinear), fill)
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, color)
			for i := range points {
				// A reading with no neighbour has no line to join: a dot.
				if points[i].OK && (i == 0 || !points[i-1].OK) && (i == len(points)-1 || !points[i+1].OK) {
					p.FillPath((&ui.Path{}).Circle(chart.X(r, xs[i]), chart.Y(r, ys[i]), 3), color)
				}
			}
		})
		area.Label("Usage over time values")
		chart.Select(c, area, hover, xs, func(i int) string {
			return slotText(points[i], span, format)
		})
		if i := *hover; i >= 0 && i < len(points) {
			chart.RuleX(c, xs[i], 2).Background(kit.Cursor)
			if points[i].OK {
				chart.Point(c, xs[i], ys[i], 8, 8).Rotate(45).Background(t.Background).Border(2, kit.Cursor)
			}
			h := ui.Start
			if xs[i] > 0.5 {
				h = ui.End
			}
			chart.Anchor(c, xs[i], 1, h, ui.Start, func() {
				ui.Column(c).Gap(4).Padding(6, 8).Margin(4, 6, 0, 6).Radius(6).
					Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Text(c, clock(points[i].At, span)).NoWrap().Bold().FontSize(12).FontFeatures("tnum")
					ui.Text(c, valueText(points[i], format)).NoWrap().FontSize(12).FontFeatures("tnum")
				})
			})
		}
	}).Height(180).Gap(6).Label("Usage over time chart")
}

func valueText(p Point, format func(float64) string) string {
	if !p.OK {
		return "No sample"
	}
	return format(p.Value)
}

func slotText(p Point, span time.Duration, format func(float64) string) string {
	return clock(p.At, span) + ", " + valueText(p, format)
}
