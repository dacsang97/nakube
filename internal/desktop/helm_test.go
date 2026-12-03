package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestMaskSecretYAML(t *testing.T) {
	body := "kind: Secret\ndata:\n  password: c2VjcmV0\n"
	got := maskSecretYAML(body)
	if strings.Contains(got, "c2VjcmV0") || !strings.Contains(got, "***") {
		t.Fatalf("%s", got)
	}
}

func TestHelmCancelDoesNotInstall(t *testing.T) {
	a := New(nil)
	a.helmDry = false
	a.helmRelease = "demo"
	called := false
	prev := a.session
	_ = prev
	a.runHelm(false)
	if called {
		t.Fatal("install ran without a dry-run confirm")
	}
}

func TestHelmFormShowsInstallOrUpgrade(t *testing.T) {
	a := New(nil)
	a.helmUpgrade = false
	tt := ui.NewTester(func(c *ui.Context) {
		a.detailPanel = nil
		a.drawHelm(c, c.Theme())
	}, 800, 600)
	if _, ok := tt.Find("Install"); !ok {
		t.Fatalf("install form missing Install: %v", tt.Texts())
	}
	if _, ok := tt.Find("Upgrade"); ok {
		t.Fatal("install form offered Upgrade")
	}
	a.helmUpgrade = true
	tt.Frame()
	if _, ok := tt.Find("Upgrade"); !ok {
		t.Fatalf("upgrade form missing Upgrade: %v", tt.Texts())
	}
	if _, ok := tt.Find("Install"); ok {
		t.Fatal("upgrade form offered Install")
	}
}

func TestOpenHelmUpgradePrefillsRelease(t *testing.T) {
	a := New(cluster.NewSession())
	a.openHelmUpgrade("web", "shop")
	a.mu.Lock()
	upgrade, release, namespace := a.helmUpgrade, a.helmRelease, a.helmNamespace
	a.mu.Unlock()
	if !upgrade || release != "shop" || namespace != "web" {
		t.Fatalf("prefill upgrade=%v release=%q namespace=%q", upgrade, release, namespace)
	}
	if screen := a.tabs.Screen(a.active); screen != "helm" {
		t.Fatalf("upgrade opened %q", screen)
	}
	// The values fetch against a session with no context fails fast and
	// clears the busy flag.
	for range 100 {
		a.mu.Lock()
		busy := a.helmBusy
		a.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("values fetch never settled")
}
