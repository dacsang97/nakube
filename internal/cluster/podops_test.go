package cluster

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestEvictPodUsesEvictionSubresource(t *testing.T) {
	cs := k8sfake.NewClientset()
	var got *policyv1.Eviction
	cs.PrependReactor("create", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			t.Errorf("subresource = %q", action.GetSubresource())
			return true, nil, nil
		}
		got = action.(clienttesting.CreateAction).GetObject().(*policyv1.Eviction)
		return true, nil, nil
	})
	cs.PrependReactor("delete", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		t.Error("evict deleted the pod directly")
		return true, nil, nil
	})
	s := &Session{cs: cs}
	if err := s.EvictPod(context.Background(), "ns", "web-1"); err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Name != "web-1" || got.Namespace != "ns" {
		t.Fatalf("eviction = %+v", got)
	}
}

func TestEvictPodBlockedByBudget(t *testing.T) {
	cs := k8sfake.NewClientset()
	cs.PrependReactor("create", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewTooManyRequests("Cannot evict pod as it would violate the pod's disruption budget.", 0)
	})
	s := &Session{cs: cs}
	if err := s.EvictPod(context.Background(), "ns", "web-1"); !errors.Is(err, ErrEvictionBlocked) {
		t.Fatalf("err = %v", err)
	}
}

func forwardFixtures() (*corev1.Service, *corev1.Pod) {
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "ns"},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{
			{Name: "http", Port: 80, TargetPort: intstr.FromString("http")},
			{Name: "metrics", Port: 9090, TargetPort: intstr.FromInt32(9100)},
			{Name: "same", Port: 7000},
			{Name: "ghost", Port: 81, TargetPort: intstr.FromString("nope")},
		}},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "ns"},
		Spec: corev1.PodSpec{Containers: []corev1.Container{
			{Name: "sidecar", Ports: []corev1.ContainerPort{{Name: "admin", ContainerPort: 15000}}},
			{Name: "app", Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}}},
		}},
	}
	return svc, pod
}

func TestResolveTargetPort(t *testing.T) {
	svc, pod := forwardFixtures()
	cases := []struct {
		port    int32
		want    uint16
		wantErr bool
	}{
		{80, 8080, false},
		{9090, 9100, false},
		{7000, 7000, false},
		{81, 0, true},
		{443, 0, true},
	}
	for _, c := range cases {
		got, err := ResolveTargetPort(svc, pod, c.port)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("ResolveTargetPort(%d) = %d, %v; want %d, err=%v", c.port, got, err, c.want, c.wantErr)
		}
	}
}

func TestServiceForwardTarget(t *testing.T) {
	svc, pod := forwardFixtures()
	ready := true
	slice := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Name: "web-abc", Namespace: "ns", Labels: map[string]string{discoveryv1.LabelServiceName: "web"}},
		Endpoints: []discoveryv1.Endpoint{{
			Conditions: discoveryv1.EndpointConditions{Ready: &ready},
			TargetRef:  &corev1.ObjectReference{Kind: "Pod", Name: "web-1", Namespace: "ns"},
		}},
	}
	s := &Session{cs: k8sfake.NewClientset(svc, pod, slice)}
	name, port, err := s.ServiceForwardTarget(context.Background(), "ns", "web", 80)
	if err != nil {
		t.Fatal(err)
	}
	if name != "web-1" || port != 8080 {
		t.Fatalf("target = %s:%d", name, port)
	}
}
