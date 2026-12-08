package overview

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestRenderFrames(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	nodes := map[string]*corev1.Node{
		"cp": node("cp", true, true, "2000m", "4Gi", "20"),
		"wk": node("wk", true, false, "8000m", "16Gi", "110"),
	}
	pods := map[string]*corev1.Pod{
		"api": pod("api", "wk", corev1.PodRunning, "500m", "1000m", "256Mi", "512Mi"),
		"web": pod("web", "wk", corev1.PodRunning, "200m", "400m", "128Mi", "256Mi"),
		"sys": pod("sys", "cp", corev1.PodPending, "100m", "200m", "64Mi", "128Mi"),
	}
	events := map[string]*corev1.Event{
		"new": warning("ns", "Pod", "api", "Failed", "secret-token was not found", now.Add(-2*time.Minute)),
	}
	latest := []cluster.NodeUsage{
		{Name: "cp", CPUMilli: 80, MemoryBytes: 200 << 20},
		{Name: "wk", CPUMilli: 700, MemoryBytes: 900 << 20},
	}
	snap := From(nodes, pods, events, cluster.Usage{Available: true, Nodes: latest}, nil, now)
	var samples []Sample
	for i := 0; i < 12; i++ {
		samples = append(samples, Sample{
			At: now.Add(-time.Duration(12-i) * time.Minute),
			Nodes: []cluster.NodeUsage{
				{Name: "wk", CPUMilli: int64(300 + i*40), MemoryBytes: int64(400+i*20) * 1024 * 1024},
				{Name: "cp", CPUMilli: 80, MemoryBytes: 200 * 1024 * 1024},
			},
		})
	}
	role, metric, window := Worker, CPU, "15m"
	assertFrame(t, false, snap, samples, &role, &metric, &window, now)
	assertFrame(t, true, snap, samples, &role, &metric, &window, now)
	empty := From(nil, nil, nil, cluster.Usage{}, nil, now)
	assertFrame(t, false, empty, nil, &role, &metric, &window, now)
}

func assertFrame(t *testing.T, dark bool, snap Snapshot, samples []Sample, role, metric, window *string, now time.Time) {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), snap, samples, "dev", role, metric, window, now, nil, nil, nil)
	}, 1280, 980)
	tt.SetDark(dark)
	for _, want := range []string{"Overview", "Usage over time", "Capacity", "Requests", "Limits", "Messages", "Worker", "CPU"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	if snap.MetricsOK {
		for _, want := range []string{"Metrics Server · local history", "Current allocatable"} {
			if !tt.HasText(want) {
				t.Errorf("missing %q in %v", want, tt.Texts())
			}
		}
	}
	if !snap.MetricsOK && !tt.HasText("metrics unavailable") {
		t.Fatal("missing metrics was drawn as a number")
	}
}

func TestRenderWaits(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	empty := From(nil, nil, nil, cluster.Usage{}, nil, now)
	role, metric, window := Worker, CPU, "15m"
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), empty, nil, "dev", &role, &metric, &window, now, nil, &Wait{Facts: true}, nil)
	}, 1280, 980)
	if tt.HasText("metrics unavailable") || tt.HasText("0/0") || tt.HasText("No issues found") {
		t.Fatalf("facts wait drew settled copy %v", tt.Texts())
	}
	for _, want := range []string{"Overview", "CPU", "Memory", "Pods", "Messages"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	if !tt.HasText("Overview") || !tt.HasText("Messages") {
		t.Fatalf("facts wait lost the chrome %v", tt.Texts())
	}
	settled := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), empty, nil, "dev", &role, &metric, &window, now, nil, &Wait{Metrics: true}, nil)
	}, 1280, 980)
	if settled.HasText("metrics unavailable") {
		t.Fatalf("metrics wait drew the missing-API copy %v", settled.Texts())
	}
}

// overviewFixture is one worker with 4 cores and 4 GiB, running pods that
// request all of it and limit 140%: 15 minutes of readings, with a hole.
func overviewFixture(now time.Time) (Snapshot, []Sample) {
	nodes := map[string]*corev1.Node{"wk": node("wk", true, false, "4000m", "4Gi", "110")}
	pods := map[string]*corev1.Pod{
		"a": pod("a", "wk", corev1.PodRunning, "2000m", "2800m", "2Gi", "2800Mi"),
		"b": pod("b", "wk", corev1.PodRunning, "2000m", "2800m", "2Gi", "2800Mi"),
	}
	use := func(milli int64) []cluster.NodeUsage {
		return []cluster.NodeUsage{{Name: "wk", CPUMilli: milli, MemoryBytes: milli << 20}}
	}
	snap := From(nodes, pods, nil, cluster.Usage{Available: true, Nodes: use(1000)}, nil, now)
	var samples []Sample
	for sec := 14 * 60; sec >= 0; sec -= 15 {
		at := now.Add(-time.Duration(sec) * time.Second)
		switch {
		case sec <= 9*60 && sec > 4*60: // metrics-server was gone for five minutes
			samples = append(samples, Sample{At: at})
		default:
			samples = append(samples, Sample{At: at, Nodes: use(1000)})
		}
	}
	return snap, samples
}

func drawOverview(snap Snapshot, samples []Sample, now time.Time, w, h int, dark bool) *ui.Tester {
	role, metric, window := Worker, CPU, "15m"
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), snap, samples, "dev", &role, &metric, &window, now, nil, nil, nil)
	}, w, h)
	tt.SetDark(dark)
	tt.Frame()
	return tt
}

func rectOf(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q in %v", label, tt.Texts())
	}
	return r
}

func TestPanelsFollowTheContentWidth(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	snap, samples := overviewFixture(now)
	for _, tc := range []struct {
		width int
		wide  bool
	}{{1280, true}, {900, true}, {899, false}, {798, false}, {480, false}} {
		for _, dark := range []bool{false, true} {
			tt := drawOverview(snap, samples, now, tc.width, 980, dark)
			trend, capacity := rectOf(t, tt, "Usage panel"), rectOf(t, tt, "Capacity panel")
			warnings := rectOf(t, tt, "Messages")
			if tc.wide {
				if trend.Y != capacity.Y || capacity.X < trend.X+trend.W {
					t.Errorf("%d: trend %v and capacity %v are not side by side", tc.width, trend, capacity)
				}
			} else if capacity.Y < trend.Y+trend.H {
				t.Errorf("%d: capacity %v does not sit under trend %v", tc.width, capacity, trend)
			}
			if warnings.Y < max(trend.Y+trend.H, capacity.Y+capacity.H)-1 {
				t.Errorf("%d: messages %v above the panels", tc.width, warnings)
			}
			for _, r := range []ui.Rect{trend, capacity} {
				if r.X < 0 || r.X+r.W > float32(tc.width)+1 {
					t.Errorf("%d: panel %v runs past the window", tc.width, r)
				}
			}
		}
	}
}

func TestCapacityRingsStateOvercommitAndKeepFiguresShort(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	snap, samples := overviewFixture(now)
	tt := drawOverview(snap, samples, now, 1280, 980, false)
	for _, want := range []string{"Limits 140%", "Limits 137%", "4.0 cores allocatable", "4.0 GiB allocatable", "25%", "5.6", "Running", "Pending", "Failed"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	for _, label := range []string{"CPU capacity", "Memory capacity", "Pods capacity"} {
		r := rectOf(t, tt, label)
		if r.W > 160 {
			t.Errorf("%s column %v is wider than its ring and legend", label, r)
		}
	}
	// Under allocatable says nothing about overcommit.
	nodes := map[string]*corev1.Node{"wk": node("wk", true, false, "4000m", "4Gi", "110")}
	calm := From(nodes, map[string]*corev1.Pod{"a": pod("a", "wk", corev1.PodRunning, "1", "2", "1Gi", "2Gi")}, nil, cluster.Usage{}, nil, now)
	tt = drawOverview(calm, nil, now, 1280, 980, false)
	if _, ok := tt.Find("CPU overcommitted"); ok || tt.HasText("Limits 50%") {
		t.Fatal("a cluster under its allocatable was called overcommitted")
	}
	if !tt.HasText("no metrics") {
		t.Fatalf("unknown usage %v", tt.Texts())
	}
}

func TestChartBreaksAtAGapAndSelectsByKeyboard(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	snap, samples := overviewFixture(now)
	tt := drawOverview(snap, samples, now, 1280, 980, false)
	plot := rectOf(t, tt, "Usage over time chart")
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1280
	ink := func(x float32) int {
		n := 0
		for y := int(plot.Y * scale); y < int((plot.Y+plot.H)*scale); y++ {
			r, g, b, _ := img.At(int(x*scale), y).RGBA()
			if near(r>>8, 0x2f) && near(g>>8, 0x6f) && near(b>>8, 0xed) {
				n++
			}
		}
		return n
	}
	// The five-minute hole lies between 0.27 and 0.60 of the window, and the
	// right axis takes a little of the plot's width.
	if got := ink(plot.X + plot.W*0.40); got != 0 {
		t.Fatalf("the line was drawn across the gap (%d px)", got)
	}
	if got := ink(plot.X + plot.W*0.10); got == 0 {
		t.Fatal("no line where there are readings")
	}
	for range 12 {
		tt.Key(0, ui.KeyTab)
		if tt.Focused("Usage over time values") {
			break
		}
	}
	if !tt.Focused("Usage over time values") {
		t.Fatal("the chart cannot be reached with Tab")
	}
	tt.Key(0, ui.KeyEnd)
	found := false
	for _, a := range tt.Announcements() {
		found = found || strings.Contains(a, "1.00 cores")
	}
	if !found {
		t.Fatalf("keyboard selection announced %v", tt.Announcements())
	}
}

func TestChartStatesAreNotZero(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	snap, _ := overviewFixture(now)
	tt := drawOverview(snap, nil, now, 1280, 980, false)
	if !tt.HasText("No samples in this range") {
		t.Fatalf("no readings drew %v", tt.Texts())
	}
	_, samples := overviewFixture(now)
	short := samples[len(samples)-8:]
	tt = drawOverview(snap, short, now, 1280, 980, false)
	if !tt.HasText("· 1\u00a0min of 15\u00a0min") {
		t.Fatalf("limited coverage not said: %v", tt.Texts())
	}
}

func TestHistorySourceReplacesLocalPoints(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	snap, samples := overviewFixture(now)
	role, metric, window := Worker, CPU, "15m"
	var asked Request
	history := func(r Request) Timeline {
		asked = r
		return Timeline{Source: "Prometheus · monitoring/prometheus:9090", Points: []Point{
			{At: now.Add(-10 * time.Minute), Value: 500, OK: true},
			{At: now.Add(-5 * time.Minute), Value: 700, OK: true},
		}}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), snap, samples, "dev", &role, &metric, &window, now, nil, nil, history)
	}, 1280, 980)
	if !tt.HasText("Prometheus · monitoring/prometheus:9090") || tt.HasText("Metrics Server · local history") {
		t.Fatalf("source %v", tt.Texts())
	}
	if asked.Role != Worker || asked.Metric != CPU || asked.Window != "15m" || len(asked.Nodes) != 1 {
		t.Fatalf("request %+v", asked)
	}
	noted := func(Request) Timeline { return Timeline{Note: "Prometheus unavailable: access denied"} }
	tt = ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), snap, samples, "dev", &role, &metric, &window, now, nil, nil, noted)
	}, 1280, 980)
	if !tt.HasText("Metrics Server · local history") || !tt.HasText("· Prometheus unavailable: access denied") {
		t.Fatalf("fallback %v", tt.Texts())
	}
}

func TestReduceKeepsTheSpike(t *testing.T) {
	start := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	var points []Point
	for i := 0; i < 5760; i++ {
		v := 100.0
		if i == 3001 {
			v = 900
		}
		points = append(points, Point{At: start.Add(time.Duration(i) * 15 * time.Second), Value: v, OK: true})
	}
	points = append(points[:2000], append([]Point{{At: points[2000].At, Value: math.NaN()}}, points[2000:]...)...)
	got := reduce(points, 120)
	if len(got) > 2*120+1 {
		t.Fatalf("kept %d points", len(got))
	}
	peak, gaps := 0.0, 0
	for _, p := range got {
		if !p.OK {
			gaps++
			continue
		}
		peak = max(peak, p.Value)
	}
	if peak != 900 || gaps != 1 {
		t.Fatalf("peak %v gaps %d", peak, gaps)
	}
}

func near(a, b uint32) bool {
	d := int(a) - int(b)
	return d > -24 && d < 24
}
