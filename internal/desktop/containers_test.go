package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestPodPanelListsContainers(t *testing.T) {
	a := New(cluster.NewSession())
	a.row = -1
	a.pods["prod/api"] = &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: "api"},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "init", Image: "busybox"}},
			Containers: []corev1.Container{
				{Name: "app", Image: "nginx:1"},
				{Name: "sidecar", Image: "envoy"},
			},
		},
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{
				{Name: "init", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0}}},
			},
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, RestartCount: 2, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
				{Name: "sidecar", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}},
			},
		},
	}
	a.current = "dev"
	a.router.Push("/pods")
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("api"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Containers", "Init Containers", "app", "sidecar", "init", "running, ready, 2 restarts", "waiting: CrashLoopBackOff", "completed", "Code nginx:1"} {
		if !tt.HasText(want) {
			t.Fatalf("container section missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Shell"); err != nil {
		t.Fatal(err)
	}
	d := a.activeDetail()
	// tt.Click targets the first match, the app container's Shell.
	if d == nil || d.title != "Shell: api (app)" {
		t.Fatalf("shell button opened %#v", d)
	}
}

func TestContainerState(t *testing.T) {
	cases := []struct {
		status *corev1.ContainerStatus
		want   string
	}{
		{nil, "created"},
		{&corev1.ContainerStatus{State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}, "running"},
		{&corev1.ContainerStatus{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0}}}, "completed"},
		{&corev1.ContainerStatus{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error"}}}, "terminated: Error"},
		{&corev1.ContainerStatus{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}, "waiting: CrashLoopBackOff"},
		{&corev1.ContainerStatus{}, "created"},
	}
	for _, tc := range cases {
		if got, _ := containerState(tc.status); got != tc.want {
			t.Fatalf("containerState(%#v) = %q, want %q", tc.status, got, tc.want)
		}
	}
}
