package desktop

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/helm"
	"github.com/dacsang97/nakube/internal/views/settings"
)

const helmRepoTimeout = 90 * time.Second

// drawSettings is a page of this window. It is not a second window.
func (a *App) drawSettings(c *ui.Context, t *ui.Theme) {
	a.ensureHelmRepos()
	a.mu.Lock()
	repos := make([]helm.Repo, len(a.helmRepos))
	for i, r := range a.helmRepos {
		repos[i] = helm.Repo{Name: r.Name, URL: r.URL}
	}
	errText := a.helmReposErr
	a.mu.Unlock()

	index := settings.Index(a.appearance)
	settings.Draw(c, t, &index, a.appearance, helm.Repos{
		Repos:    repos,
		Name:     &a.helmRepoName,
		URL:      &a.helmRepoURL,
		Err:      errText,
		OnAdd:    a.AddHelmRepo,
		OnRemove: a.RemoveHelmRepo,
		OnUpdate: a.UpdateHelmRepos,
	})
	if next := settings.FromIndex(index); next != a.appearance {
		a.applyAppearance(next, true)
	}
}

// ensureHelmRepos reads Helm's repositories.yaml once, off the UI thread.
// A non-nil helmRepos marks the list as loaded or loading. The read is
// local; nothing touches the network until the user adds or updates a repo.
func (a *App) ensureHelmRepos() {
	a.mu.Lock()
	if a.helmRepos != nil || a.helmReposErr != "" {
		a.mu.Unlock()
		return
	}
	a.helmRepos = []cluster.HelmRepo{}
	a.mu.Unlock()
	go a.reloadHelmRepos()
}

func (a *App) reloadHelmRepos() {
	repos, err := cluster.HelmRepos()
	a.mu.Lock()
	if err != nil {
		a.helmReposErr = publicError(err)
	} else {
		a.helmReposErr = ""
		if repos == nil {
			repos = []cluster.HelmRepo{}
		}
		a.helmRepos = repos
	}
	a.mu.Unlock()
	a.invalidate()
}

// helmRepoMu orders repository changes: Helm's repositories.yaml is one
// process-wide file, so two overlapping changes must not interleave.
var helmRepoMu sync.Mutex

// AddHelmRepo adds a repository and downloads its index. It runs in the
// background; the result lands in helmRepos or helmReposErr.
func (a *App) AddHelmRepo(name, url string) { a.helmRepoOp(a.addRepoOp(name, url)) }

// RemoveHelmRepo removes a repository from Helm's config.
func (a *App) RemoveHelmRepo(name string) {
	a.helmRepoOp(func(context.Context) error { return cluster.HelmRepoRemove(name) })
}

// UpdateHelmRepos downloads fresh indexes; name "" updates every repository.
func (a *App) UpdateHelmRepos(name string) {
	a.helmRepoOp(func(ctx context.Context) error { return cluster.HelmRepoUpdate(ctx, name) })
}

func (a *App) addRepoOp(name, url string) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := cluster.HelmRepoAdd(ctx, name, url); err != nil {
			return err
		}
		a.mu.Lock()
		a.helmRepoName, a.helmRepoURL = "", ""
		a.mu.Unlock()
		return nil
	}
}

// helmRepoOp runs one repository change off the UI thread.
func (a *App) helmRepoOp(op func(context.Context) error) {
	a.mu.Lock()
	a.helmReposErr = ""
	a.mu.Unlock()
	go a.runHelmRepoOp(op)
}

// runHelmRepoOp runs op, reloads the list, and drops every tab's chart list
// so the browser searches the new indexes.
func (a *App) runHelmRepoOp(op func(context.Context) error) {
	helmRepoMu.Lock()
	defer helmRepoMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), helmRepoTimeout)
	defer cancel()
	err := op(ctx)
	a.mu.Lock()
	a.helmCharts = nil
	a.helmChartsErr = ""
	for _, b := range a.bodies {
		b.helmCharts = nil
		b.helmChartsErr = ""
	}
	a.mu.Unlock()
	a.reloadHelmRepos()
	if err != nil {
		a.mu.Lock()
		a.helmReposErr = publicError(err)
		a.mu.Unlock()
		a.invalidate()
	}
}
