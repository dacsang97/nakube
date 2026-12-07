package overview

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestCountLineShowsCordonedBadge(t *testing.T) {
	held := node("n-held", true, false, "1000m", "1Gi", "8")
	held.Spec.Unschedulable = true
	nodes := map[string]*corev1.Node{"n-held": held, "n-ok": node("n-ok", true, false, "1000m", "1Gi", "8")}
	s := From(nodes, nil, nil, cluster.Usage{}, nil, time.Now())
	role, metric, window := "", "", ""
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), s, nil, "dev", &role, &metric, &window, time.Now(), nil, nil, nil)
	}, 1100, 300)
	if !tt.HasText("1 cordoned") {
		t.Fatalf("no cordoned badge: %v", tt.Texts())
	}
	held.Spec.Unschedulable = false
	s = From(nodes, nil, nil, cluster.Usage{}, nil, time.Now())
	tt.Frame()
	if tt.HasText("cordoned") {
		t.Fatal("the badge stays with no node cordoned")
	}
}
