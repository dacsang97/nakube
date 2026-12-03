package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

// TestClosingSettingsRestoresSidebarForDetailTab reproduces the audit's
// steps: a YAML editor tab in front, Settings opened from the rail, then
// the rail's Settings clicked again. The YAML tab comes back, and the
// router, which the sidebar and the rail read, is on the tab's page, not
// on /settings: the catalog menu shows, not the Settings menu.
func TestClosingSettingsRestoresSidebarForDetailTab(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.openPage("pods")
	a.openYAML(cluster.Identity{Kind: "ConfigMap", Namespace: "shop", Name: "cfg"})
	yamlTab := a.activeTab()
	tt := ui.NewTester(a.view, 1280, 800)

	a.togglePage("/settings")
	tt.Frame()
	if got := screenID(a.router.Path()); got != "settings" || tt.HasText("Workloads") {
		t.Fatalf("settings did not open: router %q, texts %v", got, tt.Texts())
	}

	a.togglePage("/settings")
	tt.Frame()
	if a.activeTab() != yamlTab {
		t.Fatalf("front tab %q, want the YAML tab %q", a.activeTab(), yamlTab)
	}
	if got := screenID(a.router.Path()); got != "pods" {
		t.Fatalf("router on %q after closing Settings, want the YAML tab's page pods", got)
	}
	if !tt.HasText("Workloads") {
		t.Fatalf("sidebar still shows the Settings menu: %v", tt.Texts())
	}
}

// TestDedupePropsKeepsOneRowPerField pins the drawer's Properties de-dup
// for the kinds the audit found doubled.
func TestDedupePropsKeepsOneRowPerField(t *testing.T) {
	keys := func(props []kit.Prop) []string {
		out := make([]string, len(props))
		for i, p := range props {
			out[i] = p.Key + "=" + p.Value
		}
		return out
	}
	for _, tc := range []struct {
		name string
		in   []kit.Prop
		want []string
	}{
		{
			name: "Service",
			in: []kit.Prop{
				{Key: "Created", Value: "1d ago"},
				{Key: "Name", Value: "demo-web"},
				{Key: "Type", Value: "ClusterIP"},
				{Key: "Cluster-IP", Value: "10.0.0.1"},
				{Key: "External-IP", Value: "<none>"},
				{Key: "Port(s)", Value: "80/TCP"},
				{Key: "Type", Value: "ClusterIP"},
				{Key: "Cluster IP", Value: "10.0.0.1"},
				{Key: "External IPs", Value: "1.2.3.4"},
				{Key: "Selector", Value: "app=web"},
			},
			want: []string{"Created=1d ago", "Name=demo-web", "Type=ClusterIP", "Cluster-IP=10.0.0.1", "External-IP=1.2.3.4", "Port(s)=80/TCP", "Selector=app=web"},
		},
		{
			name: "Secret",
			in:   []kit.Prop{{Key: "Name", Value: "tls"}, {Key: "Type", Value: "kubernetes.io/tls"}, {Key: "type", Value: "kubernetes.io/tls"}},
			want: []string{"Name=tls", "Type=kubernetes.io/tls"},
		},
		{
			name: "CRD",
			in:   []kit.Prop{{Key: "Created", Value: "1d ago (2026-12-01 15:56)"}, {Key: "Name", Value: "addons.k3s.cattle.io"}, {Key: "Created At", Value: "2026-12-01T08:56:04Z"}},
			want: []string{"Created=1d ago (2026-12-01 15:56)", "Name=addons.k3s.cattle.io"},
		},
	} {
		got := keys(dedupeProps(tc.in))
		if len(got) != len(tc.want) {
			t.Fatalf("%s: %v, want %v", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}
