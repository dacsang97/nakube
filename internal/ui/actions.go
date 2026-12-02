package ui

import "github.com/egoist/mygo/ui"

// Density is how much width a detail view gives its sections. The shell
// picks it from the width; sections only read it.
type Density uint8

const (
	// DensityNarrow tightens insets and the fact key column and draws
	// actions as icons.
	DensityNarrow Density = iota
	// DensityMedium draws actions as icons.
	DensityMedium
	// DensityWide labels the action icons.
	DensityWide
)

// IconCell is the side of an icon-only action button. Every cell is the
// same size, so a wrapped row of them reads as a grid.
const IconCell = 32

// SectionPadding is the inset of a detail panel and its cards: tighter
// where the panel is narrow, so the values keep the width.
func SectionPadding(d Density) float32 {
	if d == DensityNarrow {
		return 12
	}
	return 16
}

// ActionButton paints one action as its icon in an IconCell square, named
// and tipped by label. Labeled adds the label beside the icon, for a panel
// with room for it; a nil icon shows the label alone. Danger tints the
// icon, the label and the border in the danger colour, so a destructive
// action never reads as a safe one.
func ActionButton(c *ui.Context, t *ui.Theme, icon *ui.SVG, label string, danger, labeled bool) ui.Element {
	labeled = labeled || icon == nil
	b := ui.Button(c, "").Height(IconCell).Shrink(0).Radius(6).Label(label)
	if labeled {
		b.Padding(0, 10).Gap(6)
	} else {
		b.Width(IconCell).Padding(0).Tooltip(label)
	}
	if danger {
		b.TextColor(t.Danger).Border(1, t.Danger.Alpha(0.45))
	}
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(16, 16).Shrink(0)
		}
		if labeled {
			ui.Text(c, label).FontSize(13).SingleLine()
		}
	})
	return b
}

// ActionGrid lays action buttons out in rows that wrap, with the gap of a
// grid of IconCell squares.
func ActionGrid(c *ui.Context) ui.Element {
	return ui.Row(c).Gap(4).Wrap().AlignItems(ui.Center).MinWidth(0)
}
