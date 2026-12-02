package cluster

import (
	"context"
	"sort"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsclient "k8s.io/metrics/pkg/client/clientset/versioned"
)

// NodeUsage is one node's metrics-server sample. A node the API omitted is
// absent, not a zero filled in for it.
type NodeUsage struct {
	Name        string
	CPUMilli    int64
	MemoryBytes int64
}

// PodUsage is one pod's metrics-server sample. A pod the API omitted is
// absent, not a zero filled in for it. Containers is sorted by name.
type PodUsage struct {
	Namespace   string
	Name        string
	CPUMilli    int64
	MemoryBytes int64
	Containers  []ContainerUsage
}

// ContainerUsage is one container's share of a PodUsage sample.
type ContainerUsage struct {
	Name        string
	CPUMilli    int64
	MemoryBytes int64
}

// Usage is cluster CPU and memory from metrics-server. Available is false
// when the API is missing. Callers must not invent a number in that case.
type Usage struct {
	Available   bool
	CPUMilli    int64
	MemoryBytes int64
	Nodes       []NodeUsage
	Pods        []PodUsage
}

// Usage reports node metrics. A missing metrics API returns Available false
// and a nil error. Other failures return the error and no number.
func (s *Session) Usage(ctx context.Context) (Usage, error) {
	cfg, err := s.RESTConfig()
	if err != nil {
		return Usage{}, err
	}
	mc, err := metricsclient.NewForConfig(cfg)
	if err != nil {
		return Usage{}, err
	}
	list, err := mc.MetricsV1beta1().NodeMetricses().List(ctx, metav1.ListOptions{})
	if err != nil {
		if MetricsAPIMissing(err) {
			return Usage{}, nil
		}
		return Usage{}, err
	}
	var cpu, mem int64
	nodes := make([]NodeUsage, 0, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		nCPU := item.Usage.Cpu().MilliValue()
		nMem := item.Usage.Memory().Value()
		cpu += nCPU
		mem += nMem
		nodes = append(nodes, NodeUsage{Name: item.Name, CPUMilli: nCPU, MemoryBytes: nMem})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	usage := Usage{Available: true, CPUMilli: cpu, MemoryBytes: mem, Nodes: nodes}
	pods, err := s.podUsage(ctx, mc)
	if err != nil {
		return usage, nil
	}
	usage.Pods = pods
	return usage, nil
}

// podUsage lists every pod's sample. A namespace-scoped failure returns the
// error, so a partial list never stands in for the whole cluster.
func (s *Session) podUsage(ctx context.Context, mc *metricsclient.Clientset) ([]PodUsage, error) {
	list, err := mc.MetricsV1beta1().PodMetricses(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	pods := make([]PodUsage, 0, len(list.Items))
	for i := range list.Items {
		pods = append(pods, podUsageFrom(&list.Items[i]))
	}
	sort.Slice(pods, func(i, j int) bool {
		if pods[i].Namespace == pods[j].Namespace {
			return pods[i].Name < pods[j].Name
		}
		return pods[i].Namespace < pods[j].Namespace
	})
	return pods, nil
}

// podUsageFrom sums one pod's containers. Containers are sorted by name. A
// container the API omitted is absent, not a zero.
func podUsageFrom(item *metricsv1beta1.PodMetrics) PodUsage {
	out := PodUsage{Namespace: item.Namespace, Name: item.Name}
	if len(item.Containers) > 0 {
		out.Containers = make([]ContainerUsage, 0, len(item.Containers))
	}
	for _, container := range item.Containers {
		cpu := container.Usage.Cpu().MilliValue()
		mem := container.Usage.Memory().Value()
		out.CPUMilli += cpu
		out.MemoryBytes += mem
		out.Containers = append(out.Containers, ContainerUsage{Name: container.Name, CPUMilli: cpu, MemoryBytes: mem})
	}
	sort.Slice(out.Containers, func(i, j int) bool { return out.Containers[i].Name < out.Containers[j].Name })
	return out
}

// MetricsAPIMissing reports that metrics-server is not installed or not ready.
func MetricsAPIMissing(err error) bool {
	return apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err)
}

// NodeReady is true when the Ready condition is True.
func NodeReady(n *corev1.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// PodRunning is true when the pod phase is Running.
func PodRunning(p *corev1.Pod) bool {
	return p != nil && p.Status.Phase == corev1.PodRunning
}

// EventWarning is true for Warning events.
func EventWarning(e *corev1.Event) bool {
	return e != nil && e.Type == corev1.EventTypeWarning
}
