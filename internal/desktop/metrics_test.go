package desktop

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

// cell reads one named column of a row.
func cell(t *testing.T, cols []string, row listRow, name string) string {
	t.Helper()
	i := slices.Index(cols, name)
	if i < 0 || i >= len(row.Cells) {
		t.Fatalf("no %q column in %v", name, cols)
	}
	return row.Cells[i]
}

func TestPodTableUsageCells(t *testing.T) {
	pods := map[string]*corev1.Pod{
		"a": {ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api"}},
		"b": {ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "no-metrics"}},
	}
	usage := map[string]cluster.PodUsage{
		"web/api": {Namespace: "web", Name: "api", CPUMilli: 1050, MemoryBytes: 3 * 1024 * 1024},
	}
	cols, rows := podTable(pods, usage)
	if len(rows) != 2 {
		t.Fatalf("rows %d", len(rows))
	}
	for _, row := range rows {
		cpu, mem := cell(t, cols, row, "CPU"), cell(t, cols, row, "Memory")
		switch row.Name {
		case "api":
			if cpu != "1050m" || mem != "3.0 Mi" {
				t.Fatalf("api cells %v", row.Cells)
			}
		case "no-metrics":
			if cpu != "—" || mem != "—" {
				t.Fatalf("no-metrics cells %v", row.Cells)
			}
		default:
			t.Fatalf("unexpected row %s", row.Name)
		}
	}
}

func TestPodTableWithoutMetrics(t *testing.T) {
	pods := map[string]*corev1.Pod{
		"a": {ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api"}},
	}
	cols, rows := podTable(pods, podUsageMap(cluster.Usage{}))
	if len(rows) != 1 || cell(t, cols, rows[0], "CPU") != "—" || cell(t, cols, rows[0], "Memory") != "—" {
		t.Fatalf("unavailable metrics invented a number: %v %v", cols, rows)
	}
}
