package logs

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// podWidth is the pod column's width: room for a fan-out's distinguishing
// pod suffix and container (SourceLabel keeps the tail of a long source).
const podWidth = 220

// timeWidth is the time column's width, "15:04:05".
const timeWidth = 64

// sourceRunes is how much of a source the pod column shows before
// SourceLabel cuts its head: what fits podWidth at the body font (about
// 8px a character), so the column never cuts the tail as well.
const sourceRunes = 24

// SourceLabel is what the pod column shows of source ("pod/container"):
// all of it when short, else its tail behind "…". Pods of one workload
// share their head ("demo-web-5d46484d7c-") and differ at the end, so the
// tail is what tells them apart.
func SourceLabel(source string) string {
	runes := []rune(source)
	if len(runes) <= sourceRunes {
		return source
	}
	return "…" + string(runes[len(runes)-sourceRunes+1:])
}

// builtLine is a line the list built this frame: its row and the ID of
// the paragraph showing its text.
type builtLine struct {
	row int
	id  uint64
}

// drawLines paints the lines as one selectable region, as Lens's log
// view: a drag selects across lines, a double click a word, a triple click
// a line, and Cmd+C (Ctrl+C), Edit › Copy or the context menu copy the
// selected text, a line per line. Select All (Cmd+A) copies every line,
// though the list builds only those near the view. The pod column labels
// the lines and stays out of the selection. While text is selected the
// list holds still rather than following new lines, which would scroll
// the selection away, and goes back to the newest line once it is gone.
func drawLines(c *ui.Context, t *ui.Theme, page Page) {
	lines := page.Lines
	// The header is opaque, so lines scrolled under it do not show through.
	ui.Row(c).Gap(16).Padding(0, 10).Shrink(0).Background(t.Surface).Label("Log columns").Children(func() {
		if page.ShowTime {
			ui.Text(c, "Time").FontWeight(600).TextColor(t.TextMuted).Width(timeWidth).Shrink(0)
		}
		if page.ShowPod {
			ui.Text(c, "Pod").FontWeight(600).TextColor(t.TextMuted).Width(podWidth).Shrink(0)
		}
		ui.Text(c, "Line").FontWeight(600).TextColor(t.TextMuted)
	})
	ui.Divider(c)
	// Clip keeps a line scrolled half out of view from drawing over the
	// column header.
	region := ui.Column(c).Grow(1).MinHeight(0).FillWidth().Clip()
	hold := ui.Local(region, "hold", func() followHold { return followHold{} })
	region.Children(func() {
		// FollowEnd keeps the newest line in view as lines come while
		// Follow is on; off, the list stays where it is.
		follow := page.Follow != nil && *page.Follow
		if hold.resume && follow {
			page.List.ScrollToEnd()
		}
		hold.resume = false
		page.List.FollowEnd = follow && !hold.held
		var built []builtLine
		list := ui.List(c, page.List, len(lines), func(row int) {
			line := lines[row]
			ui.Row(c).Gap(16).Padding(3, 10).AlignItems(ui.Start).Children(func() {
				// The time and pod columns label the line and stay out of
				// the selection and the copied text.
				if page.ShowTime {
					ui.Text(c, line.Time).FontSize(12).TextColor(t.TextMuted).Width(timeWidth).Shrink(0).SingleLine().Unselectable()
				}
				if page.ShowPod {
					label := line.Label
					if label == "" {
						label = SourceLabel(line.Pod)
					}
					ui.Text(c, label).TextColor(line.Color).Width(podWidth).Shrink(0).SingleLine().Unselectable().Tooltip(line.Pod)
				}
				id := ui.Text(c, line.Text).Grow(1).MinWidth(0).ID()
				built = append(built, builtLine{row: row, id: id})
			})
		}).Grow(1).FillWidth().Selectable()
		list.CopyData(func(parts []ui.SelectedText) transfer.Data {
			return transfer.TextData(selectionText(parts, built, lines))
		})
		selecting := len(list.SelectedTexts()) > 0
		hold.resume = hold.held && !selecting
		hold.held = selecting
	})
}

// followHold is the log list holding still for a selection: held while
// text is selected, and resume once it is gone, for the next frame to go
// back to the newest line.
type followHold struct {
	held, resume bool
}

// selectionText is what Copy writes for the selected parts: their text, a
// line per line, or every line when they run from the start of the first
// line built to the end of the last while lines lie beyond those, as only
// Select All selects.
func selectionText(parts []ui.SelectedText, built []builtLine, lines []Line) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	if selectsAll(parts, built, len(lines)) {
		for i, line := range lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(line.Text)
		}
		return b.String()
	}
	for i, p := range parts {
		if i > 0 {
			b.WriteByte('\n')
		}
		runes := []rune(p.Text)
		start := min(max(p.Start, 0), len(runes))
		end := min(max(p.End, start), len(runes))
		b.WriteString(string(runes[start:end]))
	}
	return b.String()
}

// selectsAll reports whether parts hold every line the list built, from
// the first's start to the last's end, while it did not build all n.
func selectsAll(parts []ui.SelectedText, built []builtLine, n int) bool {
	if len(built) == 0 {
		return false
	}
	first, last := built[0], built[0]
	for _, l := range built[1:] {
		if l.row < first.row {
			first = l
		}
		if l.row > last.row {
			last = l
		}
	}
	if first.row == 0 && last.row == n-1 {
		return false // every line is built: the parts are the selection
	}
	a, z := parts[0], parts[len(parts)-1]
	return a.ID == first.id && a.Start == 0 && z.ID == last.id && z.End == utf8.RuneCountInString(z.Text)
}
