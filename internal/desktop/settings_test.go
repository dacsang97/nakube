package desktop

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
)

const testRepoIndex = `apiVersion: v1
generated: "2026-01-01T00:00:00Z"
entries:
  demo:
  - apiVersion: v2
    name: demo
    version: 0.1.0
    appVersion: "1.0"
    description: Demo chart
    urls:
    - demo-0.1.0.tgz
`

func helmRepoEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HELM_REPOSITORY_CONFIG", filepath.Join(root, "config", "repositories.yaml"))
	t.Setenv("HELM_REPOSITORY_CACHE", filepath.Join(root, "cache", "repository"))
	t.Setenv("HELM_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("HELM_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("HELM_DATA_HOME", filepath.Join(root, "data"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.yaml" {
			_, _ = w.Write([]byte(testRepoIndex))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func waitRepos(t *testing.T, a *App, ok func(names []string, errText string) bool) {
	t.Helper()
	var names []string
	var errText string
	for range 500 {
		a.mu.Lock()
		names = names[:0]
		for _, r := range a.helmRepos {
			names = append(names, r.Name)
		}
		errText = a.helmReposErr
		a.mu.Unlock()
		if ok(names, errText) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("repos never reached the wanted state: names=%v err=%q", names, errText)
}

func TestSettingsRepoLifecycle(t *testing.T) {
	url := helmRepoEnv(t)
	a := isolatedApp(t)
	a.settingsPage = "helm"
	tt := ui.NewTester(func(c *ui.Context) { a.drawSettings(c, c.Theme()) }, 1000, 900)
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 0 && e == "" })
	if !tt.HasText("Repositories") {
		t.Fatalf("settings has no repositories section: %v", tt.Texts())
	}

	a.runHelmRepoOp(a.addRepoOp("local", url))
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 1 && n[0] == "local" && e == "" })
	tt.Frame()
	if !tt.HasText("local") {
		t.Fatalf("added repo not drawn: %v", tt.Texts())
	}

	a.runHelmRepoOp(func(ctx context.Context) error { return cluster.HelmRepoUpdate(ctx, "local") })
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 1 && e == "" })

	a.runHelmRepoOp(func(ctx context.Context) error { return cluster.HelmRepoUpdate(ctx, "missing") })
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 1 && e != "" })

	a.runHelmRepoOp(func(context.Context) error { return cluster.HelmRepoRemove("local") })
	waitRepos(t, a, func(n []string, _ string) bool { return len(n) == 0 })
}

// The exported entry points the UI callbacks use reach the same lifecycle.
func TestSettingsCallbacksRunInBackground(t *testing.T) {
	url := helmRepoEnv(t)
	a := isolatedApp(t)
	a.AddHelmRepo("local", url)
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 1 && e == "" })
	a.RemoveHelmRepo("local")
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 0 && e == "" })
}

func TestSettingsRepoAddFailureKeepsList(t *testing.T) {
	helmRepoEnv(t)
	a := isolatedApp(t)
	a.runHelmRepoOp(a.addRepoOp("bad", "http://127.0.0.1:1"))
	waitRepos(t, a, func(n []string, e string) bool { return len(n) == 0 && e != "" })
}

func TestRepoChangeResetsChartLists(t *testing.T) {
	url := helmRepoEnv(t)
	a := isolatedApp(t)
	a.ensureTabs()
	a.helmChartsErr = "stale"
	a.stash()
	a.runHelmRepoOp(a.addRepoOp("local", url))
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.helmCharts != nil || a.helmChartsErr != "" || a.bodies[a.active].helmChartsErr != "" {
		t.Fatalf("chart lists survived a repository change: %v %q", a.helmCharts, a.helmChartsErr)
	}
}
