package desktop

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/overview"
)

func series(node string, values ...float64) cluster.PromSeries {
	start := time.Unix(1000, 0)
	s := cluster.PromSeries{Labels: map[string]string{"node": node}}
	for i, v := range values {
		s.Points = append(s.Points, cluster.PromPoint{At: start.Add(time.Duration(i) * time.Minute), Value: v, OK: !math.IsNaN(v)})
	}
	return s
}

func TestAssembleNodeHistory(t *testing.T) {
	start := time.Unix(1000, 0)
	end := start.Add(5 * time.Minute)
	nodes := []overview.NodeRef{{Name: "a"}, {Name: "b"}}
	nan := math.NaN()
	got, err := assembleNodeHistory([]cluster.PromSeries{
		series("a", 0, 1, nan, 1, 1, 1),
		series("b", 0, 2, 2, 2, 2, 2),
	}, nodes, start, end, time.Minute, true)
	if err != nil {
		t.Fatal(err)
	}
	var shape string
	for _, p := range got {
		switch {
		case !p.OK:
			shape += "_"
		case p.Value == 0:
			shape += "0"
		default:
			shape += "#"
		}
	}
	if shape != "0#_###" || got[1].Value != 3000 {
		t.Fatalf("shape %q, first sum %v: a hole in one node is a hole, a zero is a zero, cores become millicores", shape, got[1].Value)
	}

	// Two series for one node in a slot cannot be told apart from a double
	// count, so that slot is a gap rather than a sum.
	dup, err := assembleNodeHistory([]cluster.PromSeries{
		series("a", 1, 1, 1, 1, 1, 1), series("a", nan, nan, 1, nan, nan, nan), series("b", 1, 1, 1, 1, 1, 1),
	}, nodes, start, end, time.Minute, false)
	if err != nil || dup[2].OK {
		t.Fatalf("duplicate: %+v %v", dup, err)
	}

	// A series for a node outside the role is not this chart's business.
	if got, err := assembleNodeHistory([]cluster.PromSeries{series("a", 1, 1), series("b", 1, 1), series("z", 9, 9)}, nodes, start, start.Add(time.Minute), time.Minute, false); err != nil || got[0].Value != 2 {
		t.Fatalf("other node: %+v %v", got, err)
	}

	for name, bad := range map[string][]cluster.PromSeries{
		"no label":     {{Points: series("a", 1, 1).Points}, series("b", 1, 1)},
		"negative":     {series("a", -1, -1, -1, -1, -1, -1), series("b", 1, 1, 1, 1, 1, 1)},
		"one reading":  {series("a", 1, nan, nan, nan, nan, nan), series("b", 1, nan, nan, nan, nan, nan)},
		"half a node":  {series("a", 1, 1, 1, 1, 1, 1)},
		"empty answer": nil,
	} {
		if got, err := assembleNodeHistory(bad, nodes, start, end, time.Minute, true); err == nil {
			t.Errorf("%s: drew %+v", name, got)
		}
	}

	// A node created inside the window cannot have readings from before it,
	// plus the span its rate needs.
	young := []overview.NodeRef{{Name: "a"}, {Name: "b", Created: start.Add(2 * time.Minute)}}
	mem, err := assembleNodeHistory([]cluster.PromSeries{series("a", 1, 1, 1, 1, 1, 1), series("b", 1, 1, 1, 1, 1, 1)}, young, start, end, time.Minute, false)
	if err != nil || !mem[0].At.Equal(start.Add(4*time.Minute)) {
		t.Fatalf("a reused name inherited history: %+v %v", mem, err)
	}
}

func req(window string, nodes ...string) overview.Request {
	r := overview.Request{Role: overview.Worker, Metric: overview.CPU, Window: window}
	for _, n := range nodes {
		r.Nodes = append(r.Nodes, overview.NodeRef{Name: n})
	}
	return r
}

func promTimeline(v float64) overview.Timeline {
	return overview.Timeline{Source: "Prometheus · m/p:9090", Points: []overview.Point{{At: time.Now(), Value: v, OK: true}}}
}

func waitUntilTrue(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestOverviewHistoryFetchesOnceAndOnlyForLongWindows(t *testing.T) {
	a := isolatedApp(t)
	var calls atomic.Int32
	a.ovFetch = func(context.Context, overviewKey, overview.Request, time.Duration) overview.Timeline {
		calls.Add(1)
		return promTimeline(7)
	}
	for _, w := range []string{"1m", "5m"} {
		if got := a.overviewHistory(req(w, "a")); got.Source != "" || got.Loading {
			t.Fatalf("%s: %+v", w, got)
		}
	}
	if got := a.overviewHistory(req("1h")); got.Loading || got.Source != "" {
		t.Fatalf("no nodes: %+v", got)
	}
	if calls.Load() != 0 {
		t.Fatal("fetched for a window or a role that has no history source")
	}
	first := a.overviewHistory(req("1h", "a"))
	if !first.Loading || len(first.Points) != 0 {
		t.Fatalf("before the answer: %+v", first)
	}
	waitUntilTrue(t, "answer", func() bool { return len(a.overviewHistory(req("1h", "a")).Points) == 1 })
	for range 3 {
		a.overviewHistory(req("1h", "a"))
	}
	if calls.Load() != 1 {
		t.Fatalf("%d fetches for one chart", calls.Load())
	}
	// Another role, metric, window, or node set is another chart, and does
	// not show the last one's line under its own name.
	if got := a.overviewHistory(req("24h", "a")); len(got.Points) != 0 || !got.Loading {
		t.Fatalf("a new chart kept the old points: %+v", got)
	}
	waitUntilTrue(t, "second fetch", func() bool { return calls.Load() == 2 })
}

func TestOverviewHistoryOldAnswerLandsNowhere(t *testing.T) {
	a := isolatedApp(t)
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	var n atomic.Int32
	a.ovFetch = func(ctx context.Context, _ overviewKey, _ overview.Request, _ time.Duration) overview.Timeline {
		started <- struct{}{}
		call := n.Add(1)
		if call == 1 {
			<-release
			return promTimeline(1)
		}
		return promTimeline(2)
	}
	a.overviewHistory(req("1h", "a"))
	<-started
	// Settings → Metrics, or a context switch, resets what is known.
	a.mu.Lock()
	a.forgetMetricsLocked()
	a.mu.Unlock()
	close(release)
	a.overviewHistory(req("1h", "a"))
	<-started
	waitUntilTrue(t, "new answer", func() bool {
		got := a.overviewHistory(req("1h", "a"))
		return len(got.Points) == 1 && got.Points[0].Value == 2
	})
	time.Sleep(20 * time.Millisecond)
	if got := a.overviewHistory(req("1h", "a")); got.Points[0].Value != 2 {
		t.Fatalf("the old answer replaced the new one: %+v", got)
	}
}

func TestOverviewHistorySupersededAndHiddenFetchesAreCancelled(t *testing.T) {
	a := isolatedApp(t)
	cancelled := make(chan struct{}, 4)
	started := make(chan struct{}, 4)
	a.ovFetch = func(ctx context.Context, _ overviewKey, _ overview.Request, _ time.Duration) overview.Timeline {
		started <- struct{}{}
		<-ctx.Done()
		cancelled <- struct{}{}
		return overview.Timeline{}
	}
	a.overviewHistory(req("1h", "a"))
	<-started
	r := req("1h", "a")
	r.Metric = overview.Memory
	a.overviewHistory(r)
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("a chart that was replaced kept its fetch")
	}
	<-started
	a.releaseOverviewHistory() // the frame drew it: kept
	if a.ovHist == nil {
		t.Fatal("a drawn chart was dropped")
	}
	a.releaseOverviewHistory() // the next frame did not
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("an Overview nobody sees kept fetching")
	}
	if a.ovHist != nil {
		t.Fatal("a hidden chart was kept")
	}
}

func TestOverviewHistoryKeyFollowsOverrideAndNodes(t *testing.T) {
	a := isolatedApp(t)
	var keys []overviewKey
	a.ovFetch = func(_ context.Context, k overviewKey, _ overview.Request, _ time.Duration) overview.Timeline {
		keys = append(keys, k)
		return promTimeline(1)
	}
	a.overviewHistory(req("1h", "a"))
	waitUntilTrue(t, "first", func() bool { return len(a.overviewHistory(req("1h", "a")).Points) == 1 })
	other := req("1h", "a")
	other.Nodes[0].UID = "new-uid"
	a.overviewHistory(other)
	waitUntilTrue(t, "replacement node", func() bool { return len(a.overviewHistory(other).Points) == 1 })
	if len(keys) != 2 || keys[0] == keys[1] || !strings.Contains(keys[1].Nodes, "new-uid") {
		t.Fatalf("keys %+v", keys)
	}
}
