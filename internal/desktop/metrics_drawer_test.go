package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/metrics"
)

// withoutPrometheus makes the drawer's Metrics the metrics-server view:
// the context's Prometheus lookup failed with err, and no fetch reaches a
// cluster.
func withoutPrometheus(a *App, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.metricsFetch = func(context.Context, metricsKey) metrics.View { return metrics.View{} }
	a.forgetMetricsLocked()
	a.promFound[a.session.Current()] = promFound{err: err, at: time.Now()}
}

// podReadingsAt replaces the drawn pod's history with readings ago before
// now, oldest first.
func podReadingsAt(a *App, now time.Time, ago ...time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.podHistory = nil
	for _, d := range ago {
		a.notePodUsageLocked(a.podUsage, now.Add(-d))
	}
}

func collectingNotes(texts []string) []string {
	var out []string
	for _, s := range texts {
		if strings.HasPrefix(s, "Collecting metrics") {
			out = append(out, s)
		}
	}
	return out
}

// checkHeadingRow asserts the range control sits on the Metrics heading's
// row at its right end, compact, with the drawer's inset beside it.
func checkHeadingRow(t *testing.T, tt *ui.Tester, width float32) ui.Rect {
	t.Helper()
	heading := mustFind(t, tt, "Metrics")
	rng := mustFind(t, tt, "Metrics range")
	content := mustFind(t, tt, "Detail content")
	if d := (rng.Y + rng.H/2) - (heading.Y + heading.H/2); d < -2 || d > 2 {
		t.Fatalf("range %+v is not on the heading's row %+v", rng, heading)
	}
	if rng.H != kit.RangeControlHeight || rng.W > 200 {
		t.Fatalf("range %+v is not compact (≤200 wide, %d high)", rng, kit.RangeControlHeight)
	}
	right := content.X + content.W - kit.SectionPadding(detailDensity(width))
	if rng.X+rng.W < right-2 || rng.X+rng.W > right+1 || rng.X < heading.X+60 {
		t.Fatalf("range %+v is not at the row's right end %v beside the heading %+v", rng, right, heading)
	}
	return rng
}

// The range sits at the right end of the Metrics heading's row, as Lens's
// does, at the widest and the narrowest drawer, and each chart is a
// compact 100–120 high.
func TestPodMetricsRangeOnHeadingRow(t *testing.T) {
	for _, width := range []float32{560, 300} {
		a, tt := podDetailApp(t, width, 1400, 1100)
		withoutPrometheus(a, cluster.ErrPromNotFound)
		podReadingsAt(a, time.Now(), 30*time.Second, 0)
		tt.Frame()
		checkHeadingRow(t, tt, width)
		for _, chart := range []string{"CPU Usage chart", "Memory chart"} {
			if r := mustFind(t, tt, chart); r.H < 100 || r.H > 120 {
				t.Fatalf("%dpx drawer: %s is %v high, want 100–120", int(width), chart, r.H)
			}
		}
	}
}

// Two readings half a minute apart in a 5-minute window chart, and the
// plots say they are still collecting; once the readings cover a fifth of
// the window the note goes. Choosing 1h passes the hour to the charts,
// which the readings cover too little of again.
func TestPodMetricsCollectingUntilCovered(t *testing.T) {
	a, tt := podDetailApp(t, 560, 1400, 1100)
	withoutPrometheus(a, cluster.ErrPromNotFound)
	now := time.Now()
	podReadingsAt(a, now, 30*time.Second, 0)
	tt.Frame()
	texts := drawerTexts(t, tt)
	notes := collectingNotes(texts)
	if len(notes) != 2 || !strings.HasSuffix(notes[0], " of 5\u00a0min") {
		t.Fatalf("collecting notes = %q, want one per chart over 5 min: %v", notes, texts)
	}
	if !slices.Contains(texts, "9 mCPU") || !slices.Contains(texts, "50.0 Mi") {
		t.Fatalf("legends lost the latest values: %v", texts)
	}
	podReadingsAt(a, now, 90*time.Second, 60*time.Second, 30*time.Second, 0)
	tt.Frame()
	if notes := collectingNotes(drawerTexts(t, tt)); len(notes) != 0 {
		t.Fatalf("a fifth of the window covered still says %q", notes)
	}
	// The last segment is 1h.
	rng := mustFind(t, tt, "Metrics range")
	tt.ClickAt(rng.X+rng.W-12, rng.Y+rng.H/2)
	if a.metricsRange != 2 {
		t.Fatalf("metricsRange = %d after clicking 1h", a.metricsRange)
	}
	notes = collectingNotes(drawerTexts(t, tt))
	if len(notes) != 2 || !strings.HasSuffix(notes[0], " of 1\u00a0h") {
		t.Fatalf("the charts did not take the hour: %q", notes)
	}
}

// Without Prometheus the drawer says so once, under both charts, and its
// "Settings" opens Settings at Metrics.
func TestPodMetricsPrometheusNoteOnceOpensSettings(t *testing.T) {
	a, tt := podDetailApp(t, 560, 1400, 1100)
	withoutPrometheus(a, cluster.ErrPromNotFound)
	podReadingsAt(a, time.Now(), 30*time.Second, 0)
	tt.Frame()
	n := 0
	for _, s := range drawerTexts(t, tt) {
		n += strings.Count(s, "Prometheus not found")
	}
	if n != 1 {
		t.Fatalf("Prometheus note shown %d times: %v", n, drawerTexts(t, tt))
	}
	if err := tt.Click("Open Settings"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage != "metrics" || a.tabs.Screen(a.active) != "settings" {
		t.Fatalf("Settings link opened page %q on screen %q", a.settingsPage, a.tabs.Screen(a.active))
	}
}

// With Prometheus the block's range takes the same place on the heading
// row, and choosing a range there changes what the block fetches.
func TestPodMetricsPrometheusRangeOnHeadingRow(t *testing.T) {
	a, tt := podDetailApp(t, 560, 1400, 1100)
	a.mu.Lock()
	a.metricsFetch = func(_ context.Context, key metricsKey) metrics.View { return ready("Usage") }
	a.forgetMetricsLocked()
	a.promFound[a.session.Current()] = promFound{at: time.Now()}
	a.mu.Unlock()
	tt.Frame()
	settle(t, a, metricsKey{Context: a.session.Current(), Namespace: "prod", Pod: "web-abc-1", Tab: metrics.DefaultTab, Range: metrics.DefaultRange})
	tt.Frame()
	rng := checkHeadingRow(t, tt, 560)
	if tt.HasText("Prometheus not found. Set its service in ") {
		t.Fatal("the no-Prometheus note shows with Prometheus")
	}
	// The last segment is 7d.
	tt.ClickAt(rng.X+rng.W-12, rng.Y+rng.H/2)
	if a.metricsUI.rng != "7d" {
		t.Fatalf("range = %q after clicking 7d", a.metricsUI.rng)
	}
}

// Without any reading the section says so and why, with no range to
// choose.
func TestPodMetricsNoReadingsSaysWhy(t *testing.T) {
	a, tt := podDetailApp(t, 560, 1400, 1100)
	withoutPrometheus(a, cluster.ErrPromNotFound)
	a.mu.Lock()
	a.podUsage, a.podHistory = nil, nil
	a.mu.Unlock()
	tt.Frame()
	texts := drawerTexts(t, tt)
	if !slices.Contains(texts, "No metrics yet") || !slices.Contains(texts, "Waiting for the first reading from metrics-server.") {
		t.Fatalf("no empty state: %v", texts)
	}
	if _, ok := tt.Find("Metrics range"); ok {
		t.Fatal("a range to choose with nothing to chart")
	}
	a.mu.Lock()
	a.metricsSeen, a.usageErr = true, errors.New("the server could not find the requested resource")
	a.mu.Unlock()
	tt.Frame()
	if !tt.HasText("metrics-server is not installed or not reachable in this context.") {
		t.Fatalf("no reason for an unreachable metrics-server: %v", drawerTexts(t, tt))
	}
}
