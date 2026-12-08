package cluster

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

func TestPodUsageFromSumsAndSortsContainers(t *testing.T) {
	item := &metricsv1beta1.PodMetrics{
		ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api"},
		Containers: []metricsv1beta1.ContainerMetrics{
			{Name: "sidecar", Usage: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("16Mi")}},
			{Name: "app", Usage: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1Gi")}},
		},
	}
	got := podUsageFrom(item)
	if got.Namespace != "web" || got.Name != "api" || got.CPUMilli != 1050 || got.MemoryBytes != (1<<30)+(16<<20) {
		t.Fatalf("pod = %+v", got)
	}
	if len(got.Containers) != 2 || got.Containers[0] != (ContainerUsage{Name: "app", CPUMilli: 1000, MemoryBytes: 1 << 30}) || got.Containers[1].Name != "sidecar" || got.Containers[1].CPUMilli != 50 {
		t.Fatalf("containers = %+v", got.Containers)
	}
	if empty := podUsageFrom(&metricsv1beta1.PodMetrics{}); empty.Containers != nil {
		t.Fatalf("a pod with no samples got invented containers: %+v", empty.Containers)
	}
}
