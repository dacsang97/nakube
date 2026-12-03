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
	heading(c, t, text)
}

func heading(c *ui.Context, t *ui.Theme, text string) ui.Element {
	return ui.Text(c, text).FontSize(17).FontWeight(500).TextColor(t.Text).Padding(6, 0, 2, 0)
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

// DetailBody paints facts and groups below a shell-owned title, laid out
// for density.
func DetailBody(c *ui.Context, t *ui.Theme, d Detail, actions func(*ui.Context), density Density) {
	if actions != nil {
		actions(c)
	}
	// Each part is a child of the caller's column, so its gap sets them
	// apart; an empty part draws nothing, or its gap would double the
	// space under a heading.
	if len(d.Facts) > 0 {
		Facts(c, t, d.Facts, density)
	}
	for _, group := range d.Groups {
		if group.empty() {
			continue
		}
		Heading(c, t, group.Title)
		if len(group.Facts) > 0 {
			Facts(c, t, group.Facts, density)
		}
		if len(group.Chips) > 0 {
			Chips(c, t, group.Chips, false)
		}
		if len(group.Lines) > 0 {
			ui.Column(c).Gap(4).MinWidth(0).Children(func() {
				for _, line := range group.Lines {
					ui.Text(c, line).MinWidth(0)
				}
			})
		}
	}
}

func (g Group) empty() bool {
	return len(g.Facts) == 0 && len(g.Chips) == 0 && len(g.Lines) == 0
}
