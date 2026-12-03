package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/helm"
)

// helmListApp is an app whose helm list shows one release, with its detail
// already loaded so no fetch starts.
func helmListApp(t *testing.T, revision string) *App {
	t.Helper()
	a := isolatedApp(t)
	a.ensureTabs()
	a.listID = "helm"
	a.listRows = []listRow{{
		Namespace: "shop", Name: "web",
		Cells: []string{"shop", "web", "demo-0.1.0", revision, "deployed"},
	}}
	a.row = 0
	a.helmDetailKey = "shop/web"
	// Arrives oldest first on purpose: the view orders it.
	a.helmHistory = []cluster.HelmRevision{
		{Revision: 1, Status: "superseded", Chart: "demo-0.1.0", Description: "Install complete"},
		{Revision: 2, Status: "deployed", Chart: "demo-0.1.0", Description: "Upgrade complete"},
	}
	a.helmDetail = &cluster.HelmReleaseDetail{Revision: 2, Manifest: "kind: ConfigMap-marker", Values: "note: current"}
	a.helmCharts = []cluster.HelmChart{}
	return a
}

func drawHelmTester(a *App) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.detailPanel = nil
		a.drawHelm(c, c.Theme())
	}, 1200, 1400)
}

func TestHelmReleasePanelRollsBackNewestFirst(t *testing.T) {
	a := helmListApp(t, "2")
	tt := drawHelmTester(a)
	for _, want := range []string{"Release: web (shop)", "History", "Install complete", "Upgrade complete", "kind: ConfigMap-marker", "note: current"} {
		if !tt.HasText(want) {
			t.Fatalf("release panel missing %q: %v", want, tt.Texts())
		}
	}
	texts := strings.Join(tt.Texts(), "\n")
	if strings.Index(texts, "Upgrade complete") > strings.Index(texts, "Install complete") {
		t.Fatalf("history is not newest first:\n%s", texts)
	}
	if err := tt.Click("Rollback"); err != nil {
		t.Fatal(err)
	}
	c, ok := a.ConfirmIdentity()
	if !ok || c.Kind != "Release" || c.Action != "rollback" || c.Namespace != "shop" || c.Name != "web" || c.Revision != 2 {
		t.Fatalf("confirm = %+v, %v", c, ok)
	}
}

func TestHelmReleasePanelLoadsOnSelectAndSurfacesErrors(t *testing.T) {
	a := helmListApp(t, "2")
	a.helmDetailKey, a.helmHistory, a.helmDetail = "", nil, nil
	tt := drawHelmTester(a) // selecting starts the load; the session has no context
	_ = tt
	var errText string
	for range 200 {
		a.mu.Lock()
		loading := a.helmDetailLoading
		errText = a.helmDetailErr
		key := a.helmDetailKey
		a.mu.Unlock()
		if !loading && errText != "" {
			if key != "shop/web" {
				t.Fatalf("key = %q", key)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(errText, "history:") || !strings.Contains(errText, "release:") {
		t.Fatalf("each section should report its own error, got %q", errText)
	}
	a.mu.Lock()
	chartsErr := a.helmChartsErr
	a.mu.Unlock()
	if chartsErr != "" {
		t.Fatalf("a detail failure leaked into the chart section: %q", chartsErr)
	}
}

func TestHelmReleaseDetailReloadsAfterNewerRevision(t *testing.T) {
	a := helmListApp(t, "3") // the list moved on to revision 3 after a rollback
	drawHelmTester(a)
	a.mu.Lock()
	reloaded := a.helmDetailLoading || a.helmDetailErr != ""
	a.mu.Unlock()
	if !reloaded {
		t.Fatal("a list revision newer than the loaded history did not reload the detail")
	}
}

func TestHelmDetailClearsWhenSelectionGoes(t *testing.T) {
	a := helmListApp(t, "2")
	a.row = -1
	drawHelmTester(a)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.helmDetailKey != "" || a.helmHistory != nil || a.helmDetail != nil {
		t.Fatalf("detail kept after deselect: key=%q", a.helmDetailKey)
	}
}

func waitHelmIdle(t *testing.T, a *App) string {
	t.Helper()
	for range 300 {
		a.mu.Lock()
		busy, errText := a.helmBusy, a.helmErr
		a.mu.Unlock()
		if !busy && errText != "" {
			return errText
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("helm request never settled")
	return ""
}

func TestHelmUpgradeWithEmptyChartIsAllowed(t *testing.T) {
	a := isolatedApp(t)
	a.helmUpgrade, a.helmDry = true, true
	a.helmRelease, a.helmNamespace, a.helmChart = "web", "shop", ""
	tt := ui.NewTester(func(c *ui.Context) { a.drawHelmForm(c, c.Theme()) }, 1200, 800)
	if !tt.HasText("Upgrade") {
		t.Fatalf("no Upgrade button: %v", tt.Texts())
	}
	if err := tt.Click("Upgrade"); err != nil {
		t.Fatal(err)
	}
	// With no cluster the call fails fast. The point: an empty chart is
	// sent as an upgrade, not refused as a missing field.
	errText := waitHelmIdle(t, a)
	if strings.Contains(errText, "chart is required") {
		t.Fatalf("an empty chart was refused for an upgrade: %q", errText)
	}
}

func TestHelmInstallNeedsChart(t *testing.T) {
	a := isolatedApp(t)
	a.helmUpgrade, a.helmDry = false, true
	a.helmRelease = "web"
	a.runHelm(false)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.helmErr != "chart is required to install" || a.helmBusy {
		t.Fatalf("err=%q busy=%v", a.helmErr, a.helmBusy)
	}
}

func TestChartBrowserInstallPrefillsForm(t *testing.T) {
	a := isolatedApp(t)
	a.helmCharts = []cluster.HelmChart{{Repo: "bitnami", Name: "nginx", Version: "1.2.3", AppVersion: "1.25", Description: "web server"}}
	a.helmUpgrade, a.helmDry, a.helmDiff = true, true, nil
	a.helmRelease = ""
	tt := drawHelmTester(a)
	if !tt.HasText("bitnami/nginx") {
		t.Fatalf("chart not listed: %v", tt.Texts())
	}
	a.prefillHelmInstall(helm.Chart{Repo: "bitnami", Name: "nginx", Version: "1.2.3"})
	a.mu.Lock()
	chart, version, release, upgrade, dry := a.helmChart, a.helmVersion, a.helmRelease, a.helmUpgrade, a.helmDry
	a.mu.Unlock()
	if chart != "bitnami/nginx" || version != "1.2.3" || release != "nginx" || upgrade || dry {
		t.Fatalf("prefill chart=%q version=%q release=%q upgrade=%v dry=%v", chart, version, release, upgrade, dry)
	}
	tt.Frame()
	if !tt.HasText("Install") || tt.HasText("Upgrade") {
		t.Fatalf("form is not an install form: %v", tt.Texts())
	}
}
