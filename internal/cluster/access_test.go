package cluster

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	authv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

var configMapsGVR = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}

// accessClient answers allowed for get/list and denied for everything else.
// fail makes every review error.
func accessClient(calls *atomic.Int32, fail bool) *k8sfake.Clientset {
	cs := k8sfake.NewClientset()
	cs.PrependReactor("create", "selfsubjectaccessreviews", func(action clienttesting.Action) (bool, runtime.Object, error) {
		calls.Add(1)
		if fail {
			return true, nil, errors.New("apiserver unavailable")
		}
		review := action.(clienttesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		verb := review.Spec.ResourceAttributes.Verb
		review.Status.Allowed = verb == "get" || verb == "list"
		return true, review, nil
	})
	return cs
}

func TestCanIAllowedDeniedAndCached(t *testing.T) {
	var calls atomic.Int32
	s := &Session{name: "a", cs: accessClient(&calls, false)}
	list := AccessCheck{Verb: "list", GVR: configMapsGVR, Namespace: "ns"}
	del := AccessCheck{Verb: "delete", GVR: configMapsGVR, Namespace: "ns"}
	if ok, err := s.CanI(context.Background(), list); err != nil || !ok {
		t.Fatalf("list = %v, %v", ok, err)
	}
	if ok, err := s.CanI(context.Background(), del); err != nil || ok {
		t.Fatalf("delete = %v, %v", ok, err)
	}
	if ok, _ := s.CanI(context.Background(), list); !ok || calls.Load() != 2 {
		t.Fatalf("cached answer missing: ok=%v calls=%d", ok, calls.Load())
	}
}

func TestCanIErrorsAreNotCached(t *testing.T) {
	var calls atomic.Int32
	s := &Session{name: "a", cs: accessClient(&calls, true)}
	check := AccessCheck{Verb: "list", GVR: configMapsGVR}
	for range 2 {
		if _, err := s.CanI(context.Background(), check); err == nil {
			t.Fatal("expected an error")
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d; a failed answer was cached", calls.Load())
	}
}

func TestCanIAllReportsFailedIndices(t *testing.T) {
	var calls atomic.Int32
	s := &Session{name: "a", cs: accessClient(&calls, false)}
	checks := []AccessCheck{
		{Verb: "get", GVR: configMapsGVR},
		{Verb: "list"}, // invalid: no resource
		{Verb: "delete", GVR: configMapsGVR},
	}
	got, err := s.CanIAll(context.Background(), checks)
	if len(got) != 3 || !got[0] || got[1] || got[2] {
		t.Fatalf("answers = %v", got)
	}
	if err == nil || !strings.Contains(err.Error(), "check 1") || strings.Contains(err.Error(), "check 0") || strings.Contains(err.Error(), "check 2") {
		t.Fatalf("err = %v", err)
	}
}

func TestUseClearsAccessCache(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "config")
	if err := os.WriteFile(kubeconfig, []byte(twoContextKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfig)
	s := NewSessionAt(filepath.Join(dir, "context"))
	s.RefreshLoadingRules()
	var calls atomic.Int32
	check := AccessCheck{Verb: "list", GVR: configMapsGVR}

	if err := s.Use(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.cs = accessClient(&calls, false)
	s.mu.Unlock()
	for range 2 {
		if _, err := s.CanI(context.Background(), check); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1 (cached)", calls.Load())
	}

	if err := s.Use(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.cs = accessClient(&calls, false)
	s.mu.Unlock()
	if _, err := s.CanI(context.Background(), check); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d; context b reused context a's answer", calls.Load())
	}
}
