package cluster

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

// drainRecorder captures every write a drain sends.
type drainRecorder struct {
	mu        sync.Mutex
	evictions []*policyv1.Eviction
	deletes   []metav1.DeleteOptions
	patches   []metav1.PatchOptions
}

func drainFixture(t *testing.T, objects ...runtime.Object) (*Session, *k8sfake.Clientset, *drainRecorder) {
	t.Helper()
	isController := true
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1"}}
	web := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "app", OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "web-abc", Controller: &isController}}},
		Spec:       corev1.PodSpec{NodeName: "n1"},
	}
	cs := k8sfake.NewClientset(append([]runtime.Object{node, web}, objects...)...)
	cs.Resources = []*metav1.APIResourceList{{
		GroupVersion: "v1",
		APIResources: []metav1.APIResource{{Name: "pods/eviction", Kind: "Eviction", Group: "policy", Version: "v1"}},
	}}
	rec := &drainRecorder{}
	cs.PrependReactor("create", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		rec.mu.Lock()
		rec.evictions = append(rec.evictions, action.(clienttesting.CreateAction).GetObject().(*policyv1.Eviction))
		rec.mu.Unlock()
		return true, nil, nil
	})
	cs.PrependReactor("delete", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		rec.mu.Lock()
		rec.deletes = append(rec.deletes, action.(clienttesting.DeleteActionImpl).GetDeleteOptions())
		rec.mu.Unlock()
		return false, nil, nil
	})
	cs.PrependReactor("patch", "nodes", func(action clienttesting.Action) (bool, runtime.Object, error) {
		opts := action.(clienttesting.PatchActionImpl).GetPatchOptions()
		rec.mu.Lock()
		rec.patches = append(rec.patches, opts)
		rec.mu.Unlock()
		if len(opts.DryRun) > 0 {
			// A server dry run answers with the predicted object and stores nothing.
			n := node.DeepCopy()
			n.Spec.Unschedulable = true
			return true, n, nil
		}
		return false, nil, nil
	})
	return &Session{cs: cs}, cs, rec
}

func unschedulable(t *testing.T, cs *k8sfake.Clientset) bool {
	t.Helper()
	n, err := cs.CoreV1().Nodes().Get(context.Background(), "n1", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return n.Spec.Unschedulable
}

func TestCordonPatchesUnschedulable(t *testing.T) {
	s, cs, rec := drainFixture(t)
	if err := s.Cordon(context.Background(), "n1", true); err != nil {
		t.Fatal(err)
	}
	if !unschedulable(t, cs) || len(rec.patches) != 1 || len(rec.patches[0].DryRun) != 0 {
		t.Fatalf("unschedulable=%v patches=%+v", unschedulable(t, cs), rec.patches)
	}
	if err := s.Cordon(context.Background(), "n1", true); err != nil {
		t.Fatal(err)
	}
	if len(rec.patches) != 1 {
		t.Fatalf("an already cordoned node was patched again: %d patches", len(rec.patches))
	}
	if err := s.Cordon(context.Background(), "n1", false); err != nil {
		t.Fatal(err)
	}
	if unschedulable(t, cs) {
		t.Fatal("uncordon left the node unschedulable")
	}
}

func TestDrainDryRunChangesNothing(t *testing.T) {
	s, cs, rec := drainFixture(t)
	if err := s.Drain(context.Background(), "n1", DrainOptions{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if unschedulable(t, cs) {
		t.Fatal("dry-run drain cordoned the node")
	}
	if len(rec.patches) != 1 || !slices.Equal(rec.patches[0].DryRun, []string{metav1.DryRunAll}) {
		t.Fatalf("cordon patches = %+v", rec.patches)
	}
	if len(rec.evictions) != 1 || rec.evictions[0].DeleteOptions == nil || !slices.Equal(rec.evictions[0].DeleteOptions.DryRun, []string{metav1.DryRunAll}) {
		t.Fatalf("evictions = %+v", rec.evictions)
	}
	if len(rec.deletes) != 0 {
		t.Fatalf("dry-run drain deleted pods: %+v", rec.deletes)
	}
}

func TestDrainEvictsByDefault(t *testing.T) {
	s, cs, rec := drainFixture(t)
	// The fake keeps the pod after an eviction; drop it so the wait ends.
	cs.PrependReactor("get", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		rec.mu.Lock()
		evicted := len(rec.evictions) > 0
		rec.mu.Unlock()
		if !evicted {
			return false, nil, nil
		}
		return true, nil, apierrors.NewNotFound(corev1.Resource("pods"), "web-1")
	})
	if err := s.Drain(context.Background(), "n1", DrainOptions{Timeout: 10 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if !unschedulable(t, cs) {
		t.Fatal("drain did not cordon the node")
	}
	if len(rec.evictions) != 1 || rec.evictions[0].Name != "web-1" || len(rec.deletes) != 0 {
		t.Fatalf("evictions=%+v deletes=%+v", rec.evictions, rec.deletes)
	}
}

func TestDrainDaemonSetPods(t *testing.T) {
	isController := true
	ds := &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "kube-system"}}
	agent := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-1", Namespace: "kube-system", OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "DaemonSet", Name: "agent", Controller: &isController}}},
		Spec:       corev1.PodSpec{NodeName: "n1"},
	}

	s, _, rec := drainFixture(t, ds, agent)
	if err := s.Drain(context.Background(), "n1", DrainOptions{DryRun: true}); err == nil {
		t.Fatal("drain went ahead with a DaemonSet pod and no IgnoreDaemonSets")
	}
	if len(rec.evictions) != 0 {
		t.Fatalf("pods were evicted before the refusal: %+v", rec.evictions)
	}

	s, _, rec = drainFixture(t, ds, agent)
	if err := s.Drain(context.Background(), "n1", DrainOptions{DryRun: true, IgnoreDaemonSets: true}); err != nil {
		t.Fatal(err)
	}
	if len(rec.evictions) != 1 || rec.evictions[0].Name != "web-1" {
		t.Fatalf("evictions = %+v, want only web-1", rec.evictions)
	}
}

func TestDrainHelperDefaults(t *testing.T) {
	h := drainHelper(context.Background(), k8sfake.NewClientset(), DrainOptions{})
	if h.GracePeriodSeconds != -1 || h.Timeout != defaultDrainTimeout || h.DryRunStrategy != 0 {
		t.Fatalf("defaults: grace=%d timeout=%v dryRun=%v", h.GracePeriodSeconds, h.Timeout, h.DryRunStrategy)
	}
	h = drainHelper(context.Background(), k8sfake.NewClientset(), DrainOptions{GracePeriodSeconds: 30, Timeout: time.Minute})
	if h.GracePeriodSeconds != 30 || h.Timeout != time.Minute {
		t.Fatalf("overrides: grace=%d timeout=%v", h.GracePeriodSeconds, h.Timeout)
	}
}
