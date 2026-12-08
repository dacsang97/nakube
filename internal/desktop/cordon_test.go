package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/nodes"
)

func fakeNode(name string, cordoned bool) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, CreationTimestamp: metav1.NewTime(time.Now().Add(-time.Hour))},
		Spec:       corev1.NodeSpec{Unschedulable: cordoned},
		Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}},
	}
}

// nodesApp shows the Nodes screen over a schedulable node "n-ok" and a
// cordoned one "n-held", from the watch alone.
func nodesApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := isolatedApp(t)
	a.current = "dev"
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Node", Object: fakeNode("n-ok", false)})
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Node", Object: fakeNode("n-held", true)})
	a.router.Push("/nodes")
	return a, ui.NewTester(a.view, 1568, 900)
}

func TestCordonedNodeDrawerOffersUncordonOnly(t *testing.T) {
	_, tt := nodesApp(t)
	if err := tt.Click("n-held"); err != nil {
		t.Fatal(err)
	}
	page := drawerTexts(t, tt)
	if i := slices.Index(page, "Schedulable"); i < 0 || page[i+1] != "No (cordoned)" {
		t.Fatalf("no Schedulable: No (cordoned) in %v", page)
	}
	if !slices.Contains(page, "Ready,SchedulingDisabled") {
		t.Fatalf("Status is not kubectl's Ready,SchedulingDisabled: %v", page)
	}
	uncordon := mustFind(t, tt, "Uncordon")
	if _, ok := tt.Find("Cordon"); ok {
		t.Fatal("a cordoned node offers Cordon")
	}
	tt.Move(uncordon.X+uncordon.W/2, uncordon.Y+uncordon.H/2)
	tt.Advance(700 * time.Millisecond)
	if !tt.HasText("Uncordon: mark node schedulable — new pods may be scheduled here again") {
		t.Fatalf("Uncordon has no explaining tooltip: %v", tt.Texts())
	}

	if err := tt.Click("n-ok"); err != nil {
		t.Fatal(err)
	}
	page = drawerTexts(t, tt)
	if i := slices.Index(page, "Schedulable"); i < 0 || page[i+1] != "Yes" {
		t.Fatalf("no Schedulable: Yes in %v", page)
	}
	cordon := mustFind(t, tt, "Cordon")
	if _, ok := tt.Find("Uncordon"); ok {
		t.Fatal("a schedulable node offers Uncordon")
	}
	tt.Move(2, 2)
	tt.Advance(time.Second)
	tt.Move(cordon.X+cordon.W/2, cordon.Y+cordon.H/2)
	tt.Advance(700 * time.Millisecond)
	if !tt.HasText("Cordon: mark node unschedulable — new pods won't be scheduled here") {
		t.Fatalf("Cordon has no explaining tooltip: %v", tt.Texts())
	}
}

// A cordon seen on the watch shows in the table and the drawer on the
// next frame, with no reload.
func TestWatchedCordonUpdatesBadgeNextFrame(t *testing.T) {
	a, tt := nodesApp(t)
	if err := tt.Click("n-ok"); err != nil {
		t.Fatal(err)
	}
	if n := countText(tt, "Cordoned marker"); n != 1 {
		t.Fatalf("%d cordon markers before the cordon, want n-held's", n)
	}
	a.onWatch(cluster.WatchEvent{Type: "update", Kind: "Node", Object: fakeNode("n-ok", true)})
	tt.Frame()
	if n := countText(tt, "Cordoned marker"); n != 2 {
		t.Fatalf("%d cordon markers after the cordon, want 2: %v", n, tt.Texts())
	}
	if page := drawerTexts(t, tt); !slices.Contains(page, "No (cordoned)") {
		t.Fatalf("drawer did not follow the watch: %v", page)
	}
	mustFind(t, tt, "Uncordon")
	if _, ok := tt.Find("Cordon"); ok {
		t.Fatal("still offers Cordon after the cordon")
	}

	a.onWatch(cluster.WatchEvent{Type: "update", Kind: "Node", Object: fakeNode("n-ok", false)})
	tt.Frame()
	if n := countText(tt, "Cordoned marker"); n != 1 {
		t.Fatalf("%d cordon markers after the uncordon, want 1", n)
	}
	mustFind(t, tt, "Cordon")
}

// A pod on a cordoned node says so beside its Node link.
func TestPodDrawerFlagsItsCordonedNode(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 1200)
	if _, ok := tt.Find(nodes.CordonedBadge.Text); ok {
		t.Fatal("Cordoned shows for a node that is not")
	}
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Node", Object: fakeNode("node-1", true)})
	tt.Frame()
	row := mustFind(t, tt, "Node row")
	badge := mustFind(t, tt, nodes.CordonedBadge.Text)
	if badge.Y < row.Y || badge.Y+badge.H > row.Y+row.H {
		t.Fatalf("Cordoned at %v is not in the Node row %v", badge, row)
	}
}

// A node drawer says Ready once, as its Status (not again as a condition
// chip and a condition line), and has a Metrics section.
func TestNodeDrawerListsReadyOnceWithMetrics(t *testing.T) {
	_, tt := nodesApp(t)
	if err := tt.Click("n-ok"); err != nil {
		t.Fatal(err)
	}
	page := drawerTexts(t, tt)
	n := 0
	for _, text := range page {
		if strings.Contains(text, "Ready") && !strings.HasSuffix(text, " row") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("Ready shows %d times in the node drawer: %v", n, page)
	}
	if !slices.Contains(page, "Metrics") {
		t.Fatalf("node drawer has no Metrics section: %v", page)
	}
}
