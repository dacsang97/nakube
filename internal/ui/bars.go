package ui

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// Sample is one real sample in a history. OK false is a gap, not a zero bar.
type Sample struct {
	At    time.Time
	Value float64
	OK    bool
}

// Bars draws one slot per sample across the window. Slots stay equal and
// inset, so a sample near the end cannot slide its bar past the plot.
// OK false is a gap in that slot, not a zero bar. Empty input draws nothing.
func Bars(c *ui.Context, t *ui.Theme, start, end time.Time, bars []Sample, max float64, color ui.Color, format func(float64) string) {
	if !end.After(start) || len(bars) == 0 {
		return
	}
	if max <= 0 {
		max = 1
	}
	y := chart.NewLinear(0, max)
	slots := make([]string, len(bars))
	x := chart.NewBand(slots...).Padding(0.32, 0.55)
	span := end.Sub(start)
	well := Tint(t, color)
	label := func(s string) {
		ui.Text(c, s).NoWrap().TextColor(t.TextMuted).FontSize(11).FontFeatures("tnum")
	}
	ui.Column(c).Gap(4).MinWidth(0).AlignSelf(ui.Stretch).Children(func() {
		chart.Plot(c, chart.Axes{}, func(area ui.Element) {
			area.Background(well).Radius(12)
			for i, bar := range bars {
				if !bar.OK || bar.Value <= 0 {
					continue
				}
				tip := clock(bar.At, span)
				if format != nil {
					tip += "  " + format(bar.Value)
				}
				chart.Rect(c, x.Band(i), y.Span(0, bar.Value)).Background(color).Radius(3).Tooltip(tip)
			}
		}).Height(132)
		// The window's ends, kept inside the chart's width as Trend's are,
		// rather than centred on the plot's edges and past them.
		ui.Row(c).MinWidth(0).Children(func() {
			label(clock(start, span))
			ui.Box(c).Grow(1)
			label("now")
		})
	})
}

func clock(at time.Time, span time.Duration) string {
	if span <= 6*time.Hour {
		return at.Format("15:04")
	}
	return at.Format("Jan 2 15:04")
}
