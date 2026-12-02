package ui

import "github.com/egoist/mygo/ui"

// Fact is one labeled value in a detail pane. An empty value is an em dash.
type Fact struct {
	Label string
	Value string
	Tone  Tone
}

// Group is one titled block of facts, chips, or lines.
type Group struct {
	Title string
	Facts []Fact
	Chips []Chip
	Lines []string
}

// Detail is the selected row: a title, facts, then groups.
type Detail struct {
	Title  string
	Tone   Tone
	Facts  []Fact
	Groups []Group
}

// Heading starts one section of a detail page, as Lens's "Properties" or
// "Containers": plain text of medium weight, a step above the body.
func Heading(c *ui.Context, t *ui.Theme, text string) {
	if text == "" {
		return
	}
	ui.Text(c, text).FontSize(17).FontWeight(500).TextColor(t.Text).Padding(6, 0, 2, 0)
}

// FactKeyWidth is the fixed key column of a fact list: the values line up
// beside it, as Lens's details do. A narrow panel keeps more for values.
func FactKeyWidth(d Density) float32 {
	if d == DensityNarrow {
		return 112
	}
	return 140
}

// Facts paints facts as a properties table (Props): one per row, the key
// in a fixed muted column, long values wrapping under themselves.
func Facts(c *ui.Context, t *ui.Theme, facts []Fact, d Density) {
	rows := make([]Prop, len(facts))
	for i, f := range facts {
		rows[i] = Prop{Key: f.Label, Value: f.Value, Tone: f.Tone}
	}
	Props(c, t, rows, d)
}

// DetailView paints a selected object's title and body.
func DetailView(c *ui.Context, t *ui.Theme, d Detail, actions func(*ui.Context), density Density) {
	if d.Title != "" || actions != nil {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if d.Title != "" {
				e := ui.Text(c, d.Title).FontSize(16).Bold().Grow(1).MinWidth(0)
				if d.Tone != ToneNone && t != nil {
					e.TextColor(d.Tone.Color(t))
				}
			}
			if actions != nil {
				actions(c)
			}
		})
	}
	DetailBody(c, t, d, actions, density)
}

// DetailBody paints facts and groups below a shell-owned title, laid out
// for density.
func DetailBody(c *ui.Context, t *ui.Theme, d Detail, actions func(*ui.Context), density Density) {
	if actions != nil {
		actions(c)
	}
	Facts(c, t, d.Facts, density)
	for _, group := range d.Groups {
		if group.empty() {
			continue
		}
		title, facts, chips, lines := group.Title, group.Facts, group.Chips, group.Lines
		Heading(c, t, title)
		Facts(c, t, facts, density)
		if len(chips) > 0 {
			Chips(c, t, chips, false)
		}
		for _, line := range lines {
			line := line
			ui.Text(c, line)
		}
	}
}

func (g Group) empty() bool {
	return len(g.Facts) == 0 && len(g.Chips) == 0 && len(g.Lines) == 0
}
