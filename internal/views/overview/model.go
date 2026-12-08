package overview

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/component-helpers/resource"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

const (
	Worker = "worker"
	Master = "master"
	CPU    = "cpu"
	Memory = "memory"
)

// Window is one pill in the time control. Samples outside it are not drawn.
type Window struct {
	Label string
	Dur   time.Duration
}

// Windows are the time ranges, plus a day for a cluster that has been open.
func Windows() []Window {
	return []Window{
		{"1m", time.Minute},
		{"5m", 5 * time.Minute},
		{"15m", 15 * time.Minute},
		{"1h", time.Hour},
		{"24h", 24 * time.Hour},
	}
}

// WindowBy returns the named window, or 15m when the name is unknown.
func WindowBy(label string) Window {
	for _, w := range Windows() {
		if w.Label == label {
			return w
		}
	}
	return Windows()[2]
}

// Sample is one metrics-server observation. Nodes are the API's list, copied.
type Sample struct {
	At    time.Time
	Nodes []cluster.NodeUsage
}

// Trim drops samples older than the longest window, plus a little slack.
func Trim(samples []Sample, now time.Time) []Sample {
	cut := now.Add(-25 * time.Hour)
	i := 0
	for i < len(samples) && samples[i].At.Before(cut) {
		i++
	}
	if i == 0 {
		return samples
	}
	return append([]Sample(nil), samples[i:]...)
}

// Snapshot is the cluster-wide reading the phone and the screen share.
// CPU and Memory are never an invented figure.
type Snapshot struct {
	NodesReady  int
	NodesTotal  int
	PodsRunning int
	PodsTotal   int
	Warnings    int
	CPU         string
	Memory      string
	MetricsOK   bool
	NotReady    []string
	// Cordoned names the nodes with spec.unschedulable, sorted.
	Cordoned []string
	Nodes    []nodeFact
	Pods     []podFact
	Events   []Event
	// Usage is the latest per-node metrics-server response, only while the
	// latest poll succeeded.
	Usage []cluster.NodeUsage
	// UnassignedPending counts Pending pods no node has taken yet, which
	// belong to no node role.
	UnassignedPending int
}

// Event is one warning, newest first when listed.
type Event struct {
	When    time.Time
	Object  string
	Reason  string
	Message string
}

func (s Snapshot) NodesText() string {
	return fmt.Sprintf("%d/%d", s.NodesReady, s.NodesTotal)
}

func (s Snapshot) PodsText() string {
	return fmt.Sprintf("%d/%d", s.PodsRunning, s.PodsTotal)
}

func (s Snapshot) WarningsText() string {
	return fmt.Sprintf("%d", s.Warnings)
}

type nodeFact struct {
	Name             string
	UID              types.UID
	Created          time.Time
	Master           bool
	Ready            bool
	CPUAlloc, CPUCap int64
	MemAlloc, MemCap int64
	PodAlloc, PodCap int64
}

type podFact struct {
	Node                 string
	Phase                corev1.PodPhase
	CPURequest, CPULimit int64
	MemRequest, MemLimit int64
}

// From counts nodes, pods, and warnings. A missing metrics API leaves CPU
// and Memory as "metrics unavailable" and does not store a usage number.
func From(nodes map[string]*corev1.Node, pods map[string]*corev1.Pod, events map[string]*corev1.Event, usage cluster.Usage, usageErr error, now time.Time) Snapshot {
	s := Snapshot{
		CPU:       metricsText(usageErr, usage.Available, formatMilli(usage.CPUMilli)),
		Memory:    metricsText(usageErr, usage.Available, formatBytes(usage.MemoryBytes)),
		MetricsOK: usage.Available && usageErr == nil,
	}
	if s.MetricsOK {
		s.Usage = append([]cluster.NodeUsage(nil), usage.Nodes...)
	}
	var notReady []string
	for _, n := range nodes {
		if n == nil {
			continue
		}
		s.NodesTotal++
		fact := nodeFact{
			Name:     n.Name,
			UID:      n.UID,
			Created:  n.CreationTimestamp.Time,
			Master:   masterNode(n),
			Ready:    cluster.NodeReady(n),
			CPUAlloc: n.Status.Allocatable.Cpu().MilliValue(),
			CPUCap:   n.Status.Capacity.Cpu().MilliValue(),
			MemAlloc: n.Status.Allocatable.Memory().Value(),
			MemCap:   n.Status.Capacity.Memory().Value(),
			PodAlloc: n.Status.Allocatable.Pods().Value(),
			PodCap:   n.Status.Capacity.Pods().Value(),
		}
		s.Nodes = append(s.Nodes, fact)
		if n.Spec.Unschedulable {
			s.Cordoned = append(s.Cordoned, n.Name)
		}
		if fact.Ready {
			s.NodesReady++
			continue
		}
		notReady = append(notReady, n.Name)
	}
	sort.Strings(notReady)
	sort.Strings(s.Cordoned)
	s.NotReady = notReady
	sort.Slice(s.Nodes, func(i, j int) bool { return s.Nodes[i].Name < s.Nodes[j].Name })
	for _, p := range pods {
		if p == nil {
			continue
		}
		s.PodsTotal++
		if p.Status.Phase == corev1.PodRunning {
			s.PodsRunning++
		}
		if p.Spec.NodeName == "" && p.Status.Phase == corev1.PodPending {
			s.UnassignedPending++
		}
		reqCPU, limCPU, reqMem, limMem := podResources(p)
		s.Pods = append(s.Pods, podFact{
			Node:       p.Spec.NodeName,
			Phase:      p.Status.Phase,
			CPURequest: reqCPU,
			CPULimit:   limCPU,
			MemRequest: reqMem,
			MemLimit:   limMem,
		})
	}
	var evs []Event
	for _, e := range events {
		if e == nil || !cluster.EventWarning(e) {
			continue
		}
		s.Warnings++
		evs = append(evs, Event{
			When:    eventWhen(e),
			Object:  eventObject(e),
			Reason:  e.Reason,
			Message: trim(e.Message, 160),
		})
	}
	sort.Slice(evs, func(i, j int) bool {
		if evs[i].When.Equal(evs[j].When) {
			return evs[i].Object < evs[j].Object
		}
		return evs[i].When.After(evs[j].When)
	})
	if len(evs) > 8 {
		evs = evs[:8]
	}
	s.Events = evs
	return s
}

// PollInterval is how often the desktop reads metrics-server. A stretch of
// history longer than two polls without a reading is a gap, not a line.
const PollInterval = 15 * time.Second

// SourceLocal names history kept by this app from metrics-server readings.
const SourceLocal = "Metrics Server · local history"

// Point is one reading of a history. OK false is a gap, not a measured zero.
type Point struct {
	At    time.Time
	Value float64
	OK    bool
}

// Series is usage, requests, and limits against allocatable and capacity.
// UsageOK is false unless every node of the role reported in the latest
// poll: Reporting of Expected says how many did. Requests and limits come
// from the specs of the pods bound to those nodes.
type Series struct {
	Usage, Requests, Limits float64
	Allocatable, Capacity   float64
	UsageOK                 bool
	OverLimit               bool
	Reporting, Expected     int
}

// NodeRef identifies one node of the selected role.
type NodeRef struct {
	Name    string
	UID     string
	Created time.Time
}

// Timeline is what the usage chart draws: timestamped points over
// Start..End from one source. A Note says why the source is not the one
// asked for. Loading means a better source is still being fetched.
type Timeline struct {
	Start, End time.Time
	Points     []Point
	Source     string
	Note       string
	Loading    bool
}

// Presented is what the screen draws for one role, metric, and window.
type Presented struct {
	Role       string
	Metric     string
	Window     Window
	HasMaster  bool
	HasWorker  bool
	Nodes      []NodeRef
	CPU        Series
	Memory     Series
	Pods       Series
	Running    int
	Pending    int
	Failed     int
	Unassigned int
	Timeline   Timeline
	Events     []Event
	Start, End time.Time
	MetricsOK  bool
}

// Present filters the snapshot to one node role and one time window.
// Current readings come from the latest poll, so the window never changes
// them; only the timeline follows the window. It does not invent a usage
// point for a poll that had none.
func Present(s Snapshot, role, metric, window string, samples []Sample, now time.Time) Presented {
	if role != Master {
		role = Worker
	}
	if metric != Memory {
		metric = CPU
	}
	w := WindowBy(window)
	hasMaster, hasWorker := false, false
	names := map[string]bool{}
	var refs []NodeRef
	var cpu, mem, pods Series
	for _, n := range s.Nodes {
		if n.Master {
			hasMaster = true
		} else {
			hasWorker = true
		}
		if n.Master != (role == Master) {
			continue
		}
		names[n.Name] = true
		refs = append(refs, NodeRef{Name: n.Name, UID: string(n.UID), Created: n.Created})
		cpu.Allocatable += float64(n.CPUAlloc)
		cpu.Capacity += float64(n.CPUCap)
		mem.Allocatable += float64(n.MemAlloc)
		mem.Capacity += float64(n.MemCap)
		pods.Allocatable += float64(n.PodAlloc)
		pods.Capacity += float64(n.PodCap)
	}
	var running, pending, failed int
	for _, p := range s.Pods {
		if p.Node == "" || !names[p.Node] {
			continue
		}
		switch p.Phase {
		case corev1.PodFailed:
			failed++
			continue
		case corev1.PodSucceeded:
			continue
		case corev1.PodRunning:
			running++
		case corev1.PodPending:
			pending++
		}
		cpu.Requests += float64(p.CPURequest)
		cpu.Limits += float64(p.CPULimit)
		mem.Requests += float64(p.MemRequest)
		mem.Limits += float64(p.MemLimit)
		pods.Usage++
	}
	pods.UsageOK = len(names) > 0
	pods.Requests = pods.Usage
	pods.Expected = len(names)
	pods.Reporting = len(names)
	cpu.OverLimit = cpu.Allocatable > 0 && cpu.Limits > cpu.Allocatable
	mem.OverLimit = mem.Allocatable > 0 && mem.Limits > mem.Allocatable
	cpu.Expected, mem.Expected = len(names), len(names)
	if s.MetricsOK {
		cpu.Usage, mem.Usage, cpu.Reporting = latestUsage(s.Usage, names)
		mem.Reporting = cpu.Reporting
		complete := len(names) > 0 && cpu.Reporting == len(names)
		cpu.UsageOK, mem.UsageOK = complete, complete
		if !complete {
			cpu.Usage, mem.Usage = 0, 0
		}
	}
	start := now.Add(-w.Dur)
	return Presented{
		Role: role, Metric: metric, Window: w,
		HasMaster: hasMaster, HasWorker: hasWorker,
		Nodes: refs,
		CPU:   cpu, Memory: mem, Pods: pods,
		Running: running, Pending: pending, Failed: failed, Unassigned: s.UnassignedPending,
		Timeline: Timeline{
			Start: start, End: now, Source: SourceLocal,
			Points: localHistory(samples, refs, start, now, metric == CPU),
		},
		Events: s.Events, Start: start, End: now, MetricsOK: s.MetricsOK,
	}
}

// latestUsage sums the nodes of a role in one response. A node named twice
// is ambiguous and does not count as reporting.
func latestUsage(nodes []cluster.NodeUsage, names map[string]bool) (cpu, mem float64, reporting int) {
	seen := map[string]int{}
	for _, n := range nodes {
		if names[n.Name] {
			seen[n.Name]++
		}
	}
	for _, n := range nodes {
		if names[n.Name] && seen[n.Name] == 1 {
			cpu += float64(n.CPUMilli)
			mem += float64(n.MemoryBytes)
			reporting++
		}
	}
	return cpu, mem, reporting
}

// localHistory is the role's readings inside start..end, one point per
// poll. A poll that did not reach every node, a failed poll, and a stretch
// with no polls are gaps. Readings from before the newest node of the role
// was created are dropped: a node that reuses a name does not inherit the
// old one's history.
func localHistory(samples []Sample, nodes []NodeRef, start, end time.Time, cpu bool) []Point {
	if len(nodes) == 0 {
		return nil
	}
	var floor time.Time
	for _, n := range nodes {
		if n.Created.After(floor) {
			floor = n.Created
		}
	}
	var out []Point
	gap := func(at time.Time) {
		if len(out) > 0 && out[len(out)-1].OK {
			out = append(out, Point{At: at, Value: math.NaN()})
		}
	}
	for _, sample := range samples {
		if sample.At.Before(start) || sample.At.After(end) || sample.At.Before(floor) {
			continue
		}
		if n := len(out); n > 0 && out[n-1].OK && sample.At.Sub(out[n-1].At) > 2*PollInterval {
			gap(out[n-1].At.Add(PollInterval))
		}
		sum, ok := sumRole(sample, nodes, cpu)
		if !ok {
			gap(sample.At)
			continue
		}
		out = append(out, Point{At: sample.At, Value: sum, OK: true})
	}
	for len(out) > 0 && !out[len(out)-1].OK {
		out = out[:len(out)-1]
	}
	return out
}

// sumRole totals a sample over exactly the role's nodes. One missing or
// repeated node makes the total unknown.
func sumRole(sample Sample, nodes []NodeRef, cpu bool) (float64, bool) {
	if len(sample.Nodes) == 0 {
		return 0, false
	}
	by := make(map[string]int, len(nodes))
	for _, n := range nodes {
		by[n.Name] = 0
	}
	var sum float64
	for _, n := range sample.Nodes {
		if _, ok := by[n.Name]; !ok {
			continue
		}
		by[n.Name]++
		if cpu {
			sum += float64(n.CPUMilli)
		} else {
			sum += float64(n.MemoryBytes)
		}
	}
	for _, n := range by {
		if n != 1 {
			return 0, false
		}
	}
	return sum, true
}

func masterNode(n *corev1.Node) bool {
	if n == nil {
		return false
	}
	for key := range n.Labels {
		role, ok := nodeRole(key)
		if ok && (role == "master" || role == "control-plane") {
			return true
		}
	}
	return false
}

func nodeRole(key string) (string, bool) {
	const mark = "node-role.kubernetes.io/"
	i := strings.Index(key, mark)
	if i < 0 {
		return "", false
	}
	role := strings.Trim(key[i+len(mark):], "/")
	if role == "" || strings.Contains(role, "/") {
		return "", false
	}
	return role, true
}

// podResources is what the scheduler counts for a pod: init containers,
// sidecars, pod-level resources, and overhead included.
func podResources(p *corev1.Pod) (reqCPU, limCPU, reqMem, limMem int64) {
	if p == nil {
		return 0, 0, 0, 0
	}
	req := resource.PodRequests(p, resource.PodResourcesOptions{})
	lim := resource.PodLimits(p, resource.PodResourcesOptions{})
	return req.Cpu().MilliValue(), lim.Cpu().MilliValue(), req.Memory().Value(), lim.Memory().Value()
}

func metricsText(err error, available bool, value string) string {
	if apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) || !available || value == "" {
		return "metrics unavailable"
	}
	return value
}

func formatMilli(milli int64) string {
	return kit.MilliText(milli)
}

func formatBytes(n int64) string {
	const (
		ki = 1024
		mi = 1024 * ki
		gi = 1024 * mi
	)
	switch {
	case n >= gi:
		return fmt.Sprintf("%.1f Gi", float64(n)/float64(gi))
	case n >= mi:
		return fmt.Sprintf("%.1f Mi", float64(n)/float64(mi))
	case n >= ki:
		return fmt.Sprintf("%.1f Ki", float64(n)/float64(ki))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func eventWhen(ev *corev1.Event) time.Time {
	switch {
	case !ev.LastTimestamp.IsZero():
		return ev.LastTimestamp.Time
	case !ev.EventTime.IsZero():
		return ev.EventTime.Time
	default:
		return ev.FirstTimestamp.Time
	}
}

func eventObject(ev *corev1.Event) string {
	ref := ev.InvolvedObject
	name := ref.Name
	if ref.Kind != "" && name != "" {
		name = ref.Kind + "/" + name
	}
	if ev.Namespace == "" {
		return name
	}
	if name == "" {
		return ev.Namespace
	}
	return ev.Namespace + "/" + name
}

// Percent is usage against allocatable, or "—" when that ratio is unknown.
func Percent(used, total float64, ok bool) string {
	if !ok || total <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", used/total*100)
}

// FormatMilli renders millicores. FormatBytes renders a byte count.
func FormatMilli(v float64) string { return formatMilli(int64(math.Round(v))) }

// FormatBytes renders a byte count.
func FormatBytes(v float64) string { return formatBytes(int64(math.Round(v))) }
