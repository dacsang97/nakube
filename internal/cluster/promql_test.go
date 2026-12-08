package cluster

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPodQueriesCPU(t *testing.T) {
	got := PodQueries(MetricCPU, "shop", []string{"web-1"}, "", time.Minute)
	want := []MetricQuery{
		{Name: "Usage", Expr: `sum(rate(container_cpu_usage_seconds_total{namespace="shop",pod=~"^(web-1)$",container!="",container!="POD",image!=""}[120s]))`},
		{Name: "Requests", Expr: `sum(kube_pod_container_resource_requests{namespace="shop",pod=~"^(web-1)$",resource="cpu"})`, Line: true},
		{Name: "Limits", Expr: `sum(kube_pod_container_resource_limits{namespace="shop",pod=~"^(web-1)$",resource="cpu"})`, Line: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d queries, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("query %d\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestPodQueriesContainer(t *testing.T) {
	got := PodQueries(MetricMemory, "shop", []string{"web-1"}, "app", time.Minute)
	if !strings.Contains(got[0].Expr, `container="app",image!=""`) {
		t.Errorf("usage ignores the container: %s", got[0].Expr)
	}
	if !strings.Contains(got[1].Expr, `container="app",resource="memory"`) {
		t.Errorf("requests ignore the container: %s", got[1].Expr)
	}
	net := PodQueries(MetricNetwork, "shop", []string{"web-1"}, "app", time.Minute)
	if strings.Contains(net[0].Expr, "container=") {
		t.Errorf("network is pod level: %s", net[0].Expr)
	}
}

func TestPodQueriesQuotesNames(t *testing.T) {
	got := PodQueries(MetricFilesystem, "a", []string{"x.y", "z"}, "", time.Minute)
	if !strings.Contains(got[0].Expr, `pod=~"^(x\\.y|z)$"`) {
		t.Errorf("pod names are not quoted: %s", got[0].Expr)
	}
	if len(got) != 3 || !got[1].Line || !got[2].Line || got[0].Line {
		t.Errorf("filesystem series: %+v", got)
	}
}

func TestPodQueriesEmpty(t *testing.T) {
	if q := PodQueries(MetricCPU, "a", nil, "", time.Minute); q != nil {
		t.Errorf("no pods must be no query, got %v", q)
	}
	if q := PodQueries("disk", "a", []string{"p"}, "", time.Minute); q != nil {
		t.Errorf("unknown tab must be no query, got %v", q)
	}
}

func TestMetricStep(t *testing.T) {
	cases := map[time.Duration]time.Duration{
		time.Minute:        time.Minute,
		time.Hour:          time.Minute,
		6 * time.Hour:      6 * time.Minute,
		24 * time.Hour:     24 * time.Minute,
		7 * 24 * time.Hour: 168 * time.Minute,
	}
	for rng, want := range cases {
		if got := MetricStep(rng); got != want {
			t.Errorf("MetricStep(%v) = %v, want %v", rng, got, want)
		}
	}
	if got := RateWindow(6 * time.Minute); got != "720s" {
		t.Errorf("RateWindow = %s", got)
	}
}

func TestNodeUsageQuery(t *testing.T) {
	cpu := NodeUsageQuery(true, []string{"a.b", "c"})
	for _, want := range []string{`rate(node_cpu_usage_seconds_total{node=~"^(a\\.b|c)$"}[300s])`, `timestamp(node_cpu_usage_seconds_total{node=~"^(a\\.b|c)$"})) < 120`} {
		if !strings.Contains(cpu, want) {
			t.Errorf("cpu query %q lacks %q", cpu, want)
		}
	}
	mem := NodeUsageQuery(false, []string{"a"})
	if !strings.HasPrefix(mem, `node_memory_working_set_bytes{node=~"^(a)$"} and `) || strings.Contains(mem, "sum") {
		t.Errorf("memory query %q", mem)
	}
	if NodeUsageQuery(true, nil) != "" {
		t.Error("no nodes must be no query")
	}
	for window, want := range map[string]time.Duration{"15m": 30 * time.Second, "1h": time.Minute, "24h": 4 * time.Minute} {
		if got, ok := OverviewStep(window); !ok || got != want {
			t.Errorf("%s step %v", window, got)
		}
	}
	if _, ok := OverviewStep("5m"); ok {
		t.Error("short windows stay local")
	}
}

func TestQueryRangeSeriesKeepsLabels(t *testing.T) {
	start := time.Unix(1000, 0)
	client := proxyClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"node":"a"},"values":[[1000,"1"],[1060,"2"]]},
			{"metric":{"node":"b"},"values":[[1060,"3"]]}]}}`))
	})
	got, err := QueryRangeSeries(context.Background(), client, PromSource{"m", "p", "9090"}, "up", start, start.Add(time.Minute), time.Minute)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].Labels["node"] != "a" || !got[0].Points[1].OK || got[1].Labels["node"] != "b" || got[1].Points[0].OK {
		t.Fatalf("series %+v", got)
	}
}

func TestNodeExporterQueryJoinsToNodes(t *testing.T) {
	cpu := NodeExporterQuery(true, []string{"a"})
	mem := NodeExporterQuery(false, []string{"a"})
	for _, q := range []string{cpu, mem} {
		if !strings.Contains(q, `group_left(node) kube_pod_info{node=~"^(a)$"}`) {
			t.Errorf("not joined to its node: %q", q)
		}
	}
	if !strings.Contains(cpu, `mode!~"idle|iowait|steal"`) || !strings.Contains(mem, "MemTotal_bytes - node_memory_MemAvailable_bytes") {
		t.Errorf("%q %q", cpu, mem)
	}
	if NodeExporterQuery(false, nil) != "" {
		t.Error("no nodes must be no query")
	}
}
