package cluster

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
)

func captureDelete(t *testing.T) (*Session, *metav1.DeleteOptions, *int) {
	t.Helper()
	var got metav1.DeleteOptions
	calls := 0
	dyn := fake.NewSimpleDynamicClient(runtime.NewScheme())
	dyn.PrependReactor("delete", "*", func(action clienttesting.Action) (bool, runtime.Object, error) {
		calls++
		got = action.(clienttesting.DeleteActionImpl).DeleteOptions
		return true, nil, nil
	})
	return &Session{dyn: dyn}, &got, &calls
}

func TestDeleteWithPropagationAndGrace(t *testing.T) {
	s, got, _ := captureDelete(t)
	grace := int64(30)
	err := s.DeleteWith(context.Background(), Identity{Kind: "Deployment", Namespace: "ns", Name: "web"}, DeleteOptions{Propagation: "Foreground", GracePeriodSeconds: &grace})
	if err != nil {
		t.Fatal(err)
	}
	if got.PropagationPolicy == nil || *got.PropagationPolicy != metav1.DeletePropagationForeground {
		t.Fatalf("propagation = %v", got.PropagationPolicy)
	}
	if got.GracePeriodSeconds == nil || *got.GracePeriodSeconds != 30 {
		t.Fatalf("grace = %v", got.GracePeriodSeconds)
	}
}

func TestDeleteKeepsServerDefaults(t *testing.T) {
	s, got, calls := captureDelete(t)
	if err := s.Delete(context.Background(), Identity{Kind: "ConfigMap", Namespace: "ns", Name: "c"}); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || got.PropagationPolicy != nil || got.GracePeriodSeconds != nil {
		t.Fatalf("calls=%d opts=%+v", *calls, got)
	}
}

func TestForceDeletePodZeroGrace(t *testing.T) {
	s, got, _ := captureDelete(t)
	if err := s.DeleteWith(context.Background(), Identity{Kind: "Pod", Namespace: "ns", Name: "p"}, DeleteOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if got.GracePeriodSeconds == nil || *got.GracePeriodSeconds != 0 {
		t.Fatalf("grace = %v", got.GracePeriodSeconds)
	}
}

func TestDeleteWithRefusesBadOptionsBeforeRequest(t *testing.T) {
	cases := []struct {
		id   Identity
		opts DeleteOptions
	}{
		{Identity{Kind: "Deployment", Namespace: "ns", Name: "web"}, DeleteOptions{Force: true}},
		{Identity{Kind: "Pod", Namespace: "ns", Name: "p"}, DeleteOptions{Propagation: "Sideways"}},
		{Identity{Kind: "Pod", Namespace: "ns", Name: "p"}, DeleteOptions{GracePeriodSeconds: new(int64(-1))}},
	}
	for _, c := range cases {
		s, _, calls := captureDelete(t)
		if err := s.DeleteWith(context.Background(), c.id, c.opts); err == nil {
			t.Errorf("DeleteWith(%+v, %+v) succeeded", c.id, c.opts)
		}
		if *calls != 0 {
			t.Errorf("DeleteWith(%+v, %+v) sent a request", c.id, c.opts)
		}
	}
}
