package manifest

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Page is the YAML editor. Dry-run and apply stay with the shell.
type Page struct {
	Err       string
	Kind      string
	State     *editor.State
	Diff      *editor.DiffState
	OnBack    func()
	OnDryRun  func()
	OnReveal  func()
	OnCancel  func()
	OnConfirm func()
	Pending   bool
	// Masked means the text shows hidden Secret values. Dry-run and Confirm
	// are disabled until the shell reveals them.
	Masked bool
	// Applying is true while a confirmed apply runs; Confirm is disabled.
	Applying bool
	// Warnings are drawn above the editor in the warning colour.
	Warnings []string
	// Templates, when set, shows a picker for a new resource; Template is
	// the chosen one and OnTemplate switches the editor to another.
	Templates  []string
	Template   string
	OnTemplate func(name string)
}

// MaskedNotice is shown while Masked is true.
const MaskedNotice = "Values are hidden. Reveal values before you edit or apply."

// ApplyingNotice is shown while Applying is true.
const ApplyingNotice = "Applying…"

// Draw paints the editor or the dry-run diff.
func Draw(c *ui.Context, t *ui.Theme, page Page) {
	title := "YAML"
	if len(page.Templates) > 0 {
		title = "New resource"
	}
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, "Back").Clicked() && page.OnBack != nil {
			page.OnBack()
		}
		ui.Text(c, title).FontSize(22).Bold()
		if ui.Button(c, "Dry-run").Disabled(page.Masked).Clicked() && !page.Masked && page.OnDryRun != nil {
			page.OnDryRun()
		}
		if page.Kind == "Secret" && page.OnReveal != nil && ui.Button(c, "Reveal").Clicked() {
			page.OnReveal()
		}
	})
	if len(page.Templates) > 0 {
		ui.Row(c).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Template").FontSize(12).TextColor(t.TextMuted)
			for _, name := range page.Templates {
				b := ui.Button(c, name).Shrink(0).FontSize(12)
				if name == page.Template {
					b.Background(t.Accent).TextColor(t.AccentText)
				}
				if b.Clicked() && page.OnTemplate != nil {
					page.OnTemplate(name)
				}
			}
		})
	}
	if page.Masked {
		ui.Text(c, MaskedNotice).TextColor(t.Warning)
	}
	for _, w := range page.Warnings {
		ui.Text(c, w).TextColor(t.Warning)
	}
	if page.Err != "" {
		ui.Text(c, page.Err).TextColor(t.Danger)
	}
	if page.State == nil {
		if page.Err == "" {
			editorSkeleton(c, t)
		}
		return
	}
	if page.Pending && page.Diff == nil {
		editor.View(c, page.State).Height(160)
		editorSkeleton(c, t)
		return
	}
	if page.Diff != nil {
		editor.DiffView(c, page.Diff).Fill()
		blocked := page.Masked || page.Applying
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Cancel").Disabled(page.Applying).Clicked() && !page.Applying && page.OnCancel != nil {
				page.OnCancel()
			}
			if ui.Button(c, "Confirm").Disabled(blocked).Clicked() && !blocked && page.OnConfirm != nil {
				page.OnConfirm()
			}
			if page.Applying {
				ui.Text(c, ApplyingNotice).TextColor(t.TextMuted)
			}
		})
		return
	}
	editor.View(c, page.State).Fill()
}

func editorSkeleton(c *ui.Context, t *ui.Theme) {
	widths := []float32{280, 160, 320, 220, 120, 260, 180, 300}
	kit.Status(c, "Loading").Children(func() {
		for _, width := range widths {
			kit.Bar(c, t, width, 10)
		}
	})
}
