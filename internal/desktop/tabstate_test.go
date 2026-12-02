package desktop

import (
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dacsang97/nakube/internal/cluster"
)

// tabExtras is every per-tab field B0 added, read from App or tabBody.
type tabExtras struct {
	NSFilter                                     map[string]bool
	NSOpen                                       bool
	NSQuery                                      string
	Describe                                     *describeScreen
	LogNamespace, LogContainer, LogSelector      string
	LogPrevious, LogTimestamps                   bool
	LogSince                                     int64
	DetailKey                                    string
	DetailConfig                                 *cluster.ConfigData
	DetailSecret                                 *cluster.SecretInfo
	DetailObject                                 *unstructured.Unstructured
	DetailErr                                    string
	DetailLoading                                bool
	HelmVersion                                  string
	HelmHistory                                  []cluster.HelmRevision
	HelmDetail                                   *cluster.HelmReleaseDetail
	HelmDetailKey, HelmDetailErr, HelmChartQuery string
	HelmDetailLoading, HelmChartsLoading         bool
	HelmCharts                                   []cluster.HelmChart
	HelmChartsErr                                string
}

func extrasFromApp(a *App) tabExtras {
	return tabExtras{
		a.nsFilter, a.nsOpen, a.nsQuery, a.describe, a.logNamespace, a.logContainer, a.logSelector,
		a.logPrevious, a.logTimestamps, a.logSince,
		a.detailKey, a.detailConfig, a.detailSecret, a.detailObject, a.detailErr, a.detailLoading,
		a.helmVersion, a.helmHistory, a.helmDetail, a.helmDetailKey, a.helmDetailErr, a.helmChartQuery,
		a.helmDetailLoading, a.helmChartsLoading, a.helmCharts, a.helmChartsErr,
	}
}

func extrasFromBody(b *tabBody) tabExtras {
	return tabExtras{
		b.nsFilter, b.nsOpen, b.nsQuery, b.describe, b.logNamespace, b.logContainer, b.logSelector,
		b.logPrevious, b.logTimestamps, b.logSince,
		b.detailKey, b.detailConfig, b.detailSecret, b.detailObject, b.detailErr, b.detailLoading,
		b.helmVersion, b.helmHistory, b.helmDetail, b.helmDetailKey, b.helmDetailErr, b.helmChartQuery,
		b.helmDetailLoading, b.helmChartsLoading, b.helmCharts, b.helmChartsErr,
	}
}

func TestTabBodyRoundTripsNewFields(t *testing.T) {
	a := isolatedApp(t)
	a.nsFilter = map[string]bool{"web": true}
	a.nsOpen, a.nsQuery = true, "kube"
	a.describe = &describeScreen{Identity: cluster.Identity{Kind: "Pod", Namespace: "web", Name: "api"}, Text: "Name: api"}
	a.logNamespace, a.logContainer, a.logSelector = "web", "app", "job-name=report"
	a.logPrevious, a.logTimestamps, a.logSince = true, true, 600
	a.secretValues = map[string]string{"web/db/password": "hunter2"}
	a.detailKey = "ConfigMap/web/cfg"
	a.detailConfig = &cluster.ConfigData{Data: map[string]string{"a": "1"}}
	a.detailSecret = &cluster.SecretInfo{Type: "Opaque", Keys: []cluster.SecretKey{{Name: "password", Size: 7}}}
	a.detailObject = &unstructured.Unstructured{Object: map[string]any{"kind": "Service"}}
	a.detailErr, a.detailLoading = "forbidden", true
	a.helmVersion = "0.2.0"
	a.helmHistory = []cluster.HelmRevision{{Revision: 2}, {Revision: 1}}
	a.helmDetail = &cluster.HelmReleaseDetail{Revision: 2, Notes: "hi"}
	a.helmDetailKey, a.helmDetailErr, a.helmChartQuery = "web/shop", "boom", "redis"
	a.helmDetailLoading, a.helmChartsLoading = true, true
	a.helmCharts = []cluster.HelmChart{{Repo: "bitnami", Name: "redis"}}
	a.helmChartsErr = "repo stale"
	want := extrasFromApp(a)
	want.NSFilter = map[string]bool{"web": true}

	b := newTabBody()
	saveInto(a, b)
	if got := extrasFromBody(b); !reflect.DeepEqual(got, want) {
		t.Fatalf("saveInto lost fields:\n got %+v\nwant %+v", got, want)
	}
	// The saved filter is a copy: editing the live one must not change it.
	a.nsFilter["other"] = true
	if b.nsFilter["other"] {
		t.Fatal("tabBody shares the live namespace filter map")
	}

	other := isolatedApp(t)
	other.secretValues = map[string]string{"x/y/z": "stale"}
	loadFrom(other, b)
	if got := extrasFromApp(other); !reflect.DeepEqual(got, want) {
		t.Fatalf("loadFrom lost fields:\n got %+v\nwant %+v", got, want)
	}
	if other.secretValues != nil {
		t.Fatalf("revealed secret values followed a tab switch: %v", other.secretValues)
	}
}
