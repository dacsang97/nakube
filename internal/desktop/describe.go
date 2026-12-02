package desktop

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

// describeEditors keeps one read-only editor per describe screen, so scroll
// and selection survive frames. Keys are screen pointers, which are unique
// per opened tab.
var describeEditors sync.Map

// openDescribe opens a detail tab with kubectl-describe text for id. The
// text arrives in the background; a closed or reopened tab drops it.
func (a *App) openDescribe(id cluster.Identity) {
	a.openDetail("describe", id.Kind, id.Namespace, id.Name, "Describe: "+id.Name)
	a.ensureTabs()
	owner := a.active
	screen := &describeScreen{Identity: id, Loading: true}
	a.mu.Lock()
	a.describe = screen
	a.mu.Unlock()
	a.stash()
	a.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		text, err := a.session.Describe(ctx, id)
		a.mu.Lock()
		b := a.bodies[owner]
		if b == nil || b.describe != screen {
			a.mu.Unlock()
			return
		}
		screen.Loading = false
		if err != nil {
			screen.Err = publicError(err)
		} else {
			screen.Text = text
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// drawDescribe paints the describe tab: a skeleton while loading, the
// error, or the text in a read-only, selectable editor.
func (a *App) drawDescribe(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	screen := a.describe
	var shot describeScreen
	if screen != nil {
		shot = *screen
	}
	a.mu.Unlock()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, "Back").Clicked() {
			a.backFromOverlay()
		}
		ui.Text(c, "Describe "+shot.Identity.Kind+" "+shot.Identity.Name).FontSize(22).Bold().SingleLine()
	})
	switch {
	case screen == nil || shot.Loading:
		kit.Status(c, "Loading").Children(func() {
			for range 8 {
				kit.Bar(c, t, 320, 12)
			}
		})
	case shot.Err != "":
		ui.Text(c, shot.Err).TextColor(t.Danger)
	default:
		var st *editor.State
		if v, ok := describeEditors.Load(screen); ok {
			st = v.(*editor.State)
		} else {
			st = &editor.State{Buffer: editor.NewBuffer(shot.Text), ReadOnly: true}
			describeEditors.Store(screen, st)
		}
		editor.View(c, st).Fill()
	}
}
