package desktop

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"

	kit "github.com/dacsang97/nakube/internal/ui"
)

const (
	// Connected tab: 35px row, 8px cap. The inverse shoulder is only
	// beside another tab. The first tab sits on the editor edge with no left S.
	tabStripH = 35
	// tabMinW keeps a shrunk tab's icon and about eight characters of its
	// title; tabs shrink toward it before the strip scrolls.
	tabMinW = 112
	tabMaxW = 160
	tabCap  = 8
	// shoulder is the inverse corner beside the chosen tab.
	shoulder = 8
)

// showScreen opens screen from a sidebar click. ephemeral
// replaces the preview tab. A screen that is already open is focused, and
// a non-ephemeral show pins it.
func (a *App) showScreen(screen string, ephemeral bool) {
	a.ensureTabs()
	if a.tabs.Screen(a.active) == screen {
		if !ephemeral {
			a.tabs.Pin(a.active)
		}
		// The sidebar shows the list alone, closing any drawer.
		a.navClear()
		a.syncRouter(screen)
		return
	}
	if id, ok := a.tabs.byScreen(screen); ok {
		if !ephemeral {
			a.tabs.Pin(id)
		}
		a.activate(id)
		return
	}
	a.stash()
	id, _, closed := a.tabs.Show(screen, ephemeral)
	a.mu.Lock()
	if closed != "" {
		dead := a.bodies[closed]
		delete(a.bodies, closed)
		a.mu.Unlock()
		releaseBody(dead)
		a.mu.Lock()
	}
	if a.bodies == nil {
		a.bodies = map[string]*tabBody{}
	}
	body := newTabBody()
	if inspectScreen(screen) {
		body.row = -1
	}
	a.bodies[id] = body
	a.active = id
	a.mu.Unlock()
	a.restore()
	a.syncRouter(screen)
	if !isLive(screen) {
		a.loadList(screen)
	}
	a.invalidate()
}

// bindCurrent attaches the fields already on App to a new tab of screen.
// Tests and a replaced router set the screen before the strip exists.
func (a *App) bindCurrent(screen string) {
	a.ensureTabs()
	id, _, closed := a.tabs.Show(screen, true)
	if inspectScreen(screen) && a.listKey == "" {
		a.row = -1
	}
	b := a.capture()
	b.loaded = true
	b.listID = screen
	a.mu.Lock()
	if closed != "" {
		dead := a.bodies[closed]
		delete(a.bodies, closed)
		a.mu.Unlock()
		releaseBody(dead)
		a.mu.Lock()
	}
	a.bodies[id] = b
	a.active = id
	a.selected = screen
	a.mu.Unlock()
}

func (a *App) activate(id string) {
	if id == "" {
		return
	}
	// Nothing in front means the tab that was is closed: its state must not
	// be stashed into id, and id's own state must be loaded, even though
	// ensureTabs puts the strip's selection, often id, in front.
	closed := a.active == ""
	a.ensureTabs()
	if a.tabs.tab(id) == nil {
		return
	}
	if a.active == id && !closed {
		a.tabs.Select(id)
		a.pointAt(id)
		return
	}
	if !closed {
		a.stash()
	}
	a.tabs.Select(id)
	a.mu.Lock()
	a.active = id
	if a.bodies[id] == nil {
		a.bodies[id] = newTabBody()
	}
	a.mu.Unlock()
	a.restore()
	a.finishDetailOrScreen(id)
	a.invalidate()
}

// finishDetailOrScreen points the selected page and the router, which the
// sidebar and the rail read, at id's page: a screen tab's own, or for a
// logs, shell or YAML tab the page it belongs to, so coming back to one
// from Settings takes the sidebar off the Settings menu. A screen tab's
// list loads if it has not.
func (a *App) finishDetailOrScreen(id string) {
	a.pointAt(id)
	if a.tabs.Detail(id) != nil {
		return
	}
	if screen := a.tabs.Screen(id); !isLive(screen) && !a.bodyLoaded(id) {
		a.loadList(screen)
	}
}

// pointAt sets the selected page and the router to id's page (see
// finishDetailOrScreen).
func (a *App) pointAt(id string) {
	screen := a.tabs.Screen(id)
	if d := a.tabs.Detail(id); d != nil {
		screen = d.parent
	}
	if screen == "" {
		return
	}
	a.mu.Lock()
	a.selected = screen
	a.mu.Unlock()
	a.syncRouter(screen)
}

func (a *App) bodyLoaded(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bodies[id]
	return b != nil && b.loaded
}

func (a *App) closeTab(id string) {
	a.ensureTabs()
	if a.tabs.tab(id) == nil {
		return
	}
	was := a.active == id
	if was {
		a.stash()
	}
	a.mu.Lock()
	dead := a.bodies[id]
	delete(a.bodies, id)
	if was {
		a.active = ""
		a.logCancel = nil
		a.execTerm = nil
		a.execConn = nil
	}
	a.mu.Unlock()
	releaseBody(dead)
	next := a.tabs.Close(id)
	if next == "" {
		var closed string
		next, _, closed = a.tabs.Show("overview", false)
		if closed != "" {
			a.dropBody(closed)
		}
		a.mu.Lock()
		if a.bodies[next] == nil {
			a.bodies[next] = newTabBody()
		}
		a.mu.Unlock()
	}
	a.activate(next)
}

func (a *App) closeOtherTabs(id string) {
	a.ensureTabs()
	if a.tabs.tab(id) == nil {
		return
	}
	if a.active != id {
		a.activate(id)
	}
	for _, dead := range a.tabs.CloseOthers(id) {
		a.dropBody(dead)
	}
	a.invalidate()
}

func (a *App) closeTabsRight(id string) {
	a.ensureTabs()
	dead := a.tabs.CloseRight(id)
	closedActive := false
	for _, id := range dead {
		if id == a.active {
			closedActive = true
		}
		a.dropBody(id)
	}
	if closedActive {
		a.mu.Lock()
		a.active = ""
		a.logCancel = nil
		a.execTerm = nil
		a.execConn = nil
		a.mu.Unlock()
		a.activate(a.tabs.Selected())
	}
	a.invalidate()
}

func (a *App) closeAllTabs() {
	a.ensureTabs()
	a.stash()
	dead := a.tabs.Clear()
	a.mu.Lock()
	a.active = ""
	a.logCancel = nil
	a.execTerm = nil
	a.execConn = nil
	a.mu.Unlock()
	for _, id := range dead {
		a.dropBody(id)
	}
	id, _, _ := a.tabs.Show("overview", false)
	a.mu.Lock()
	a.bodies[id] = newTabBody()
	a.active = id
	a.mu.Unlock()
	a.restore()
	a.syncRouter("overview")
	a.invalidate()
}

func (a *App) dropBody(id string) {
	a.mu.Lock()
	dead := a.bodies[id]
	delete(a.bodies, id)
	if a.active == id {
		a.active = ""
		a.logCancel = nil
		a.execTerm = nil
		a.execConn = nil
	}
	a.mu.Unlock()
	releaseBody(dead)
}

func (a *App) followRouter() {
	if a.router == nil {
		a.router = ui.NewRouter("/overview")
	}
	a.ensureTabs()
	if a.tabs.Detail(a.active) != nil {
		return
	}
	screen := screenID(a.router.Path())
	if a.tabs.Screen(a.active) == screen {
		return
	}
	if _, ok := a.tabs.byScreen(screen); ok {
		a.showScreen(screen, true)
		return
	}
	if a.selected == screen {
		a.bindCurrent(screen)
		return
	}
	a.showScreen(screen, true)
}

func (a *App) syncRouter(screen string) {
	if a.router == nil {
		a.router = ui.NewRouter(pagePath(screen))
		return
	}
	if screenID(a.router.Path()) != screen {
		a.router.Replace(pagePath(screen))
	}
}

func (a *App) tabKeys(e shortcuts) {
	paletteMods := ui.Ctrl
	if runtime.GOOS == "darwin" {
		paletteMods = ui.Cmd
	}
	nextMods, nextKey := ui.Ctrl, ui.KeyPageUp
	prevMods, prevKey := ui.Ctrl, ui.KeyPageDown
	if runtime.GOOS == "darwin" {
		nextMods, nextKey = ui.Cmd|ui.Alt, ui.KeyRight
		prevMods, prevKey = ui.Cmd|ui.Alt, ui.KeyLeft
	}
	switch {
	case a.namespacePaletteShown() && e.Shortcut(paletteMods, ui.KeyP):
		a.nsPaletteOpen = !a.nsPaletteOpen
		a.nsPaletteQuery = ""
		a.invalidate()
	case e.Shortcut(ui.Cmd, ui.KeyW):
		a.requestClose(a.tabs.Selected())
	case e.Shortcut(nextMods, nextKey):
		a.activate(a.tabs.Next())
	case e.Shortcut(prevMods, prevKey):
		a.activate(a.tabs.Prev())
	case e.Shortcut(ui.Cmd, ui.Key1):
		a.activate(a.tabs.At(0))
	case e.Shortcut(ui.Cmd, ui.Key2):
		a.activate(a.tabs.At(1))
	case e.Shortcut(ui.Cmd, ui.Key3):
		a.activate(a.tabs.At(2))
	case e.Shortcut(ui.Cmd, ui.Key4):
		a.activate(a.tabs.At(3))
	case e.Shortcut(ui.Cmd, ui.Key5):
		a.activate(a.tabs.At(4))
	case e.Shortcut(ui.Cmd, ui.Key6):
		a.activate(a.tabs.At(5))
	case e.Shortcut(ui.Cmd, ui.Key7):
		a.activate(a.tabs.At(6))
	case e.Shortcut(ui.Cmd, ui.Key8):
		a.activate(a.tabs.At(7))
	case e.Shortcut(ui.Cmd, ui.Key9):
		a.activate(a.tabs.At(-1))
	}
}

// drawTabs is the tab strip. The tabs share its width, shrinking toward
// tabMinW; past that they scroll sideways, the chosen one kept in view,
// and a chevron menu at the end lists every tab, so none is out of reach.
func (a *App) drawTabs(c *ui.Context, t *ui.Theme) {
	a.ensureTabs()
	vis := a.tabs.Visible()
	strip := ui.Row(c).Height(tabStripH).FillWidth().Shrink(0).Background(tabInactive(t)).Label("Main header")
	// The strip's width as the last frame laid it out, settled with one
	// more frame while it moves.
	room := strip.Bounds().W
	if seen := ui.Local(strip, "room", func() float32 { return 0 }); *seen != room {
		*seen = room
		c.After(0)
	}
	least := float32(len(vis))*tabMinW + float32(max(len(vis)-1, 0))*shoulder
	overflow := room > 0 && least > room
	strip.Children(func() {
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			ui.Row(c).FillHeight().FillWidth().MinWidth(least).Gap(shoulder).Role(ui.RoleTabList).Label("Tabs").Children(func() {
				for i, tab := range vis {
					a.drawTab(c, t, tab, i == 0)
				}
			})
		})
		if overflow {
			a.tabOverflowMenu(c, t, vis)
		}
	})
}

// tabOverflowMenu is the chevron at the end of an overflowing strip: a menu of
// every tab, the chosen one checked, that brings the one picked to front.
func (a *App) tabOverflowMenu(c *ui.Context, t *ui.Theme, vis []*mainTab) {
	selected := a.tabs.Selected()
	ui.PopoverMenuButton(c, "", func(m *ui.Menu) {
		for _, tab := range vis {
			if m.Item(tabLabel(tab)).Checked(tab.id == selected).Chosen() {
				a.activate(tab.id)
			}
		}
	}).Shrink(0).Width(28).Padding(0).FontSize(16).Border(0, ui.Transparent).Background(ui.Transparent).
		TextColor(t.TextMuted).Tooltip("All tabs").Label("All tabs")
}

func (a *App) drawTab(c *ui.Context, t *ui.Theme, tab *mainTab, first bool) {
	on := tab.id == a.tabs.Selected()
	row := ui.Row(c.Key("tab-"+tab.id)).MinWidth(tabMinW).MaxWidth(tabMaxW).FillHeight().Shrink(1).Padding(0, 8).Gap(4).AlignItems(ui.Center)
	if on {
		// The outer tab is square on the editor edge. The S is only inward.
		if first {
			row.Margin(4, 0, 0, 0).Radius(0, tabCap, 0, 0)
		} else {
			row.Margin(4, 0, 0, 0).Radius(tabCap, tabCap, 0, 0)
		}
		row.Background(kit.CardFace(t)).ScrollIntoView()
	} else {
		row.Margin(4, 0)
		if first {
			row.Radius(0, 6, 6, 0)
		} else {
			row.Radius(6)
		}
		if row.Hovered() {
			row.Background(t.SurfacePressed)
		}
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item("Close").Chosen() {
			a.requestClose(tab.id)
		}
		m.Separator()
		if m.Item("Close other tabs").Disabled(a.tabs.Len() < 2).Chosen() {
			a.closeOtherTabs(tab.id)
		}
		if m.Item("Close tabs to the right").Disabled(!a.tabs.HasRight(tab.id)).Chosen() {
			a.closeTabsRight(tab.id)
		}
		if m.Item("Close all").Chosen() {
			a.closeAllTabs()
		}
	})
	var closed bool
	showClose := on || row.Hovered()
	row.Children(func() {
		if on && !first {
			smoothShoulder(c, kit.CardFace(t), true)
		}
		if on {
			smoothShoulder(c, kit.CardFace(t), false)
		}
		icon := t.TextMuted
		if on {
			icon = t.Text
		}
		// The title is the tab to assistive technology, "Tab: Pods", chosen
		// or not; it leaves the pointer to the row, whose click, drag and
		// menu stay, and its press activates the tab as a click would. The
		// close button beside it is its own element, "Close tab Pods".
		name := tabLabel(tab)
		dirty := a.yamlDirty(tab.id)
		title := ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).IgnoreInput(true).
			Role(ui.RoleTab).Label("Tab: " + name).Checked(on)
		if dirty {
			title.Description("Unsaved changes")
		}
		title.Children(func() {
			ui.Icon(c, tabGlyph(tab)).Size(16, 16).Shrink(0).TextColor(icon)
			text := name
			if dirty {
				text = dirtyMark + text
			}
			label := ui.Text(c, text).FontSize(13).SingleLine().MinWidth(0).Grow(1)
			if tab.ephemeral {
				label.Italic()
			}
			if on {
				label.TextColor(t.Text)
			} else {
				label.TextColor(t.TextMuted)
			}
		})
		if title.Clicked() {
			a.activate(tab.id)
		}
		closeBtn := ui.Button(c, "").Size(16, 16).Padding(0).Radius(4).AlignItems(ui.Center).Justify(ui.Center).Tooltip("Close").Label("Close tab " + name)
		closeBtn.Border(0, ui.Transparent).TextColor(t.TextMuted)
		if closeBtn.Hovered() {
			closeBtn.Background(t.SurfacePressed).TextColor(t.Text)
		}
		if showClose {
			closeBtn.Children(func() {
				ui.Text(c, "×").FontSize(14)
			})
		}
		if closeBtn.Clicked() {
			closed = true
			a.requestClose(tab.id)
		}
	})
	if row.DoubleClicked() {
		a.tabs.Pin(tab.id)
	} else if !closed && row.Clicked() {
		a.activate(tab.id)
	}
	a.dragTab(row, tab.id)
}

// smoothShoulder is the checked corner: one quarter-circle from the vertical
// tab side to the horizontal editor edge. The tangent matches both, so there
// is no extra step.
func smoothShoulder(c *ui.Context, color ui.Color, left bool) {
	box := ui.Box(c).Absolute().Bottom(0).Width(shoulder).Height(shoulder)
	if left {
		box.Left(-shoulder)
	} else {
		box.Right(-shoulder)
	}
	box.DrawOver(func(p *ui.Painter, r ui.Rect) {
		const k = float32(0.5522847498)
		rad := r.W
		path := &ui.Path{}
		if left {
			// Circle centered at the outer top. Vertical tangent on the tab side,
			// horizontal tangent on the editor line. Fill the tab-corner side.
			path.MoveTo(r.X+r.W, r.Y)
			path.CubeTo(r.X+r.W, r.Y+k*rad, r.X+k*rad, r.Y+r.H, r.X, r.Y+r.H)
			path.LineTo(r.X+r.W, r.Y+r.H)
		} else {
			path.MoveTo(r.X, r.Y)
			path.CubeTo(r.X, r.Y+k*rad, r.X+r.W-k*rad, r.Y+r.H, r.X+r.W, r.Y+r.H)
			path.LineTo(r.X, r.Y+r.H)
		}
		path.Close()
		p.FillPath(path, color)
	})
}

func tabInactive(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.SurfaceHover
	}
	return t.Surface
}

func (a *App) openDetail(kind, objectKind, namespace, name, title string) {
	a.ensureTabs()
	parent := a.tabs.Screen(a.active)
	if parent == "" {
		if d := a.tabs.Detail(a.active); d != nil {
			parent = d.parent
		}
	}
	if parent == "" {
		parent = a.selected
	}
	if parent == "" {
		parent = "overview"
	}
	key := detailKey(kind, objectKind, namespace, name)
	id, created := a.tabs.ShowDetail(kind, key, title, parent)
	if created {
		a.mu.Lock()
		if a.bodies == nil {
			a.bodies = map[string]*tabBody{}
		}
		if a.bodies[id] == nil {
			a.bodies[id] = newTabBody()
		}
		a.mu.Unlock()
	}
	a.activate(id)
}

func (a *App) activeDetail() *tabDetail {
	if a.tabs == nil {
		return nil
	}
	return a.tabs.Detail(a.active)
}

func (a *App) dragTab(row ui.Element, id string) {
	dx, _, held := row.Dragged()
	if !held {
		if a.dragID == id {
			a.dragID = ""
			a.dragAcc = 0
		}
		return
	}
	if a.dragID != id {
		a.dragID = id
		a.dragAcc = 0
	}
	a.dragAcc += dx
	width := row.Bounds().W
	if width < 40 {
		width = tabMinW
	}
	shift := int(a.dragAcc / width)
	if shift == 0 {
		return
	}
	vis := a.tabs.Visible()
	from := -1
	for i, t := range vis {
		if t.id == id {
			from = i
			break
		}
	}
	if from < 0 {
		return
	}
	to := from + shift
	if to < 0 {
		to = 0
	}
	if to >= len(vis) {
		to = len(vis) - 1
	}
	if to == from || !a.tabs.Move(id, to) {
		return
	}
	a.dragAcc -= float32(to-from) * width
}

func tabLabel(tab *mainTab) string {
	if tab.detail != nil && tab.detail.title != "" {
		return tab.detail.title
	}
	return labelFor(tab.screen)
}

func tabGlyph(tab *mainTab) *ui.SVG {
	if tab.detail != nil {
		switch tab.detail.kind {
		case "logs":
			return kit.Icon(lucide.List)
		case "exec":
			return kit.Icon(lucide.Terminal)
		case "yaml":
			return kit.Icon(lucide.FileCog)
		}
	}
	return IconFor(tab.screen)
}
