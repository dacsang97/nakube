package resource

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// dash stands for an empty value, and for the "<none>" kubectl prints.
const dash = "—"

// cell paints one value of the generic table. A list value ("53/UDP,
// 53/TCP", two IPs) wraps only between its items, each kept whole on its
// line; a single value stays on one line, with an ellipsis where its
// column is narrower. Status words read in their tone; ages read as the
// app's other ages do ("1d", not kubectl's "44h").
func cell(c *ui.Context, t *ui.Theme, title, value string, on bool) {
	value = display(title, value)
	parts := tokens(title, value)
	if len(parts) <= 1 {
		tone := wordTone(title, value)
		if value == dash {
			tone = kit.ToneMuted
		}
		kit.Line(c, t, value, tone, on)
		return
	}
	sep := ", "
	if spaced(title) {
		sep = " "
	}
	ui.Row(c).Wrap().MinWidth(0).Children(func() {
		for i, part := range parts {
			text := part
			if i < len(parts)-1 && sep == ", " {
				text += ","
			}
			e := ui.Text(c, text).SingleLine().Shrink(1).MinWidth(0)
			if i < len(parts)-1 {
				e.MarginEnd(4)
			}
			tone := wordTone(title, part)
			switch {
			case on:
				e.TextColor(t.AccentText)
			case tone != kit.ToneNone:
				e.TextColor(tone.Color(t))
			}
		}
	})
}

// display is a value as the table shows it: "<none>" and blanks as a dash,
// ages in the app's format.
func display(title, value string) string {
	value = strings.TrimSpace(value)
	switch {
	case value == "" || value == "<none>" || value == "<unset>":
		return dash
	case isAge(title):
		if age, ok := ageText(value); ok {
			return age
		}
	}
	return value
}

// tokens splits a value at the places it may wrap: between the items of a
// list, and between the words of a status column. Everything else, a
// name, an IP, a port, is one token that never breaks.
func tokens(title, value string) []string {
	var parts []string
	if spaced(title) {
		parts = strings.Fields(value)
	} else {
		parts = strings.Split(value, ",")
	}
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// spaced reports a column whose words are separate states, as a
// Deployment's "Available Progressing".
func spaced(title string) bool {
	switch title {
	case "Conditions", "Status":
		return true
	}
	return false
}

func isAge(title string) bool {
	switch title {
	case "Age", "Last Seen", "Duration", "Last Schedule":
		return true
	}
	return false
}

func isNumber(value string) bool {
	_, err := strconv.ParseFloat(value, 64)
	return err == nil
}

// ageText rewrites a kubectl age ("44h", "2d3h", "5m30s", "3y") in the
// app's format (kit.Age): its largest whole unit, days past a day.
func ageText(value string) (string, bool) {
	var total time.Duration
	num := 0
	digits := false
	for _, r := range value {
		switch {
		case unicode.IsDigit(r):
			num = num*10 + int(r-'0')
			digits = true
		case digits:
			unit, ok := ageUnits[r]
			if !ok {
				return "", false
			}
			total += time.Duration(num) * unit
			num, digits = 0, false
		default:
			return "", false
		}
	}
	if digits || total == 0 && value != "0s" {
		return "", false
	}
	now := time.Now()
	return kit.Age(now.Add(-total), now), true
}

var ageUnits = map[rune]time.Duration{
	's': time.Second,
	'm': time.Minute,
	'h': time.Hour,
	'd': 24 * time.Hour,
	'y': 365 * 24 * time.Hour,
}

// wordTone colors the states of status columns as the Pods list colors a
// pod's: settled states green, ones on their way blue, failures red.
func wordTone(title, word string) kit.Tone {
	switch title {
	case "Status", "Phase", "Conditions", "Health", "Sync", "Ready":
	default:
		return kit.ToneNone
	}
	switch word {
	case "Running", "Active", "Available", "Bound", "Complete", "Completed", "Succeeded",
		"Ready", "True", "Healthy", "Synced", "deployed", "Deployed", "Established":
		return kit.ToneOK
	case "Progressing", "Pending", "ContainerCreating", "Terminating", "Waiting", "pending-install", "pending-upgrade":
		return kit.ToneInfo
	case "Failed", "Error", "CrashLoopBackOff", "Degraded", "Missing", "Lost", "Evicted", "False", "failed", "ReplicaFailure":
		return kit.ToneBad
	case "OutOfSync", "Suspended", "Released", "Unknown", "superseded":
		return kit.ToneWarn
	}
	return kit.ToneNone
}
