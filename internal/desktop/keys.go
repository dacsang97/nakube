package desktop

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/views/settings"
)

// The window's keyboard, in one place. Cmd is Command on macOS and Ctrl
// elsewhere (ui.Cmd). shortcutList is what Settings › Keyboard Shortcuts
// shows; the handlers are where noted.
//
//	Cmd+1 … Cmd+8        the first … eighth tab; Cmd+9 the last (tabKeys)
//	Cmd+Alt+→ / ←        next / previous tab; Ctrl+PageUp / PageDown
//	                     outside macOS (tabKeys)
//	Cmd+W                close the tab; a YAML editor with changes asks
//	                     Save / Discard / Cancel first (tabKeys)
//	Cmd+P                namespace palette, on namespaced lists (tabKeys)
//	Cmd+Shift+E          expand or collapse the contexts rail (railKeys)
//	Cmd+F                the list's search field (searchKeys)
//	/                    the list's search field, from the table
//	                     (kit.tableKeys)
//	↑ ↓ Home End         choose a row; the drawer follows (ui.Table)
//	Enter                open the chosen row in the drawer (kit.Board)
//	Escape               close the drawer, a popover, the palette or the
//	                     editor's prompt (drawResourceDrawer and the
//	                     overlays' own)
//	Alt+←                back in the drawer, ahead of the router's own
//	                     Back outside macOS (drawerBackKeys)
//	Cmd+S                apply the YAML editor (manifest)
//	Tab / Shift+Tab      the focus: rail, sidebar search, sidebar items,
//	                     list header, table, drawer
//	↑ ↓ in the sidebar   among its items, one stop of Tab (FocusGroup);
//	                     Enter or Space opens the one focused

// shortcutList is the keyboard as the user reads it, in this platform's
// names for the keys.
func shortcutList() []settings.Shortcut {
	mac := runtime.GOOS == "darwin"
	cmd, alt, shift := "Ctrl+", "Alt+", "Shift+"
	next, prev := "Ctrl+PageUp", "Ctrl+PageDown"
	if mac {
		cmd, alt, shift = "⌘", "⌥", "⇧"
		next, prev = "⌘⌥→", "⌘⌥←"
	}
	return []settings.Shortcut{
		{Keys: cmd + "1 … " + cmd + "8", Action: "Go to tab 1 … 8"},
		{Keys: cmd + "9", Action: "Go to the last tab"},
		{Keys: next + " / " + prev, Action: "Next / previous tab"},
		{Keys: cmd + "W", Action: "Close tab"},
		{Keys: cmd + "P", Action: "Namespace palette"},
		{Keys: cmd + shift + "E", Action: "Expand or collapse contexts"},
		{Keys: cmd + "F  or  /", Action: "Search the list"},
		{Keys: "↑ ↓", Action: "Choose a row"},
		{Keys: "Enter", Action: "Open the chosen row"},
		{Keys: "Escape", Action: "Close the details, popover or prompt"},
		{Keys: alt + "←", Action: "Back in the details"},
		{Keys: cmd + "S", Action: "Apply the YAML editor"},
		{Keys: "Tab / " + shift + "Tab", Action: "Move the focus between sidebar, list and details"},
	}
}

// shortcuts takes the window's keys: the view's ui.Context, which has
// them wherever the focus is, or none is.
type shortcuts interface {
	Shortcut(mods ui.Modifiers, key ui.Key) bool
}

// searchKeys moves the keyboard to the list's search field on Cmd+F. A
// code editor's own Cmd+F, around the focus, comes first.
func (a *App) searchKeys(e shortcuts) {
	if e.Shortcut(ui.Cmd, ui.KeyF) {
		a.focusSearch = true
		a.invalidate()
	}
}
