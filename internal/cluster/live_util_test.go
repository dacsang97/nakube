//go:build live

package cluster

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
)

var (
	gvrConfigMaps  = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	gvrSecrets     = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	gvrServices    = schema.GroupVersionResource{Version: "v1", Resource: "services"}
	gvrPVCs        = schema.GroupVersionResource{Version: "v1", Resource: "persistentvolumeclaims"}
	gvrDeployments = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
)

// waitFor polls cond every 250ms until it is true or d passes.
func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("condition not met within %s", d)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// liveCtx is a bounded context that ends with the test.
func liveCtx(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// liveClient is the typed client of s, for fixtures that must not depend on
// the code under test.
func liveClient(t *testing.T, s *Session) kubernetes.Interface {
	t.Helper()
	cs, err := s.Clientset()
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func liveMeta(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Labels: map[string]string{liveTestLabel: "true"}}
}

// quickPod is a pod that stops at once when deleted.
func quickPod(name string, labels map[string]string, containers ...corev1.Container) *corev1.Pod {
	grace := int64(0)
	meta := liveMeta(name)
	for k, v := range labels {
		meta.Labels[k] = v
	}
	return &corev1.Pod{
		ObjectMeta: meta,
		Spec: corev1.PodSpec{
			TerminationGracePeriodSeconds: &grace,
			Containers:                    containers,
		},
	}
}

func pauseContainer(name string) corev1.Container {
	return corev1.Container{Name: name, Image: "registry.k8s.io/pause:3.10"}
}

// podReady reports whether the named pod is Ready.
func podReady(ctx context.Context, cs kubernetes.Interface, ns, name string) bool {
	pod, err := cs.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return false
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// impersonatedSession is a Session that acts as user on s's context.
func impersonatedSession(t *testing.T, s *Session, user string) *Session {
	t.Helper()
	imp, err := s.impersonated(user)
	if err != nil {
		t.Fatal(err)
	}
	return imp
}
