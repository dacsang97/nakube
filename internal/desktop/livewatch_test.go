package desktop

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestLiveChangesDebounceIntoOneRefetch(t *testing.T) {
	a := isolatedApp(t)
	prevDelay, prevRefetch := liveDebounce, liveRefetch
	t.Cleanup(func() { liveDebounce, liveRefetch = prevDelay, prevRefetch })
	liveDebounce = 40 * time.Millisecond
	var fetched atomic.Int32
	liveRefetch = func(_ *App, tabID, id string) {
		if tabID == "tab" && id == "configmaps" {
			fetched.Add(1)
		}
	}
	w := &liveWatch{key: "k"}
	a.mu.Lock()
	a.liveWatches = map[string]*liveWatch{"tab": w}
	a.mu.Unlock()

	for range 10 {
		a.noteLiveChange("tab", "configmaps", w)
		time.Sleep(2 * time.Millisecond)
	}
	// A change from a watch that was replaced is ignored.
	a.noteLiveChange("tab", "configmaps", &liveWatch{key: "old"})
	time.Sleep(250 * time.Millisecond)
	if got := fetched.Load(); got != 1 {
		t.Fatalf("refetches = %d, want 1", got)
	}
}

func TestBusyLiveWatchRefetchesBeforeTheStreamGoesQuiet(t *testing.T) {
	a := isolatedApp(t)
	original := liveRefetch
	t.Cleanup(func() { liveRefetch = original })
	synctest.Test(t, func(t *testing.T) {
		var calls int
		liveRefetch = func(_ *App, _, _ string) { calls++ }
		w := &liveWatch{key: "k"}
		a.liveWatches = map[string]*liveWatch{"tab": w}
		const step = liveMaxWait / 20
		for elapsed := time.Duration(0); elapsed < liveMaxWait; elapsed += step {
			a.noteLiveChange("tab", "configmaps", w)
			time.Sleep(step)
		}
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("refetches while stream was busy = %d, want 1", calls)
		}
		a.noteLiveChange("tab", "configmaps", w)
		time.Sleep(liveDebounce)
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("refetches after final changes = %d, want 2", calls)
		}
	})
}

func TestFailedLiveSetupIsScopedAndManualRefreshCanRetry(t *testing.T) {
	a := isolatedApp(t)
	a.active = "tab"
	w := &liveWatch{key: "k"}
	a.liveWatches = map[string]*liveWatch{"tab": w}
	// No open context: WatchResource cannot create a client.
	a.startLiveWatch("tab", "configmaps", schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}, "", w)
	if !a.liveUnavailable() {
		t.Fatal("failed watch was reported as available")
	}
	a.active = "other"
	if a.liveUnavailable() {
		t.Fatal("failed watch affected an unrelated tab")
	}
	a.active = "tab"
	a.retryLiveWatch()
	if a.liveUnavailable() || a.liveWatches["tab"] != nil {
		t.Fatal("manual refresh did not release the failed watch for a new attempt")
	}
}

func TestClosingTabStopsItsWatch(t *testing.T) {
	a := isolatedApp(t)
	a.showScreen("configmaps", false)
	tab := a.active
	var stopped atomic.Bool
	a.mu.Lock()
	a.liveWatches = map[string]*liveWatch{tab: {key: "k", stop: func() { stopped.Store(true) }}}
	a.mu.Unlock()
	a.closeTab(tab)
	a.pruneLiveWatches()
	if !stopped.Load() {
		t.Fatal("closing the tab left its watch running")
	}
	a.mu.Lock()
	left := len(a.liveWatches)
	a.mu.Unlock()
	if left != 0 {
		t.Fatalf("watches left = %d", left)
	}
}

func TestLeavingTableScreenOrContextStopsWatch(t *testing.T) {
	a := isolatedApp(t)
	a.showScreen("configmaps", false)
	tab := a.active
	var screenStop, contextStop atomic.Bool
	a.mu.Lock()
	a.liveWatches = map[string]*liveWatch{tab: {key: "k", stop: func() { screenStop.Store(true) }}}
	a.mu.Unlock()
	a.syncLiveWatch("overview")
	if !screenStop.Load() {
		t.Fatal("a non-table screen kept the watch")
	}

	a.mu.Lock()
	a.liveWatches = map[string]*liveWatch{tab: {key: "k", stop: func() { contextStop.Store(true) }}}
	a.mu.Unlock()
	a.onContextOpened()
	if !contextStop.Load() {
		t.Fatal("a context switch kept the old context's watch")
	}
}

func TestRefreshInPlaceKeepsRowsOnFailure(t *testing.T) {
	a := isolatedApp(t)
	a.ensureTabs()
	tab := a.active
	a.mu.Lock()
	b := a.bodies[tab]
	b.listID = "configmaps"
	b.listRows = []listRow{{Namespace: "web", Name: "kept"}}
	a.projectListLocked(b)
	a.mu.Unlock()

	// No context is open, so the refetch fails fast.
	a.refreshInPlace(tab, "configmaps")
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.listRows) != 1 || a.listRows[0].Name != "kept" || a.listLoading || a.listErr == "" {
		t.Fatalf("rows=%v loading=%v err=%q", a.listRows, a.listLoading, a.listErr)
	}
}

func TestRefreshInPlaceDropsAnswerForAnotherScreen(t *testing.T) {
	a := isolatedApp(t)
	a.ensureTabs()
	tab := a.active
	a.mu.Lock()
	b := a.bodies[tab]
	b.listID = "secrets"
	gen := b.listGen
	a.mu.Unlock()
	a.refreshInPlace(tab, "configmaps")
	a.mu.Lock()
	defer a.mu.Unlock()
	if b.listGen != gen || b.listErr != "" {
		t.Fatalf("a refetch for a screen the tab left touched it: gen %d -> %d err=%q", gen, b.listGen, b.listErr)
	}
}
