package logs

import (
	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Line is one log row already filtered by the shell.
type Line struct {
	Pod   string
	Text  string
	Color ui.Color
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

	// List is the lines' scroll state, kept by the shell for the life of
	// one stream: the table starts at the newest line and stays on it while
	// Follow is on, and stays where the user scrolled while it is off.
	List *ui.ListState

	// Containers and Container drive the container chooser, drawn when
	// OnContainer is set and there is more than one container. Container
	// is the one streaming; "" while the shell still resolves it.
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

func (p Page) hasOptions() bool {
	return p.OnPrevious != nil || p.OnTimestamps != nil || p.OnSince != nil || p.OnCopyAll != nil || p.OnSave != nil
}

func drawOptions(c *ui.Context, page Page) {
	if !page.hasOptions() {
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if page.OnPrevious != nil {
			toggle(c, "Previous", page.Previous, page.OnPrevious)
		}
		if page.OnTimestamps != nil {
			toggle(c, "Timestamps", page.Timestamps, page.OnTimestamps)
		}
		if page.OnSince != nil {
			ui.Text(c, "Since").Shrink(0)
			index := -1
			for i, v := range SincePresets {
				if v == page.Since {
					index = i
				}
			}
			before := index
			ui.Segmented(c, &index, sinceLabels...).Shrink(0).Label("Since")
			if index != before && index >= 0 {
				page.OnSince(SincePresets[index])
			}
		}
		if page.OnCopyAll != nil && ui.Button(c, "Copy all").Clicked() {
			page.OnCopyAll()
		}
		if page.OnSave != nil && ui.Button(c, "Save").Clicked() {
			page.OnSave()
		}
	})
}

// toggle is a button reading "<name> on" or "<name> off", like Follow.
func toggle(c *ui.Context, name string, state *bool, on func(bool)) {
	label := name + " off"
	if state != nil && *state {
		label = name + " on"
	}
	if ui.Button(c, label).Clicked() {
		next := state == nil || !*state
		if state != nil {
			*state = next
		}
		on(next)
	}
}

// Draw paints the log stream.
func Draw(c *ui.Context, t *ui.Theme, page Page) {
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, "Back").Clicked() && page.OnBack != nil {
			page.OnBack()
		}
		ui.Text(c, "Logs").FontSize(22).Bold()
		if page.Pod != "" {
			ui.Text(c, page.Pod).TextColor(t.TextMuted)
		}
		ui.TextInput(c, page.Filter).Placeholder("regex").Width(180)
		label := "Follow on"
		if page.Follow != nil && !*page.Follow {
			label = "Follow off"
		}
		if ui.Button(c, label).Clicked() && page.Follow != nil {
			*page.Follow = !*page.Follow
			if *page.Follow {
				page.List.ScrollToEnd()
			}
		}
	})
	drawContainers(c, page)
	drawOptions(c, page)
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

func logSkeleton(c *ui.Context, t *ui.Theme) {
	kit.Status(c, "Loading").Children(func() {
		ui.Row(c).Gap(16).Children(func() {
			ui.Text(c, "Pod").FontSize(12).TextColor(t.TextMuted).Width(140)
			ui.Text(c, "Line").FontSize(12).TextColor(t.TextMuted).Grow(1)
		})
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
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		for _, name := range page.Containers {
			label := name
			if name == page.Container {
				label = "● " + name
			}
			if ui.Button(c, label).Clicked() && name != page.Container {
				page.OnContainer(name)
			}
		}
	})
}
