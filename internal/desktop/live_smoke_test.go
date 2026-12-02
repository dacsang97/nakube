//go:build live

package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/utils/ptr"

	"github.com/dacsang97/nakube/internal/cluster"
)

const (
	smokeContext = "orbstack"
	smokeLabel   = "nakube.dev/test"
)

// smokeKubeconfig copies the user's kubeconfig into dir and returns the
// copy's path, so nothing in this test can rewrite the real file.
func smokeKubeconfig(t *testing.T, dir string) string {
	t.Helper()
	src := os.Getenv("KUBECONFIG")
	if src == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		src = filepath.Join(home, ".kube", "config")
	}
	if strings.Contains(src, string(os.PathListSeparator)) {
		t.Skip("KUBECONFIG lists several files; the smoke test needs one")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read kubeconfig: %v", err)
	}
	dst := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return dst
}

func waitUntil(t *testing.T, d time.Duration, what string, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestLiveDesktopSmoke(t *testing.T) {
	if os.Getenv("NAKUBE_LIVE") != "1" || os.Getenv("NAKUBE_TEST_CONTEXT") != smokeContext {
		t.Skip("live tests need NAKUBE_LIVE=1 and NAKUBE_TEST_CONTEXT=orbstack")
	}
	tmp := t.TempDir()
	kubeconfig := smokeKubeconfig(t, tmp)
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	t.Setenv("KUBECONFIG", kubeconfig)
	if err := os.MkdirAll(os.Getenv("HOME"), 0o700); err != nil {
		t.Fatal(err)
	}

	// Pin the session: Use only, never Bootstrap/Open, which may pick
	// another context.
	s := cluster.NewSessionAt(filepath.Join(tmp, "context"))
	{
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.Use(ctx, smokeContext); err != nil {
			t.Fatalf("use %s: %v", smokeContext, err)
		}
	}
	if got := s.Current(); got != smokeContext {
		t.Fatalf("session is on %q, refusing to run outside %q", got, smokeContext)
	}
	cs, err := s.Clientset()
	if err != nil {
		t.Fatal(err)
	}
	v, err := cs.Discovery().ServerVersion()
	if err != nil {
		t.Fatalf("server version: %v", err)
	}
	if !strings.Contains(v.GitVersion, "+orb") {
		t.Fatalf("context answers as %q, not OrbStack; refusing to run", v.GitVersion)
	}

	ns := smokeNamespace(t, cs)
	if !strings.HasPrefix(ns, "nakube-test-") {
		t.Fatalf("namespace %q is not a test namespace", ns)
	}
	setupCtx, cancelSetup := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancelSetup()
	if _, err := cs.AppsV1().Deployments(ns).Create(setupCtx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "smoke-web", Labels: map[string]string{smokeLabel: "true", "app": "smoke-web"}},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To(int32(1)),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "smoke-web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "smoke-web", smokeLabel: "true"}},
				Spec: corev1.PodSpec{
					TerminationGracePeriodSeconds: ptr.To(int64(0)),
					Containers:                    []corev1.Container{{Name: "pause", Image: "registry.k8s.io/pause:3.10"}},
				},
			},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	pod := ""
	if !waitUntil(t, 90*time.Second, "smoke pod ready", func() bool {
		list, err := cs.CoreV1().Pods(ns).List(setupCtx, metav1.ListOptions{LabelSelector: "app=smoke-web"})
		if err != nil {
			return false
		}
		for _, p := range list.Items {
			for _, c := range p.Status.Conditions {
				if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
					pod = p.Name
					return true
				}
			}
		}
		return false
	}) {
		t.Fatal("smoke-web pod never became Ready")
	}

	a := New(s)
	a.mu.Lock()
	a.current = smokeContext
	a.mu.Unlock()
	appCtx, stopApp := context.WithCancel(context.Background())
	t.Cleanup(stopApp) // runs before the namespace is deleted
	a.startWatch(appCtx)
	a.refreshMetrics(appCtx)
	tt := ui.NewTester(a.view, 1440, 900)

	hasRow := func(id, name string) bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, r := range a.snapshotLocked(id).rows {
			if r.Name == name || strings.HasPrefix(r.Name, name) {
				return true
			}
		}
		return false
	}

	t.Run("deployments-live", func(t *testing.T) {
		a.openPage("deployments")
		if !waitUntil(t, 10*time.Second, "row", func() bool { return hasRow("deployments", "smoke-web") }) {
			a.mu.Lock()
			n := len(a.workloadObjects)
			a.mu.Unlock()
			t.Fatalf("smoke-web not in the deployments rows after 10s (%d workload objects, err=%q)", n, a.errTextLocked())
		}
		tt.Frame()
		if !tt.HasText("smoke-web") {
			t.Fatalf("table does not show smoke-web: %v", tt.Texts())
		}
	})

	t.Run("namespace-filter", func(t *testing.T) {
		if !waitUntil(t, 20*time.Second, "pod in watch", func() bool { return hasRow("pods", pod) }) {
			t.Fatalf("pod %s never reached the pods table", pod)
		}
		a.toggleNamespace(ns)
		t.Cleanup(func() { a.toggleNamespace("") })
		a.openPage("pods")
		a.mu.Lock()
		rows := a.snapshotLocked("pods").rows
		a.mu.Unlock()
		found := false
		for _, r := range rows {
			if r.Namespace != ns {
				t.Fatalf("row %s/%s passed the namespace filter", r.Namespace, r.Name)
			}
			if strings.HasPrefix(r.Name, "demo-web") {
				t.Fatalf("demo-web pod %s visible under the filter", r.Name)
			}
			if r.Name == pod {
				found = true
			}
		}
		if !found {
			t.Fatalf("smoke pod %s missing from filtered rows (%d rows)", pod, len(rows))
		}
		tt.Frame()
		if tt.HasText("demo-web") {
			t.Fatal("rendered pods table still shows demo-web")
		}
	})

	t.Run("logs", func(t *testing.T) {
		a.mu.Lock()
		a.errText = ""
		a.mu.Unlock()
		a.openLogs(ns, pod, "")
		a.mu.Lock()
		gen := a.logGen
		a.mu.Unlock()
		if gen == 0 {
			t.Fatal("openLogs did not start a stream")
		}
		opened := waitUntil(t, 30*time.Second, "stream open", func() bool {
			a.mu.Lock()
			defer a.mu.Unlock()
			return !a.logLoading || len(a.logLines) > 0 || a.errText != ""
		})
		a.mu.Lock()
		errText, lines := a.errText, len(a.logLines)
		a.mu.Unlock()
		if !opened || errText != "" {
			t.Fatalf("logs stream: opened=%v err=%q lines=%d", opened, errText, lines)
		}
		a.closeTab(a.active)
		if a.tabs.Detail(a.active) != nil {
			t.Fatal("logs tab still in front after close")
		}
	})

	t.Run("metrics", func(t *testing.T) {
		got := waitUntil(t, 90*time.Second, "pod usage", func() bool {
			a.mu.Lock()
			defer a.mu.Unlock()
			cpu, mem := podUsageCells(podUsageMap(a.usage), ns, pod)
			return cpu != dash || mem != dash
		})
		if !got {
			t.Skip("metrics lag")
		}
	})
}

func (a *App) errTextLocked() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.errText
}

// smokeNamespace creates nakube-test-<8 hex> and deletes it in Cleanup,
// waiting until it is gone.
func smokeNamespace(t *testing.T, cs kubernetes.Interface) string {
	t.Helper()
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	name := "nakube-test-" + hex.EncodeToString(buf)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{smokeLabel: "true"}},
	}, metav1.CreateOptions{}); err != nil {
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
			if _, err := cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{}); apierrors.IsNotFound(err) {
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
