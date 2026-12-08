package settings

import "github.com/egoist/mygo/ui"

// Shortcut is a key and what it does, as the user reads them.
type Shortcut struct {
	Keys, Action string
}

// DrawShortcuts lists the window's keyboard shortcuts: a row each, the
// action and its keys, which a screen reader reads as one line.
func DrawShortcuts(c *ui.Context, t *ui.Theme, shortcuts []Shortcut) {
	page(c, t, "Keyboard Shortcuts", "Every screen works from the keyboard. Cmd is Ctrl outside macOS.", func() {
		card(c, t, func() {
			ui.Column(c).Gap(8).Label("Keyboard shortcuts").Children(func() {
				for _, s := range shortcuts {
					ui.Row(c).Gap(16).AlignItems(ui.Baseline).Label(s.Action + ": " + s.Keys).Children(func() {
						ui.Text(c, s.Action).Grow(1).MinWidth(0).Wrap()
						ui.Text(c, s.Keys).Font("monospace").FontSize(12).Shrink(0).TextColor(t.TextMuted)
					})
				}
			})
		})
	})
}
