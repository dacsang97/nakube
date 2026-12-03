package cluster

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	kubefake "helm.sh/helm/v3/pkg/kube/fake"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	helmtime "helm.sh/helm/v3/pkg/time"
)

// memoryHelmSession is a Session whose Helm storage is in memory and holds
// release "shop" in namespace "ns" at revisions 1 (superseded) and 2
// (deployed).
func memoryHelmSession(t *testing.T) *Session {
	t.Helper()
	ch, err := loader.Load("testdata/charts/demo")
	if err != nil {
		t.Fatal(err)
	}
	mem := driver.NewMemory()
	mem.SetNamespace("ns")
	cfg := &action.Configuration{
		Releases:     storage.Init(mem),
		KubeClient:   &kubefake.PrintingKubeClient{Out: io.Discard},
		Capabilities: chartutil.DefaultCapabilities,
		Log:          func(string, ...any) {},
	}
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, rel := range []*release.Release{
		{
			Name: "shop", Namespace: "ns", Version: 1, Chart: ch,
			Config:   map[string]any{"note": "first"},
			Manifest: "kind: ConfigMap\nnote: first\n",
			Info:     &release.Info{Status: release.StatusSuperseded, LastDeployed: helmtime.Time{Time: base}, Description: "Install complete", Notes: "notes one"},
		},
		{
			Name: "shop", Namespace: "ns", Version: 2, Chart: ch,
			Config:   map[string]any{"note": "second"},
			Manifest: "kind: ConfigMap\nnote: second\n",
			Info:     &release.Info{Status: release.StatusDeployed, LastDeployed: helmtime.Time{Time: base.Add(time.Hour)}, Description: "Upgrade complete", Notes: "notes two"},
		},
	} {
		if err := cfg.Releases.Create(rel); err != nil {
			t.Fatal(err)
		}
	}
	return &Session{helmConfigFor: func(string) (*action.Configuration, error) { return cfg, nil }}
}

func failOnHelmWrite(t *testing.T) {
	t.Helper()
	prev := helmMutate
	helmMutate = func(HelmRequest) error {
		t.Error("a dry run invoked the Helm write path")
		return nil
	}
	t.Cleanup(func() { helmMutate = prev })
}

func TestHelmHistoryNewestFirst(t *testing.T) {
	s := memoryHelmSession(t)
	revs, err := s.HelmHistory(context.Background(), "ns", "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 || revs[0].Revision != 2 || revs[1].Revision != 1 {
		t.Fatalf("revisions = %+v", revs)
	}
	if revs[0].Status != "deployed" || revs[0].Chart != "demo-0.1.0" || revs[0].AppVersion != "1.0" || revs[0].Description != "Upgrade complete" || revs[0].Updated.IsZero() {
		t.Fatalf("latest = %+v", revs[0])
	}
}

func TestHelmGetLatestAndRevision(t *testing.T) {
	s := memoryHelmSession(t)
	latest, err := s.HelmGet(context.Background(), "ns", "shop", 0)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Revision != 2 || latest.Notes != "notes two" || !strings.Contains(latest.Manifest, "second") || !strings.Contains(latest.Values, "note: second") || latest.ChartVersion != "0.1.0" {
		t.Fatalf("latest = %+v", latest)
	}
	first, err := s.HelmGet(context.Background(), "ns", "shop", 1)
	if err != nil {
		t.Fatal(err)
	}
	if first.Revision != 1 || first.Status != "superseded" || !strings.Contains(first.Values, "first") {
		t.Fatalf("revision 1 = %+v", first)
	}
	if _, err := s.HelmGet(context.Background(), "ns", "shop", -1); err == nil {
		t.Fatal("a negative revision was accepted")
	}
}

func TestHelmUpgradeEmptyChartReusesDeployedChart(t *testing.T) {
	failOnHelmWrite(t)
	s := memoryHelmSession(t)
	res, err := s.HelmUpgrade(context.Background(), HelmRequest{Release: "shop", Namespace: "ns", Values: "note: third\n", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || !strings.Contains(res.Manifest, "third") || !strings.Contains(res.Manifest, "name: shop") {
		t.Fatalf("manifest = %+v", res)
	}
}

func TestHelmUpgradeEmptyChartWithoutContext(t *testing.T) {
	failOnHelmWrite(t)
	_, err := NewSession().HelmUpgrade(context.Background(), HelmRequest{Release: "shop", Namespace: "ns", DryRun: true})
	if !errors.Is(err, ErrNoContext) {
		t.Fatalf("err = %v, want ErrNoContext", err)
	}
}

func TestHelmUpgradeVersionNeedsChart(t *testing.T) {
	failOnHelmWrite(t)
	s := memoryHelmSession(t)
	if _, err := s.HelmUpgrade(context.Background(), HelmRequest{Release: "shop", Namespace: "ns", Version: "0.2.0", DryRun: true}); err == nil {
		t.Fatal("a version without a chart was accepted")
	}
}

func TestLoadChartRefusesOCI(t *testing.T) {
	if _, err := loadChart("oci://registry.example.com/charts/demo", ""); err == nil || !strings.Contains(err.Error(), "OCI") {
		t.Fatalf("err = %v", err)
	}
}
