package desktop

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

// openRowLogs streams logs for a row: one pod directly, a workload as a
// fan-out over its pods' label selector. A workload without a usable
// selector reports that instead of streaming every pod.
func (a *App) openRowLogs(row listRow) {
	if row.Identity.Kind == "Pod" || row.Identity.Kind == "" {
		a.openLogs(row.Namespace, row.Name, "")
		return
	}
	selector := a.workloadLogSelector(row.Identity)
	if selector == "" {
		a.setErr("no pod selector for " + row.Identity.Kind + " " + row.Name)
		return
	}
	a.OpenFanoutLogs(row.Namespace, selector, row.Identity.Kind+" "+row.Name)
}

// workloadLogSelector is the label selector of a workload's pods: the
// job-name label for a Job, spec.selector for controllers, and the job
// template's pod labels for a CronJob. "" means none is known.
func (a *App) workloadLogSelector(id cluster.Identity) string {
	if id.Kind == "Job" {
		return "job-name=" + id.Name
	}
	a.mu.Lock()
	obj := a.workloadObjects[id.Kind+"/"+id.Namespace+"/"+id.Name]
	a.mu.Unlock()
	var sel *metav1.LabelSelector
	switch o := obj.(type) {
	case *appsv1.Deployment:
		sel = o.Spec.Selector
	case *appsv1.StatefulSet:
		sel = o.Spec.Selector
	case *appsv1.DaemonSet:
		sel = o.Spec.Selector
	case *appsv1.ReplicaSet:
		sel = o.Spec.Selector
	case *batchv1.CronJob:
		if l := o.Spec.JobTemplate.Spec.Template.Labels; len(l) > 0 {
			sel = &metav1.LabelSelector{MatchLabels: l}
		}
	}
	if sel == nil {
		return ""
	}
	s, err := metav1.LabelSelectorAsSelector(sel)
	if err != nil || s.Empty() {
		return ""
	}
	return s.String()
}

const dash = "—"

// controllerIDs are the per-kind workload screens built from the watch.
var controllerIDs = []string{"deployments", "replicasets", "daemonsets", "statefulsets", "jobs", "cronjobs"}

func isControllerScreen(id string) bool {
	for _, c := range controllerIDs {
		if c == id {
			return true
		}
	}
	return false
}

// controllerTable builds the Lens-style table of one workload kind from
// the watched objects (App.workloadObjects, keyed "Kind/namespace/name").
// Unknown values are an em dash, never a zero. Rows sort by namespace,
// then name.
func controllerTable(id string, objects map[string]runtime.Object, now time.Time) ([]string, []listRow) {
	kind := workloadKind(id)
	if kind.Kind == "" || kind.Kind == "Pod" {
		return nil, nil
	}
	prefix := kind.Kind + "/"
	var rows []listRow
	for key, obj := range objects {
		if !strings.HasPrefix(key, prefix) || obj == nil {
			continue
		}
		cells, meta, ok := controllerCells(obj, now)
		if !ok {
			continue
		}
		rows = append(rows, listRow{
			Cells:     append([]string{meta.GetNamespace(), meta.GetName()}, cells...),
			Namespace: meta.GetNamespace(),
			Name:      meta.GetName(),
			Identity:  cluster.Identity{GVR: kind.GVR, Kind: kind.Kind, Namespace: meta.GetNamespace(), Name: meta.GetName()},
		})
	}
	sortRows(rows)
	return append([]string{"Namespace", "Name"}, controllerColumns(kind.Kind)...), rows
}

func controllerColumns(kind string) []string {
	switch kind {
	case "Deployment":
		return []string{"Pods", "Replicas", "Age", "Conditions"}
	case "StatefulSet":
		return []string{"Pods", "Replicas", "Age"}
	case "DaemonSet":
		return []string{"Desired", "Current", "Ready", "Node Selector", "Age"}
	case "ReplicaSet":
		return []string{"Desired", "Current", "Ready", "Age"}
	case "Job":
		return []string{"Completions", "Conditions", "Age"}
	case "CronJob":
		return []string{"Schedule", "Suspend", "Active", "Last Schedule", "Age"}
	default:
		return nil
	}
}

func controllerCells(obj runtime.Object, now time.Time) ([]string, metav1.Object, bool) {
	switch o := obj.(type) {
	case *appsv1.Deployment:
		desired := replicaText(o.Spec.Replicas)
		return []string{
			fmt.Sprintf("%d/%s", o.Status.ReadyReplicas, desired),
			desired,
			ageCell(o.CreationTimestamp, now),
			deploymentConditions(o.Status.Conditions),
		}, o, true
	case *appsv1.StatefulSet:
		desired := replicaText(o.Spec.Replicas)
		return []string{
			fmt.Sprintf("%d/%s", o.Status.ReadyReplicas, desired),
			desired,
			ageCell(o.CreationTimestamp, now),
		}, o, true
	case *appsv1.DaemonSet:
		return []string{
			strconv.Itoa(int(o.Status.DesiredNumberScheduled)),
			strconv.Itoa(int(o.Status.CurrentNumberScheduled)),
			strconv.Itoa(int(o.Status.NumberReady)),
			selectorText(o.Spec.Template.Spec.NodeSelector),
			ageCell(o.CreationTimestamp, now),
		}, o, true
	case *appsv1.ReplicaSet:
		return []string{
			replicaText(o.Spec.Replicas),
			strconv.Itoa(int(o.Status.Replicas)),
			strconv.Itoa(int(o.Status.ReadyReplicas)),
			ageCell(o.CreationTimestamp, now),
		}, o, true
	case *batchv1.Job:
		return []string{
			fmt.Sprintf("%d/%s", o.Status.Succeeded, replicaText(o.Spec.Completions)),
			jobConditions(o.Status.Conditions),
			ageCell(o.CreationTimestamp, now),
		}, o, true
	case *batchv1.CronJob:
		suspend := "False"
		if o.Spec.Suspend != nil && *o.Spec.Suspend {
			suspend = "True"
		}
		last := dash
		if o.Status.LastScheduleTime != nil {
			last = kit.Age(o.Status.LastScheduleTime.Time, now) + " ago"
		}
		return []string{
			orDash(o.Spec.Schedule),
			suspend,
			strconv.Itoa(len(o.Status.Active)),
			last,
			ageCell(o.CreationTimestamp, now),
		}, o, true
	default:
		return nil, nil, false
	}
}

// replicaText is an optional count; an unset one is unknown, not zero.
func replicaText(n *int32) string {
	if n == nil {
		return dash
	}
	return strconv.Itoa(int(*n))
}

func deploymentConditions(conds []appsv1.DeploymentCondition) string {
	var out []string
	for _, c := range conds {
		if c.Status == corev1.ConditionTrue {
			out = append(out, string(c.Type))
		}
	}
	if len(out) == 0 {
		return dash
	}
	return strings.Join(out, " ")
}

func jobConditions(conds []batchv1.JobCondition) string {
	var out []string
	for _, c := range conds {
		if c.Status == corev1.ConditionTrue {
			out = append(out, string(c.Type))
		}
	}
	if len(out) == 0 {
		return dash
	}
	return strings.Join(out, " ")
}

func selectorText(sel map[string]string) string {
	if len(sel) == 0 {
		return dash
	}
	parts := make([]string, 0, len(sel))
	for k, v := range sel {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func ageCell(created metav1.Time, now time.Time) string {
	return orDash(kit.Age(created.Time, now))
}

func orDash(s string) string {
	if s == "" {
		return dash
	}
	return s
}

func sortRows(rows []listRow) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Namespace == rows[j].Namespace {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Namespace < rows[j].Namespace
	})
}

// podColumns are the Pods table headings, Lens order.
func podColumns() []string {
	return []string{"Namespace", "Name", "Status", "Ready", "Restarts", "CPU", "Memory", "Node", "QoS", "Controlled By", "Age"}
}

// podTable builds the Pods table from the watch. CPU and memory come from
// metrics-server and read as an em dash when a pod has no sample.
func podTable(pods map[string]*corev1.Pod, usage map[string]cluster.PodUsage) ([]string, []listRow) {
	gvr := workloadKind("pods").GVR
	now := time.Now()
	out := make([]listRow, 0, len(pods))
	for _, pod := range pods {
		if pod == nil {
			continue
		}
		cpu, mem := podUsageCells(usage, pod.Namespace, pod.Name)
		out = append(out, listRow{
			Cells: []string{
				pod.Namespace,
				pod.Name,
				podStatusReason(pod),
				readyCount(pod),
				strconv.Itoa(int(podRestarts(pod))),
				cpu,
				mem,
				orDash(pod.Spec.NodeName),
				orDash(string(pod.Status.QOSClass)),
				controlledBy(pod),
				ageCell(pod.CreationTimestamp, now),
			},
			Namespace: pod.Namespace,
			Name:      pod.Name,
			Identity:  cluster.Identity{GVR: gvr, Kind: "Pod", Namespace: pod.Namespace, Name: pod.Name},
		})
	}
	sortRows(out)
	return podColumns(), out
}

// podStatusReason is what kubectl prints as STATUS: a terminating pod, a
// failing init container, then the last container's waiting or terminated
// reason, then the pod reason, then the phase.
func podStatusReason(pod *corev1.Pod) string {
	if pod.DeletionTimestamp != nil {
		return "Terminating"
	}
	reason := string(pod.Status.Phase)
	if pod.Status.Reason != "" {
		reason = pod.Status.Reason
	}
	for i := range pod.Status.InitContainerStatuses {
		st := pod.Status.InitContainerStatuses[i].State
		switch {
		case st.Terminated != nil && st.Terminated.ExitCode != 0:
			return "Init:" + orWord(st.Terminated.Reason, "Error")
		case st.Waiting != nil && st.Waiting.Reason != "" && st.Waiting.Reason != "PodInitializing":
			return "Init:" + st.Waiting.Reason
		}
	}
	for i := len(pod.Status.ContainerStatuses) - 1; i >= 0; i-- {
		st := pod.Status.ContainerStatuses[i].State
		switch {
		case st.Waiting != nil && st.Waiting.Reason != "":
			return st.Waiting.Reason
		case st.Terminated != nil && st.Terminated.Reason != "":
			reason = st.Terminated.Reason
		case st.Terminated != nil:
			reason = "ExitCode:" + strconv.Itoa(int(st.Terminated.ExitCode))
		}
	}
	return orDash(reason)
}

func orWord(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func podRestarts(pod *corev1.Pod) int32 {
	var n int32
	for _, cs := range pod.Status.ContainerStatuses {
		n += cs.RestartCount
	}
	return n
}

func controlledBy(pod *corev1.Pod) string {
	if ref := metav1.GetControllerOf(pod); ref != nil {
		return ref.Kind + "/" + ref.Name
	}
	return dash
}

// podUsageMap indexes the latest metrics by namespace/name. An unavailable
// metrics API yields a nil map, so every cell reads as an em dash.
func podUsageMap(usage cluster.Usage) map[string]cluster.PodUsage {
	if !usage.Available || len(usage.Pods) == 0 {
		return nil
	}
	out := make(map[string]cluster.PodUsage, len(usage.Pods))
	for _, pod := range usage.Pods {
		out[pod.Namespace+"/"+pod.Name] = pod
	}
	return out
}

// podUsageCells formats one pod's sample. A pod the API omitted shows an
// em dash, not a zero.
func podUsageCells(usage map[string]cluster.PodUsage, namespace, name string) (string, string) {
	pod, ok := usage[namespace+"/"+name]
	if !ok {
		return dash, dash
	}
	return kit.MilliText(pod.CPUMilli), kit.ByteText(pod.MemoryBytes)
}

func readyCount(pod *corev1.Pod) string {
	var ready, total int
	for _, cs := range pod.Status.ContainerStatuses {
		total++
		if cs.Ready {
			ready++
		}
	}
	return fmt.Sprintf("%d/%d", ready, total)
}
