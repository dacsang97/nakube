package helm

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Form is the release panel under the release list. Upgrade turns Install
// into Upgrade and keeps the release fixed.
type Form struct {
	Release   *string
	Chart     *string
	Version   *string // optional; hidden when nil
	Namespace *string
	Values    *editor.State
	Diff      *editor.DiffState
	Err       string
	Dry       bool
	Loading   bool
	Upgrade   bool
	OnDryRun  func()
	OnCancel  func()
	OnInstall func()
	OnUpgrade func()
}

// Draw paints the release form. It does not call Helm.
func Draw(c *ui.Context, t *ui.Theme, form Form) {
	title := "Install chart"
	if form.Upgrade {
		title = "Upgrade release"
	}
	ui.Text(c, title).FontSize(16).Bold()
	ui.Row(c).Gap(8).Children(func() {
		ui.TextInput(c, form.Release).Placeholder("release").Label("Release").Width(140)
		placeholder := "repo/chart or path"
		if form.Upgrade {
			placeholder = "blank = same chart"
		}
		ui.TextInput(c, form.Chart).Placeholder(placeholder).Label("Chart").Width(180)
		if form.Version != nil {
			ui.TextInput(c, form.Version).Placeholder("latest").Label("Version").Width(100)
		}
		ui.TextInput(c, form.Namespace).Placeholder("namespace").Label("Namespace").Width(120)
	})
	if form.Values != nil {
		editor.View(c, form.Values).Height(120)
	}
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, "Dry-run").Clicked() && form.OnDryRun != nil {
			form.OnDryRun()
		}
		if ui.Button(c, "Cancel").Clicked() && form.OnCancel != nil {
			form.OnCancel()
		}
		if form.Upgrade {
			if ui.Button(c, "Upgrade").Clicked() && form.Dry && form.OnUpgrade != nil {
				form.OnUpgrade()
			}
			return
		}
		if ui.Button(c, "Install").Clicked() && form.Dry && form.OnInstall != nil {
			form.OnInstall()
		}
	})
	if form.Loading && form.Diff == nil {
		kit.Status(c, "Loading").Children(func() {
			kit.Block(c, t, 160, 8)
		})
	}
	if form.Diff != nil {
		editor.DiffView(c, form.Diff).Height(160)
	}
	if form.Err != "" {
		ui.Text(c, form.Err).TextColor(t.Danger)
	}
}
