package overview

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// ringSize fits three bands: usage, requests, and limits, outermost first.
const ringSize = 104

// capacityPanel is one ring per resource, as Lens draws them, with only
// the three figures that matter beside each. A limit total past allocatable
// fills its ring in the warning color and says so; the ring cannot show
// more than a full turn.
func capacityPanel(c *ui.Context, t *ui.Theme, shown Presented, loadingMetrics bool) {
	colors := kit.Colors()
	kit.Panel(c, t).Grow(1).MinWidth(0).Children(func() {
		ui.Text(c, "Capacity").FontSize(16).Bold()
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Start).Justify(ui.SpaceBetween).Children(func() {
			resourceRing(c, t, "CPU", colors.CPU, shown.CPU, "cores", coresNum, loadingMetrics)
			resourceRing(c, t, "Memory", colors.Memory, shown.Memory, "GiB", gibNum, loadingMetrics)
			podsRing(c, t, colors.Pods, shown)
		})
	})
}

// coresNum and gibNum are a figure without its unit, which a column's
// subtitle carries.
func coresNum(milli float64) string {
	if c := milli / 1000; c >= 100 {
		return fmt.Sprintf("%.0f", c)
	}
	return fmt.Sprintf("%.1f", milli/1000)
}

func gibNum(bytes float64) string {
	if g := bytes / (1 << 30); g >= 100 {
		return fmt.Sprintf("%.0f", g)
	}
	return fmt.Sprintf("%.1f", bytes/(1<<30))
}

func resourceRing(c *ui.Context, t *ui.Theme, name string, accent ui.Color, s Series, unit string, num func(float64) string, loading bool) {
	colors := kit.Colors()
	limits := colors.Limits
	if s.OverLimit {
		limits = t.Warning
	}
	center, caption := "—", ""
	switch {
	case s.UsageOK:
		center = Percent(s.Usage, s.Allocatable, true)
	case loading:
		caption = "loading"
	case s.Reporting > 0 && s.Reporting < s.Expected:
		caption = fmt.Sprintf("%d/%d nodes", s.Reporting, s.Expected)
	default:
		caption = "no metrics"
	}
	ui.Column(c).Gap(8).AlignItems(ui.Center).Label(name + " capacity").Children(func() {
		ui.Column(c).Gap(0).AlignItems(ui.Center).Children(func() {
			kit.Title(c, t, nil, name, accent)
			ui.Text(c, num(s.Allocatable)+" "+unit+" allocatable").FontSize(11).TextColor(t.TextMuted).NoWrap()
		})
		kit.DonutBands(c, t, ringSize, 7, 3, center, caption, []kit.Ring{
			{Value: s.Usage, Total: s.Allocatable, Color: colors.Usage, Known: s.UsageOK},
			{Value: s.Requests, Total: s.Allocatable, Color: colors.Requests, Known: true},
			{Value: s.Limits, Total: s.Allocatable, Color: limits, Known: true},
		})
		usage := "—"
		if s.UsageOK {
			usage = num(s.Usage)
		}
		kit.Legend(c, t, []kit.Swatch{
			{Color: colors.Usage, Name: "Usage", Value: usage},
			{Color: colors.Requests, Name: "Requests", Value: num(s.Requests)},
			{Color: limits, Name: "Limits", Value: num(s.Limits)},
		})
		if s.OverLimit {
			ui.Text(c, "Limits "+Percent(s.Limits, s.Allocatable, true)).FontSize(11).Bold().TextColor(t.Warning).NoWrap()
		}
	})
}

func podsRing(c *ui.Context, t *ui.Theme, accent ui.Color, shown Presented) {
	colors := kit.Colors()
	p := shown.Pods
	ui.Column(c).Gap(8).AlignItems(ui.Center).Label("Pods capacity").Children(func() {
		ui.Column(c).Gap(0).AlignItems(ui.Center).Children(func() {
			kit.Title(c, t, nil, "Pods", accent)
			ui.Text(c, itoa(int(p.Allocatable))+" slots allocatable").FontSize(11).TextColor(t.TextMuted).NoWrap()
		})
		kit.DonutBands(c, t, ringSize, 7, 3, itoa(int(p.Usage)), "active", []kit.Ring{
			{Value: float64(shown.Running), Total: p.Allocatable, Color: colors.Pods, Known: p.UsageOK},
			{Value: float64(shown.Pending), Total: p.Allocatable, Color: colors.Allocatable, Known: p.UsageOK},
			{Value: float64(shown.Failed), Total: p.Allocatable, Color: t.Danger, Known: p.UsageOK},
		})
		items := []kit.Swatch{
			{Color: colors.Pods, Name: "Running", Value: itoa(shown.Running)},
			{Color: colors.Allocatable, Name: "Pending", Value: itoa(shown.Pending)},
			{Color: t.Danger, Name: "Failed", Value: itoa(shown.Failed)},
		}
		kit.Legend(c, t, items)
		if shown.Unassigned > 0 {
			ui.Text(c, itoa(shown.Unassigned)+" unassigned").FontSize(11).TextColor(t.TextMuted).NoWrap()
		}
	})
}

func capacitySkeleton(c *ui.Context, t *ui.Theme) {
	colors := kit.Colors()
	kit.Panel(c, t).Grow(1).MinWidth(0).Children(func() {
		ui.Text(c, "Capacity").FontSize(16).Bold()
		ui.Row(c).Gap(8).Wrap().Justify(ui.SpaceBetween).Children(func() {
			for _, item := range []struct {
				name  string
				color ui.Color
			}{{"CPU", colors.CPU}, {"Memory", colors.Memory}, {"Pods", colors.Pods}} {
				ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
					kit.Title(c, t, nil, item.name, item.color)
					kit.Circle(c, t, ringSize)
				})
			}
		})
	})
}
