//go:build live

package cluster

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestLiveMetrics(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 150*time.Second)

	usage, err := s.Usage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !usage.Available {
		t.Fatal("metrics API reported unavailable on OrbStack")
	}
	if len(usage.Nodes) == 0 {
		t.Fatal("no node usage")
	}

	if _, err := cs.CoreV1().Pods(ns).Create(ctx, quickPod("nk-metrics", nil, pauseContainer("pause")), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		u, err := s.Usage(ctx)
		if err == nil {
			for _, p := range u.Pods {
				if p.Namespace == ns && p.Name == "nk-metrics" {
					return
				}
			}
		}
		time.Sleep(5 * time.Second)
	}
	t.Skip("metrics-server had not sampled the new pod within 90s (scrape lag)")
}

// syncBuffer collects exec output from the reader goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLiveLogsExecForward(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 150*time.Second)

	loop := func(name string) corev1.Container {
		return corev1.Container{
			Name: name, Image: "busybox:1.36",
			Command: []string{"sh", "-c", "while true; do echo " + name + "-line; sleep 1; done"},
		}
	}
	a := loop("a")
	a.Ports = []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}}
	if _, err := cs.CoreV1().Pods(ns).Create(ctx, quickPod("nk-multi", map[string]string{"app": "nk-multi"}, a, loop("b")), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CoreV1().Services(ns).Create(ctx, &corev1.Service{
		ObjectMeta: liveMeta("nk-multi"),
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"app": "nk-multi"},
			Ports:    []corev1.ServicePort{{Port: 80, TargetPort: intstr.FromString("http")}},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 100*time.Second, func() bool { return podReady(ctx, cs, ns, "nk-multi") })

	t.Run("logs", func(t *testing.T) {
		for _, name := range []string{"a", "b"} {
			var lines []string
			waitFor(t, 30*time.Second, func() bool {
				lines = nil
				err := s.StreamLogsWith(ctx, ns, "nk-multi", LogOptions{Container: name, Timestamps: true, TailLines: 10}, func(batch []string) {
					lines = append(lines, batch...)
				})
				return err == nil && len(lines) > 0
			})
			joined := strings.Join(lines, "\n")
			if !strings.Contains(joined, name+"-line") {
				t.Fatalf("container %s lines = %q", name, joined)
			}
			// Timestamps:true prefixes an RFC3339 time.
			if !strings.HasPrefix(lines[0], "20") || !strings.Contains(lines[0], "T") {
				t.Fatalf("no timestamp prefix on %q", lines[0])
			}
		}
		err := s.StreamLogsWith(ctx, ns, "nk-multi", LogOptions{Container: "a", Previous: true}, nil)
		if err == nil {
			t.Fatal("Previous on a never-restarted container returned no error")
		}
	})

	t.Run("exec", func(t *testing.T) {
		conn, err := s.Exec(ctx, ns, "nk-multi", "a", []string{"sh", "-c", "echo nakube-exec-ok"})
		if err != nil {
			t.Fatalf("exec: %v", err)
		}
		defer conn.Close()
		out := &syncBuffer{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = io.Copy(out, conn)
		}()
		waitFor(t, 30*time.Second, func() bool { return strings.Contains(out.String(), "nakube-exec-ok") })
		conn.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("exec reader did not stop after Close")
		}
	})

	t.Run("forward-target", func(t *testing.T) {
		var pod string
		var port uint16
		waitFor(t, 60*time.Second, func() bool {
			var err error
			pod, port, err = s.ServiceForwardTarget(ctx, ns, "nk-multi", 80)
			return err == nil
		})
		if pod != "nk-multi" || port != 8080 {
			t.Fatalf("target = %s:%d, want nk-multi:8080", pod, port)
		}
	})
}
