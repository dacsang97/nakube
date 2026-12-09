package desktop

import (
	"runtime"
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
	railExpandedW  = 200
	railLabelMinW  = 120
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
//     label their tooltip; the resource drawer uses More when they do not fit.
//   - height: the header is pinned and only the page scrolls, so the
//     actions and X stay in reach in a short window.
const (
	// The default drawer takes defaultDetailShare of the width the list
	// and the drawer share, within defaultDetailMin–defaultDetailMax: 560
	// at 1568, 400 at 1100, which leaves the list room for its header.
	defaultDetailMin   = 400
	defaultDetailMax   = 560
	defaultDetailShare = 0.45
	minDetailW         = 300
	maxDetailW         = 960
	minEditorW         = 320
	detailNarrowW      = 420
	detailWideW        = 720
)

// detailPanelWidth is the detail card's width in this frame: the width the
// user dragged to, or the default for this window, within what the window
// leaves.
func (a *App) detailPanelWidth(c *ui.Context) float32 {
	window, _ := c.Size()
	rail := float32(activityBarW)
	if a.railExpanded {
		rail = railExpandedW
	}
	// shared is what the list and the drawer split between them.
	shared := window - rail - a.sideWidth() - 4*shellGap
	w := a.detailWidth
	if w == 0 {
		w = min(max(defaultDetailShare*shared, defaultDetailMin), defaultDetailMax)
	}
	w = min(max(w, minDetailW), maxDetailW)
	if room := shared - minEditorW; w > room {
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

func rightPanel(c *ui.Context, t *ui.Theme, label string, width float32) ui.Element {
	return ui.Column(c).Width(width).Shrink(0).FillHeight().
		Radius(shellRadius).Clip().Background(kit.CardFace(t)).Border(1, t.Border).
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
	a.mu.Lock()
	confirmOpen := a.confirm != nil && a.confirm.Open
	a.mu.Unlock()
	if !confirmOpen && c.Shortcut(0, ui.KeyEscape) {
		a.closeDetailPanel(c)
		return
	}
	panel := a.detailPanel
	width := a.detailPanelWidth(c)
	density := detailDensity(width)
	rightPanel(c, t, panel.label, width).Children(func() {
		ui.Row(c).Height(sideTitleH).Shrink(0).Padding(0, 8, 0, 12).Gap(4).AlignItems(ui.Center).Background(tabInactive(t)).Label("Detail panel header").Children(func() {
			row := ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center)
			row.Children(func() {
				a.copyTitle(c, t, row, IconFor(screenID(a.router.Path())), panel.title, panel.copyText, panel.label+"\x00"+panel.title+"\x00"+panel.copyText)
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
					a.closeDetailPanel(c)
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

func (a *App) closeDetailPanel(c *ui.Context) {
	a.detailPanel = nil
	a.detailPanelOpen = false
	a.focusList = true
	c.After(0)
}

// copyTitle paints a header's title, led by its kind's icon, as the way to
// copy text, the object's full name however the title is cut: a click
// writes it to the clipboard and "Copied" shows for two seconds. row is the
// title's row in the header; the feedback stays in it, never over the
// header's buttons, and the title never moves for it (copyFeedback). key
// tells this header's copy from another's.
func (a *App) copyTitle(c *ui.Context, t *ui.Theme, row ui.Element, icon *ui.SVG, title, text, key string) {
	b := ui.Button(c, "").Padding(0, 0, 0, 4).Gap(titleIconGap).AlignItems(ui.Center).Radius(4).Border(0, ui.Transparent).
		Background(ui.Transparent).Justify(ui.Start).Shrink(1).MinWidth(0).Cursor(ui.CursorPointer).
		Tooltip(text + " — click to copy")
	if b.Clicked() {
		c.WriteClipboard(text)
		a.detailCopiedKey = key
		a.detailCopiedUntil = c.Now().Add(2 * time.Second)
		c.After(2 * time.Second)
	}
	feedback := copyNone
	if a.detailCopiedKey == key && c.Now().Before(a.detailCopiedUntil) {
		// The free stretch of the title's row after the title, as the last
		// frame laid them out, up to the end of the title's row.
		r, tb := row.Bounds(), b.Bounds()
		feedback = copyFeedback(r.X+r.W-(tb.X+tb.W), copyChipWidth(c))
	}
	b.Children(func() {
		// The icon's slot is always there, so swapping it for the check
		// moves nothing.
		if feedback == copyInIcon {
			ui.Icon(c, kit.Icon(lucide.Check)).Size(titleIcon, titleIcon).Shrink(0).TextColor(t.Success).Label("Copied")
		} else {
			ui.Icon(c, icon).Size(titleIcon, titleIcon).Shrink(0).TextColor(t.TextMuted)
		}
		ui.Text(c, title).FontSize(13).FontWeight(650).SingleLine().Shrink(1).MinWidth(0)
	})
	if feedback == copyNone || feedback == copyInIcon {
		return
	}
	// Over the window, just after the title on its line, centred on it.
	ui.Overlay(c, func() {
		note := ui.Row(c).AttachTo(b, ui.AnchorRight, ui.AnchorLeft).MarginStart(copyGap).Gap(4).AlignItems(ui.Center).
			Radius(4).Background(kit.CardFace(t)).Border(1, t.Border).Label("Copied")
		if feedback == copyCheck {
			note.Size(copyCheckW, copyCheckW).Justify(ui.Center)
		} else {
			note.Padding(2, 6)
		}
		note.Children(func() {
			ui.Icon(c, kit.Icon(lucide.Check)).Size(12, 12).Shrink(0).TextColor(t.Success)
			if feedback == copyChip {
				ui.Text(c, "Copied").FontSize(11).SingleLine().TextColor(t.Text)
			}
		})
	})
}

// copyShown is how a copy is acknowledged in the title's row.
type copyShown int

const (
	copyNone   copyShown = iota
	copyChip             // "✓ Copied" after the title
	copyCheck            // just the ✓ after it
	copyInIcon           // the ✓ in the title's icon slot
)

// copyFeedback picks the acknowledgement that fits free, the room after
// the title: the chip (chip wide), else the check, else the check in the
// icon's place.
func copyFeedback(free, chip float32) copyShown {
	switch {
	case free >= chip+copyGap:
		return copyChip
	case free >= copyCheckW+copyGap:
		return copyCheck
	default:
		return copyInIcon
	}
}

// copyChipWidth is the "✓ Copied" chip's width: its check, gap and word,
// padding and border.
func copyChipWidth(c *ui.Context) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: "Copied", Size: 11})
	return 12 + 4 + w + 12 + 2
}

// Title geometry: the kind icon and its gap, the copy feedback's gap after
// the title, and the check alone's size.
const (
	titleIcon    = 14
	titleIconGap = 6
	copyGap      = 6
	copyCheckW   = 18
)

// titleWidth is the width copyTitle's title takes on one line, icon
// included, so a header can keep room for it before its buttons.
func titleWidth(c *ui.Context, title string) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: title, Size: 13, Weight: 650})
	return titleIcon + titleIconGap + w + 6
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

func (a *App) drawActivityBar(c *ui.Context, t *ui.Theme, current, switching string, contexts, labels []string) {
	a.ensureCatalog()
	page := ""
	if a.router != nil {
		page = screenID(a.router.Path())
	}
	target := float32(activityBarW)
	if a.railExpanded {
		target = railExpandedW
	}
	bar := ui.Column(c).FillHeight().Shrink(0).Clip().Background(t.Surface).BorderEndWidth(1).BorderColor(t.Border)
	w := bar.Animate("rail-width", target, 150*time.Millisecond)
	// Wide rows follow the animated width in both directions, so their labels
	// do not disappear before the rail reaches them while collapsing.
	wide := w >= railLabelMinW
	if len(labels) != len(contexts) {
		labels = contextDisplayNames(contexts)
	}
	bar.Width(w).Children(func() {
		ui.Scroll(c).Grow(1).FillHeight().Shrink(0).Children(func() {
			ui.Column(c).Padding(4, 0).Gap(4).Role(ui.RoleRadioGroup).Label("Contexts").Children(func() {
				for i, name := range contexts {
					a.railContextButton(c, t, name, labels[i], name == current, name != current && name == switching, wide, switching != "")
				}
			})
		})
		ui.Column(c).Shrink(0).Padding(4, 0).Gap(4).Children(func() {
			a.activityButton(c, t, lucide.Keyboard, "Keyboard shortcuts", "Keyboard shortcuts", false, wide, func() {
				a.openSettingsPage("keys")
			})
			a.activityButton(c, t, lucide.Settings, "Settings", "Settings", page == "settings", wide, func() {
				a.togglePage("/settings")
			})
			icon, tip := lucide.PanelLeftOpen, "Expand contexts"
			if a.railExpanded {
				icon, tip = lucide.PanelLeftClose, "Collapse contexts"
			}
			a.activityButton(c, t, icon, tip+" ("+railShortcutHint()+")", tip, false, wide, a.toggleRail).Expanded(a.railExpanded)
		})
	})
}

// railSlot and railButton shape the rail's buttons: a 40px target centered
// in the compact rail and a full-width 40px row in the expanded one. The icon
// keeps the same x in both, so it does not jump while the rail animates.
func railSlot(c *ui.Context, expanded bool) ui.Element {
	slot := ui.Box(c).Height(activitySlot).AlignSelf(ui.Stretch).AlignItems(ui.Center)
	if expanded {
		return slot.Padding(0, 8)
	}
	return slot.Justify(ui.Center)
}

func railButton(c *ui.Context, expanded bool) ui.Element {
	if expanded {
		return ui.Button(c, "").Height(activitySlot).AlignSelf(ui.Stretch).Padding(0, 6).Gap(10).Radius(6).Border(0, ui.Transparent).AlignItems(ui.Center).Justify(ui.Start)
	}
	return ui.Button(c, "").Size(activitySlot, activitySlot).Padding(0).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
}

func (a *App) activityButton(c *ui.Context, t *ui.Theme, icon, tip, label string, active, expanded bool, fn func()) (btn ui.Element) {
	railSlot(c, expanded).Children(func() {
		if active {
			ui.Box(c).Absolute().Left(0).Top(9).Width(2).Height(22).Radius(1).Background(t.Accent)
		}
		btn = railButton(c, expanded)
		btn.Tooltip(tip).Label(label)
		if active {
			btn.TextColor(t.Text).Background(t.SurfacePressed).Description("Current page")
		} else {
			btn.TextColor(t.TextMuted)
		}
		if btn.Hovered() {
			btn.Background(t.SurfaceHover)
		}
		btn.Children(func() {
			ui.Icon(c, kit.Icon(icon)).Size(20, 20)
			if expanded {
				ui.Text(c, label).FontSize(13).SingleLine().Grow(1).MinWidth(0)
			}
		})
		if btn.Clicked() {
			fn()
		}
	})
	return btn
}

func (a *App) railContextButton(c *ui.Context, t *ui.Theme, name, displayName string, active, pending, expanded, switching bool) {
	railSlot(c, expanded).Children(func() {
		// One of the contexts is the current one: a radio button each, in
		// the "Contexts" group, read as "orbstack, selected".
		btn := railButton(c, expanded).Role(ui.RoleRadio).Checked(active)
		tip, icon, color := name, lucide.Server, contextColor(name)
		if pending {
			tip = name + " — Connecting…"
			icon, color = lucide.LoaderCircle, t.TextMuted
		}
		btn.Tooltip(tip).Label(name).Disabled(switching && !active && !pending)
		if active {
			btn.TextColor(t.Text).Background(t.SurfacePressed)
		} else {
			btn.TextColor(t.TextMuted)
			if btn.Hovered() {
				btn.Background(t.SurfaceHover)
			}
		}
		btn.Children(func() {
			ui.Icon(c, kit.Icon(icon)).Size(20, 20).TextColor(color)
			if expanded {
				ui.Text(c, displayName).FontSize(13).SingleLine().Grow(1).MinWidth(0)
				if active {
					ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(t.Success)
				} else if pending {
					ui.Text(c, "Connecting…").FontSize(11).Shrink(0)
				}
			} else if active {
				// Top-right corner of the button, clear of the icon; the ring
				// matches the pressed background so it reads as a badge.
				ui.Box(c).Absolute().Top(1).Right(1).Size(8, 8).Radius(4).Background(t.Success).Border(1.5, t.SurfacePressed)
			}
		})
		if !active && btn.Clicked() {
			a.switchContext(name)
		}
	})
}

func railShortcutHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘⇧E"
	}
	return "Ctrl+Shift+E"
}

// railKeys toggles the rail from the keyboard.
func (a *App) railKeys(e shortcuts) {
	mods := ui.Ctrl | ui.Shift
	if runtime.GOOS == "darwin" {
		mods = ui.Cmd | ui.Shift
	}
	if e.Shortcut(mods, ui.KeyE) {
		a.toggleRail()
	}
}

func (a *App) drawContextHeader(c *ui.Context, t *ui.Theme, current string) {
	if current == "" {
		ui.Text(c, "No context").FontSize(13).FontWeight(650).TextColor(t.TextMuted).SingleLine()
		return
	}
	ui.Text(c, current).FontSize(13).FontWeight(650).SingleLine().Tooltip(current)
}

func (a *App) drawSide(c *ui.Context, t *ui.Theme, current string) {
	page := ""
	if a.router != nil {
		page = screenID(a.router.Path())
	}
	if page == "settings" {
		a.drawSettingsSide(c, t)
		return
	}
	ui.Column(c).Width(a.sideWidth()).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Height(sideTitleH).Shrink(0).Padding(0, 12).AlignItems(ui.Center).Background(tabInactive(t)).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Label("Sidebar header").Children(func() {
			a.drawContextHeader(c, t, current)
		})
		ui.Column(c).Shrink(0).Padding(8, 8, 4, 8).Children(func() {
			ui.TextInput(c, &a.menuQuery).Placeholder("Search").Label("Search resources").Grow(1)
		})
		ui.Scroll(c).Grow(1).FillHeight().Children(func() {
			// The catalog is one stop of Tab; ↑ and ↓ move among its items,
			// Enter or Space opens the one focused.
			ui.Column(c).Padding(4, 8, 8, 8).Gap(2).FocusGroup(ui.Vertical).Label("Resource catalog").Children(func() {
				shown := 0
				for _, section := range a.sections() {
					items := menuItems(section, a.menuQuery)
					if len(items) == 0 {
						continue
					}
					shown++
					ui.Text(c, strings.ToUpper(section.Title)).FontSize(11).FontWeight(600).TextColor(t.TextMuted).Padding(8, 8, 2, 8).Role(ui.RoleHeading).Level(2)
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

// sideRow is an item of the catalog: a button named by its label, which a
// click, Enter, Space or assistive technology's press opens.
func (a *App) sideRow(c *ui.Context, t *ui.Theme, item Item, selected, muted bool) {
	row := ui.Row(c).Height(sideRowH).Padding(0, 8).Gap(8).Radius(4).AlignItems(ui.Center).Focusable().Role(ui.RoleButton)
	switch {
	case muted:
		row.Description("You may not list these")
	case selected:
		row.Description("Current page")
	}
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
