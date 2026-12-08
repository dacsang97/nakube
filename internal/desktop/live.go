package desktop

import (
	"context"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
)

// liveDebounce is how long a table waits after the last change before it
// refetches. Tests shorten it.
var liveDebounce = 300 * time.Millisecond

// A busy stream still refreshes within this window, rather than waiting
// indefinitely for a pause between events.
const liveMaxWait = 2 * time.Second

// liveRefetch refreshes one tab's fetched list in place. Tests replace it to
// count refetches.
var liveRefetch = (*App).refreshInPlace

// onContextOpened resets the caches that belong to one kube context and
// starts their loads in the background. Bootstrap and switchContext call it
// right after startWatch. It makes no cluster call itself and may run more
// than once for the same context.
func (a *App) onContextOpened() {
	name := a.session.Current()
	a.mu.Lock()
	a.crds = nil
	a.crdsErr = ""
	a.crdsReady = false
	a.listAccess = nil
	a.verbAccess = nil
	a.accessErr = ""
	a.nsFilter = a.namespaceSelectionLocked()
	watches := a.liveWatches
	a.liveWatches = nil
	a.mu.Unlock()
	for _, w := range watches {
		w.close()
	}
	a.invalidate()
	if name == "" {
		return
	}
	go a.loadCRDs(name)
	go a.loadListAccess(name)
}

// loadCRDs fills the Custom Resources section. A result for a context that
// is no longer open is dropped.
func (a *App) loadCRDs(contextName string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	crds, err := a.session.ListCRDs(ctx)
	if a.session.Current() != contextName {
		return
	}
	a.mu.Lock()
	a.crds = crds
	a.crdsErr = ""
	if err != nil {
		a.crdsErr = publicError(err)
	}
	a.crdsReady = true
	selected := a.selected
	a.mu.Unlock()
	a.invalidate()
	// A CRD screen opened before discovery finished showed a waiting
	// notice; list it now.
	if strings.HasPrefix(selected, crScreenPrefix) {
		a.loadList(selected)
	}
}

// sidebarGVRs are the resources sidebar items list, checked for "list".
func sidebarGVRs() []schema.GroupVersionResource {
	seen := map[schema.GroupVersionResource]bool{}
	var out []schema.GroupVersionResource
	add := func(g schema.GroupVersionResource) {
		if g.Resource != "" && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	for _, id := range append([]string{"pods"}, controllerIDs...) {
		add(workloadKind(id).GVR)
	}
	for _, kind := range GenericKinds() {
		add(kind.GVR)
	}
	return out
}

// loadListAccess asks once per sidebar resource whether the user may list
// it cluster-wide. A failed check is left out (draws normally) and noted in
// accessErr; only an explicit denial mutes an item.
func (a *App) loadListAccess(contextName string) {
	gvrs := sidebarGVRs()
	checks := make([]cluster.AccessCheck, len(gvrs))
	for i, g := range gvrs {
		checks[i] = cluster.AccessCheck{Verb: "list", GVR: g}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	answers, err := a.session.CanIAll(ctx, checks)
	if a.session.Current() != contextName {
		return
	}
	access := make(map[schema.GroupVersionResource]bool, len(gvrs))
	for i, g := range gvrs {
		// With a partial failure a false may mean "unknown"; keep only the
		// answers that cannot be a failure.
		if err == nil || answers[i] {
			access[g] = answers[i]
		}
	}
	a.mu.Lock()
	a.listAccess = access
	a.accessErr = ""
	if err != nil {
		a.accessErr = publicError(err)
	}
	a.mu.Unlock()
	a.invalidate()
}

// actionCheck maps a gated action on a row to the access it needs. ok is
// false for actions that are not gated.
func actionCheck(row listRow, action string) (cluster.AccessCheck, bool) {
	id := row.Identity
	if id.GVR.Resource == "" {
		return cluster.AccessCheck{}, false
	}
	check := cluster.AccessCheck{GVR: id.GVR, Namespace: id.Namespace}
	switch action {
	case "delete":
		check.Verb = "delete"
	case "scale":
		check.Verb, check.Subresource = "update", "scale"
	case "restart", "cordon", "uncordon", "suspend", "resume":
		check.Verb = "patch"
	case "edit":
		// Saving the YAML editor; the pencil itself always opens it, read-only when denied.
		check.Verb = "patch"
	case "drain":
		check.Verb = "patch"
	case "evict":
		check.Verb, check.Subresource = "create", "eviction"
	case "trigger":
		check.Verb, check.GVR = "create", workloadKind("jobs").GVR
	default:
		return cluster.AccessCheck{}, false
	}
	return check, true
}

// actionAllowed reports whether to draw a gated action. An unchecked action
// draws (and a check starts in the background); only a denial hides it.
func (a *App) actionAllowed(row listRow, action string) bool {
	check, gated := actionCheck(row, action)
	if !gated {
		return true
	}
	a.mu.Lock()
	allowed, known := a.verbAccess[check]
	if !known {
		if a.verbAccess == nil {
			a.verbAccess = map[cluster.AccessCheck]bool{}
		}
		// Optimistic until answered, and the entry stops a second check.
		a.verbAccess[check] = true
	}
	a.mu.Unlock()
	if !known {
		go a.checkVerb(a.session.Current(), check)
		return true
	}
	return allowed
}

func (a *App) checkVerb(contextName string, check cluster.AccessCheck) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	allowed, err := a.session.CanI(ctx, check)
	if a.session.Current() != contextName {
		return
	}
	a.mu.Lock()
	if err != nil {
		a.accessErr = publicError(err)
	} else if a.verbAccess != nil {
		a.verbAccess[check] = allowed
	}
	a.mu.Unlock()
	if err == nil && !allowed {
		a.invalidate()
	}
}

// liveTargetLocked is what a fetched table screen watches: its resource and
// the single selected namespace (or all). ok is false for screens that are
// not live-watched tables. Callers hold a.mu.
func (a *App) liveTargetLocked(id string) (schema.GroupVersionResource, string, bool) {
	kind, ok := a.kindForScreenLocked(id)
	if !ok {
		return schema.GroupVersionResource{}, "", false
	}
	ns := ""
	if !kind.Cluster {
		ns = a.singleNamespaceLocked()
	}
	return kind.GVR, ns, true
}

func liveKey(contextName string, g schema.GroupVersionResource, ns string) string {
	return contextName + "|" + strings.Join([]string{g.Group, g.Version, g.Resource}, "/") + "@" + ns
}

// close stops the watch and any pending refetch.
func (w *liveWatch) close() {
	if w == nil {
		return
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	if w.stop != nil {
		w.stop()
	}
}

// syncLiveWatch keeps exactly one watch, for the tab in front, on the table
// that tab shows. Watches of closed or background tabs, and of a screen the
// tab left, are stopped. drawMain calls it every frame; it is cheap when
// nothing changed.
func (a *App) syncLiveWatch(id string) {
	a.mu.Lock()
	if a.contextSwitching != "" {
		a.mu.Unlock()
		return
	}
	tabID := a.active
	var dead []*liveWatch
	for key, w := range a.liveWatches {
		if key != tabID || a.tabs == nil || a.tabs.tab(key) == nil {
			dead = append(dead, w)
			delete(a.liveWatches, key)
		}
	}
	g, ns, ok := a.liveTargetLocked(id)
	var start *liveWatch
	key := ""
	if ok && tabID != "" {
		key = liveKey(a.current, g, ns)
	}
	if cur := a.liveWatches[tabID]; cur != nil && (key == "" || cur.key != key) {
		dead = append(dead, cur)
		delete(a.liveWatches, tabID)
	}
	if key != "" && a.liveWatches[tabID] == nil {
		start = &liveWatch{key: key}
		if a.liveWatches == nil {
			a.liveWatches = map[string]*liveWatch{}
		}
		a.liveWatches[tabID] = start
	}
	a.mu.Unlock()
	for _, w := range dead {
		w.close()
	}
	if start != nil {
		go a.startLiveWatch(tabID, id, g, ns, start)
	}
}

func (a *App) startLiveWatch(tabID, id string, g schema.GroupVersionResource, ns string, w *liveWatch) {
	stop, err := a.session.WatchResource(context.Background(), g, ns, func() { a.noteLiveChange(tabID, id, w) })
	a.mu.Lock()
	current := a.liveWatches[tabID] == w
	if current {
		w.stop, w.failed = stop, err != nil
	}
	a.mu.Unlock()
	switch {
	case !current && stop != nil:
		stop()
	case current && err != nil:
		a.invalidate()
	}
}

func (a *App) liveUnavailable() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	w := a.liveWatches[a.active]
	return w != nil && w.failed
}

func (a *App) retryLiveWatch() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.liveWatches[a.active]; w != nil && w.failed {
		delete(a.liveWatches, a.active)
	}
}

// noteLiveChange debounces a burst of watch events into one refetch.
func (a *App) noteLiveChange(tabID, id string, w *liveWatch) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.liveWatches[tabID] != w {
		return
	}
	now := time.Now()
	if w.first.IsZero() {
		w.first = now
	}
	w.last = now
	a.scheduleLiveChangesLocked(tabID, id, w)
}

// Schedule only one wake-up per burst. Further events move the quiet
// deadline, but never the first event's deadline. Also keep refetches
// serial so slow responses cannot keep invalidating one another.
func (a *App) scheduleLiveChangesLocked(tabID, id string, w *liveWatch) {
	if w.timer != nil || w.fetching || w.first.IsZero() {
		return
	}
	w.timer = time.AfterFunc(time.Until(w.deadline()), func() {
		a.mu.Lock()
		if a.liveWatches[tabID] != w {
			a.mu.Unlock()
			return
		}
		if wait := time.Until(w.deadline()); wait > 0 {
			w.timer.Reset(wait)
			a.mu.Unlock()
			return
		}
		w.timer = nil
		w.first = time.Time{}
		w.fetching = true
		a.mu.Unlock()

		liveRefetch(a, tabID, id)

		a.mu.Lock()
		w.fetching = false
		if a.liveWatches[tabID] == w {
			a.scheduleLiveChangesLocked(tabID, id, w)
		}
		a.mu.Unlock()
	})
}

func (w *liveWatch) deadline() time.Time {
	quiet, limit := w.last.Add(liveDebounce), w.first.Add(liveMaxWait)
	if quiet.Before(limit) {
		return quiet
	}
	return limit
}

// pruneLiveWatches stops watches whose tab is gone or not in front.
func (a *App) pruneLiveWatches() {
	a.mu.Lock()
	var dead []*liveWatch
	for key, w := range a.liveWatches {
		if key != a.active || a.tabs == nil || a.tabs.tab(key) == nil {
			dead = append(dead, w)
			delete(a.liveWatches, key)
		}
	}
	a.mu.Unlock()
	for _, w := range dead {
		w.close()
	}
}

// refreshInPlace refetches a tab's list and swaps the rows when the answer
// is still the newest for that tab. Unlike loadList it keeps the rows on
// screen meanwhile, so a live update never flashes the skeleton. A failed
// refetch keeps the rows and shows the error.
func (a *App) refreshInPlace(tabID, id string) {
	a.mu.Lock()
	b := a.bodies[tabID]
	if b == nil || b.listID != id {
		a.mu.Unlock()
		return
	}
	// Like loadList, the body's listGen is authoritative and is projected
	// onto App when the tab is in front.
	b.listGen++
	gen := b.listGen
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cols, rows, notice, err := a.fetchList(ctx, id)
	a.mu.Lock()
	defer a.mu.Unlock()
	b = a.bodies[tabID]
	if b == nil || b.listGen != gen || b.listID != id {
		return
	}
	b.listLoading = false
	b.loaded = true
	if err != nil {
		b.listErr = publicError(err)
	} else {
		b.listCols, b.listRows, b.listNotice, b.listErr = cols, rows, notice, ""
	}
	if a.active == tabID {
		a.projectListLocked(b)
	}
	a.invalidate()
}
