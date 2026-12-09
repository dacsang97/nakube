package metrics

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

// Icons are the tab glyphs. The desktop owns the icon set.
type Icons map[string]*ui.SVG

// Draw paints the block's tabs and chart under the caller's Metrics
// heading, whose row carries the range (DrawRange). tab and hover are the
// reader's choices; the caller fetches again when tab changes.
func Draw(c *ui.Context, t *ui.Theme, v View, tab *string, hover *int, icons Icons) {
	ui.Column(c).Gap(10).MinWidth(0).Label("Prometheus metrics").Children(func() {
		toolbar(c, t, tab, hover, icons)
		if v.Source != "" {
			ui.Text(c, "Displaying metrics from Prometheus: "+v.Source).FontSize(12).TextColor(t.TextMuted)
		}
		body(c, t, v, hover)
	})
}

// DrawRange is the block's range choice, a compact control for the right
// end of the caller's Metrics heading row. The caller fetches again when
// *rng changes.
func DrawRange(c *ui.Context, t *ui.Theme, rng *string) {
	ranges := Ranges()
	spans := make([]time.Duration, len(ranges))
	for i, label := range ranges {
		spans[i] = RangeDur(label)
	}
	i := max(slices.Index(ranges, *rng), 0)
	kit.RangeControl(c, t, &i, ranges, spans).Label("Metrics range")
	*rng = ranges[i]
}

func toolbar(c *ui.Context, t *ui.Theme, tab *string, hover *int, icons Icons) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ids := cluster.MetricTabs()
		selected := 0
		for i, id := range ids {
			if id == *tab {
				selected = i
			}
		}
		tabs := ui.TabsBase(c, &selected, len(ids))
		tabs.List.Gap(6).Label("Metric").Children(func() {
			for i, id := range ids {
				name := TabLabel(id)
				button := tabs.Tab(i).Size(40, 40).Padding(0).Radius(4).
					AlignItems(ui.Center).Justify(ui.Center).Tooltip(name).Label(name)
				if i == selected {
					button.Background(t.SurfacePressed).Border(1, t.Border).TextColor(t.Text)
				} else {
					button.Border(0, ui.Transparent).TextColor(t.TextMuted)
					if button.Hovered() {
						button.Background(t.SurfaceHover)
					}
				}
				button.Children(func() {
					ui.Icon(c, icons[id]).Size(16, 16)
				})
			}
		})
		if ids[selected] != *tab {
			*tab = ids[selected]
			*hover = -1
		}
	})
}

func body(c *ui.Context, t *ui.Theme, v View, hover *int) {
	if v.Err != "" {
		ui.Text(c, "Metrics error: "+v.Err).TextColor(t.Danger)
		return
	}
	if v.Loading && v.PreviousRange != "" {
		ui.Text(c, "Loading "+v.Range+" · showing previous "+v.PreviousRange).FontSize(12).TextColor(t.TextMuted)
	}
	if v.Tab == cluster.MetricFilesystem && len(v.Results) > 0 {
		filesystem(c, t, v, hover)
		return
	}
	traces := Traces(v.Tab, v.Results)
	switch {
	case v.Loading && len(traces) == 0:
		kit.Status(c, "Loading metrics").Children(func() {
			kit.Block(c, t, 160, 6)
		})
	case len(traces) == 0:
		ui.Text(c, "No data in this range").TextColor(t.TextMuted)
	default:
		kit.MetricsChart(c, t, traces, Format(v.Tab), hover)
		kit.MetricsLegend(c, t, traces)
	}
}

// Filesystem capacity and throughput have different dimensions; sharing
// an axis would make the rate series look like byte counts.
func filesystem(c *ui.Context, t *ui.Theme, v View, hover *int) {
	var usage, throughput []Result
	for _, result := range v.Results {
		if result.Line {
			throughput = append(throughput, result)
		} else {
			usage = append(usage, result)
		}
	}
	for _, group := range []struct {
		title   string
		results []Result
		format  func(float64) string
	}{
		{"Usage (bytes)", usage, Bytes},
		{"Throughput (bytes/s)", throughput, Format(cluster.MetricNetwork)},
	} {
		ui.Text(c, group.title).FontSize(12).Bold().TextColor(t.TextMuted)
		traces := Traces(v.Tab, group.results)
		if len(traces) == 0 {
			ui.Text(c, "No data in this range").TextColor(t.TextMuted)
			continue
		}
		kit.MetricsChart(c, t, traces, group.format, hover)
		kit.MetricsLegend(c, t, traces)
	}
}
