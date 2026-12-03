package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"
)

// RangeControlHeight is the height of a RangeControl: compact enough to sit
// on a section heading's row.
const RangeControlHeight = 28

// RangeControl is a compact time-range choice for the right end of a
// section's heading row (HeadingRow), as Lens's metrics carry their range:
// one segment per label, each as wide as its text, the chosen one filled
// with the accent and the others plain muted text. *selected is the index
// chosen; a click or the arrows choose another. spans, beside labels, tip
// each segment with what it covers ("Last 5 minutes"). Name it with Label.
func RangeControl(c *ui.Context, t *ui.Theme, selected *int, labels []string, spans []time.Duration) ui.Element {
	parts := ui.SegmentedBase(c, selected, len(labels))
	// AlignSelf keeps it as wide as its labels in a column too, never a bar.
	parts.Track.Height(RangeControlHeight).Shrink(0).AlignSelf(ui.Center).Padding(2).Gap(2).Radius(6).Border(1, t.Border).AlignItems(ui.Stretch)
	parts.Track.Children(func() {
		for i, label := range labels {
			s := parts.Segment(i).Padding(0, 8).MinWidth(28).Radius(4).Cursor(ui.CursorPointer)
			if i < len(spans) {
				s.Tooltip(lastText(spans[i]))
			}
			switch {
			case i == *selected:
				s.Background(t.Accent).TextColor(t.AccentText)
			case s.Hovered():
				s.Background(t.SurfaceHover).TextColor(t.Text)
			default:
				s.TextColor(t.TextMuted)
			}
			s.Children(func() {
				ui.Text(c, label).FontSize(12).FontWeight(500).SingleLine()
			})
		}
	})
	return parts.Track
}

// HeadingRow is Heading with controls at the row's right end, as Lens's
// Metrics header carries its range. trailing builds the controls; nil draws
// Heading alone. Too narrow for both, the controls wrap under the title.
func HeadingRow(c *ui.Context, t *ui.Theme, text string, trailing func()) {
	if trailing == nil {
		Heading(c, t, text)
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().MinWidth(0).Children(func() {
		heading(c, t, text).Grow(1).MinWidth(0)
		trailing()
	})
}

// Note is a muted information line under a section: Lucide's info icon,
// then text. When text contains link, its last occurrence is a link that
// runs onLink, as "Settings" in "Set its service in Settings."; assistive
// technology names it "Open Settings".
func Note(c *ui.Context, t *ui.Theme, text, link string, onLink func()) {
	i := -1
	if link != "" {
		i = strings.LastIndex(text, link)
	}
	ui.Row(c).Gap(6).AlignItems(ui.Start).MinWidth(0).Children(func() {
		// The icon centres on the text's first line.
		ui.Row(c).Height(17).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon(lucide.Info)).Size(14, 14).TextColor(t.TextMuted)
		})
		ui.RichText(c).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).Children(func() {
			if i < 0 {
				ui.Text(c, text)
				return
			}
			ui.Text(c, text[:i])
			if ui.Link(c, link, "").Label("Open "+link).Clicked() && onLink != nil {
				onLink()
			}
			ui.Text(c, text[i+len(link):])
		})
	})
}

// lastText names the span a range covers: "Last 5 minutes", "Last 1 hour",
// "Last 7 days".
func lastText(d time.Duration) string {
	n, unit := int(d/time.Minute), "minute"
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		n, unit = int(d/(24*time.Hour)), "day"
	case d >= time.Hour && d%time.Hour == 0:
		n, unit = int(d/time.Hour), "hour"
	}
	if n != 1 {
		unit += "s"
	}
	return "Last " + strconv.Itoa(n) + " " + unit
}
