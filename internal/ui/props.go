package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Prop is one row of a properties table, as Lens draws its details: a key,
// then a value that is plain or toned text, an accent link, code chips, a
// disclosure, or the caller's own content.
type Prop struct {
	Key string
	// Value is the row's text; "" with nothing else to show reads as an
	// em dash.
	Value string
	Tone  Tone
	// Before is plain text ahead of a linked Value ("ReplicaSet ").
	Before string
	// Link makes Value an accent link that runs it.
	Link func()
	// Codes are code chips after Value: an image, an annotation, a path.
	Codes []string
	// Items make the row a disclosure: Value is its summary ("8 Labels"),
	// a click on the key or the summary toggles *Open, and the open row
	// lists the items as code chips. A nil Open keeps it shut.
	Items []string
	Open  *bool
	// Body draws more value content, after the above.
	Body func(c *ui.Context, t *ui.Theme)
	// After draws at the row's end, as a "Forward…" button.
	After func(c *ui.Context, t *ui.Theme)
}

// Props paints a properties table: a muted key column, the values beside
// it, a hairline under each row. The key column is FactKeyWidth(d) wide,
// or as wide as its longest key up to keyCap(d), so a long key such as
// "PodReadyToStartContainers" stays whole. Values wrap; nothing is cut to
// an ellipsis.
func Props(c *ui.Context, t *ui.Theme, rows []Prop, d Density) {
	keyW := FactKeyWidth(d)
	for _, p := range rows {
		w, _ := c.MeasureText(0, ui.Span{Text: p.Key, Size: t.FontSize})
		if len(p.Items) > 0 && p.Open != nil {
			w += 16 // the disclosure mark
		}
		keyW = max(keyW, min(w+2, keyCap(d)))
	}
	ui.Column(c).MinWidth(0).Children(func() {
		for _, p := range rows {
			prop(c, t, p, keyW)
		}
	})
}

// keyCap is the widest a properties key column grows for a long key.
func keyCap(d Density) float32 {
	if d == DensityNarrow {
		return 200
	}
	return 260
}

func prop(c *ui.Context, t *ui.Theme, p Prop, keyW float32) {
	disclosure := len(p.Items) > 0 && p.Open != nil
	// The row reads as its key with its value, "Status row, Ready", which
	// also overwrites a value left on a reused platform element.
	ui.Row(c).Gap(8).AlignItems(ui.Start).MinWidth(0).Padding(7, 0).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Label(p.Key + " row").Value(propText(p)).Children(func() {
		if disclosure {
			// A disclosure: "Toggle Labels", collapsed or expanded, its
			// summary ("2 Labels") the description.
			key := ui.Button(c, "").Width(keyW).Shrink(0).Padding(0).Gap(4).Justify(ui.Start).Border(0, ui.Transparent).Background(ui.Transparent).Label("Toggle " + p.Key).
				Role(ui.RoleDisclosure).Expanded(*p.Open).Description(p.Value)
			key.Children(func() {
				ui.Text(c, p.Key).TextColor(t.TextMuted)
				ui.Text(c, "⇕").FontSize(11).TextColor(t.TextMuted)
			})
			if key.Clicked() {
				*p.Open = !*p.Open
			}
		} else {
			ui.Text(c, p.Key).TextColor(t.TextMuted).Width(keyW).Shrink(0)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			propValue(c, t, p, disclosure)
		})
		if p.After != nil {
			ui.Box(c).Shrink(0).Children(func() { p.After(c, t) })
		}
	})
}

func propValue(c *ui.Context, t *ui.Theme, p Prop, disclosure bool) {
	empty := p.Value == "" && p.Before == "" && len(p.Codes) == 0 && p.Body == nil
	switch {
	case empty:
		ui.Text(c, "—").TextColor(t.TextMuted)
	case p.Link != nil:
		ui.Row(c).Wrap().Gap(4).MinWidth(0).AlignItems(ui.Baseline).Children(func() {
			if p.Before != "" {
				ui.Text(c, p.Before).MinWidth(0)
			}
			Link(c, t, p.Value, p.Link)
		})
	case p.Value != "" || p.Before != "":
		text := p.Value
		if p.Before != "" {
			text = p.Before + " " + p.Value
		}
		e := ui.Text(c, text).MinWidth(0)
		if p.Tone != ToneNone {
			e.TextColor(p.Tone.Color(t))
		}
	}
	if len(p.Codes) > 0 {
		Codes(c, t, p.Codes)
	}
	if disclosure && *p.Open {
		Codes(c, t, p.Items)
	}
	if p.Body != nil {
		p.Body(c, t)
	}
}

// Link paints an accent, underlined text that runs fn when clicked.
func Link(c *ui.Context, t *ui.Theme, label string, fn func()) ui.Element {
	b := ui.Button(c, "").Padding(0).Radius(2).Border(0, ui.Transparent).Background(ui.Transparent).Justify(ui.Start).MinWidth(0).Shrink(1).Label(label)
	b.Children(func() { ui.Text(c, label).TextColor(t.Accent).Underline().MinWidth(0) })
	if b.Clicked() && fn != nil {
		fn()
	}
	return b
}

// Code paints text as a code chip: monospace on a rounded face a step off
// the page, as Lens shows images, annotations and paths. Assistive
// technology reads its text, described as code.
func Code(c *ui.Context, t *ui.Theme, text string) ui.Element {
	return ui.Text(c, text).Font("monospace").FontSize(12).Padding(3, 8).Radius(4).Background(codeFace(t)).MinWidth(0).Description("Code")
}

// propText is a row's value as text: what it shows before its chips and
// body, else its chips, else the em dash an empty row shows.
func propText(p Prop) string {
	switch {
	case p.Before != "" && p.Value != "":
		return p.Before + " " + p.Value
	case p.Before != "" || p.Value != "":
		return p.Before + p.Value
	case len(p.Codes) > 0:
		return strings.Join(p.Codes, ", ")
	case p.Body == nil:
		return "—"
	}
	return ""
}

// Codes paints code chips one under another.
func Codes(c *ui.Context, t *ui.Theme, items []string) {
	ui.Column(c).Gap(4).MinWidth(0).AlignItems(ui.Start).Children(func() {
		for _, item := range items {
			Code(c, t, item)
		}
	})
}

func codeFace(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Background
	}
	return t.SurfacePressed
}
