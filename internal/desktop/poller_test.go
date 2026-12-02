package desktop

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/dacsang97/nakube/internal/cluster"
)

func isolatedApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
	return New(cluster.NewSession())
}

func TestRefreshMetricsCancelsPreviousPoller(t *testing.T) {
	a := isolatedApp(t)
	first := a.restartMetrics(context.Background())
	done := make(chan struct{})
	go func() {
		a.pollMetrics(first)
		close(done)
	}()
	// The poller samples once (the session has no context, so it records
	// an error) and then waits on its ticker.
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.mu.Lock()
		seen := a.metricsSeen
		a.mu.Unlock()
		if seen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("poller never sampled")
		}
		time.Sleep(10 * time.Millisecond)
	}

	second := a.restartMetrics(context.Background())
	if first.Err() == nil {
		t.Fatal("starting a new poller left the previous one running")
	}
	if second.Err() != nil {
		t.Fatal("the new poller was cancelled")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the cancelled poller did not exit")
	}
}

func TestCancelledPollerDropsLateSample(t *testing.T) {
	a := isolatedApp(t)
	ctx := a.restartMetrics(context.Background())
	a.restartMetrics(context.Background())
	a.pollMetrics(ctx) // already cancelled: returns without recording
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.metricsSeen || a.usageErr != nil {
		t.Fatalf("a cancelled poller recorded a sample: seen=%v err=%v", a.metricsSeen, a.usageErr)
	}
}
