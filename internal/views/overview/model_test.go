package overview

import (
	"errors"
	"math"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestFromCountsPhasesAndKeepsPhoneText(t *testing.T) {
	nodes := map[string]*corev1.Node{
		"a": node("a", true, false, "2000m", "1Gi", "10"),
		"b": node("b", false, true, "1000m", "1Gi", "8"),
		"c": nil,
	}
	pods := map[string]*corev1.Pod{
		"run": pod("run", "a", corev1.PodRunning, "100m", "200m", "64Mi", "128Mi"),
		"pen": pod("pen", "b", corev1.PodPending, "50m", "50m", "32Mi", "32Mi"),
		"bad": pod("bad", "", corev1.PodFailed, "10m", "10m", "1Mi", "1Mi"),
		"ok":  pod("ok", "a", corev1.PodSucceeded, "0", "0", "0", "0"),
	}
	now := time.Now()
	events := map[string]*corev1.Event{
		"old": warning("ns", "Pod", "web", "BackOff", "old", now.Add(-time.Hour)),
		"new": warning("ns", "Pod", "api", "Failed", "secret-token", now),
	}
	s := From(nodes, pods, events, cluster.Usage{Available: true, CPUMilli: 500, MemoryBytes: 256 * 1024 * 1024}, nil, now)
	if s.NodesText() != "1/2" || s.PodsText() != "1/4" || s.WarningsText() != "2" {
		t.Fatalf("nodes %s pods %s warnings %s", s.NodesText(), s.PodsText(), s.WarningsText())
	}
	if s.CPU != "500 mCPU" || s.Memory != "256.0 Mi" || !s.MetricsOK {
		t.Fatalf("phone text %+v", s)
	}
	if len(s.NotReady) != 1 || s.NotReady[0] != "b" {
		t.Fatalf("not ready %v", s.NotReady)
	}
	if len(s.Events) != 2 || s.Events[0].Reason != "Failed" || s.Events[0].Message != "secret-token" {
		t.Fatalf("events %+v", s.Events)
	}
}

func TestFromDoesNotInventUsage(t *testing.T) {
	s := From(map[string]*corev1.Node{
		"a": node("a", true, false, "2000m", "1Gi", "10"),
	}, nil, nil, cluster.Usage{}, nil, time.Now())
	if s.MetricsOK || s.CPU != "metrics unavailable" || s.Memory != "metrics unavailable" {
		t.Fatalf("%+v", s)
	}
	shown := Present(s, Worker, CPU, "15m", nil, time.Now())
	if shown.CPU.UsageOK || shown.Memory.UsageOK {
		t.Fatal("missing metrics still produced a usage")
	}
	if shown.CPU.Requests != 0 || shown.CPU.Allocatable != 2000 {
		t.Fatalf("spec totals changed %+v", shown.CPU)
	}
}

func TestPresentSplitsRolesAndKeepsCurrentOutOfTheWindow(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	nodes := map[string]*corev1.Node{
		"cp": node("cp", true, true, "1000m", "1Gi", "4"),
		"wk": node("wk", true, false, "4000m", "4Gi", "20"),
	}
	pods := map[string]*corev1.Pod{
		"api": pod("api", "wk", corev1.PodRunning, "250m", "500m", "128Mi", "256Mi"),
		"sys": pod("sys", "cp", corev1.PodRunning, "100m", "100m", "64Mi", "64Mi"),
	}
	usage := cluster.Usage{Available: true, Nodes: []cluster.NodeUsage{
		{Name: "cp", CPUMilli: 80, MemoryBytes: 64 << 20},
		{Name: "wk", CPUMilli: 300, MemoryBytes: 512 << 20},
	}}
	s := From(nodes, pods, nil, usage, nil, now)
	samples := []Sample{{At: now.Add(-2 * time.Minute), Nodes: usage.Nodes}}
	worker := Present(s, Worker, CPU, "15m", samples, now)
	if !worker.HasMaster || !worker.HasWorker {
		t.Fatal("roles not detected")
	}
	if worker.CPU.Allocatable != 4000 || worker.CPU.Requests != 250 || worker.CPU.Limits != 500 {
		t.Fatalf("worker cpu %+v", worker.CPU)
	}
	if !worker.CPU.UsageOK || worker.CPU.Usage != 300 {
		t.Fatalf("worker usage %+v", worker.CPU)
	}
	if worker.Running != 1 {
		t.Fatalf("running %d", worker.Running)
	}
	master := Present(s, Master, CPU, "15m", samples, now)
	if master.CPU.Usage != 80 || master.CPU.Requests != 100 || master.CPU.Allocatable != 1000 {
		t.Fatalf("master leaked worker totals %+v", master.CPU)
	}
	// The window moves the chart, never the reading beside it.
	short := Present(s, Worker, CPU, "1m", samples, now)
	if !short.CPU.UsageOK || short.CPU.Usage != 300 {
		t.Fatalf("narrowing the window changed the current reading %+v", short.CPU)
	}
	if len(short.Timeline.Points) != 0 {
		t.Fatal("a sample outside the window was drawn")
	}
	if len(worker.Timeline.Points) != 1 || worker.Timeline.Points[0].Value != 300 {
		t.Fatalf("timeline %+v", worker.Timeline.Points)
	}
}

func TestCurrentUsageNeedsEveryNodeOfTheRole(t *testing.T) {
	now := time.Now()
	nodes := map[string]*corev1.Node{
		"a": node("a", true, false, "1000m", "1Gi", "8"),
		"b": node("b", true, false, "1000m", "1Gi", "8"),
	}
	for name, tc := range map[string]struct {
		nodes  []cluster.NodeUsage
		ok     bool
		report int
		cpu    float64
	}{
		"complete zero": {[]cluster.NodeUsage{{Name: "a"}, {Name: "b"}}, true, 2, 0},
		"partial":       {[]cluster.NodeUsage{{Name: "a", CPUMilli: 10}}, false, 1, 0},
		"duplicate":     {[]cluster.NodeUsage{{Name: "a", CPUMilli: 10}, {Name: "a", CPUMilli: 10}, {Name: "b", CPUMilli: 5}}, false, 1, 0},
		"unknown name":  {[]cluster.NodeUsage{{Name: "a", CPUMilli: 1}, {Name: "x", CPUMilli: 9}}, false, 1, 0},
		"none":          {nil, false, 0, 0},
	} {
		s := From(nodes, nil, nil, cluster.Usage{Available: true, Nodes: tc.nodes}, nil, now)
		got := Present(s, Worker, CPU, "15m", nil, now).CPU
		if got.UsageOK != tc.ok || got.Reporting != tc.report || got.Expected != 2 || got.Usage != tc.cpu {
			t.Errorf("%s: %+v", name, got)
		}
	}
	s := From(nodes, nil, nil, cluster.Usage{Available: true, Nodes: []cluster.NodeUsage{{Name: "a"}, {Name: "b"}}}, errors.New("late"), now)
	if Present(s, Worker, CPU, "15m", nil, now).CPU.UsageOK {
		t.Fatal("a failed latest poll still showed a reading")
	}
}

func TestPresentCountsActiveBoundPods(t *testing.T) {
	now := time.Now()
	nodes := map[string]*corev1.Node{"wk": node("wk", true, false, "4000m", "4Gi", "20")}
	pods := map[string]*corev1.Pod{
		"run":   pod("run", "wk", corev1.PodRunning, "100m", "200m", "64Mi", "128Mi"),
		"pend":  pod("pend", "wk", corev1.PodPending, "100m", "200m", "64Mi", "128Mi"),
		"free":  pod("free", "", corev1.PodPending, "900m", "900m", "1Gi", "1Gi"),
		"bad":   pod("bad", "wk", corev1.PodFailed, "700m", "700m", "1Gi", "1Gi"),
		"done":  pod("done", "wk", corev1.PodSucceeded, "700m", "700m", "1Gi", "1Gi"),
		"limbo": pod("limbo", "wk", corev1.PodUnknown, "50m", "50m", "32Mi", "32Mi"),
	}
	got := Present(From(nodes, pods, nil, cluster.Usage{}, nil, now), Worker, CPU, "15m", nil, now)
	if got.Pods.Usage != 3 || got.Running != 1 || got.Pending != 1 || got.Failed != 1 || got.Unassigned != 1 {
		t.Fatalf("pods %+v running %d pending %d failed %d free %d", got.Pods, got.Running, got.Pending, got.Failed, got.Unassigned)
	}
	if got.CPU.Requests != 250 || got.CPU.Limits != 450 {
		t.Fatalf("terminal and unbound pods counted: %+v", got.CPU)
	}
}

func TestPodResourcesFollowTheScheduler(t *testing.T) {
	p := pod("p", "wk", corev1.PodRunning, "100m", "100m", "64Mi", "64Mi")
	p.Spec.InitContainers = []corev1.Container{{Name: "init", Resources: corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m"), corev1.ResourceMemory: resource.MustParse("32Mi")},
	}}}
	p.Spec.Overhead = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m")}
	reqCPU, _, reqMem, _ := podResources(p)
	if reqCPU != 510 || reqMem != 64<<20 {
		t.Fatalf("init and overhead: cpu %d mem %d", reqCPU, reqMem)
	}
}

func TestHistoryKeepsGapsAndForgetsReusedNodeNames(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return now.Add(time.Duration(sec-300) * time.Second) }
	both := func(a, b int64) []cluster.NodeUsage {
		return []cluster.NodeUsage{{Name: "a", CPUMilli: a, MemoryBytes: a << 20}, {Name: "b", CPUMilli: b, MemoryBytes: b << 20}}
	}
	refs := []NodeRef{{Name: "a"}, {Name: "b"}}
	samples := []Sample{
		{At: at(0), Nodes: both(0, 0)}, // a true zero
		{At: at(15), Nodes: both(10, 10)},
		{At: at(30), Nodes: []cluster.NodeUsage{{Name: "a", CPUMilli: 99}}}, // b missing
		{At: at(45), Nodes: both(20, 20)},
		{At: at(60)}, // a failed poll
		{At: at(75)},
		{At: at(90), Nodes: both(30, 30)},
		{At: at(200), Nodes: both(40, 40)}, // nothing for 110 s
	}
	got := localHistory(samples, refs, at(0), now, true)
	var shape string
	for _, p := range got {
		switch {
		case !p.OK:
			shape += "_"
			if !math.IsNaN(p.Value) {
				t.Fatal("a gap stored a number")
			}
		case p.Value == 0:
			shape += "0"
		default:
			shape += "#"
		}
	}
	if shape != "0#_#_#_#" {
		t.Fatalf("shape %q", shape)
	}
	if got[1].Value != 20 {
		t.Fatalf("sum %v", got[1].Value)
	}
	young := []NodeRef{{Name: "a"}, {Name: "b", Created: at(80)}}
	got = localHistory(samples, young, at(0), now, true)
	if len(got) == 0 || got[0].At.Before(at(80)) {
		t.Fatalf("a reused name inherited older readings: %+v", got)
	}
	if mem := localHistory(samples, refs, at(0), now, false); mem[1].Value != 20<<20 {
		t.Fatalf("memory %v", mem[1].Value)
	}
}

func node(name string, ready, master bool, cpu, mem, pods string) *corev1.Node {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	labels := map[string]string{}
	if master {
		labels["node-role.kubernetes.io/control-plane"] = ""
	}
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels},
		Status: corev1.NodeStatus{
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse(cpu),
				corev1.ResourceMemory: resource.MustParse(mem),
				corev1.ResourcePods:   resource.MustParse(pods),
			},
			Capacity: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse(cpu),
				corev1.ResourceMemory: resource.MustParse(mem),
				corev1.ResourcePods:   resource.MustParse(pods),
			},
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: status}},
		},
	}
}

func pod(name, nodeName string, phase corev1.PodPhase, reqCPU, limCPU, reqMem, limMem string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: corev1.PodSpec{
			NodeName: nodeName,
			Containers: []corev1.Container{{
				Name: "app",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse(reqCPU),
						corev1.ResourceMemory: resource.MustParse(reqMem),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse(limCPU),
						corev1.ResourceMemory: resource.MustParse(limMem),
					},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: phase},
	}
}

func warning(ns, kind, name, reason, message string, when time.Time) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Namespace: ns, Name: name},
		Reason:         reason,
		Message:        message,
		Type:           corev1.EventTypeWarning,
		LastTimestamp:  metav1.NewTime(when),
		InvolvedObject: corev1.ObjectReference{Kind: kind, Name: name, Namespace: ns},
	}
}

func TestFromListsCordonedNodes(t *testing.T) {
	held := node("held", true, false, "1000m", "1Gi", "8")
	held.Spec.Unschedulable = true
	nodes := map[string]*corev1.Node{"held": held, "ok": node("ok", true, false, "1000m", "1Gi", "8")}
	s := From(nodes, nil, nil, cluster.Usage{}, nil, time.Now())
	if len(s.Cordoned) != 1 || s.Cordoned[0] != "held" || s.NodesReady != 2 {
		t.Fatalf("cordoned %v, ready %d", s.Cordoned, s.NodesReady)
	}
}
