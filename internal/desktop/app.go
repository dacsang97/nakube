package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/overview"
)

// Confirm is a dialog's captured identity. Later watch updates do not
// retarget it.
type Confirm struct {
	Open         bool
	Kind         string
	Namespace    string
	Name         string
	Action       string
	GVR          schema.GroupVersionResource
	Replicas     int32
	Revision     int64
	SyncRevision string
	Cascade      string
	Prune        bool
	Targets      []syncTarget
	// Drain carries the options a node drain dialog captured.
	Drain cluster.DrainOptions
}

// syncTarget is one Application captured for a fleet sync or refresh.
type syncTarget struct {
	Namespace string
	Name      string
	Revision  string
}

// App is the native window state. It adapts one Session. It does not open
// a second Kubernetes client.
type App struct {
	mu sync.Mutex

	session *cluster.Session
	window  *mygo.Window
	redraw  func()
	router  *ui.Router
	tabs    *tabStrip
	active  string
	bodies  map[string]*tabBody
	dragID  string
	dragAcc float32

	selected         string
	appearance       Appearance
	contexts         []string
	contextLabels    []string
	contextInfos     []cluster.ContextInfo
	current          string
	contextSwitching string
	errText          string

	pods            map[string]*corev1.Pod
	nodes           map[string]*corev1.Node
	namespaces      map[string]*corev1.Namespace
	events          map[string]*corev1.Event
	workloadObjects map[string]runtime.Object
	usage           cluster.Usage
	usageErr        error
	samples         []overview.Sample
	seen            map[string]bool
	watchSettled    bool
	watchStarted    time.Time
	metricsSeen     bool

	overviewRole   string
	overviewMetric string
	overviewRange  string

	confirm *Confirm
	// pendingKey/pendingAction track the one operation in flight, whether
	// confirmed or direct. actionNotice acknowledges completion and expires
	// like logNotice does.
	pendingKey     string
	pendingAction  string
	actionNotice   string
	actionNoticeAt time.Time
	// closePrompt is the tab whose YAML editor asks Save / Discard /
	// Cancel before it closes, "" when none does.
	closePrompt string

	mode       string
	row        int
	logLines   []LogLine
	logFilter  string
	logFollow  bool
	logPod     string
	logGen     int
	logLoading bool
	logCancel  context.CancelFunc
	logList    *ui.ListState
	// logErr is the front logs tab's stream failure, shown in that tab
	// only (errText is for failures of the whole window). logNotice is a
	// passing confirmation there ("Copied 12 lines"); logNoticeAt is when
	// it first drew, zero until then.
	logErr          string
	logNotice       string
	logNoticeAt     time.Time
	execTerm        *terminal.Terminal
	execConn        io.Closer
	execErr         string
	yaml            *yamlScreen
	forwards        []*cluster.Forward
	forwardStarting map[uint16]forwardRequest
	forwardKeys     map[*cluster.Forward]string
	forwardFailed   map[string]forwardFailure
	forwardEdit     string
	forwardSeq      uint64
	secretReveal    bool

	portForwardRun func(context.Context, string, string, string, uint16, uint16) (*cluster.Forward, error)
	openExternal   func(string) error
	contextUse     func(context.Context, string) error

	podEnvPod       string
	podEnvContainer string
	podEnvInit      bool
	podEnvName      string
	podEnvValue     string
	podEnvEditing   string
	podEnvBusy      bool
	podEnvErr       string
	podEnvGen       uint64
	podEnvBusyGen   uint64
	podEnvContext   string
	podEnvMutate    podEnvMutator

	// The front tab's shell: its pod, the container it is attached to (""
	// while the default is read), and a generation that drops a stale
	// connect after a reattach.
	execNamespace string
	execPod       string
	execContainer string
	execGen       int

	scaleTo       string
	forwardLocal  string
	forwardRemote string
	rollbackRev   string

	helmRelease   string
	helmChart     string
	helmNamespace string
	helmValues    *editor.State
	helmDiff      *editor.DiffState
	helmBusy      bool
	helmDry       bool
	helmUpgrade   bool
	helmErr       string

	syncRev     string
	cascadeMode string
	pruneSync   bool

	argoApps          []cluster.ArgoApp
	argoSets          []cluster.ArgoApplicationSet
	argoProjects      []cluster.ArgoProject
	argoRepos         []cluster.ArgoRepository
	argoClusters      []cluster.ArgoCluster
	argoNotice        string
	argoErr           string
	argoRepoErr       string
	argoClusterErr    string
	argoAppsReady     bool
	argoSetsReady     bool
	argoProjectsReady bool
	argoReposReady    bool
	argoClustersReady bool

	listGen        int
	nsPaletteOpen  bool
	nsPaletteQuery string
	// focusSearch and focusList ask the list's search field (Cmd+F) or
	// its table (the drawer closing) for the keyboard focus (keys.go).
	focusSearch, focusList bool
	// drawerFocused is whether the drawer held the focus in the last build.
	drawerFocused bool
	// drawerBack is whether Alt+← asked the drawer to go back in this
	// build (drawerBackKeys).
	drawerBack         bool
	listID             string
	listLoading        bool
	listErr            string
	listNotice         string
	listCols           []string
	listRows           []listRow
	listQuery          string
	listFilter         int
	listSort           ui.SortOrder
	sortDrawn          ui.SortOrder
	listColumns        ui.TableLayout
	savedColumnLayouts map[string]ui.TableLayout
	listKey            string
	listState          ui.ListState
	detailPanel        *shellDetailPanel
	detailPanelOpen    bool
	detailCopiedKey    string
	detailCopiedUntil  time.Time
	catalogLoaded      bool
	catalogFiles       []string
	catalogKinds       map[string]string
	catalogDefault     string
	catalogErr         string
	catalogBusy        bool
	catalogPasteOpen   bool
	catalogPaste       string

	mobileAddress string
	mobileErr     string
	mobileQR      *ui.Bitmap

	sidebarWidth float32
	sideDrag     float32
	// detailWidth is the detail card's dragged width for this window; 0 is
	// the default.
	detailWidth float32
	menuQuery   string

	railExpanded bool
	settingsPage string

	metricsCache map[metricsKey]*metricsEntry
	metricsUI    metricsBlock
	metricsShown metricsShown
	metricsFetch metricsFetcher
	promFound    map[string]promFound
	// metricsGen moves on every reset of what is known about a Prometheus.
	// A lookup or fetch that began before the move lands nowhere.
	metricsGen    int
	ovHist        *overviewEntry
	ovShown       bool
	ovFetch       overviewFetcher
	promOverrides map[string]string
	promLoaded    bool
	promDraft     string
	promDraftFor  string
	promErr       string
	promErrFor    string

	podUsage      map[string]cluster.PodUsage
	podUsageBusy  bool
	podUsageGen   int
	podUsageFetch podUsageFetcher

	watchCancel   context.CancelFunc
	metricsCancel context.CancelFunc

	// Window-wide caches for the open context. A missing access key means
	// "not checked yet": callers draw normally until an answer arrives.
	crds       []cluster.CRDInfo
	crdsErr    string
	crdsReady  bool
	listAccess map[schema.GroupVersionResource]bool
	verbAccess map[cluster.AccessCheck]bool
	accessErr  string
	// services is each namespace's Services ("context/namespace"), for the
	// drawer's Related section.
	services map[string]*serviceSet
	// podHistory is each pod's metrics readings ("namespace/name") over the
	// last podHistoryKeep, for the drawer's Metrics; metricsRange is the
	// range it shows, an index into metricsRangeSpans.
	podHistory   map[string][]podSample
	metricsRange int
	// expanded is the open state of the drawer's disclosure rows (Labels,
	// Environment, …), by object and row.
	expanded map[string]*bool

	// catalogNamespaces is the persisted namespace selection per context.
	catalogNamespaces map[string][]string

	// Helm repositories are Helm's local config, not per tab.
	helmRepos    []cluster.HelmRepo
	helmReposErr string
	helmRepoName string
	helmRepoURL  string

	// liveWatches holds one WatchResource per tab id.
	liveWatches map[string]*liveWatch

	// Per-tab projection; tabBody holds the copy for tabs not in front.
	nsFilter map[string]bool
	nsOpen   bool
	nsQuery  string
	// nav is the tab's drawer history: empty closes the drawer, the last
	// entry is the object it shows.
	nav []cluster.Identity

	logNamespace  string
	logContainer  string
	logSelector   string
	logPrevious   bool
	logTimestamps bool
	logSince      int64

	// secretValues maps "namespace/name/key" to a revealed value. It is
	// transient: a tab switch drops it and it is never saved into a tabBody.
	secretValues map[string]string

	detailKey     string
	detailConfig  *cluster.ConfigData
	detailSecret  *cluster.SecretInfo
	detailObject  *unstructured.Unstructured
	detailErr     string
	detailLoading bool

	helmVersion       string
	helmHistory       []cluster.HelmRevision
	helmDetail        *cluster.HelmReleaseDetail
	helmDetailKey     string
	helmDetailErr     string
	helmDetailLoading bool
	helmChartQuery    string
	helmCharts        []cluster.HelmChart
	helmChartsErr     string
	helmChartsLoading bool
}

// liveWatch is one tab's WatchResource. key names what it watches
// ("group/version/resource@namespace") so a screen change can tell whether
// to restart it; timer debounces refetches.
type liveWatch struct {
	key      string
	stop     func()
	failed   bool
	timer    *time.Timer
	first    time.Time
	last     time.Time
	fetching bool
}

// New returns an app on session. The window opens before the shell import
// finishes. selected starts on the overview.
func New(session *cluster.Session) *App {
	if session == nil {
		session = cluster.NewSession()
	}
	return &App{
		session:         session,
		router:          ui.NewRouter("/overview"),
		selected:        "overview",
		appearance:      DefaultAppearance(),
		settingsPage:    "catalog",
		pods:            map[string]*corev1.Pod{},
		nodes:           map[string]*corev1.Node{},
		namespaces:      map[string]*corev1.Namespace{},
		events:          map[string]*corev1.Event{},
		workloadObjects: map[string]runtime.Object{},
		row:             -1,
		scaleTo:         "1",
		forwardLocal:    "8080",
		forwardRemote:   "80",
		forwardStarting: map[uint16]forwardRequest{},
		forwardKeys:     map[*cluster.Forward]string{},
		forwardFailed:   map[string]forwardFailure{},
		rollbackRev:     "1",
		podEnvMutate:    session.SetContainerEnv,
		contextUse:      session.Use,
		openExternal:    mygo.Shell.OpenExternal,
		helmNamespace:   "default",
		overviewRole:    overview.Worker,
		overviewMetric:  overview.CPU,
		overviewRange:   "15m",
	}
}

// Attach stores the window used to coalesce redraws. Tests leave it nil.
func (a *App) Attach(w *mygo.Window) { a.window = w }

// Session is the single cluster client.
func (a *App) Session() *cluster.Session { return a.session }

// Selected is the sidebar id.
func (a *App) Selected() string { a.mu.Lock(); defer a.mu.Unlock(); return a.selected }

// Appearance is light or dark. The layout does not change with it.
func (a *App) Appearance() Appearance {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.appearance
}

// ConfirmIdentity is the object the open dialog captured, if any.
func (a *App) ConfirmIdentity() (Confirm, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.confirm == nil || !a.confirm.Open {
		return Confirm{}, false
	}
	return *a.confirm, true
}

// OpenConfirm captures kind, namespace, and name at open time.
func (a *App) OpenConfirm(kind, namespace, name, action string) {
	a.mu.Lock()
	a.confirm = &Confirm{Open: true, Kind: kind, Namespace: namespace, Name: name, Action: action}
	a.mu.Unlock()
	a.invalidate()
}

// Bootstrap imports the login shell without gating the first frame, then
// opens the saved context. A failure is a non-blocking error string.
func (a *App) Bootstrap(ctx context.Context) {
	if err := cluster.ImportShellEnv(); err != nil {
		a.setErr(publicError(err))
	}
	a.session.RefreshLoadingRules()
	a.ensureCatalog()
	a.syncCatalog()
	a.startCatalogWatch(ctx)
	if err := a.session.Open(ctx); err != nil {
		a.setErr(publicError(err))
		a.loadContexts()
		a.invalidate()
		return
	}
	a.loadContexts()
	a.startWatch(ctx)
	a.onContextOpened()
	a.refreshMetrics(ctx)
	a.invalidate()
}

func (a *App) loadContexts() {
	infos, _, err := a.session.ContextInfos()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.errText = publicError(err)
		a.contexts = nil
		a.contextLabels = nil
		a.contextInfos = nil
		return
	}
	names := make([]string, len(infos))
	for i := range infos {
		names[i] = infos[i].Name
	}
	a.contexts = names
	a.contextLabels = contextDisplayNames(names)
	a.contextInfos = infos
	a.current = a.session.Current()
}

func (a *App) startWatch(ctx context.Context) {
	wctx, cancel := context.WithCancel(ctx)
	a.mu.Lock()
	if a.watchCancel != nil {
		a.watchCancel()
	}
	a.watchCancel = cancel
	// The old context's poller must not write a reading into the new one's
	// state while it starts: the caller restarts it once the watch is up.
	if a.metricsCancel != nil {
		a.metricsCancel()
	}
	a.pods = map[string]*corev1.Pod{}
	a.nodes = map[string]*corev1.Node{}
	a.namespaces = map[string]*corev1.Namespace{}
	a.events = map[string]*corev1.Event{}
	a.workloadObjects = map[string]runtime.Object{}
	a.samples = nil
	a.podHistory = nil
	a.usage = cluster.Usage{}
	a.usageErr = nil
	a.seen = map[string]bool{}
	a.watchSettled = false
	a.watchStarted = time.Now()
	a.metricsSeen = false
	a.forgetMetricsLocked()
	a.forgetPodUsageLocked()
	a.mu.Unlock()
	a.invalidate()
	if err := a.session.Watch(wctx, a.onWatch); err != nil {
		a.setErr(publicError(err))
		a.markListed()
		return
	}
	go a.settleWatch(wctx)
}

// refreshMetrics replaces the metrics poller: the previous loop is cancelled
// first, so a context switch never leaves two pollers running.
func (a *App) refreshMetrics(ctx context.Context) {
	go a.pollMetrics(a.restartMetrics(ctx))
}

// restartMetrics cancels the running poller and returns the new loop's
// context.
func (a *App) restartMetrics(ctx context.Context) context.Context {
	mctx, cancel := context.WithCancel(ctx)
	a.mu.Lock()
	if a.metricsCancel != nil {
		a.metricsCancel()
	}
	a.metricsCancel = cancel
	a.mu.Unlock()
	return mctx
}

// pollMetrics samples every 15 seconds until ctx ends: node usage, and pod
// usage through ensurePodUsageLocked, which the Pods list and the drawer's
// Metrics read. A sample that returns after cancellation is dropped, so an
// old context cannot overwrite a new one.
func (a *App) pollMetrics(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		call, cancel := context.WithTimeout(ctx, 12*time.Second)
		usage, err := a.session.Usage(call)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if !a.noteUsageIn(ctx, usage, err) {
			return
		}
		a.mu.Lock()
		a.ensurePodUsageLocked(time.Now(), podNamespaces(a.pods))
		a.mu.Unlock()
		a.invalidate()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// noteUsage records a metrics-client result. A missing API does not append
// a sample, so the chart cannot invent a zero.
func (a *App) noteUsage(usage cluster.Usage, err error) {
	a.noteUsageIn(context.Background(), usage, err)
}

// noteUsageIn records a result unless ctx, the poller that took it, was
// cancelled: that check and the write share one lock, so a reading from a
// context that has been left cannot land in the next one. A failed poll
// marks a gap in the history it follows, once; before any history there is
// nothing to mark. It reports whether the poller should go on.
func (a *App) noteUsageIn(ctx context.Context, usage cluster.Usage, err error) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	a.usage = usage
	a.usageErr = err
	a.metricsSeen = true
	now := time.Now()
	if err != nil || !usage.Available {
		if n := len(a.samples); n > 0 && len(a.samples[n-1].Nodes) > 0 {
			a.samples = append(a.samples, overview.Sample{At: now})
		}
		return true
	}
	a.samples = append(a.samples, overview.Sample{
		At:    now,
		Nodes: append([]cluster.NodeUsage(nil), usage.Nodes...),
	})
	a.samples = overview.Trim(a.samples, now)
	return true
}

func (a *App) onWatch(ev cluster.WatchEvent) {
	a.mu.Lock()
	if a.seen == nil {
		a.seen = map[string]bool{}
	}
	a.seen[ev.Kind] = true
	a.fold(ev)
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) fold(ev cluster.WatchEvent) {
	key := objectKey(ev.Object)
	a.foldWorkload(ev, key)
	switch ev.Kind {
	case "Pod":
		if ev.Type == "delete" {
			delete(a.pods, key)
			return
		}
		if pod, ok := ev.Object.(*corev1.Pod); ok {
			a.pods[key] = pod.DeepCopy()
		}
	case "Node":
		if ev.Type == "delete" {
			delete(a.nodes, key)
			return
		}
		if node, ok := ev.Object.(*corev1.Node); ok {
			a.nodes[key] = node.DeepCopy()
		}
	case "Namespace":
		if a.namespaces == nil {
			a.namespaces = map[string]*corev1.Namespace{}
		}
		if ev.Type == "delete" {
			delete(a.namespaces, key)
			return
		}
		if item, ok := ev.Object.(*corev1.Namespace); ok {
			a.namespaces[key] = item.DeepCopy()
		}
	case "Event":
		if ev.Type == "delete" {
			delete(a.events, key)
			return
		}
		if event, ok := ev.Object.(*corev1.Event); ok {
			a.events[key] = event.DeepCopy()
		}
	}
}

func (a *App) foldWorkload(ev cluster.WatchEvent, key string) {
	switch ev.Kind {
	case "Pod", "Deployment", "ReplicaSet", "DaemonSet", "StatefulSet", "Job", "CronJob":
	default:
		return
	}
	if a.workloadObjects == nil {
		a.workloadObjects = map[string]runtime.Object{}
	}
	key = ev.Kind + "/" + key
	if ev.Type == "delete" {
		delete(a.workloadObjects, key)
		return
	}
	if ev.Object != nil {
		a.workloadObjects[key] = ev.Object.DeepCopyObject()
	}
}

func (a *App) invalidate() {
	if a.redraw != nil {
		a.redraw()
		return
	}
	if a.window != nil {
		a.window.Invalidate()
	}
}

func (a *App) setErr(msg string) {
	a.mu.Lock()
	a.errText = msg
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) switchContext(name string) {
	a.mu.Lock()
	oldContext := a.session.Current()
	if name == "" || name == oldContext || a.contextSwitching != "" {
		a.mu.Unlock()
		return
	}
	if a.pendingKey != "" {
		a.mu.Unlock()
		a.setErr("wait for the current action to finish before switching contexts")
		return
	}
	a.contextSwitching = name
	a.confirm = nil
	a.mu.Unlock()
	a.invalidate()
	go func() {
		if err := a.contextUse(context.Background(), name); err != nil {
			a.mu.Lock()
			a.contextSwitching = ""
			a.errText = publicError(err)
			a.mu.Unlock()
			a.invalidate()
			return
		}
		a.deactivateContextForwards(oldContext)
		a.mu.Lock()
		a.current = name
		a.resetPodEnvironmentStateLocked()
		a.forwardEdit = ""
		a.errText = ""
		a.mu.Unlock()
		a.loadContexts()
		a.startWatch(context.Background())
		a.onContextOpened()
		a.refreshMetrics(context.Background())
		a.loadList(a.Selected())
		a.mu.Lock()
		a.contextSwitching = ""
		a.mu.Unlock()
		a.invalidate()
	}()
}

func (a *App) deactivateContextForwards(contextName string) {
	a.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(a.forwardStarting))
	for _, request := range a.forwardStarting {
		if request.Context == contextName && request.Cancel != nil {
			cancels = append(cancels, request.Cancel)
		}
	}
	forwards := make([]*cluster.Forward, 0, len(a.forwards))
	for _, fw := range a.forwards {
		if fw != nil && fw.Context == contextName {
			forwards = append(forwards, fw)
		}
	}
	prefix := contextName + "|"
	for key := range a.forwardFailed {
		if strings.HasPrefix(key, prefix) {
			delete(a.forwardFailed, key)
		}
	}
	if strings.HasPrefix(a.forwardEdit, prefix) {
		a.forwardEdit = ""
	}
	a.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	for _, fw := range forwards {
		fw.Stop()
	}
}

// View draws the window. It applies the coalesced snapshot on the frame.
func (a *App) View(c *ui.Context) { a.view(c) }

func (a *App) view(c *ui.Context) {
	a.mu.Lock()
	wait := overview.Wait{}
	if a.errText == "" {
		wait.Nodes = !a.kindReady("Node")
		wait.Pods = !a.kindReady("Pod")
		wait.Events = !a.kindReady("Event")
		wait.Facts = wait.Nodes && wait.Pods && wait.Events
		wait.Metrics = !a.metricsSeen
	}
	snap := overview.From(a.nodes, a.pods, a.events, a.usage, a.usageErr, time.Now())
	samples := append([]overview.Sample(nil), a.samples...)
	current := a.current
	switching := a.contextSwitching
	contexts := a.contexts
	contextLabels := a.contextLabels
	errText := a.errText
	pending := a.pendingAction
	notice := a.actionNotice
	if notice != "" {
		now := c.Now()
		if a.actionNoticeAt.IsZero() {
			a.actionNoticeAt = now
			c.After(actionNoticeFor)
		} else if now.Sub(a.actionNoticeAt) >= actionNoticeFor {
			a.actionNotice, a.actionNoticeAt, notice = "", time.Time{}, ""
		}
	}
	confirm := a.confirm
	a.mu.Unlock()
	a.detailPanel = nil
	a.followRouter()
	// Asked in the last build, for the board this one builds; one that
	// builds none drops them, so a later list does not take the focus.
	if a.focusSearch {
		kit.FocusSearch(c)
	}
	if a.focusList {
		kit.FocusTable(c)
	}
	a.focusSearch, a.focusList = false, false
	// Alt+← is the drawer's Back; outside macOS the router has it go back
	// in its own history too (drawerBackKeys).
	backKeys := a.drawerBackKeys()
	a.drawerBack = backKeys && c.Shortcut(ui.Alt, ui.KeyLeft)

	t := c.Theme()
	shell := ui.Row(c).Fill().AlignItems(ui.Stretch).Background(shellBackdrop(t)).Padding(shellGap).Gap(shellGap)
	shell.Children(func() {
		ui.Row(c).Shrink(0).FillHeight().Radius(shellRadius).Clip().Background(t.Surface).Border(1, t.Border).Children(func() {
			a.drawActivityBar(c, t, current, switching, contexts, contextLabels)
			a.drawSide(c, t, current)
		})
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Radius(shellRadius).Clip().Background(kit.CardFace(t)).Border(1, t.Border).Label("Main content panel").Children(func() {
			a.drawTabs(c, t)
			// The page's read-only text selects and copies as in Lens; the
			// controls on it keep their clicks (kit.Cell for table cells).
			ui.Column(c).Grow(1).MinWidth(0).FillWidth().Padding(12, 16).Gap(12).Selectable().Children(func() {
				if errText != "" {
					ui.Text(c, errText).TextColor(t.Danger)
				}
				if pending != "" {
					ui.Text(c, pending).TextColor(t.TextMuted)
				}
				if notice != "" {
					ui.Text(c, notice).TextColor(t.Success)
				}
				a.router.View(c, func(r *ui.Route) {
					if backKeys && r.Page().Shortcut(ui.Alt, ui.KeyLeft) {
						a.drawerBack = true
					}
					a.drawPage(c, t, r, current, confirm, snap, samples, wait)
				})
			})
		})
		if a.detailPanel != nil {
			a.drawDetailPanel(c, t)
		} else if screen := a.tabs.Screen(a.active); screen != "" && a.activeDetail() == nil && a.mode == "" {
			a.drawResourceDrawer(c, t, screen)
		}
	})
	kit.DropFocusRequests(c)
	// The window's shortcuts, wherever the focus is, none too: at launch,
	// or once the element with it went away (keys.go).
	a.tabKeys(c)
	a.railKeys(c)
	a.searchKeys(c)
	a.releaseOverviewHistory()
}

func (a *App) drawPage(c *ui.Context, t *ui.Theme, r *ui.Route, current string, confirm *Confirm, shown overview.Snapshot, samples []overview.Sample, wait overview.Wait) {
	if d := a.activeDetail(); d != nil {
		r.Title(d.title)
		switch d.kind {
		case "logs":
			a.drawLogs(c, t)
		case "exec":
			a.drawExec(c, t)
		case "yaml":
			a.drawYAML(c, t)
		}
		a.confirmDialog(c, t, confirm)
		return
	}
	switch {
	case screenID(a.router.Path()) == "settings":
		r.Title(a.selectedSettingsTitle())
		a.drawSettings(c, t)
	case r.Match("/overview"), r.Match("/"):
		r.Title("Overview")
		overview.Draw(c, t, shown, samples, current, &a.overviewRole, &a.overviewMetric, &a.overviewRange, time.Now(), a.openPage, &wait, a.overviewHistory)
	case r.Match("/{id}"):
		id := r.Param("id")
		r.Title(labelFor(id))
		if inspectScreen(id) {
			a.drawInspect(c, t, id)
			break
		}
		a.mu.Lock()
		list := a.snapshotLocked(id)
		if a.errText == "" {
			if kind := watchKind(id); kind != "" && !a.kindReady(kind) && len(list.rows) == 0 {
				if a.kindStalled(kind) {
					// Past the grace an endless skeleton would pass for
					// loading: say the watch is stuck instead. The informer
					// keeps retrying, so the list fills in by itself.
					list.loading = false
					if list.err == "" {
						list.err = kind + " data is still not loaded — the cluster is slow to answer or access to it is denied. This page fills in automatically once the watch syncs."
					}
				} else {
					list.loading = true
				}
			}
		}
		a.mu.Unlock()
		a.drawMain(c, t, id, list)
	default:
		r.Title("Not found")
		ui.Text(c, "Not found")
	}
	a.confirmDialog(c, t, confirm)
	a.drawNamespacePalette(c, t)
}

// actionNoticeFor is how long a completed operation's confirmation shows.
const actionNoticeFor = 4 * time.Second

func (a *App) setActionNotice(msg string) {
	a.mu.Lock()
	a.actionNotice = msg
	a.actionNoticeAt = time.Time{}
	a.mu.Unlock()
	a.invalidate()
}

// watchGrace is how long a screen shows a loading skeleton for a kind
// whose informer has not synced. Past it, the screen says so instead of
// waiting silently — a slow or denied watch must not look like an empty
// cluster, and an endless skeleton must not pass for loading either.
const watchGrace = 12 * time.Second

func (a *App) kindReady(kind string) bool {
	if a.seen[kind] || a.session.KindSynced(kind) {
		return true
	}
	switch kind {
	case "Pod":
		return len(a.pods) > 0
	case "Node":
		return len(a.nodes) > 0
	case "Namespace":
		return len(a.namespaces) > 0
	case "Event":
		return len(a.events) > 0
	default:
		return false
	}
}

// kindStalled reports whether the watch has outlasted its grace without
// the kind's first list completing. The informer keeps retrying, so the
// screen fills in by itself when the sync finally lands.
func (a *App) kindStalled(kind string) bool {
	return !a.watchStarted.IsZero() && time.Since(a.watchStarted) >= watchGrace && !a.kindReady(kind)
}

func (a *App) settleWatch(ctx context.Context) {
	deadline := time.NewTimer(12 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if a.session.KindSynced("Pod") && a.session.KindSynced("Node") && a.session.KindSynced("Namespace") && a.session.KindSynced("Event") {
			a.markListed()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			a.markListed()
			return
		case <-tick.C:
		}
	}
}

func (a *App) markListed() {
	a.mu.Lock()
	a.watchSettled = true
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) openPage(id string) {
	a.showScreen(id, true)
}

func (a *App) togglePage(path string) {
	a.ensureTabs()
	id := screenID(path)
	if a.tabs.Screen(a.active) == id {
		a.closeTab(a.active)
		return
	}
	a.showScreen(id, true)
}

func pagePath(id string) string {
	id = strings.Trim(strings.TrimSpace(id), "/")
	if id == "" {
		return "/overview"
	}
	return "/" + id
}

func screenID(path string) string {
	path = strings.Trim(strings.TrimSpace(path), "/")
	if i := strings.IndexByte(path, '/'); i >= 0 {
		path = path[:i]
	}
	if path == "" {
		return "overview"
	}
	return path
}

// confirmVerb is the action as the dialog's title and button name it:
// direct and specific, never a generic "Confirm".
func confirmVerb(action string) string {
	switch action {
	case "sync-drift":
		return "Sync drift"
	case "refresh-all":
		return "Refresh all"
	case "hard-refresh":
		return "Hard refresh"
	case "":
		return "Confirm"
	}
	return strings.ToUpper(action[:1]) + action[1:]
}

func (a *App) confirmDialog(c *ui.Context, t *ui.Theme, confirm *Confirm) {
	if confirm == nil || !confirm.Open {
		return
	}
	verb := confirmVerb(confirm.Action)
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Padding(16).Gap(8).Children(func() {
			ui.Text(c, verb+" "+strings.ToLower(confirm.Kind)).FontSize(18).Bold()
			object := confirm.Name
			if confirm.Namespace != "" {
				object = confirm.Namespace + "/" + confirm.Name
			}
			ui.Text(c, object)
			if confirm.Action == "drain" {
				ui.Text(c, "Cordons the node and evicts its pods onto other nodes.").TextColor(t.TextMuted)
				// Discarding emptyDir data destroys it with the pod, so it
				// is never the default: the user chooses it here, in the
				// dialog that carries out the drain.
				ui.Checkbox(c, &confirm.Drain.DeleteEmptyDirData, "Delete data in emptyDir volumes")
			}
			if extra := confirmExtra(confirm); extra != "" {
				ui.Text(c, extra).TextColor(t.TextMuted)
			}
			ui.Text(c, "This dialog keeps the object it opened on.").TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Cancel").Clicked() {
					open = false
				}
				if ui.Button(c, verb).Clicked() {
					a.applyConfirm()
					open = false
				}
			})
		})
	})
	if !open {
		a.mu.Lock()
		if a.confirm != nil {
			a.confirm.Open = false
		}
		a.mu.Unlock()
	}
}

func confirmExtra(confirm *Confirm) string {
	if confirm == nil {
		return ""
	}
	switch confirm.Action {
	case "delete":
		if confirm.Kind != "Application" {
			return ""
		}
		mode := confirm.Cascade
		if mode == "" {
			mode = "foreground"
		}
		return "Cascade: " + mode
	case "sync":
		rev := confirm.SyncRevision
		if rev == "" {
			rev = "HEAD"
		}
		line := "Revision: " + rev
		if confirm.Prune {
			line += " · prune"
		}
		return line
	case "sync-drift":
		line := fmt.Sprintf("%d applications", len(confirm.Targets))
		if confirm.Prune {
			line += " · prune"
		}
		return line
	case "refresh-all":
		return fmt.Sprintf("%d applications", len(confirm.Targets))
	case "hard-refresh":
		return "Hard refresh drops the manifest cache"
	case "rollback":
		return fmt.Sprintf("Revision: %d", confirm.Revision)
	default:
		return ""
	}
}

// labelFor is a screen's name, as its tab shows it: its sidebar item's
// label, or for a screen whose item says less on its own, its own name.
func labelFor(id string) string {
	switch id {
	case "settings":
		return "Settings"
	case "argo":
		// The sidebar's Argo CD section names its one item "Dashboard".
		return "Argo CD"
	}
	if label, ok := crScreenLabel(id); ok {
		return label
	}
	for _, section := range Sections() {
		for _, item := range section.Items {
			if item.ID == id {
				return item.Label
			}
		}
	}
	return id
}

func objectKey(obj any) string {
	type named interface {
		GetNamespace() string
		GetName() string
	}
	n, ok := obj.(named)
	if !ok || n == nil {
		return ""
	}
	if ns := n.GetNamespace(); ns != "" {
		return ns + "/" + n.GetName()
	}
	return n.GetName()
}

func publicError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "token") || strings.Contains(lower, "certificate-authority-data") || strings.Contains(lower, "kubeconfig file") {
		return "could not connect to the cluster"
	}
	return msg
}
