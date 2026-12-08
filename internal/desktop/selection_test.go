package desktop

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func TestSelectedRowFollowsFilterAndQuery(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.listID = "helm"
	a.listRows = []listRow{
		{Namespace: "db", Name: "pg", Cells: []string{"db", "pg"}},
		{Namespace: "web", Name: "shop", Cells: []string{"web", "shop"}},
		{Namespace: "web", Name: "blog", Cells: []string{"web", "blog"}},
	}
	// Filtered to web, the visible rows are shop, blog. Position 1 is
	// blog, while listRows[1] is shop.
	a.catalogNamespaces = map[string][]string{"dev": {"web"}}
	a.row = 1
	a.mu.Lock()
	row, ok := a.selectedRowLocked("helm")
	a.mu.Unlock()
	if !ok || row.Name != "blog" {
		t.Fatalf("filtered selection = %+v ok=%v", row, ok)
	}
	// A query narrows further: position 0 among matches of "sho".
	a.listQuery, a.row = "sho", 0
	a.mu.Lock()
	row, ok = a.selectedRowLocked("helm")
	a.mu.Unlock()
	if !ok || row.Name != "shop" {
		t.Fatalf("queried selection = %+v ok=%v", row, ok)
	}
	a.row = 5
	a.mu.Lock()
	_, ok = a.selectedRowLocked("helm")
	a.mu.Unlock()
	if ok {
		t.Fatal("an out-of-range selection resolved")
	}
}

func TestWorkloadLogSelector(t *testing.T) {
	a := isolatedApp(t)
	a.workloadObjects["Deployment/web/api"] = &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api"},
		Spec:       appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api", "tier": "be"}}},
	}
	a.workloadObjects["CronJob/web/bare"] = &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "bare"}}
	a.workloadObjects["CronJob/web/labelled"] = &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "labelled"},
		Spec: batchv1.CronJobSpec{JobTemplate: batchv1.JobTemplateSpec{Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "report"}},
		}}}},
	}
	cases := []struct {
		id   cluster.Identity
		want string
	}{
		{cluster.Identity{Kind: "Job", Namespace: "web", Name: "report-1"}, "job-name=report-1"},
		{cluster.Identity{Kind: "Deployment", Namespace: "web", Name: "api"}, "app=api,tier=be"},
		{cluster.Identity{Kind: "CronJob", Namespace: "web", Name: "labelled"}, "app=report"},
		{cluster.Identity{Kind: "CronJob", Namespace: "web", Name: "bare"}, ""},
		{cluster.Identity{Kind: "Deployment", Namespace: "web", Name: "unwatched"}, ""},
	}
	for _, tc := range cases {
		if got := a.workloadLogSelector(tc.id); got != tc.want {
			t.Errorf("%s/%s selector = %q, want %q", tc.id.Kind, tc.id.Name, got, tc.want)
		}
	}
}
