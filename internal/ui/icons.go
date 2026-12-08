package ui

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/opengoui/icons"
)

// Every icon the app draws is Lucide's, from github.com/opengoui/icons,
// which embeds the SVG files of one official Lucide release unchanged:
// Lucide 1.53.0 (24×24, fill none, stroke currentColor, width 2). Lucide is
// ISC; its notice is LICENSE.lucide beside this file. Name icons with the
// constants of github.com/opengoui/icons/name, so a name Lucide does not
// have fails to compile. ui.Icon paints them in the text color, so they
// follow the theme and take a destructive button's red.

var (
	iconMu    sync.Mutex
	iconCache = map[string]*ui.SVG{}
)

// Icon is the Lucide icon called name (or a former name Lucide still
// resolves, as trash-2 for trash), parsed once. An unknown name is nil,
// which draws nothing.
func Icon(name string) *ui.SVG {
	iconMu.Lock()
	defer iconMu.Unlock()
	if svg, ok := iconCache[name]; ok {
		return svg
	}
	var svg *ui.SVG
	if body, err := icons.SVG(name); err == nil {
		svg = ui.MustParseSVG(body)
	}
	iconCache[name] = svg
	return svg
}
