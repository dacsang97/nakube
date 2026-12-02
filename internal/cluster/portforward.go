package cluster

import (
	"context"
	"fmt"
	"io"
	"net/http"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

// Forward is one port-forward this process started. It binds localhost only.
type Forward struct {
	Namespace string
	Pod       string
	Local     uint16
	Remote    uint16
	stop      chan struct{}
}

// Stop closes the forward.
func (f *Forward) Stop() {
	if f == nil || f.stop == nil {
		return
	}
	select {
	case <-f.stop:
	default:
		close(f.stop)
	}
}

// PortForward dials pods/{name}/portforward and binds 127.0.0.1 only.
func (s *Session) PortForward(ctx context.Context, namespace, pod string, local, remote uint16) (*Forward, error) {
	if pod == "" {
		return nil, fmt.Errorf("port-forward requires a pod")
	}
	cs, err := s.clientset()
	if err != nil {
		return nil, err
	}
	cfg, err := s.RESTConfig()
	if err != nil {
		return nil, err
	}
	req := cs.CoreV1().RESTClient().Post().
		Resource("pods").
		Namespace(namespace).
		Name(pod).
		SubResource("portforward").
		URL()
	transport, upgrader, err := spdy.RoundTripperFor(cfg)
	if err != nil {
		return nil, err
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req)
	stop := make(chan struct{})
	ready := make(chan struct{})
	pf, err := portforward.NewOnAddresses(dialer, []string{"127.0.0.1"}, []string{fmt.Sprintf("%d:%d", local, remote)}, stop, ready, io.Discard, io.Discard)
	if err != nil {
		return nil, err
	}
	go func() { _ = pf.ForwardPorts() }()
	select {
	case <-ready:
	case <-ctx.Done():
		close(stop)
		return nil, ctx.Err()
	}
	return &Forward{Namespace: namespace, Pod: pod, Local: local, Remote: remote, stop: stop}, nil
}

// ReadyPod lists EndpointSlices and returns one ready pod for the service.
func (s *Session) ReadyPod(ctx context.Context, namespace, service string) (string, error) {
	cs, err := s.clientset()
	if err != nil {
		return "", err
	}
	selector := labels.Set{"kubernetes.io/service-name": service}.AsSelector().String()
	list, err := cs.DiscoveryV1().EndpointSlices(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return "", err
	}
	return ReadyPodForService(list.Items, service)
}

// ReadyPodForService returns one ready endpoint pod. It refuses when none is ready.
// A nil Ready condition means ready.
func ReadyPodForService(slices []discoveryv1.EndpointSlice, service string) (string, error) {
	for i := range slices {
		slice := &slices[i]
		if slice.Labels["kubernetes.io/service-name"] != service {
			continue
		}
		for _, ep := range slice.Endpoints {
			if ep.Conditions.Ready != nil && !*ep.Conditions.Ready {
				continue
			}
			if ep.TargetRef != nil && ep.TargetRef.Kind == "Pod" && ep.TargetRef.Name != "" {
				return ep.TargetRef.Name, nil
			}
		}
	}
	return "", fmt.Errorf("no ready pod for service %s", service)
}

// ServiceForwardTarget picks one ready pod behind service and maps the
// service port to that pod's container port, resolving named and numeric
// targetPorts. It only reads; it does not start a forward.
func (s *Session) ServiceForwardTarget(ctx context.Context, namespace, service string, port int32) (string, uint16, error) {
	cs, err := s.clientset()
	if err != nil {
		return "", 0, err
	}
	svc, err := cs.CoreV1().Services(namespace).Get(ctx, service, metav1.GetOptions{})
	if err != nil {
		return "", 0, err
	}
	podName, err := s.ReadyPod(ctx, namespace, service)
	if err != nil {
		return "", 0, err
	}
	pod, err := cs.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return "", 0, err
	}
	target, err := ResolveTargetPort(svc, pod, port)
	if err != nil {
		return "", 0, err
	}
	return podName, target, nil
}

// ResolveTargetPort maps a service port to the pod's container port. An
// unset targetPort means the service port itself. A named targetPort must
// match a container port name in pod.
func ResolveTargetPort(svc *corev1.Service, pod *corev1.Pod, port int32) (uint16, error) {
	if svc == nil || pod == nil {
		return 0, fmt.Errorf("service and pod are required")
	}
	var sp *corev1.ServicePort
	for i := range svc.Spec.Ports {
		if svc.Spec.Ports[i].Port == port {
			sp = &svc.Spec.Ports[i]
			break
		}
	}
	if sp == nil {
		return 0, fmt.Errorf("service %s has no port %d", svc.Name, port)
	}
	target := sp.Port
	switch {
	case sp.TargetPort.Type == intstr.String:
		name := sp.TargetPort.StrVal
		found := false
		for _, c := range pod.Spec.Containers {
			for _, cp := range c.Ports {
				if cp.Name == name {
					target, found = cp.ContainerPort, true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			return 0, fmt.Errorf("pod %s has no container port named %q", pod.Name, name)
		}
	case sp.TargetPort.IntVal != 0:
		target = sp.TargetPort.IntVal
	}
	if target < 1 || target > 65535 {
		return 0, fmt.Errorf("target port %d is out of range", target)
	}
	return uint16(target), nil
}
