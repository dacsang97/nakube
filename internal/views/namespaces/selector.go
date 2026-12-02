package namespaces

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

const (
	// AllLabel names the empty selection, on the button and as the first
	// entry of the checklist.
	AllLabel = "All namespaces"

	// labelRunes bounds the joined names on the button, before the count
	// suffix, so the header row keeps one line.
	labelRunes = 32
	// labelNames is how many selected names the button spells out; the
	// rest show as a "+N" count.
	labelNames = 2

	popoverWidth  = 280
	popoverHeight = 320
)

// Selector is the namespace filter for list headers: a dropdown button
// opening a searchable checklist. An empty Selected means all namespaces.
// Names should be sorted by the caller. Open and Query hold the popover's
// state across frames; the caller owns them and both must be non-nil to
// draw.
type Selector struct {
	Names    []string
	Selected map[string]bool
	OnToggle func(name string)
	Open     *bool
	Query    *string
}

// Allows reports whether rows in namespace pass the selector: always when
// nothing is selected, otherwise only for selected names.
func (s Selector) Allows(namespace string) bool {
	return s.none() || s.Selected[namespace]
}

// none reports whether no name is selected; false entries do not count.
func (s Selector) none() bool {
	for _, on := range s.Selected {
		if on {
			return false
		}
	}
	return true
}

// Label is the button's text: AllLabel when nothing is selected, otherwise
// the first selected names in order, joined with ", ", cut to one line with
// an ellipsis, plus a "+N" count of the names not spelled out.
func (s Selector) Label() string {
	var names []string
	for name, on := range s.Selected {
		if on {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return AllLabel
	}
	slices.Sort(names)
	shown := names[:min(len(names), labelNames)]
	label := truncate(strings.Join(shown, ", "), labelRunes)
	if rest := len(names) - len(shown); rest > 0 {
		label += " +" + strconv.Itoa(rest)
	}
	return label
}

// truncate cuts s to at most n runes, the last an ellipsis when cut.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n-1]) + "…"
}

// DrawSelector paints the dropdown button showing Label. Clicking it opens
// a popover above the page with a search field and a scrolling checklist:
// AllLabel, which calls OnToggle("") so the caller clears the selection,
// then each name matching the search, whose row calls OnToggle(name).
// Clicking outside the popover or pressing Escape closes it.
func DrawSelector(c *ui.Context, t *ui.Theme, s Selector) {
	button := ui.Button(c, "").Shrink(0).MaxWidth(popoverWidth).Label("Namespace filter")
	button.Children(func() {
		ui.Text(c, s.Label()).SingleLine().FontSize(12)
		caret(c, t)
	})
	if button.Clicked() {
		*s.Open = !*s.Open
		if *s.Open {
			*s.Query = ""
		}
	}
	ui.PopoverBase(c, button, s.Open, func(panel ui.Element) {
		panel.Column().Width(popoverWidth).MaxHeight(popoverHeight).Margin(4, 0, 0, 0).Padding(6).Gap(6).
			Radius(t.Radius+2).Background(t.Background).Border(1, t.Border).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18)).Label("Namespace list")
		ui.SearchField(c, s.Query).FillWidth().AutoFocus().Label("Search namespaces")
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				all := s.none()
				if ui.Checkbox(c, &all, AllLabel).FillWidth().Padding(4).Changed() {
					s.OnToggle("")
				}
				query := strings.ToLower(strings.TrimSpace(*s.Query))
				matched := false
				for _, name := range s.Names {
					if query != "" && !strings.Contains(strings.ToLower(name), query) {
						continue
					}
					matched = true
					on := s.Selected[name]
					if ui.Checkbox(c, &on, name).FillWidth().Padding(4).Changed() {
						s.OnToggle(name)
					}
				}
				if !matched {
					ui.Text(c, "No matching namespaces").Padding(4).TextColor(t.TextMuted)
				}
			})
		})
	})
}

// caret draws the downward arrow of a button opening something below it.
func caret(c *ui.Context, t *ui.Theme) {
	ui.Box(c).Size(10, 10).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		var path ui.Path
		path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
		p.StrokePath(&path, 1.5, t.TextMuted)
	})
}
