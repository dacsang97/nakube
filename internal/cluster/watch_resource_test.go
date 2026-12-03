package cluster

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/metadata"
	metadatafake "k8s.io/client-go/metadata/fake"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"
)

var secretsGVR = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}

func metaObject(name string) *metav1.PartialObjectMetadata {
	return &metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns"},
	}
}

// fakeWatchSession returns a Session whose WatchResource uses a fake
// metadata client, and a channel that receives once the informer's watch
// is open.
func fakeWatchSession(t *testing.T, objects ...runtime.Object) (*Session, *metadatafake.FakeMetadataClient, <-chan struct{}) {
	t.Helper()
	scheme := metadatafake.NewTestScheme()
	if err := metav1.AddMetaToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	mc := metadatafake.NewSimpleMetadataClient(scheme, objects...)
	watching := make(chan struct{}, 8)
	mc.PrependWatchReactor("*", func(clienttesting.Action) (bool, watch.Interface, error) {
		watching <- struct{}{}
		return false, nil, nil
	})
	prev := newMetadataClient
	newMetadataClient = func(*rest.Config) (metadata.Interface, error) { return mc, nil }
	t.Cleanup(func() { newMetadataClient = prev })
	return &Session{cfg: &rest.Config{Host: "https://fake"}}, mc, watching
}

func waitCount(t *testing.T, n *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for n.Load() < want {
		if time.Now().After(deadline) {
			t.Fatalf("onChange fired %d times, want at least %d", n.Load(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitWatch(t *testing.T, watching <-chan struct{}) {
	t.Helper()
	select {
	case <-watching:
	case <-time.After(5 * time.Second):
		t.Fatal("informer never opened its watch")
	}
}

func createMeta(t *testing.T, mc *metadatafake.FakeMetadataClient, name string) {
	t.Helper()
	_, err := mc.Resource(secretsGVR).Namespace("ns").(metadatafake.MetadataClient).CreateFake(metaObject(name), metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWatchResourceFiresAfterListAndOnAdd(t *testing.T) {
	s, mc, watching := fakeWatchSession(t)
	var n atomic.Int32
	stop, err := s.WatchResource(context.Background(), secretsGVR, "ns", func() { n.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	waitCount(t, &n, 1) // the first list, even when empty
	waitWatch(t, watching)
	createMeta(t, mc, "db")
	waitCount(t, &n, 2)
}

func TestWatchResourceStopEndsCallbacks(t *testing.T) {
	s, mc, watching := fakeWatchSession(t)
	var n atomic.Int32
	stop, err := s.WatchResource(context.Background(), secretsGVR, "ns", func() { n.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	waitCount(t, &n, 1)
	waitWatch(t, watching)
	stop()
	before := n.Load()
	createMeta(t, mc, "late")
	time.Sleep(200 * time.Millisecond)
	if n.Load() != before {
		t.Fatalf("onChange fired after stop: %d -> %d", before, n.Load())
	}
	s.mu.Lock()
	left := len(s.resWatches)
	s.mu.Unlock()
	if left != 0 {
		t.Fatalf("stop left %d registered watches", left)
	}
}

func TestWatchResourceDropsStaleContext(t *testing.T) {
	s, mc, watching := fakeWatchSession(t)
	var n atomic.Int32
	stop, err := s.WatchResource(context.Background(), secretsGVR, "ns", func() { n.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	waitCount(t, &n, 1)
	waitWatch(t, watching)
	// Bump only the generation, as a context switch does, and leave the
	// informer running: the generation check alone must drop the callback.
	s.mu.Lock()
	s.ctxGen++
	s.mu.Unlock()
	before := n.Load()
	createMeta(t, mc, "after-switch")
	time.Sleep(200 * time.Millisecond)
	if n.Load() != before {
		t.Fatalf("a callback from the previous context ran: %d -> %d", before, n.Load())
	}
}

func TestUseStopsResourceWatches(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "config")
	if err := os.WriteFile(kubeconfig, []byte(twoContextKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfig)
	s := NewSessionAt(filepath.Join(dir, "context"))
	if err := s.Use(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	cancelled := false
	s.mu.Lock()
	gen := s.ctxGen
	s.resWatches = map[uint64]context.CancelFunc{1: func() { cancelled = true }}
	s.mu.Unlock()
	if err := s.Use(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !cancelled || s.resWatches != nil || s.ctxGen == gen {
		t.Fatalf("cancelled=%v watches=%v gen %d -> %d", cancelled, s.resWatches, gen, s.ctxGen)
	}
}

func TestWatchResourceNeedsContextAndCallback(t *testing.T) {
	if _, err := NewSession().WatchResource(context.Background(), secretsGVR, "", func() {}); !errors.Is(err, ErrNoContext) {
		t.Fatalf("err = %v, want ErrNoContext", err)
	}
	s := &Session{cfg: &rest.Config{Host: "https://fake"}}
	if _, err := s.WatchResource(context.Background(), secretsGVR, "", nil); err == nil {
		t.Fatal("a nil callback was accepted")
	}
}

func TestStripMetadataDropsAnnotationsAndManagedFields(t *testing.T) {
	obj := metaObject("db")
	obj.Annotations = map[string]string{lastAppliedAnnotation: `{"data":{"password":"c2VjcmV0"}}`}
	obj.ManagedFields = []metav1.ManagedFieldsEntry{{Manager: "kubectl"}}
	obj.Labels = map[string]string{"app": "db"}
	out, err := stripMetadata(obj)
	if err != nil {
		t.Fatal(err)
	}
	got := out.(*metav1.PartialObjectMetadata)
	if got.Annotations != nil || got.ManagedFields != nil || got.Labels["app"] != "db" {
		t.Fatalf("stripped = %+v", got.ObjectMeta)
	}
}
