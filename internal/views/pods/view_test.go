package pods

import (
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func drawn(t *testing.T, page Page, onOpen func(kind, namespace, name string)) (*ui.Tester, *int) {
	t.Helper()
	query := ""
	row := -1
	state := &ui.ListState{Selected: &row}
	tt := ui.NewTester(func(c *ui.Context) {
		var open func(int, string, string, string)
		if onOpen != nil {
			open = func(_ int, kind, namespace, name string) { onOpen(kind, namespace, name) }
		}
		Draw(c, c.Theme(), page, nil, &query, state, false, t0, open, nil)
	}, 1600, 500)
	return tt, &row
}

func TestDrawColumnsAndValues(t *testing.T) {
	yes := true
	items := []*corev1.Pod{
		pod("web", func(p *corev1.Pod) {
			p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "web-1", Controller: &yes}}
		}),
		pod("done", exited(0, "Completed")),
	}
	page := Build(items, map[string]cluster.PodUsage{"shop/web": {CPUMilli: 302, MemoryBytes: 1536 * 1024 * 1024}}, "", "", false)
	tt, _ := drawn(t, page, func(string, string, string) {})
	for _, want := range []string{
		"Name", "Namespace", "Containers", "CPU", "Memory", "Restarts", "Controlled By", "Node", "QoS", "Age", "Status",
		"0.302", "1.5 Gi", "N/A", "ReplicaSet", "node-a", "Burstable", "Completed", "Running",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestDrawLinkOpensTarget(t *testing.T) {
	var kind, namespace, name string
	tt, _ := drawn(t, Build([]*corev1.Pod{pod("web")}, nil, "", "", false), func(k, ns, n string) { kind, namespace, name = k, ns, n })
	if err := tt.Click("Open node-a"); err != nil {
		t.Fatal(err)
	}
	if kind != "Node" || namespace != "" || name != "node-a" {
		t.Fatalf("opened %q %q %q", kind, namespace, name)
	}
}

func TestDrawOwnerWithoutScreenIsText(t *testing.T) {
	opened := false
	p := pod("web", func(p *corev1.Pod) {
		p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "argoproj.io/v1alpha1", Kind: "Rollout", Name: "r"}}
	})
	tt, _ := drawn(t, Build([]*corev1.Pod{p}, nil, "", "", false), func(string, string, string) { opened = true })
	if err := tt.Click("Rollout"); err != nil {
		t.Fatal(err)
	}
	if opened {
		t.Fatal("a custom owner opened an object")
	}
}

func TestPodLinksKeyboardAndHitArea(t *testing.T) {
	p := pod("web", func(p *corev1.Pod) {
		p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "web-1"}}
	})
	var opened []string
	tt, _ := drawn(t, Build([]*corev1.Pod{p}, nil, "", "", false), func(kind, namespace, name string) {
		opened = append(opened, kind+"/"+namespace+"/"+name)
	})
	// Search and the table are also tab stops. Enter on the table must
	// not follow a link; the first link reached is the owner.
	for range 8 {
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyEnter)
		if len(opened) > 0 {
			break
		}
	}
	if len(opened) != 1 || opened[0] != "ReplicaSet/shop/web-1" {
		t.Fatalf("keyboard owner navigation: %v", opened)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	if len(opened) != 2 || opened[1] != "Node//node-a" {
		t.Fatalf("keyboard node navigation: %v", opened)
	}
	for _, label := range []string{"Open ReplicaSet web-1", "Open node-a"} {
		// The hit area fills the compact row's height (the row stays 34px).
		r, ok := tt.Find(label)
		if !ok || r.W < 40 || r.H < 32 {
			t.Fatalf("%s hit area: %+v, found=%v", label, r, ok)
		}
		// Clicking near the edge, away from the text, still activates.
		tt.ClickAt(r.X+r.W-2, r.Y+r.H-2)
	}
	if len(opened) != 4 || opened[2] != opened[0] || opened[3] != opened[1] {
		t.Fatalf("expanded hit areas opened wrong targets: %v", opened)
	}
}

func TestContainerIndicatorsWrapWithoutHidingFailures(t *testing.T) {
	p := pod("web", func(p *corev1.Pod) {
		for i := range 10 {
			p.Spec.Containers = append(p.Spec.Containers, corev1.Container{Name: string(rune('a' + i))})
		}
		p.Status.ContainerStatuses = append(p.Status.ContainerStatuses, corev1.ContainerStatus{
			Name: "j", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
		})
	})
	tt, _ := drawn(t, Build([]*corev1.Pod{p}, nil, "", "", false), nil)
	for _, width := range []int{1600, 800} {
		tt.SetSize(width, 500)
		first, ok := tt.Find("app: running, ready")
		if !ok {
			t.Fatal("missing first container")
		}
		last, ok := tt.Find("j: waiting, CrashLoopBackOff")
		if !ok || last.Y <= first.Y || last.X < first.X || last.X+last.W > first.X+76 || last.Y+last.H > 500 {
			t.Fatalf("failure indicator hidden at width %d: first=%+v last=%+v found=%v", width, first, last, ok)
		}
	}
}

// The Pods table keeps 34px rows though its links' hit areas are 40px,
// left-aligns its numbers under their headers, and shows a 25-character
// name whole at 1568 wide.
func TestPodsTableCompactRowsLeftAlignedValuesWholeNames(t *testing.T) {
	const long = "demo-web-5d46f8b9c7-x2k4p"
	yes := true
	owned := func(p *corev1.Pod) {
		p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "demo-web-5d46f8b9c7", Controller: &yes}}
	}
	items := []*corev1.Pod{pod(long, owned), pod("db-0", owned)}
	usage := map[string]cluster.PodUsage{"shop/" + long: {CPUMilli: 302, MemoryBytes: 64 << 20}}
	page := Build(items, usage, "", "", false)
	query, row := "", -1
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), page, nil, &query, &ui.ListState{Selected: &row}, false, t0, func(int, string, string, string) {}, nil)
	}, 1568, 600)

	first, second := mustRect(t, tt, "db-0"), mustRect(t, tt, long)
	if h := second.Y - first.Y; h < 32 || h > 36 {
		t.Fatalf("rows are %vpx apart, want 34±2", h)
	}
	for _, pair := range [][2]string{{"CPU", "0.302"}, {"Memory", "64.0 Mi"}, {"Restarts", "0"}, {"Age", "0s"}, {"Controlled By", "ReplicaSet"}} {
		head, cell := mustRect(t, tt, pair[0]), mustRect(t, tt, pair[1])
		if d := head.X - cell.X; d < -0.5 || d > 0.5 {
			t.Errorf("%s: value %q starts at %v, header at %v: not left-aligned", pair[0], pair[1], cell.X, head.X)
		}
	}
	lone := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() { ui.Text(c, long).SingleLine().Label("measure") })
	}, 1000, 100)
	if want := mustRect(t, lone, "measure").W; second.W+0.5 < want {
		t.Fatalf("name is %vpx wide, its text needs %v: cut", second.W, want)
	}
}

func TestPodsReorderAndResizeName(t *testing.T) {
	page := Build([]*corev1.Pod{pod("demo-pod")}, nil, "", "", false)
	state := ui.ListState{}
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), page, nil, nil, &state, false, t0, nil, nil)
	}, 1568, 600)
	drag := func(x, y, dx float32) {
		tt.Press(x, y)
		tt.Move(x+dx, y)
		tt.Release(x+dx, y)
	}
	cpu := mustRect(t, tt, "CPU")
	drag(cpu.X+2, cpu.Y+cpu.H/2, 60)
	if memory, cpu := mustRect(t, tt, "Memory"), mustRect(t, tt, "CPU"); memory.X >= cpu.X {
		t.Fatalf("CPU did not move after Memory: CPU %v, Memory %v", cpu, memory)
	}
	ns := mustRect(t, tt, "Namespace")
	drag(ns.X-12, ns.Y+ns.H/2, 35)
	if got := mustRect(t, tt, "Namespace").X; got != ns.X+35 {
		t.Fatalf("resizing Name moved Namespace to %v, want %v", got, ns.X+35)
	}
}

func mustRect(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %v", s, tt.Texts())
	}
	return r
}
