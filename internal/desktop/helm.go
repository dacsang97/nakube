package desktop

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/helm"
)

// helmPanelHeight bounds the helm section under the release list. It scrolls.
const helmPanelHeight = 380

func (a *App) drawHelm(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	if a.helmValues == nil {
		buf := editor.NewBuffer("")
		buf.SetLanguage(editor.LanguageFor("values.yaml"))
		a.helmValues = &editor.State{Buffer: buf}
	}
	a.mu.Unlock()
	a.ensureHelmCharts()
	ns, name, rev, selected := a.selectedRelease()
	if selected {
		a.ensureHelmDetail(ns, name, rev)
	} else {
		a.clearHelmDetail()
	}
	a.mu.Lock()
	charts := make([]helm.Chart, len(a.helmCharts))
	for i, ch := range a.helmCharts {
		charts[i] = helm.Chart{Repo: ch.Repo, Name: ch.Name, Version: ch.Version, AppVersion: ch.AppVersion, Description: ch.Description}
	}
	chartsErr, chartsLoading := a.helmChartsErr, a.helmChartsLoading
	a.mu.Unlock()

	ui.Scroll(c).Height(helmPanelHeight).Children(func() {
		ui.Column(c).Gap(16).Children(func() {
			if selected {
				a.drawHelmRelease(c, t, ns, name)
			}
			a.drawHelmForm(c, t)
			helm.DrawChartBrowser(c, t, helm.ChartBrowser{
				Query:     &a.helmChartQuery,
				Charts:    charts,
				Loading:   chartsLoading,
				Err:       chartsErr,
				OnInstall: a.prefillHelmInstall,
			})
		})
	})
}

// drawHelmForm draws the install/upgrade form from a snapshot taken under
// the lock: background requests write these fields too. Typed input lands
// back in App only when the user changed it, so a request finishing in the
// same frame is not overwritten.
func (a *App) drawHelmForm(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	release, chart, version, namespace := a.helmRelease, a.helmChart, a.helmVersion, a.helmNamespace
	values, diff, errText := a.helmValues, a.helmDiff, a.helmErr
	dry, busy, upgrade := a.helmDry, a.helmBusy, a.helmUpgrade
	a.mu.Unlock()
	orig := [4]string{release, chart, version, namespace}
	commit := func() {
		a.mu.Lock()
		if release != orig[0] {
			a.helmRelease = release
		}
		if chart != orig[1] {
			a.helmChart = chart
		}
		if version != orig[2] {
			a.helmVersion = version
		}
		if namespace != orig[3] {
			a.helmNamespace = namespace
		}
		a.mu.Unlock()
	}
	helm.Draw(c, t, helm.Form{
		Release:   &release,
		Chart:     &chart,
		Version:   &version,
		Namespace: &namespace,
		Values:    values,
		Diff:      diff,
		Err:       errText,
		Dry:       dry,
		Loading:   busy,
		Upgrade:   upgrade,
		OnDryRun: func() {
			commit()
			a.mu.Lock()
			a.helmDry = true
			a.mu.Unlock()
			a.runHelm(true)
		},
		OnCancel: func() {
			commit()
			a.mu.Lock()
			a.helmDry = false
			a.helmUpgrade = false
			a.helmDiff = nil
			a.helmBusy = false
			a.helmVersion = ""
			a.stashLocked()
			a.mu.Unlock()
		},
		OnInstall: func() { commit(); a.applyHelm() },
		OnUpgrade: func() { commit(); a.applyHelm() },
	})
	commit()
}

// applyHelm runs the confirmed install or upgrade and ends the dry-run state.
func (a *App) applyHelm() {
	a.runHelm(false)
	a.mu.Lock()
	a.helmDry = false
	a.stashLocked()
	a.mu.Unlock()
}

// selectedRelease is the helm list's selected row.
func (a *App) selectedRelease() (namespace, name string, revision int, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// a.row is a position among the rows shown (namespace filter and
	// search applied), not an index into a.listRows.
	row, found := a.selectedRowLocked("helm")
	if !found || row.Name == "" {
		return "", "", 0, false
	}
	if len(row.Cells) > 3 {
		revision, _ = strconv.Atoi(row.Cells[3])
	}
	return row.Namespace, row.Name, revision, true
}

func helmKey(namespace, name string) string { return namespace + "/" + name }

// ensureHelmDetail loads history and the current revision of the selected
// release off the UI thread, once per selection. A list refresh that shows
// a newer revision than the loaded history (after a rollback or upgrade)
// loads again.
func (a *App) ensureHelmDetail(namespace, name string, listRevision int) {
	key := helmKey(namespace, name)
	a.mu.Lock()
	if a.helmDetailKey == key {
		newest := 0
		for _, r := range a.helmHistory {
			newest = max(newest, r.Revision)
		}
		stale := !a.helmDetailLoading && a.helmDetailErr == "" && newest > 0 && listRevision > newest
		if !stale {
			a.mu.Unlock()
			return
		}
	}
	a.ensureTabs()
	owner := a.active
	a.helmDetailKey = key
	a.helmDetailLoading = true
	a.helmDetailErr = ""
	a.helmHistory = nil
	a.helmDetail = nil
	a.stashLocked()
	a.mu.Unlock()
	go a.loadHelmDetail(owner, key, namespace, name)
}

func (a *App) loadHelmDetail(owner, key, namespace, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	history, herr := a.session.HelmHistory(ctx, namespace, name)
	detail, derr := a.session.HelmGet(ctx, namespace, name, 0)
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bodies[owner]
	if b == nil || b.helmDetailKey != key {
		return
	}
	b.helmDetailLoading = false
	b.helmHistory, b.helmDetail = nil, nil
	b.helmDetailErr = ""
	// Each half keeps what it loaded, so one failing call does not blank
	// the other.
	if herr != nil {
		b.helmDetailErr = "history: " + publicError(herr)
	} else {
		b.helmHistory = history
	}
	if derr != nil {
		if b.helmDetailErr != "" {
			b.helmDetailErr += "; "
		}
		b.helmDetailErr += "release: " + publicError(derr)
	} else {
		b.helmDetail = detail
	}
	if a.active == owner {
		a.helmDetailLoading = false
		a.helmHistory, a.helmDetail, a.helmDetailErr = b.helmHistory, b.helmDetail, b.helmDetailErr
	}
	a.invalidate()
}

// clearHelmDetail drops the loaded release once nothing is selected, so
// selecting a reinstalled release of the same name loads fresh data.
func (a *App) clearHelmDetail() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.helmDetailKey == "" {
		return
	}
	a.helmDetailKey, a.helmDetailErr = "", ""
	a.helmDetailLoading = false
	a.helmHistory, a.helmDetail = nil, nil
	a.stashLocked()
}

func (a *App) drawHelmRelease(c *ui.Context, t *ui.Theme, namespace, name string) {
	history, detail, loading, errText := a.helmSnapshot()
	ui.Text(c, "Release: "+name+" ("+namespace+")").FontSize(16).Bold()
	helmStatus(c, t, loading, errText)
	helm.DrawHistory(c, t, helm.History{
		Revisions:  history,
		OnRollback: func(rev int) { a.AskHelmRollback(namespace, name, rev) },
	})
	helm.DrawReleaseDetail(c, t, detail)
}

// AskHelmRollback opens the confirm dialog for rolling release back to
// revision. Confirming runs the existing "rollback" branch of runConfirmed
// (Kind "Release" → Session.HelmRollback). It captures the identity now.
func (a *App) AskHelmRollback(namespace, name string, revision int) {
	a.mu.Lock()
	a.confirm = &Confirm{Open: true, Kind: "Release", Namespace: namespace, Name: name, Action: "rollback", Revision: int64(revision)}
	a.mu.Unlock()
	a.invalidate()
}

// ensureHelmCharts loads the chart list from the cached repository indexes
// once per tab, off the UI thread. A non-nil helmCharts or a set error marks
// it done; a repository change in settings resets both. The search reads
// local index files only.
func (a *App) ensureHelmCharts() {
	a.mu.Lock()
	if a.helmCharts != nil || a.helmChartsErr != "" || a.helmChartsLoading {
		a.mu.Unlock()
		return
	}
	a.ensureTabs()
	owner := a.active
	a.helmChartsLoading = true
	a.stashLocked()
	a.mu.Unlock()
	go func() {
		charts, err := cluster.HelmSearchRepos("")
		if charts == nil {
			charts = []cluster.HelmChart{}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		b := a.bodies[owner]
		if b == nil || !b.helmChartsLoading {
			return
		}
		b.helmChartsLoading = false
		b.helmCharts = charts
		b.helmChartsErr = ""
		if err != nil {
			b.helmChartsErr = publicError(err)
		}
		if a.active == owner {
			a.helmChartsLoading = false
			a.helmCharts, a.helmChartsErr = b.helmCharts, b.helmChartsErr
		}
		a.invalidate()
	}()
}

// prefillHelmInstall turns the install form into an install of ch. The user
// still reviews a dry run before installing.
func (a *App) prefillHelmInstall(ch helm.Chart) {
	chart := ch.Name
	if ch.Repo != "" {
		chart = ch.Repo + "/" + ch.Name
	}
	a.mu.Lock()
	a.helmUpgrade = false
	a.helmChart = chart
	a.helmVersion = ch.Version
	if strings.TrimSpace(a.helmRelease) == "" {
		a.helmRelease = ch.Name
	}
	a.helmDiff = nil
	a.helmDry = false
	a.helmErr = ""
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
}

// openHelmUpgrade switches to the helm screen with the release prefilled.
// The current values arrive in the background. The chart stays empty, which
// upgrades with the chart the release already runs; typing a chart or a
// version changes it.
func (a *App) openHelmUpgrade(namespace, name string) {
	a.showScreen("helm", true)
	a.mu.Lock()
	a.helmUpgrade = true
	a.helmRelease = name
	a.helmNamespace = namespace
	a.helmChart = ""
	a.helmVersion = ""
	a.helmDiff = nil
	a.helmErr = ""
	a.helmDry = false
	a.helmBusy = true
	a.ensureTabs()
	owner := a.active
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
	go func() {
		values, err := a.session.HelmValues(context.Background(), namespace, name)
		a.mu.Lock()
		defer a.mu.Unlock()
		b := a.bodies[owner]
		if b == nil || !b.helmUpgrade || b.helmRelease != name {
			return
		}
		b.helmBusy = false
		if err != nil {
			b.helmErr = publicError(err)
		} else {
			buf := editor.NewBuffer(values)
			buf.SetLanguage(editor.LanguageFor("values.yaml"))
			b.helmValues = &editor.State{Buffer: buf}
		}
		if a.active == owner {
			a.helmBusy = b.helmBusy
			a.helmErr = b.helmErr
			a.helmValues = b.helmValues
		}
		a.invalidate()
	}()
}

func (a *App) runHelm(dry bool) {
	a.ensureTabs()
	a.mu.Lock()
	req := cluster.HelmRequest{
		Release:   strings.TrimSpace(a.helmRelease),
		Chart:     strings.TrimSpace(a.helmChart),
		Version:   strings.TrimSpace(a.helmVersion),
		Namespace: a.helmNamespace,
		DryRun:    dry,
	}
	if a.helmValues != nil && a.helmValues.Buffer != nil {
		req.Values = a.helmValues.Buffer.String()
	}
	if !dry && !a.helmDry {
		a.mu.Unlock()
		return
	}
	upgrade := a.helmUpgrade
	owner := a.active
	if !upgrade && req.Chart == "" {
		a.helmErr = "chart is required to install"
		a.stashLocked()
		a.mu.Unlock()
		a.invalidate()
		return
	}
	a.helmBusy = true
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
	go func() {
		var res *cluster.HelmDryRunResult
		var err error
		var oldManifest, oldErr string
		if upgrade && dry {
			// The diff's left side is what the release runs now.
			cur, gerr := a.session.HelmGet(context.Background(), req.Namespace, req.Release, 0)
			if gerr != nil {
				oldErr = "current manifest: " + publicError(gerr)
			} else {
				oldManifest = cur.Manifest
			}
		}
		if upgrade {
			res, err = a.session.HelmUpgrade(context.Background(), req)
		} else {
			res, err = a.session.HelmInstall(context.Background(), req)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		b := a.bodies[owner]
		if b == nil {
			return
		}
		b.helmBusy = false
		b.helmErr = ""
		if err != nil {
			b.helmErr = publicError(err)
		} else if dry && res != nil {
			old, newBuf := editor.NewBuffer(oldManifest), editor.NewBuffer(res.Manifest)
			b.helmDiff = &editor.DiffState{Old: old, New: newBuf}
			b.helmErr = oldErr
		} else if !dry {
			// An applied install or upgrade closes the form and refreshes
			// the list, so the new revision shows up right away.
			b.helmDiff = nil
			b.helmDry = false
			b.helmUpgrade = false
			b.helmValues = nil
			b.helmChart = ""
			b.helmVersion = ""
			go a.loadList("helm")
		}
		if a.active == owner {
			a.helmBusy = b.helmBusy
			a.helmErr = b.helmErr
			a.helmDiff = b.helmDiff
			a.helmDry = b.helmDry
			a.helmUpgrade = b.helmUpgrade
			a.helmValues = b.helmValues
			a.helmChart = b.helmChart
			a.helmVersion = b.helmVersion
		}
		a.invalidate()
	}()
}
