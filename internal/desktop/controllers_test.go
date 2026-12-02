package desktop

import (
	"slices"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestControllerTableColumnsAndUnknowns(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	created := metav1.NewTime(now.Add(-2 * time.Hour))
	objects := map[string]runtime.Object{
		"Deployment/web/api": &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api", CreationTimestamp: created},
			Status: appsv1.DeploymentStatus{ReadyReplicas: 2, Conditions: []appsv1.DeploymentCondition{
				{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionTrue},
				{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse},
			}},
		},
		"Deployment/web/bare": &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "bare"},
			Spec:       appsv1.DeploymentSpec{Replicas: new(int32(3))},
		},
		"Pod/web/api-1":        &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-1"}},
		"DaemonSet/sys/agent":  &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: "sys", Name: "agent"}, Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 1, CurrentNumberScheduled: 1, NumberReady: 0}},
		"Job/web/report":       &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "report"}, Status: batchv1.JobStatus{Succeeded: 1}},
		"CronJob/web/nightly":  &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "nightly"}, Spec: batchv1.CronJobSpec{Schedule: "0 3 * * *"}},
		"StatefulSet/data/db":  &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: "data", Name: "db"}, Spec: appsv1.StatefulSetSpec{Replicas: new(int32(1))}, Status: appsv1.StatefulSetStatus{ReadyReplicas: 1}},
		"ReplicaSet/web/api-7": &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-7"}, Status: appsv1.ReplicaSetStatus{Replicas: 2, ReadyReplicas: 1}},
	}
	cases := []struct {
		id   string
		cols []string
		name string
		want map[string]string
	}{
		{"deployments", []string{"Namespace", "Name", "Pods", "Replicas", "Age", "Conditions"}, "api",
			map[string]string{"Pods": "2/—", "Replicas": "—", "Age": "2h", "Conditions": "Available"}},
		{"deployments", nil, "bare", map[string]string{"Pods": "0/3", "Replicas": "3", "Age": "—", "Conditions": "—"}},
		{"statefulsets", []string{"Namespace", "Name", "Pods", "Replicas", "Age"}, "db", map[string]string{"Pods": "1/1", "Replicas": "1"}},
		{"daemonsets", []string{"Namespace", "Name", "Desired", "Current", "Ready", "Node Selector", "Age"}, "agent",
			map[string]string{"Desired": "1", "Current": "1", "Ready": "0", "Node Selector": "—"}},
		{"replicasets", []string{"Namespace", "Name", "Desired", "Current", "Ready", "Age"}, "api-7", map[string]string{"Desired": "—", "Current": "2", "Ready": "1"}},
		{"jobs", []string{"Namespace", "Name", "Completions", "Conditions", "Age"}, "report", map[string]string{"Completions": "1/—", "Conditions": "—"}},
		{"cronjobs", []string{"Namespace", "Name", "Schedule", "Suspend", "Active", "Last Schedule", "Age"}, "nightly",
			map[string]string{"Schedule": "0 3 * * *", "Suspend": "False", "Active": "0", "Last Schedule": "—"}},
	}
	for _, tc := range cases {
		cols, rows := controllerTable(tc.id, objects, now)
		if tc.cols != nil && !slices.Equal(cols, tc.cols) {
			t.Errorf("%s columns = %v, want %v", tc.id, cols, tc.cols)
		}
		var row *listRow
		for i := range rows {
			if rows[i].Identity.Kind == "Pod" {
				t.Errorf("%s listed a pod", tc.id)
			}
			if rows[i].Name == tc.name {
				row = &rows[i]
			}
		}
		if row == nil {
			t.Errorf("%s has no row %s", tc.id, tc.name)
			continue
		}
		for col, want := range tc.want {
			if got := cell(t, cols, *row, col); got != want {
				t.Errorf("%s/%s %s = %q, want %q", tc.id, tc.name, col, got, want)
			}
		}
		if row.Identity.GVR != workloadKind(tc.id).GVR {
			t.Errorf("%s identity GVR = %v", tc.id, row.Identity.GVR)
		}
	}
}

func TestPodStatusReasonPrecedence(t *testing.T) {
	deleting := metav1.Now()
	cases := []struct {
		name string
		pod  corev1.Pod
		want string
	}{
		{"running", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning}}, "Running"},
		{"crashloop over phase", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
			{State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
			{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}},
		}}}, "CrashLoopBackOff"},
		{"terminated reason", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodSucceeded, ContainerStatuses: []corev1.ContainerStatus{
			{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}}},
		}}}, "Completed"},
		{"exit code without reason", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: []corev1.ContainerStatus{
			{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 137}}},
		}}}, "ExitCode:137"},
		{"failing init", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodPending, InitContainerStatuses: []corev1.ContainerStatus{
			{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1}}},
		}}}, "Init:Error"},
		{"pod reason", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Evicted"}}, "Evicted"},
		{"terminating wins", corev1.Pod{ObjectMeta: metav1.ObjectMeta{DeletionTimestamp: &deleting}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}, "Terminating"},
		{"nothing known", corev1.Pod{}, "—"},
	}
	for _, tc := range cases {
		if got := podStatusReason(&tc.pod); got != tc.want {
			t.Errorf("%s: status = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPodTableCells(t *testing.T) {
	isController := true
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-1", OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "api-7", Controller: &isController}}},
		Spec:       corev1.PodSpec{NodeName: "n1"},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, QOSClass: corev1.PodQOSBurstable, ContainerStatuses: []corev1.ContainerStatus{
			{Ready: true, RestartCount: 2}, {Ready: false, RestartCount: 3},
		}},
	}
	bare := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "bare"}}
	cols, rows := podTable(map[string]*corev1.Pod{"a": pod, "b": bare}, nil)
	want := map[string]map[string]string{
		"api-1": {"Status": "Running", "Ready": "1/2", "Restarts": "5", "Node": "n1", "QoS": "Burstable", "Controlled By": "ReplicaSet/api-7"},
		"bare":  {"Node": "—", "QoS": "—", "Controlled By": "—", "Age": "—", "Restarts": "0"},
	}
	for _, row := range rows {
		for col, w := range want[row.Name] {
			if got := cell(t, cols, row, col); got != w {
				t.Errorf("%s %s = %q, want %q", row.Name, col, got, w)
			}
		}
	}
	if got := placeholderColumns("pods"); !slices.Equal(got, cols) {
		t.Fatalf("pods skeleton columns %v differ from the table %v", got, cols)
	}
}

func TestTableListRowsLayout(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	table := &cluster.ResourceTable{
		Columns: []cluster.TableColumn{{Name: "Type"}, {Name: "Age"}, {Name: "Selector", Priority: 1}, {Name: "Data"}},
		Rows: []cluster.TableRow{
			{Namespace: "web", Name: "b", Cells: []string{"Opaque", "5m", "app=x", ""}},
			{Namespace: "web", Name: "a", Created: now.Add(-3 * time.Hour), Cells: []string{"Opaque", "", "app=y", "2"}},
		},
	}
	kind, _ := LookupKind("secrets")
	gvr := kind.GVR
	cols, rows := tableListRows(table, gvr, "Secret", now)
	if !slices.Equal(cols, []string{"Namespace", "Name", "Type", "Data", "Age"}) {
		t.Fatalf("columns = %v", cols)
	}
	if rows[0].Name != "a" || cell(t, cols, rows[0], "Age") != "3h" || cell(t, cols, rows[0], "Data") != "2" {
		t.Fatalf("row a = %v", rows[0].Cells)
	}
	if cell(t, cols, rows[1], "Age") != "5m" || cell(t, cols, rows[1], "Data") != "—" {
		t.Fatalf("row b = %v", rows[1].Cells)
	}
	if rows[0].Identity != (cluster.Identity{GVR: gvr, Kind: "Secret", Namespace: "web", Name: "a"}) {
		t.Fatalf("identity = %+v", rows[0].Identity)
	}
}
