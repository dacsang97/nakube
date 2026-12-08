package term

import (
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Page is the exec terminal. The shell owns the connection.
type Page struct {
	Err    string
	Term   *terminal.Terminal
	OnBack func()

	// Pod and Container name what the shell is attached to; Container is ""
	// while the shell still resolves the pod's default. Containers with
	// OnContainer draw a chooser when the pod has more than one container;
	// a choice reattaches the shell to it.
	Pod         string
	Container   string
	Containers  []string
	OnContainer func(string)
}

// Draw paints the exec screen.
func Draw(c *ui.Context, t *ui.Theme, page Page) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.Button(c, "Back").Clicked() && page.OnBack != nil {
			page.OnBack()
		}
		ui.Text(c, "Exec").FontSize(22).Bold()
		if page.Pod != "" {
			ui.Text(c, page.Pod).TextColor(t.TextMuted)
		}
		drawContainers(c, t, page)
	})
	if page.Err != "" {
		ui.Text(c, page.Err).TextColor(t.Danger)
		return
	}
	if page.Term == nil {
		termSkeleton(c, t)
		return
	}
	terminal.View(c, page.Term).Fill()
}

// drawContainers marks the attached container: a chooser like the logs
// tab's for a pod with several, its name alone otherwise.
func drawContainers(c *ui.Context, t *ui.Theme, page Page) {
	if page.OnContainer == nil || len(page.Containers) < 2 {
		if page.Container != "" {
			ui.Text(c, "● "+page.Container).TextColor(t.TextMuted)
		}
		return
	}
	for _, name := range page.Containers {
		label := name
		if name == page.Container {
			label = "● " + name
		}
		if ui.Button(c, label).Clicked() && name != page.Container {
			page.OnContainer(name)
		}
	}
}

func termSkeleton(c *ui.Context, t *ui.Theme) {
	kit.Status(c, "Connecting").FillHeight().Radius(8).Background(t.Surface).Border(1, t.Border).Padding(12).Children(func() {
		kit.Bar(c, t, 180, 12)
		kit.Bar(c, t, 260, 12)
		kit.Bar(c, t, 120, 12)
	})
}
