package desktop

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/metrics"
	"github.com/dacsang97/nakube/internal/views/overview"
)

// errNoNodeHistory means Prometheus answered, but not with enough readings
// from every node of the role to draw a line.
var errNoNodeHistory = errors.New("fewer than two readings from every node")

// errNodeLabel means a series has no node label, or one for a node the role
// does not have: the query does not mean here what it means elsewhere.
var errNodeLabel = errors.New("no usable node label for this cluster")

// overviewKey is the one chart the Overview shows. The generation moves
// whenever the context, a watch, or Settings → Metrics resets what is
// known about a source, so an answer to an older question cannot land.
type overviewKey struct {
	Context  string
	Gen      int
	Override string
	Role     string
	Metric   string
	Window   string
	Nodes    string
}

// overviewEntry is the shown chart's last answer. busy is a fetch in
// flight; there is never more than one.
type overviewEntry struct {
	key     overviewKey
	view    overview.Timeline
	fetched time.Time
	busy    bool
	cancel  context.CancelFunc
}

// overviewFetcher answers one key from a source. Tests replace it.
type overviewFetcher func(ctx context.Context, key overviewKey, req overview.Request, step time.Duration) overview.Timeline

// overviewHistory is the Overview's history source: Prometheus through the
// service proxy for 15m, 1h, and 24h, fetched when the chart is missing or
// older than metricsEvery. It answers from the cache and never waits. A
// window the readings kept here already cover has none.
func (a *App) overviewHistory(req overview.Request) overview.Timeline {
	step, supported := cluster.OverviewStep(req.Window)
	contextName := a.session.Current()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ovShown = true
	if !supported || len(req.Nodes) == 0 {
		a.dropOverviewHistoryLocked()
		return overview.Timeline{}
	}
	var nodes strings.Builder
	for _, n := range req.Nodes {
		nodes.WriteString(n.Name + "\x00" + n.UID + "\x00" + n.Created.UTC().Format(time.RFC3339) + "\x01")
	}
	key := overviewKey{
		Context: contextName, Gen: a.metricsGen, Override: a.promOverridesLocked()[contextName],
		Role: req.Role, Metric: req.Metric, Window: req.Window, Nodes: nodes.String(),
	}
	e := a.ovHist
	if e == nil || e.key != key {
		a.dropOverviewHistoryLocked()
		e = &overviewEntry{key: key}
		a.ovHist = e
	}
	if !e.busy && (e.fetched.IsZero() || time.Since(e.fetched) >= metricsEvery) {
		e.busy = true
		ctx, cancel := context.WithTimeout(context.Background(), metricsWait)
		e.cancel = cancel
		go a.runOverviewFetch(ctx, e, req, step)
	}
	view := e.view
	view.Loading = view.Loading || e.fetched.IsZero()
	return view
}

func (a *App) runOverviewFetch(ctx context.Context, e *overviewEntry, req overview.Request, step time.Duration) {
	fetch := a.ovFetch
	if fetch == nil {
		fetch = a.fetchOverviewHistory
	}
	view := fetch(ctx, e.key, req, step)
	view.Loading = false
	a.mu.Lock()
	current := a.ovHist == e
	if current {
		e.view, e.fetched, e.busy = view, time.Now(), false
	}
	a.mu.Unlock()
	e.cancel()
	if current {
		a.invalidate()
		time.AfterFunc(metricsEvery, a.invalidate)
	}
}

// dropOverviewHistoryLocked forgets the chart and cancels its fetch, so a
// late answer lands nowhere.
func (a *App) dropOverviewHistoryLocked() {
	if a.ovHist != nil && a.ovHist.cancel != nil {
		a.ovHist.cancel()
	}
	a.ovHist = nil
}

// releaseOverviewHistory runs after a frame: an Overview chart that frame
// did not draw is no longer wanted.
func (a *App) releaseOverviewHistory() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.ovShown {
		a.dropOverviewHistoryLocked()
	}
	a.ovShown = false
}

// fetchOverviewHistory runs the node query for one key. The first failure
// is the chart's note, so the reader sees why the readings kept here are
// shown instead.
func (a *App) fetchOverviewHistory(ctx context.Context, key overviewKey, req overview.Request, step time.Duration) overview.Timeline {
	note := func(err error) overview.Timeline {
		if errors.Is(err, errNoNodeHistory) || errors.Is(err, errNodeLabel) {
			return overview.Timeline{Note: "Prometheus: " + err.Error()}
		}
		return overview.Timeline{Note: metrics.Message(err)}
	}
	cs, err := a.session.ClientsetForContext(key.Context)
	if err != nil {
		return note(err)
	}
	src, err := a.promSource(ctx, cs, key.Context)
	if err != nil {
		return note(err)
	}
	names := make([]string, len(req.Nodes))
	for i, n := range req.Nodes {
		names[i] = n.Name
	}
	cpu := req.Metric == overview.CPU
	end := time.Now().Truncate(step)
	start := end.Add(-overview.WindowBy(req.Window).Dur)
	// The kubelet's own resource metrics first; node-exporter, which the
	// common stacks run, when they are not there or do not cover every node.
	var points []overview.Point
	var firstErr error
	for i, q := range []string{cluster.NodeUsageQuery(cpu, names), cluster.NodeExporterQuery(cpu, names)} {
		series, err := cluster.QueryRangeSeries(ctx, cs.CoreV1().RESTClient(), src, q, start, end, step)
		if err == nil {
			points, err = assembleNodeHistory(series, req.Nodes, start, end, step, cpu)
		}
		if err == nil {
			if i == 1 {
				return overview.Timeline{Source: "Prometheus · " + src.String() + " · node-exporter", Points: points}
			}
			return overview.Timeline{Source: "Prometheus · " + src.String(), Points: points}
		}
		if metrics.SourceGone(err) {
			a.evictPromSource(key.Context, key.Gen)
			return note(err)
		}
		if firstErr == nil || errors.Is(firstErr, errNoNodeHistory) {
			firstErr = err
		}
	}
	return note(firstErr)
}

// assembleNodeHistory totals a node query over exactly the role's nodes. A
// slot is a point only when every node has one finite, non-negative
// reading there from one series, and the readings are not from before the
// newest of the nodes existed (a rate or a fresh sample could still be a
// node that had its name earlier). Anything else is a gap. A series
// with no node label voids the answer, and one for a node outside the role is ignored: the
// query is not what this source means by it. CPU comes back in millicores.
func assembleNodeHistory(series []cluster.PromSeries, nodes []overview.NodeRef, start, end time.Time, step time.Duration, cpu bool) ([]overview.Point, error) {
	n := int(end.Sub(start)/step) + 1
	type slot struct {
		count int
		value float64
	}
	by := make(map[string][]slot, len(nodes))
	for _, node := range nodes {
		by[node.Name] = make([]slot, n)
	}
	for _, s := range series {
		name := s.Labels["node"]
		if name == "" {
			return nil, errNodeLabel
		}
		slots, ok := by[name]
		if !ok {
			continue
		}
		for i, p := range s.Points {
			if i >= n || !p.OK || p.Value < 0 || math.IsNaN(p.Value) || math.IsInf(p.Value, 0) {
				continue
			}
			slots[i].count++
			slots[i].value += p.Value
		}
	}
	var floor time.Time
	for _, node := range nodes {
		if node.Created.After(floor) {
			floor = node.Created
		}
	}
	if cpu {
		floor = floor.Add(cluster.NodeRateWindow)
	} else {
		floor = floor.Add(cluster.NodeFreshness)
	}
	var out []overview.Point
	valid := 0
	for i := 0; i < n; i++ {
		at := start.Add(time.Duration(i) * step)
		sum, ok := 0.0, !at.Before(floor)
		for _, slots := range by {
			if slots[i].count != 1 {
				ok = false
				break
			}
			sum += slots[i].value
		}
		switch {
		case ok:
			if cpu {
				sum *= 1000
			}
			out = append(out, overview.Point{At: at, Value: sum, OK: true})
			valid++
		case len(out) > 0 && out[len(out)-1].OK:
			out = append(out, overview.Point{At: at, Value: math.NaN()})
		}
	}
	for len(out) > 0 && !out[len(out)-1].OK {
		out = out[:len(out)-1]
	}
	if valid < 2 {
		return nil, errNoNodeHistory
	}
	return out, nil
}
