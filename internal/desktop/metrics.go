package desktop

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"
	"k8s.io/client-go/kubernetes"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/metrics"
	"github.com/dacsang97/nakube/internal/views/overview"
)

const (
	metricsEvery = 60 * time.Second // a shown block fetches again after this
	metricsKeep  = 5 * time.Minute  // an entry nobody drew is dropped after this
	metricsWait  = 20 * time.Second // one fetch, discovery and queries
)

// metricsKey is one chart: a pod's tab over a range, in one context.
type metricsKey struct {
	Context   string
	Namespace string
	Pod       string
	Tab       string
	Range     string
}

// metricsEntry is a chart's last result. busy is a fetch in flight; it is
// never started twice.
type metricsEntry struct {
	view    metrics.View
	fetched time.Time
	busy    bool
	seen    time.Time
}

// metricsBlock is the reader's choice in the open Metrics block. It starts
// over on CPU and an hour whenever another resource is chosen.
type metricsBlock struct {
	target string
	tab    string
	rng    string
	hover  int
}

// metricsShown is the last chart drawn with data, kept so a new range of
// the same pod and tab can stay on it while it loads.
type metricsShown struct {
	key  metricsKey
	view metrics.View
}

// promFound is a context's Prometheus, or why there is none. A miss is
// tried again after metricsEvery, as the stack may be installed meanwhile.
type promFound struct {
	src      cluster.PromSource
	err      error
	at       time.Time
	override string
}

// metricsFetcher runs the queries for one key. Tests replace it.
type metricsFetcher func(ctx context.Context, key metricsKey) metrics.View

// drawPodMetrics is the drawer's Metrics section for a pod: its heading
// row, with the range at the right, then the charts. With Prometheus in the
// context it is the Prometheus block: CPU, memory, network and filesystem
// over 1h to 7d, with requests and limits, fetched when its chart is
// missing or older than metricsEvery. Until one is found, or without one,
// it is the metrics-server readings this window has taken
// (drawPodUsageTrend), with a note saying why there is no Prometheus.
func (a *App) drawPodMetrics(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	b := &a.metricsUI
	contextName := a.session.Current()
	if target := contextName + "\x00" + id.Namespace + "/" + id.Name; b.target != target {
		*b = metricsBlock{target: target, tab: metrics.DefaultTab, rng: metrics.DefaultRange, hover: -1}
	}
	key := metricsKey{Context: contextName, Namespace: id.Namespace, Pod: id.Name, Tab: b.tab, Range: b.rng}
	view := a.metricsView(key, time.Now())
	if ready, why := a.promReady(contextName, view); !ready {
		a.drawPodUsageTrend(c, t, id, why)
		return
	}
	tab, rng := b.tab, b.rng
	kit.HeadingRow(c, t, "Metrics", func() { metrics.DrawRange(c, t, &b.rng) })
	metrics.Draw(c, t, view, &b.tab, &b.hover, metricsIcons())
	if b.tab != tab || b.rng != rng {
		b.hover = -1
		a.invalidate()
	}
}

// openSettingsPage shows Settings at page, as a Metrics note's "Settings"
// link does.
func (a *App) openSettingsPage(page string) {
	a.settingsPage = page
	a.openPage("settings")
	a.invalidate()
}

// promReady reports whether the context has a Prometheus to chart from: it
// was found, or view came from one. Otherwise why is the reason, "" while
// the first lookup runs. A lookup that is due again keeps the last answer
// until it has a new one, so neither view flashes the other once a minute.
func (a *App) promReady(contextName string, view metrics.View) (bool, string) {
	if view.Source != "" {
		return true, ""
	}
	a.mu.Lock()
	found, ok := a.promFound[contextName]
	a.mu.Unlock()
	switch {
	case ok && found.err == nil:
		return true, ""
	case view.Err != "":
		return false, view.Err
	case ok:
		return false, metrics.Message(found.err)
	default:
		return false, ""
	}
}

// podSample is one pod's metrics-server reading.
type podSample struct {
	At          time.Time
	CPUMilli    int64
	MemoryBytes int64
}

// podHistoryKeep is how long pod readings are kept: the longest range the
// metrics-server fallback offers.
const podHistoryKeep = time.Hour

// metricsRangeLabels and metricsRangeSpans are the metrics-server
// fallback's time ranges.
var (
	metricsRangeLabels = []string{"5m", "15m", "1h"}
	metricsRangeSpans  = []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour}
)

// notePodUsageLocked records each pod's reading and drops those older than
// podHistoryKeep. Callers hold a.mu.
func (a *App) notePodUsageLocked(usage map[string]cluster.PodUsage, now time.Time) {
	if a.podHistory == nil {
		a.podHistory = map[string][]podSample{}
	}
	for key, p := range usage {
		a.podHistory[key] = append(a.podHistory[key], podSample{At: now, CPUMilli: p.CPUMilli, MemoryBytes: p.MemoryBytes})
	}
	cut := now.Add(-podHistoryKeep)
	for key, samples := range a.podHistory {
		i := 0
		for i < len(samples) && samples[i].At.Before(cut) {
			i++
		}
		switch {
		case i == len(samples):
			delete(a.podHistory, key)
		case i > 0:
			a.podHistory[key] = append([]podSample(nil), samples[i:]...)
		}
	}
}

// drawPodUsageTrend is the Metrics section from metrics-server: the
// heading with the range, then the pod's CPU and memory over it. Readings
// that have only just begun still chart, and say so (kit.Trend). Without
// any it says why. why, when not "", is the note on Prometheus.
func (a *App) drawPodUsageTrend(c *ui.Context, t *ui.Theme, id cluster.Identity, why string) {
	end := time.Now()
	history := a.podReadings(id, end)
	var trailing func()
	if len(history) > 0 {
		trailing = func() {
			kit.RangeControl(c, t, &a.metricsRange, metricsRangeLabels, metricsRangeSpans).Label("Metrics range")
		}
	}
	kit.HeadingRow(c, t, "Metrics", trailing)
	ui.Column(c).Gap(16).MinWidth(0).Children(func() {
		if len(history) == 0 {
			ui.Column(c).Gap(4).MinWidth(0).Children(func() {
				ui.Text(c, "No metrics yet").FontSize(13).FontWeight(500)
				kit.Note(c, t, a.podMetricsReason(), "", nil)
			})
		} else {
			a.drawPodUsageCharts(c, t, history, end)
		}
		if why != "" {
			kit.Note(c, t, why, "Settings", func() { a.openSettingsPage("metrics") })
		}
	})
}

// drawPodUsageCharts charts history's CPU and memory over the chosen range
// up to end: a pod's, or a node's (drawNodeMetrics).
func (a *App) drawPodUsageCharts(c *ui.Context, t *ui.Theme, history []podSample, end time.Time) {
	i := min(max(a.metricsRange, 0), len(metricsRangeSpans)-1)
	start := end.Add(-metricsRangeSpans[i])
	colors := kit.Colors()
	for _, m := range []struct {
		name   string
		legend string
		color  ui.Color
		format func(float64) string
		value  func(podSample) float64
	}{
		{"CPU", "CPU Usage", colors.CPU, func(v float64) string { return kit.CPUText(v / 1000) }, func(s podSample) float64 { return float64(s.CPUMilli) }},
		{"Memory", "Memory", colors.Memory, overview.FormatBytes, func(s podSample) float64 { return float64(s.MemoryBytes) }},
	} {
		var samples []kit.Sample
		hi := 1.0
		for _, s := range history {
			if s.At.Before(start) {
				continue
			}
			v := m.value(s)
			samples = append(samples, kit.Sample{At: s.At, Value: v, OK: true})
			hi = max(hi, v)
		}
		if len(samples) == 0 {
			ui.Text(c, "No "+m.name+" readings in this range").FontSize(12).TextColor(t.TextMuted)
			continue
		}
		kit.Trend(c, t, m.legend, start, end, samples, hi*1.15, m.color, m.format)
	}
}

// podReadings is the pod's metrics-server readings, oldest first: its
// history, or before the first poll lands there, the latest reading as of
// now. Without either it is nil.
func (a *App) podReadings(id cluster.Identity, now time.Time) []podSample {
	key := id.Namespace + "/" + id.Name
	a.mu.Lock()
	defer a.mu.Unlock()
	if history := a.podHistory[key]; len(history) > 0 {
		return append([]podSample(nil), history...)
	}
	if latest, ok := a.podUsage[key]; ok {
		return []podSample{{At: now, CPUMilli: latest.CPUMilli, MemoryBytes: latest.MemoryBytes}}
	}
	return nil
}

// drawNodeMetrics is a node drawer's Metrics: the node's CPU and memory
// over the chosen range, from the metrics-server readings the Overview
// keeps (a.samples), or the latest one before those begin.
func (a *App) drawNodeMetrics(c *ui.Context, t *ui.Theme, name string) {
	end := time.Now()
	var history []podSample
	a.mu.Lock()
	for _, s := range a.samples {
		for _, n := range s.Nodes {
			if n.Name == name {
				history = append(history, podSample{At: s.At, CPUMilli: n.CPUMilli, MemoryBytes: n.MemoryBytes})
			}
		}
	}
	if len(history) == 0 && a.usage.Available {
		for _, n := range a.usage.Nodes {
			if n.Name == name {
				history = []podSample{{At: end, CPUMilli: n.CPUMilli, MemoryBytes: n.MemoryBytes}}
			}
		}
	}
	reason := "metrics-server has not reported this node yet."
	if a.metricsSeen && (a.usageErr != nil || !a.usage.Available) {
		reason = "metrics-server is not available in this cluster."
	}
	a.mu.Unlock()
	var trailing func()
	if len(history) > 0 {
		trailing = func() {
			kit.RangeControl(c, t, &a.metricsRange, metricsRangeLabels, metricsRangeSpans).Label("Metrics range")
		}
	}
	kit.HeadingRow(c, t, "Metrics", trailing)
	ui.Column(c).Gap(16).MinWidth(0).Children(func() {
		if len(history) == 0 {
			ui.Column(c).Gap(4).MinWidth(0).Children(func() {
				ui.Text(c, "No metrics yet").FontSize(13).FontWeight(500)
				kit.Note(c, t, reason, "", nil)
			})
			return
		}
		a.drawPodUsageCharts(c, t, history, end)
	})
}

// podMetricsReason says why a pod has no metrics-server reading.
func (a *App) podMetricsReason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case !a.metricsSeen:
		return "Waiting for the first reading from metrics-server."
	case a.usageErr != nil || !a.usage.Available:
		return "metrics-server is not installed or not reachable in this context."
	default:
		return "metrics-server has no reading for this pod yet."
	}
}

// metricsView returns what to draw for key and fetches when due. While a
// new range loads, the last chart of the same tab stays, so the block does
// not flash empty.
func (a *App) metricsView(key metricsKey, now time.Time) metrics.View {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.metricsCache == nil {
		a.metricsCache = map[metricsKey]*metricsEntry{}
	}
	for k, e := range a.metricsCache {
		if !e.busy && now.Sub(e.seen) > metricsKeep {
			delete(a.metricsCache, k)
		}
	}
	e := a.metricsCache[key]
	if e == nil {
		e = &metricsEntry{}
		a.metricsCache[key] = e
	}
	e.seen = now
	if !e.busy && (e.fetched.IsZero() || now.Sub(e.fetched) >= metricsEvery) {
		e.busy = true
		go a.runMetricsFetch(key, e)
	}
	view := e.view
	view.Tab, view.Range = key.Tab, key.Range
	if e.fetched.IsZero() {
		view.Loading = true
		last := a.metricsShown
		previous := last.key.Range
		last.key.Range = key.Range
		if previous != key.Range && last.key == key && last.view.Err == "" && hasMetricPoints(last.view.Results) {
			view.Source, view.Results = last.view.Source, last.view.Results
			view.PreviousRange = previous
		}
	} else {
		a.metricsShown = metricsShown{key: key, view: view}
	}
	return view
}

func hasMetricPoints(results []metrics.Result) bool {
	for _, series := range results {
		for _, point := range series.Points {
			if point.OK {
				return true
			}
		}
	}
	return false
}

// runMetricsFetch writes into e only while e is still the key's entry: a
// fetch begun before a forget lands nowhere, so it cannot clear a newer
// fetch's busy mark or replace its chart.
func (a *App) runMetricsFetch(key metricsKey, e *metricsEntry) {
	ctx, cancel := context.WithTimeout(context.Background(), metricsWait)
	defer cancel()
	fetch := a.metricsFetch
	if fetch == nil {
		fetch = a.fetchPodMetrics
	}
	view := fetch(ctx, key)
	a.mu.Lock()
	if a.metricsCache[key] == e {
		e.view = view
		e.fetched = time.Now()
		e.busy = false
	}
	a.mu.Unlock()
	a.invalidate()
	// Draw again once the chart is due, which fetches only if it is still
	// shown.
	time.AfterFunc(metricsEvery, a.invalidate)
}

// fetchPodMetrics finds Prometheus and runs a tab's queries side by side.
// The first failure is the block's message; no number is invented for it.
func (a *App) fetchPodMetrics(ctx context.Context, key metricsKey) metrics.View {
	cs, err := a.session.Clientset()
	if err != nil {
		return metrics.View{Err: metrics.Message(err)}
	}
	if a.session.Current() != key.Context {
		return metrics.View{Err: "Context changed."}
	}
	gen := a.metricsGeneration()
	src, err := a.promSource(ctx, cs, key.Context)
	if err != nil {
		return metrics.View{Err: metrics.Message(err)}
	}
	end := time.Now().Truncate(time.Minute)
	rng := metrics.RangeDur(key.Range)
	step := cluster.MetricStep(rng)
	start := end.Add(-rng)
	queries := cluster.PodQueries(key.Tab, key.Namespace, []string{key.Pod}, "", step)
	results := make([]metrics.Result, len(queries))
	errs := make([]error, len(queries))
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			points, err := cluster.QueryRange(ctx, cs.CoreV1().RESTClient(), src, q.Expr, start, end, step)
			results[i] = metrics.Result{Name: q.Name, Line: q.Line, Points: points}
			errs[i] = err
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err == nil {
			continue
		}
		if metrics.SourceGone(err) {
			// The service moved or lost its pods: find it again next time.
			a.evictPromSource(key.Context, gen)
		}
		return metrics.View{Source: src.String(), Err: metrics.Message(err)}
	}
	return metrics.View{Source: src.String(), Results: results}
}

// promSource is the context's Prometheus, found once and kept. A miss is
// found again after metricsEvery, and a changed override at once.
func (a *App) promSource(ctx context.Context, cs kubernetes.Interface, contextName string) (cluster.PromSource, error) {
	a.mu.Lock()
	gen := a.metricsGen
	override := a.promOverridesLocked()[contextName]
	found, ok := a.promFound[contextName]
	a.mu.Unlock()
	if ok && found.override == override && (found.err == nil || time.Since(found.at) < metricsEvery) {
		return found.src, found.err
	}
	src, err := cluster.DiscoverPrometheus(ctx, cs, override)
	a.mu.Lock()
	// A reset while the lookup ran (another context, a new override) makes
	// its answer one nobody asked for.
	if a.metricsGen == gen {
		if a.promFound == nil {
			a.promFound = map[string]promFound{}
		}
		a.promFound[contextName] = promFound{src: src, err: err, at: time.Now(), override: override}
	}
	a.mu.Unlock()
	return src, err
}

func (a *App) metricsGeneration() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.metricsGen
}

// evictPromSource drops a context's found source, as when its service went
// away, unless a reset has already replaced what the caller saw.
func (a *App) evictPromSource(contextName string, gen int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.metricsGen == gen {
		delete(a.promFound, contextName)
	}
}

// forgetMetricsLocked drops every chart and found source, as on a context
// switch or a new override. A fetch in flight lands in no entry.
func (a *App) forgetMetricsLocked() {
	a.metricsGen++
	a.dropOverviewHistoryLocked()
	a.metricsCache = map[metricsKey]*metricsEntry{}
	a.promFound = map[string]promFound{}
	a.metricsShown = metricsShown{}
}

func metricsIcons() metrics.Icons {
	return metrics.Icons{
		cluster.MetricCPU:        kit.Icon(lucide.Cpu),
		cluster.MetricMemory:     kit.Icon(lucide.MemoryStick),
		cluster.MetricNetwork:    kit.Icon(lucide.ArrowUpDown),
		cluster.MetricFilesystem: kit.Icon(lucide.HardDrive),
	}
}
