package desktop

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"

	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/resource"
)

// shellDetailPanel is what an Argo screen offers the detail card: draw
// paints the sections that scroll under its header.
type shellDetailPanel struct {
	title    string
	label    string
	copyText string
	onEdit   func()
	onRemove func()
	draw     func(*ui.Context, *ui.Theme)
}

// The activity bar and sidebar share the left shell card. The editor is the
// center card; a chosen object opens in a details drawer on the right
// (resourceview.go), as in Lens, and Argo screens offer theirs the same way.
const (
	activityBarW   = 48
	activitySlot   = 40
	defaultSidebar = 240
	minSidebar     = 180
	maxSidebar     = 420
	sideTitleH     = 35
	sideRowH       = 28
	shellGap       = 4
	shellRadius    = 10
)

// Drawer layout. The drawer is resizable from its leading edge
// (a.detailWidth, 300–960, a double click resets it) and never leaves the
// editor less than minEditorW, so its width is known while the frame is
// built and its sections lay out for the drawer's width, not the
// window's, with no frame of lag from measuring the last one:
//
//   - narrow, < 420: a 112px key column, insets 12, an event's reason over
//     its message. Below 420 a 140px key column leaves values too little.
//   - 420 and up: a 140px key column, insets 16.
//   - the header's actions are icons at every width (Lens's icon row), the
//     label their tooltip; they wrap under the title when the row is full.
//   - height: the header is pinned and only the page scrolls, so the
//     actions and X stay in reach in a short window.
const (
	defaultDetailW = 560
	minDetailW     = 300
	maxDetailW     = 960
	minEditorW     = 320
	detailNarrowW  = 420
	detailWideW    = 720
)

// detailPanelWidth is the detail card's width in this frame: the width the
// user dragged to, or the default, within what the window leaves.
func (a *App) detailPanelWidth(c *ui.Context) float32 {
	w := a.detailWidth
	if w == 0 {
		w = defaultDetailW
	}
	w = min(max(w, minDetailW), maxDetailW)
	window, _ := c.Size()
	room := window - activityBarW - a.sideWidth() - minEditorW - 4*shellGap
	if w > room {
		w = max(room, 240)
	}
	return w
}

func detailDensity(width float32) kit.Density {
	switch {
	case width >= detailWideW:
		return kit.DensityWide
	case width >= detailNarrowW:
		return kit.DensityMedium
	default:
		return kit.DensityNarrow
	}
}

// panelDensity is the density the drawer's sections lay out for: the
// drawer's width.
func (a *App) panelDensity(c *ui.Context) kit.Density {
	return detailDensity(a.detailPanelWidth(c))
}

func shellBackdrop(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Background
	}
	return t.SurfaceHover
}

func editorCard(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Surface
	}
	return t.Background
}

func rightPanel(c *ui.Context, t *ui.Theme, label string, width float32) ui.Element {
	return ui.Column(c).Width(width).Shrink(0).FillHeight().
		Radius(shellRadius).Clip().Background(editorCard(t)).Border(1, t.Border).
		Label(label)
}

func (a *App) offerDetailPanel(changed, valid bool, panel shellDetailPanel) {
	if changed {
		a.detailPanelOpen = true
	}
	if !valid {
		a.detailPanelOpen = false
		return
	}
	if a.detailPanelOpen {
		a.detailPanel = &panel
	}
}

func (a *App) drawDetailPanel(c *ui.Context, t *ui.Theme) {
	if a.detailPanel == nil {
		return
	}
	panel := a.detailPanel
	width := a.detailPanelWidth(c)
	density := detailDensity(width)
	rightPanel(c, t, panel.label, width).Children(func() {
		ui.Row(c).Height(sideTitleH).Shrink(0).Padding(0, 8, 0, 12).Gap(4).AlignItems(ui.Center).Background(tabInactive(t)).Label("Detail panel header").Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
				a.copyTitle(c, t, panel.title, panel.copyText, panel.label+"\x00"+panel.title+"\x00"+panel.copyText)
			})
			// The drawer's grammar (resource.ActionBar): Edit, the destructive
			// Remove, then Close, the groups set apart.
			ui.Row(c).Gap(resource.WideGap).AlignItems(ui.Center).Shrink(0).Children(func() {
				if panel.onEdit != nil && panelHeaderButton(c, t, "Edit", lucide.Pencil, false).Clicked() {
					panel.onEdit()
				}
				if panel.onRemove != nil && panelHeaderButton(c, t, "Remove", lucide.Trash, true).Clicked() {
					panel.onRemove()
				}
				if panelHeaderButton(c, t, "Close details", lucide.X, false).Clicked() {
					a.row = -1
					a.listKey = ""
					a.detailPanel = nil
					a.detailPanelOpen = false
				}
			})
		})
		pad := kit.SectionPadding(density)
		ui.Scroll(c).Grow(1).FillHeight().Selectable().Label("Detail panel sections").Children(func() {
			ui.Column(c).Padding(pad).Gap(pad).Children(func() {
				panel.draw(c, t)
			})
		})
		a.detailResize(c, width)
	})
}

// copyTitle paints a header's title as the way to copy text, the object's
// full name however the title is cut: a click writes it to the clipboard
// and a check named "Copied" follows the title for two seconds. key tells
// this header's copy from another's.
func (a *App) copyTitle(c *ui.Context, t *ui.Theme, title, text, key string) {
	b := ui.Button(c, "").Padding(0, 0, 0, 4).Radius(4).Border(0, ui.Transparent).Background(ui.Transparent).
		Justify(ui.Start).Shrink(1).MinWidth(0).Cursor(ui.CursorPointer).Tooltip(text + " — click to copy")
	b.Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(650).SingleLine().Shrink(1).MinWidth(0)
	})
	if b.Clicked() {
		c.WriteClipboard(text)
		a.detailCopiedKey = key
		a.detailCopiedUntil = c.Now().Add(2 * time.Second)
		c.After(2 * time.Second)
	}
	if a.detailCopiedKey == key && c.Now().Before(a.detailCopiedUntil) {
		ui.Icon(c, kit.Icon(lucide.Check)).Size(14, 14).Shrink(0).TextColor(t.Success).Label("Copied").Tooltip("Copied")
	}
}

// detailResize is the detail card's leading edge. A drag keeps the width
// for this window; a double click returns the default.
func (a *App) detailResize(c *ui.Context, width float32) {
	h := ui.Box(c.Key("detail-resize")).Absolute().Left(0).Top(0).Bottom(0).Width(6).Cursor(ui.CursorResizeColumn)
	if dx, _, ok := h.Dragged(); ok {
		a.detailWidth = min(max(width-dx, minDetailW), maxDetailW)
		return
	}
	if h.DoubleClicked() {
		a.detailWidth = 0
	}
}

func panelHeaderButton(c *ui.Context, t *ui.Theme, label, icon string, danger bool) ui.Element {
	button := ui.Button(c, "").Size(26, 26).Padding(0).Radius(4).AlignItems(ui.Center).Justify(ui.Center).Tooltip(label).Label(label)
	button.Border(0, ui.Transparent)
	if button.Hovered() {
		button.Background(t.SurfacePressed)
	}
	if danger {
		button.TextColor(t.Danger)
	} else {
		button.TextColor(t.TextMuted)
	}
	button.Children(func() {
		ui.Icon(c, kit.Icon(icon)).Size(14, 14)
	})
	return button
}

func (a *App) sideWidth() float32 {
	if a.sidebarWidth < minSidebar {
		return defaultSidebar
	}
	if a.sidebarWidth > maxSidebar {
		return maxSidebar
	}
	return a.sidebarWidth
}

func (a *App) drawActivityBar(c *ui.Context, t *ui.Theme, current string) {
	a.ensureCatalog()
	page := ""
	if a.router != nil {
		page = screenID(a.router.Path())
	}
	ui.Column(c).Width(activityBarW).FillHeight().Shrink(0).Background(t.Surface).BorderEndWidth(1).BorderColor(t.Border).Children(func() {
		ui.Scroll(c).Grow(1).FillHeight().Children(func() {
			ui.Column(c).Padding(4, 0).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, name := range a.catalogPins {
					a.pinButton(c, t, name, name == current)
				}
				a.activityButton(c, t, lucide.Plus, "Catalog", page == "catalog", func() {
					a.togglePage("/catalog")
				})
			})
		})
		ui.Column(c).Shrink(0).Padding(4, 0, 8, 0).AlignItems(ui.Center).Children(func() {
			a.activityButton(c, t, lucide.Settings, "Settings", page == "settings", func() {
				a.togglePage("/settings")
			})
		})
	})
}

func (a *App) activityButton(c *ui.Context, t *ui.Theme, icon, tip string, active bool, fn func()) {
	slot := ui.Box(c).Height(activitySlot).AlignSelf(ui.Stretch).AlignItems(ui.Center).Justify(ui.Center)
	slot.Children(func() {
		if active {
			ui.Box(c).Absolute().Left(0).Top(9).Width(2).Height(22).Radius(1).Background(t.Accent)
		}
		btn := ui.Button(c, "").Size(32, 32).Padding(0).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Tooltip(tip)
		if active {
			btn.TextColor(t.Text).Background(t.SurfacePressed)
		} else {
			btn.TextColor(t.TextMuted)
		}
		if btn.Hovered() {
			btn.Background(t.SurfaceHover)
		}
		btn.Children(func() {
			ui.Icon(c, kit.Icon(icon)).Size(20, 20)
		})
		if btn.Clicked() {
			fn()
		}
	})
}

func (a *App) pinButton(c *ui.Context, t *ui.Theme, name string, active bool) {
	ui.Box(c).Height(activitySlot).AlignSelf(ui.Stretch).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		btn := ui.Button(c, "").Size(32, 32).Padding(0).Radius(8).AlignItems(ui.Center).Justify(ui.Center).Tooltip(name).Label(name)
		btn.Border(0, ui.Transparent)
		if active {
			btn.Background(t.Accent).TextColor(t.AccentText)
		} else {
			btn.Background(t.SurfacePressed).TextColor(t.Text)
		}
		btn.Children(func() {
			ui.Text(c, railLabel(name)).FontSize(13).FontWeight(650)
		})
		if btn.Clicked() {
			a.switchContext(name)
			a.openPage("overview")
		}
	})
}

func (a *App) drawSide(c *ui.Context, t *ui.Theme) {
	page := ""
	if a.router != nil {
		page = screenID(a.router.Path())
	}
	ui.Column(c).Width(a.sideWidth()).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Height(sideTitleH).Shrink(0).Padding(0, 12).AlignItems(ui.Center).Background(tabInactive(t)).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Label("Sidebar header").Children(func() {
			ui.Text(c, "NaKube").FontSize(13).FontWeight(650).SingleLine()
		})
		ui.Column(c).Shrink(0).Padding(8, 8, 4, 8).Children(func() {
			ui.TextInput(c, &a.menuQuery).Placeholder("Search").Grow(1)
		})
		ui.Scroll(c).Grow(1).FillHeight().Children(func() {
			ui.Column(c).Padding(4, 8, 8, 8).Gap(2).Children(func() {
				shown := 0
				for _, section := range a.sections() {
					items := menuItems(section, a.menuQuery)
					if len(items) == 0 {
						continue
					}
					shown++
					ui.Text(c, strings.ToUpper(section.Title)).FontSize(11).FontWeight(600).TextColor(t.TextMuted).Padding(8, 8, 2, 8)
					for _, item := range items {
						a.sideRow(c, t, item, item.ID == page, a.sideMuted(item.ID))
					}
				}
				if shown == 0 {
					ui.Text(c, "No matches").TextColor(t.TextMuted).Padding(8, 8)
				}
			})
		})
		a.sideResize(c)
	})
}

func menuItems(section Section, query string) []Item {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return section.Items
	}
	if strings.Contains(strings.ToLower(section.Title), q) {
		return section.Items
	}
	var items []Item
	for _, item := range section.Items {
		if strings.Contains(strings.ToLower(item.Label), q) || strings.Contains(strings.ToLower(item.ID), q) {
			items = append(items, item)
		}
	}
	return items
}

func (a *App) sideRow(c *ui.Context, t *ui.Theme, item Item, selected, muted bool) {
	row := ui.Row(c).Height(sideRowH).Padding(0, 8).Gap(8).Radius(4).AlignItems(ui.Center)
	icon := t.TextMuted
	if selected {
		row.Background(t.SurfacePressed)
		icon = t.Accent
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Icon(c, IconFor(item.ID)).Size(16, 16).TextColor(icon).Shrink(0)
		label := ui.Text(c, item.Label).FontSize(13).SingleLine().MinWidth(0).Grow(1)
		switch {
		case muted:
			label.TextColor(t.TextMuted).Tooltip("You may not list these")
		default:
			label.TextColor(t.Text)
		}
	})
	if row.DoubleClicked() {
		a.showScreen(item.ID, false)
	} else if row.Clicked() {
		a.showScreen(item.ID, true)
	}
}

// sideResize is the sidebar's right edge. A drag keeps the width for this
// window; a double click returns the default.
func (a *App) sideResize(c *ui.Context) {
	h := ui.Box(c.Key("side-resize")).Absolute().Right(-3).Top(0).Bottom(0).Width(6).Cursor(ui.CursorResizeColumn)
	if dx, _, ok := h.Dragged(); ok {
		if a.sideDrag == 0 {
			a.sideDrag = a.sideWidth()
		}
		a.sideDrag += dx
		if a.sideDrag < minSidebar {
			a.sideDrag = minSidebar
		}
		if a.sideDrag > maxSidebar {
			a.sideDrag = maxSidebar
		}
		a.sidebarWidth = a.sideDrag
		return
	}
	if a.sideDrag != 0 && !h.Pressed() {
		a.sideDrag = 0
	}
	if h.DoubleClicked() {
		a.sidebarWidth = defaultSidebar
	}
}
