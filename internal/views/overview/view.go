package overview

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
	nodeview "github.com/dacsang97/nakube/internal/views/nodes"
)

// sideBySide is the content width from which the usage chart and the
// capacity panel share a row. Below it they stack.
const sideBySide = 900

// Wait says which readings have not arrived. A nil pointer is a settled screen.
// Facts is every cluster fact still out. Nodes, Pods, and Events wait on their
// own list. Metrics waits on usage only. A ready reading is drawn; the others
// stay skeletons.
type Wait struct {
	Facts   bool
	Nodes   bool
	Pods    bool
	Events  bool
	Metrics bool
}

// Request is the chart the screen is about to draw, for a history source
// better than the readings kept here.
type Request struct {
	Role, Metric, Window string
	Start, End           time.Time
	Nodes                []NodeRef
}

// HistoryFunc supplies a timeline for a request. It is called on every
// frame the chart is drawn, so it must answer from a cache and fetch on its
// own. A timeline with points replaces the local one; without, only its
// Note and Loading are shown over the local points.
type HistoryFunc func(Request) Timeline

// Draw is the cluster overview. Role, metric, and window persist through
// the pointers. A nil pointer keeps the choice for this frame only.
func Draw(c *ui.Context, t *ui.Theme, snap Snapshot, samples []Sample, contextName string, role, metric, window *string, now time.Time, onOpen func(string), wait *Wait, history HistoryFunc) {
	if now.IsZero() {
		now = time.Now()
	}
	roleV, metricV, windowV := Worker, CPU, "15m"
	if role != nil && *role != "" {
		roleV = *role
	}
	if metric != nil && *metric != "" {
		metricV = *metric
	}
	if window != nil && *window != "" {
		windowV = *window
	}
	shown := Present(snap, roleV, metricV, windowV, samples, now)
	if role != nil {
		*role = shown.Role
	}
	facts, metrics := false, false
	nodes, pods, events := false, false, false
	if wait != nil {
		facts, metrics = wait.Facts, wait.Metrics
		nodes, pods, events = wait.Nodes, wait.Pods, wait.Events
		if facts {
			nodes, pods, events = true, true, true
		}
	}
	if history != nil && !nodes && !metrics {
		got := history(Request{Role: shown.Role, Metric: shown.Metric, Window: shown.Window.Label, Start: shown.Start, End: shown.End, Nodes: shown.Nodes})
		if len(got.Points) > 0 && got.Source != "" {
			got.Start, got.End = shown.Start, shown.End
			shown.Timeline = got
		} else {
			shown.Timeline.Note, shown.Timeline.Loading = got.Note, got.Loading
		}
	}
	ui.Scroll(c).Grow(1).FillHeight().Scrollbars(false).Children(func() {
		body := ui.Column(c).Gap(14).MinWidth(0)
		// The row-or-column choice follows the width this column had in the
		// last frame, as the list headers do; one more frame settles a change.
		room := body.Bounds().W
		if seen := ui.Local(body, "room", func() float32 { return 0 }); *seen != room {
			*seen = room
			c.After(0)
		}
		body.Label("Overview content").Children(func() {
			header(c, t, snap, contextName, shown, role, nodes, pods)
			if nodes && pods && events {
				loadingBody(c, t, shown, room, onOpen)
				return
			}
			panels(c, room, func() {
				trendPanel(c, t, shown, metric, window, metrics)
			}, func() {
				if nodes || pods {
					capacitySkeleton(c, t)
					return
				}
				capacityPanel(c, t, shown, metrics)
			})
			if events {
				messageSkeleton(c, t, onOpen)
			} else {
				kit.Panel(c, t).Children(func() {
					rows := make([]kit.Message, len(shown.Events))
					for i, ev := range shown.Events {
						rows[i] = kit.Message{
							Reason: ev.Reason,
							Object: ev.Object,
							Body:   ev.Message,
							Age:    kit.Age(ev.When, now),
						}
					}
					var open func()
					if onOpen != nil {
						open = func() { onOpen("events") }
					}
					kit.Messages(c, t, snap.Warnings, rows, open)
				})
			}
		})
	})
}

// panels lays the chart and capacity out in a row from sideBySide wide, one
// above the other below it. An unmeasured width is the wide layout.
func panels(c *ui.Context, room float32, trend, capacity func()) {
	if room == 0 || room >= sideBySide {
		ui.Row(c).Gap(12).AlignItems(ui.Stretch).MinWidth(0).Label("Overview panels").Children(func() {
			ui.Column(c).Grow(1.6).Basis(0).MinWidth(0).Label("Usage panel").Children(trend)
			ui.Column(c).Grow(1).Basis(0).MinWidth(340).Label("Capacity panel").Children(capacity)
		})
		return
	}
	ui.Column(c).Gap(12).MinWidth(0).Label("Overview panels").Children(func() {
		ui.Column(c).MinWidth(0).Label("Usage panel").Children(trend)
		ui.Column(c).MinWidth(0).Label("Capacity panel").Children(capacity)
	})
}

func header(c *ui.Context, t *ui.Theme, snap Snapshot, contextName string, shown Presented, role *string, nodes, pods bool) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Column(c).Grow(1).MinWidth(160).Gap(2).Children(func() {
			ui.Text(c, "Overview").FontSize(22).Bold()
			if nodes && pods {
				kit.Bar(c, t, 220, 12)
			} else {
				countLine(c, t, snap, contextName, nodes, pods)
			}
		})
		roleControl(c, shown, role)
	})
}

func countLine(c *ui.Context, t *ui.Theme, snap Snapshot, contextName string, nodes, pods bool) {
	name := contextName
	if name == "" {
		name = "No context"
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, name).TextColor(t.TextMuted)
		ui.Text(c, "·").TextColor(t.TextMuted)
		if nodes {
			kit.Bar(c, t, 72, 12)
		} else {
			ui.Text(c, snap.NodesText()+" nodes").TextColor(t.TextMuted)
		}
		ui.Text(c, "·").TextColor(t.TextMuted)
		if pods {
			kit.Bar(c, t, 72, 12)
		} else {
			ui.Text(c, snap.PodsText()+" pods").TextColor(t.TextMuted)
		}
		if !nodes && len(snap.NotReady) > 0 {
			ui.Text(c, "·").TextColor(t.TextMuted)
			ui.Text(c, snap.NotReady[0]+" not ready").TextColor(t.TextMuted)
		}
		if !nodes && len(snap.Cordoned) > 0 {
			badge := nodeview.CordonedBadge
			badge.Text = itoa(len(snap.Cordoned)) + " cordoned"
			badge.Tip = strings.Join(snap.Cordoned, ", ") + ": new pods won't be scheduled there"
			kit.Chips(c, t, []kit.Chip{badge}, false)
		}
	})
}

// roleControl picks the node role the chart and the capacity describe.
func roleControl(c *ui.Context, shown Presented, role *string) {
	labels := roleChoices(shown)
	index := indexOf(labels, roleLabel(shown.Role))
	ui.Segmented(c, &index, labels...).Label("Nodes")
	if role != nil && index >= 0 && index < len(labels) {
		if labels[index] == "Master" {
			*role = Master
		} else {
			*role = Worker
		}
	}
}

// chartControls are the usage chart's metric and time range.
func chartControls(c *ui.Context, shown Presented, metric, window *string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Shrink(0).Children(func() {
		metricIndex := 0
		if shown.Metric == Memory {
			metricIndex = 1
		}
		ui.Segmented(c, &metricIndex, "CPU", "Memory").Label("Metric")
		if metric != nil {
			if metricIndex == 1 {
				*metric = Memory
			} else {
				*metric = CPU
			}
		}
		labels := make([]string, len(Windows()))
		for i, w := range Windows() {
			labels[i] = w.Label
		}
		winIndex := indexOf(labels, shown.Window.Label)
		ui.Segmented(c, &winIndex, labels...).Label("Time range")
		if window != nil && winIndex >= 0 && winIndex < len(labels) {
			*window = labels[winIndex]
		}
	})
}

func roleChoices(shown Presented) []string {
	switch {
	case shown.HasMaster && shown.HasWorker:
		return []string{"Worker", "Master"}
	case shown.HasMaster:
		return []string{"Master"}
	default:
		return []string{"Worker"}
	}
}

func roleLabel(role string) string {
	if role == Master {
		return "Master"
	}
	return "Worker"
}

func indexOf(labels []string, want string) int {
	for i, label := range labels {
		if label == want {
			return i
		}
	}
	return 0
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func loadingBody(c *ui.Context, t *ui.Theme, shown Presented, room float32, onOpen func(string)) {
	kit.Status(c, "Loading").Children(func() {
		panels(c, room, func() {
			trendSkeleton(c, t, shown)
		}, func() {
			capacitySkeleton(c, t)
		})
		messageSkeleton(c, t, onOpen)
	})
}

func trendSkeleton(c *ui.Context, t *ui.Theme, shown Presented) {
	kit.Panel(c, t).Grow(1).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "Usage over time").FontSize(16).Bold()
			kit.Bar(c, t, 120, 12)
		})
		kit.Block(c, t, 180, 12)
	})
}

func messageSkeleton(c *ui.Context, t *ui.Theme, onOpen func(string)) {
	kit.Panel(c, t).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "Messages").FontSize(16).Bold()
			kit.Bar(c, t, 88, 12)
			if onOpen != nil && ui.Button(c, "Events").Clicked() {
				onOpen("events")
			}
		})
		for range 3 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Shrink(0).Background(t.Border)
				kit.Bar(c, t, 120, 12)
				kit.Bar(c, t, 0, 12)
				kit.Bar(c, t, 40, 12)
			})
		}
	})
}
