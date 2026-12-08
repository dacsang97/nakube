//go:build live

package cluster

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	liveContext   = "orbstack"
	liveNSPrefix  = "nakube-test-"
	liveTestLabel = "nakube.dev/test"
)

// liveSession opens the orbstack context and nothing else. It skips unless
// NAKUBE_LIVE=1 and NAKUBE_TEST_CONTEXT=orbstack. The selected context is
// written to a temp file, never to the state file the MCP process reads.
func liveSession(t *testing.T) *Session {
	t.Helper()
	if os.Getenv("NAKUBE_LIVE") != "1" || os.Getenv("NAKUBE_TEST_CONTEXT") != liveContext {
		t.Skip("live tests need NAKUBE_LIVE=1 and NAKUBE_TEST_CONTEXT=orbstack")
	}
	s := NewSessionAt(filepath.Join(t.TempDir(), "context"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.Use(ctx, liveContext); err != nil {
		t.Fatalf("use %s: %v", liveContext, err)
	}
	if got := s.Current(); got != liveContext {
		t.Fatalf("session is on %q, refusing to run outside %q", got, liveContext)
	}
	cs, err := s.Clientset()
	if err != nil {
		t.Fatal(err)
	}
	// The context name alone could point anywhere; OrbStack's server
	// version carries "+orb".
	v, err := cs.Discovery().ServerVersion()
	if err != nil {
		t.Fatalf("server version: %v", err)
	}
	if !strings.Contains(v.GitVersion, "+orb") {
		t.Fatalf("context %q answers as %q, not OrbStack; refusing to run", liveContext, v.GitVersion)
	}
	return s
}

// requireTestNamespace stops a live test from writing outside its own
// throwaway namespace.
func requireTestNamespace(t *testing.T, ns string) {
	t.Helper()
	if !strings.HasPrefix(ns, liveNSPrefix) {
		t.Fatalf("namespace %q is not a %s* test namespace; refusing to write", ns, liveNSPrefix)
	}
}

// liveNamespace creates nakube-test-<8 hex>, labelled nakube.dev/test=true,
// and deletes it in Cleanup, waiting until it is gone.
func liveNamespace(t *testing.T, s *Session) string {
	t.Helper()
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	name := liveNSPrefix + hex.EncodeToString(buf)
	requireTestNamespace(t, name)
	cs, err := s.Clientset()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{liveTestLabel: "true"}},
	}, metav1.CreateOptions{FieldManager: fieldManager})
	if err != nil {
		t.Fatalf("create namespace %s: %v", name, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		fg := metav1.DeletePropagationForeground
		if err := cs.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{PropagationPolicy: &fg}); err != nil && !apierrors.IsNotFound(err) {
			t.Errorf("delete namespace %s: %v", name, err)
			return
		}
		for {
			_, err := cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				return
			}
			select {
			case <-ctx.Done():
				t.Errorf("namespace %s still present after cleanup", name)
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
	return name
}

func TestLiveNamespaceSmoke(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	cs, err := s.Clientset()
	if err != nil {
		t.Fatal(err)
	}
	got, err := cs.CoreV1().Namespaces().Get(context.Background(), ns, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Labels[liveTestLabel] != "true" {
		t.Fatalf("labels = %v", got.Labels)
	}
}
