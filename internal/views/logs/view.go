package logs

import (
	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Line is one log row already filtered by the shell.
type Line struct {
	// Pod is the line's full source, "pod" or "pod/container"; Label is
	// what the pod column shows of it (see SourceLabel). Color marks the
	// source in that column.
	Pod   string
	Label string
	Color ui.Color
	// Time is the line's timestamp as the time column shows it, "" while
	// timestamps are off.
	Time string
	Text string
}

// Page is the log stream. Follow and Filter are shell state.
type Page struct {
	Pod     string
	Filter  *string
	Follow  *bool
	Invalid bool
	Loading bool
	Lines   []Line
	OnBack  func()

	// ShowPod draws the pod column: a stream over several pods (a fan-out)
	// needs it, one pod's stream does not. ShowTime draws the time column.
	ShowPod  bool
	ShowTime bool

	// Err is this stream's failure, drawn under the toolbar. Notice is a
	// passing confirmation ("Copied 12 lines", "Saved logs to …").
	Err    string
	Notice string

	// List is the lines' scroll state, kept by the shell for the life of
	// one stream: the table starts at the newest line and stays on it while
	// Follow is on, and stays where the user scrolled while it is off.
	List *ui.ListState

	// Containers and Container drive the container chooser, drawn when
	// OnContainer is set and there is more than one choice. Container is
	// the one streaming; "" while the shell still resolves it, or, when
	// Containers holds "", every container.
	Containers  []string
	Container   string
	OnContainer func(string)

	// Option controls. Each is drawn only when its callback is non-nil.
	// Previous and Timestamps hold the toggle state, Since the window in
	// seconds (0 = no limit; a value outside SincePresets shows no segment).
	Previous   *bool
	Timestamps *bool
	Since      int64

	OnPrevious   func(bool)
	OnTimestamps func(bool)
	OnSince      func(int64) // 0 means no limit
	OnCopyAll    func()
	OnSave       func()
}

// SincePresets are the selectable windows in seconds; 0 means no limit.
var SincePresets = []int64{0, 60, 300, 3600, 86400}

var sinceLabels = []string{"All", "1m", "5m", "1h", "1d"}

// AllContainers labels the chooser's "" entry, every container.
const AllContainers = "All"

// Draw paints the log stream: a toolbar of two groups, the source (back,
// title, pod, container) and the options (follow, previous, timestamps,
// since, filter, copy, save), on one row when the panel is wide and on two
// when it is not; then the stream's error or notice, then the lines.
func Draw(c *ui.Context, t *ui.Theme, page Page) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().FillWidth().Label("Logs toolbar").Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Shrink(1).Children(func() {
			if iconButton(c, t, "Back", lucide.ChevronLeft, false).Clicked() && page.OnBack != nil {
				page.OnBack()
			}
			// The tab already reads "Logs: <pod>"; the toolbar names the
			// source in a line, cut to leave the options room.
			if page.Pod != "" {
				ui.Text(c, page.Pod).FontWeight(600).SingleLine().MinWidth(0).MaxWidth(150).Tooltip(page.Pod).Label("Log source")
			}
			drawContainers(c, page)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			drawFollow(c, t, page)
			if page.OnPrevious != nil {
				toggle(c, t, "Previous", lucide.Rewind, page.Previous, page.OnPrevious)
			}
			if page.OnTimestamps != nil {
				toggle(c, t, "Timestamps", lucide.Clock, page.Timestamps, page.OnTimestamps)
			}
			drawSince(c, page)
			ui.TextInput(c, page.Filter).Placeholder("Filter (regex)").Width(130).Label("Filter")
			if page.OnCopyAll != nil && iconButton(c, t, "Copy all", lucide.Copy, false).Clicked() {
				page.OnCopyAll()
			}
			if page.OnSave != nil && iconButton(c, t, "Save", lucide.Download, false).Clicked() {
				page.OnSave()
			}
		})
	})
	if page.Err != "" {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 10).Radius(4).Background(t.Danger.Alpha(0.08)).Label("Stream error").Children(func() {
			ui.Icon(c, kit.Icon(lucide.CircleAlert)).Size(14, 14).Shrink(0).TextColor(t.Danger)
			ui.Text(c, page.Err).TextColor(t.Danger).MinWidth(0)
		})
	}
	if page.Notice != "" {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Label("Notice").Children(func() {
			ui.Icon(c, kit.Icon(lucide.Check)).Size(14, 14).Shrink(0).TextColor(t.Success)
			ui.Text(c, page.Notice).TextColor(t.TextMuted).MinWidth(0)
		})
	}
	if page.Invalid {
		ui.Text(c, "Invalid regex").TextColor(t.Danger)
		return
	}
	if page.Loading && len(page.Lines) == 0 {
		logSkeleton(c, t)
		return
	}
	if len(page.Lines) == 0 {
		ui.Text(c, "No log lines").TextColor(t.TextMuted)
		return
	}
	drawLines(c, t, page)
}

// iconButton is a square icon button named for assistive technology and
// the tooltip; on marks a toggle that is on.
func iconButton(c *ui.Context, t *ui.Theme, label, icon string, on bool) ui.Element {
	b := ui.Button(c, "").Size(28, 28).Padding(0).Radius(4).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Tooltip(label).Label(label)
	switch {
	case on:
		b.Background(t.Selection).TextColor(t.Accent)
	case b.Hovered():
		b.TextColor(t.Text)
	default:
		b.TextColor(t.TextMuted)
	}
	b.Children(func() {
		ui.Icon(c, kit.Icon(icon)).Size(15, 15)
	})
	return b
}

func drawFollow(c *ui.Context, t *ui.Theme, page Page) {
	on := page.Follow == nil || *page.Follow
	label := "Follow off"
	if on {
		label = "Follow on"
	}
	if iconButton(c, t, label, lucide.ArrowDownToLine, on).Clicked() && page.Follow != nil {
		*page.Follow = !*page.Follow
		if *page.Follow {
			page.List.ScrollToEnd()
		}
	}
}

// toggle is an icon button named "<name> on" or "<name> off", like Follow.
func toggle(c *ui.Context, t *ui.Theme, name, icon string, state *bool, on func(bool)) {
	isOn := state != nil && *state
	label := name + " off"
	if isOn {
		label = name + " on"
	}
	if iconButton(c, t, label, icon, isOn).Clicked() {
		next := !isOn
		if state != nil {
			*state = next
		}
		on(next)
	}
}

func drawSince(c *ui.Context, page Page) {
	if page.OnSince == nil {
		return
	}
	index := -1
	for i, v := range SincePresets {
		if v == page.Since {
			index = i
		}
	}
	before := index
	ui.Segmented(c, &index, sinceLabels...).Shrink(0).Label("Since").Tooltip("Since")
	if index != before && index >= 0 {
		page.OnSince(SincePresets[index])
	}
}

func logSkeleton(c *ui.Context, t *ui.Theme) {
	kit.Status(c, "Loading").Children(func() {
		for range 6 {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				kit.Bar(c, t, 96, 12)
				kit.Bar(c, t, 0, 12)
			})
		}
	})
}

func drawContainers(c *ui.Context, page Page) {
	if page.OnContainer == nil || len(page.Containers) < 2 {
		return
	}
	labels := make([]string, len(page.Containers))
	index := -1
	for i, name := range page.Containers {
		labels[i] = name
		if name == "" {
			labels[i] = AllContainers
		}
		if name == page.Container {
			index = i
		}
	}
	before := index
	// The group's name carries the choice, "Container: app", for assistive
	// technology (and tests) to read which segment is on.
	chosen := AllContainers
	if index >= 0 {
		chosen = labels[index]
	}
	ui.Segmented(c, &index, labels...).Shrink(0).Label("Container: " + chosen)
	if index != before && index >= 0 && page.Containers[index] != page.Container {
		page.OnContainer(page.Containers[index])
	}
}
