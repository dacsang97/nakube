package ui

import "github.com/egoist/mygo/ui"

// EventRow is one Kubernetes event for a per-object events section.
type EventRow struct {
	Time    string
	Type    string
	Reason  string
	Object  string
	Message string
}

// EventList paints compact event rows, latest first as given, under an
// "Events" heading; with none it says "No events found", as Lens does.
// Warning events read in the warning tone. Empty fields are em dashes. A
// narrow panel puts the reason over the message, so the message keeps the
// width.
func EventList(c *ui.Context, t *ui.Theme, rows []EventRow, d Density) {
	Heading(c, t, "Events")
	if len(rows) == 0 {
		ui.Text(c, "No events found").TextColor(t.TextMuted)
		return
	}
	for _, row := range rows {
		tone := ToneNone
		if row.Type == "Warning" {
			tone = ToneWarn
		}
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			eventText(c, t, row.Time, ToneMuted).Width(56).Shrink(0)
			if d == DensityNarrow {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					eventText(c, t, row.Reason, tone)
					eventText(c, t, eventSummary(row), tone)
				})
				return
			}
			eventText(c, t, row.Reason, tone).Width(120).Shrink(0)
			eventText(c, t, eventSummary(row), tone).Grow(1).MinWidth(0)
		})
	}
}

// eventSummary joins the object and message; either may be missing.
func eventSummary(row EventRow) string {
	switch {
	case row.Object != "" && row.Message != "":
		return row.Object + ": " + row.Message
	case row.Object != "":
		return row.Object
	default:
		return row.Message
	}
}

func eventText(c *ui.Context, t *ui.Theme, text string, tone Tone) ui.Element {
	if text == "" {
		text, tone = "—", ToneMuted
	}
	e := ui.Text(c, text).FontSize(12)
	if tone != ToneNone && t != nil {
		e.TextColor(tone.Color(t))
	}
	return e
}
