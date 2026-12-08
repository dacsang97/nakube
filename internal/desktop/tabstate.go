package desktop

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dacsang97/nakube/internal/cluster"
)

// tabBody is what one tab keeps while another is in front: the row, the
// overlay, and the list that screen fetched. The live watch stays on App.
// Drawing reads the active projection on App; a switch copies this in and out.
type tabBody struct {
	loaded bool

	row             int
	detailPanelOpen bool

	mode        string
	logLines    []LogLine
	logFilter   string
	logFollow   bool
	logPod      string
	logGen      int
	logLoading  bool
	logCancel   context.CancelFunc
	logList     *ui.ListState
	logErr      string
	logNotice   string
	logNoticeAt time.Time
	execTerm    *terminal.Terminal
	execConn    io.Closer
	execErr     string
	yaml        *yamlScreen

	execNamespace string
	execPod       string
	execContainer string
	execGen       int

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

	listGen     int
	listID      string
	listLoading bool
	listErr     string
	listNotice  string
	listCols    []string
	listRows    []listRow
	listQuery   string
	listFilter  int
	listSort    ui.SortOrder
	listColumns ui.TableLayout
	listKey     string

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

	nsFilter map[string]bool
	nsOpen   bool
	nsQuery  string
	nav      []cluster.Identity

	logNamespace  string
	logContainer  string
	logSelector   string
	logPrevious   bool
	logTimestamps bool
	logSince      int64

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

func cloneNamespaces(in map[string]bool) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func newTabBody() *tabBody {
	return &tabBody{
		row:           -1,
		scaleTo:       "1",
		forwardLocal:  "8080",
		forwardRemote: "80",
		rollbackRev:   "1",
		helmNamespace: "default",
	}
}

func (b *tabBody) clearList() {
	b.listRows = nil
	b.listCols = nil
	b.listErr = ""
	b.listNotice = ""
	b.listLoading = true
	b.argoApps = nil
	b.argoSets = nil
	b.argoProjects = nil
	b.argoRepos = nil
	b.argoClusters = nil
	b.argoNotice = ""
	b.argoErr = ""
	b.argoRepoErr = ""
	b.argoClusterErr = ""
	b.argoAppsReady = false
	b.argoSetsReady = false
	b.argoProjectsReady = false
	b.argoReposReady = false
	b.argoClustersReady = false
}

func (a *App) ensureTabs() {
	if a.tabs != nil && a.active != "" && a.bodies != nil {
		return
	}
	if a.tabs == nil {
		a.tabs = newTabStrip()
	}
	if a.bodies == nil {
		a.bodies = map[string]*tabBody{}
	}
	if a.active == "" {
		a.active = a.tabs.Selected()
	}
	if a.bodies[a.active] == nil {
		a.bodies[a.active] = newTabBody()
	}
}

func (a *App) stash() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stashLocked()
}

func (a *App) stashLocked() {
	if a.active == "" {
		return
	}
	if a.bodies == nil {
		a.bodies = map[string]*tabBody{}
	}
	b := a.bodies[a.active]
	if b == nil {
		b = newTabBody()
		a.bodies[a.active] = b
	}
	saveInto(a, b)
}

func (a *App) restore() {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bodies[a.active]
	if b == nil {
		return
	}
	loadFrom(a, b)
	if screen := a.tabs.Screen(a.active); screen != "" {
		a.selected = screen
	}
}

func (a *App) capture() *tabBody {
	b := newTabBody()
	saveInto(a, b)
	b.loaded = a.listID != "" || len(a.listRows) > 0 || len(a.argoApps) > 0
	return b
}

func saveInto(a *App, b *tabBody) {
	b.row = a.row
	b.detailPanelOpen = a.detailPanelOpen
	b.mode = a.mode
	b.logLines = a.logLines
	b.logFilter = a.logFilter
	b.logFollow = a.logFollow
	b.logPod = a.logPod
	b.logGen = a.logGen
	b.logLoading = a.logLoading
	b.logCancel = a.logCancel
	b.logList = a.logList
	b.logErr = a.logErr
	b.logNotice = a.logNotice
	b.logNoticeAt = a.logNoticeAt
	b.execTerm = a.execTerm
	b.execConn = a.execConn
	b.execErr = a.execErr
	b.execNamespace = a.execNamespace
	b.execPod = a.execPod
	b.execContainer = a.execContainer
	b.execGen = a.execGen
	b.yaml = a.yaml
	b.podEnvPod = a.podEnvPod
	b.podEnvContainer = a.podEnvContainer
	b.podEnvInit = a.podEnvInit
	b.podEnvName = a.podEnvName
	b.podEnvValue = a.podEnvValue
	b.podEnvEditing = a.podEnvEditing
	b.podEnvBusy = a.podEnvBusy
	b.podEnvErr = a.podEnvErr
	b.podEnvGen = a.podEnvGen
	b.podEnvBusyGen = a.podEnvBusyGen
	b.podEnvContext = a.podEnvContext
	b.scaleTo = a.scaleTo
	b.forwardLocal = a.forwardLocal
	b.forwardRemote = a.forwardRemote
	b.rollbackRev = a.rollbackRev
	b.helmRelease = a.helmRelease
	b.helmChart = a.helmChart
	b.helmNamespace = a.helmNamespace
	b.helmValues = a.helmValues
	b.helmDiff = a.helmDiff
	b.helmBusy = a.helmBusy
	b.helmDry = a.helmDry
	b.helmUpgrade = a.helmUpgrade
	b.helmErr = a.helmErr
	b.syncRev = a.syncRev
	b.cascadeMode = a.cascadeMode
	b.pruneSync = a.pruneSync
	b.listGen = a.listGen
	b.listID = a.listID
	b.listLoading = a.listLoading
	b.listErr = a.listErr
	b.listNotice = a.listNotice
	b.listCols = a.listCols
	b.listRows = a.listRows
	b.listQuery = a.listQuery
	b.listFilter = a.listFilter
	b.listSort = a.listSort
	b.listColumns = cloneLayout(a.listColumns)
	b.listKey = a.listKey
	b.argoApps = a.argoApps
	b.argoSets = a.argoSets
	b.argoProjects = a.argoProjects
	b.argoRepos = a.argoRepos
	b.argoClusters = a.argoClusters
	b.argoNotice = a.argoNotice
	b.argoErr = a.argoErr
	b.argoRepoErr = a.argoRepoErr
	b.argoClusterErr = a.argoClusterErr
	b.argoAppsReady = a.argoAppsReady
	b.argoSetsReady = a.argoSetsReady
	b.argoProjectsReady = a.argoProjectsReady
	b.argoReposReady = a.argoReposReady
	b.argoClustersReady = a.argoClustersReady
	b.nsFilter = cloneNamespaces(a.nsFilter)
	b.nsOpen = a.nsOpen
	b.nsQuery = a.nsQuery
	b.nav = slices.Clone(a.nav)
	b.logNamespace = a.logNamespace
	b.logContainer = a.logContainer
	b.logSelector = a.logSelector
	b.logPrevious = a.logPrevious
	b.logTimestamps = a.logTimestamps
	b.logSince = a.logSince
	b.detailKey = a.detailKey
	b.detailConfig = a.detailConfig
	b.detailSecret = a.detailSecret
	b.detailObject = a.detailObject
	b.detailErr = a.detailErr
	b.detailLoading = a.detailLoading
	b.helmVersion = a.helmVersion
	b.helmHistory = a.helmHistory
	b.helmDetail = a.helmDetail
	b.helmDetailKey = a.helmDetailKey
	b.helmDetailErr = a.helmDetailErr
	b.helmDetailLoading = a.helmDetailLoading
	b.helmChartQuery = a.helmChartQuery
	b.helmCharts = a.helmCharts
	b.helmChartsErr = a.helmChartsErr
	b.helmChartsLoading = a.helmChartsLoading
	b.loaded = a.listID != "" && !a.listLoading
}

func loadFrom(a *App, b *tabBody) {
	a.row = b.row
	a.detailPanelOpen = b.detailPanelOpen
	a.mode = b.mode
	a.logLines = b.logLines
	a.logFilter = b.logFilter
	a.logFollow = b.logFollow
	a.logPod = b.logPod
	a.logGen = b.logGen
	a.logLoading = b.logLoading
	a.logCancel = b.logCancel
	a.logList = b.logList
	a.logErr = b.logErr
	a.logNotice = b.logNotice
	a.logNoticeAt = b.logNoticeAt
	a.execTerm = b.execTerm
	a.execConn = b.execConn
	a.execErr = b.execErr
	a.execNamespace = b.execNamespace
	a.execPod = b.execPod
	a.execContainer = b.execContainer
	a.execGen = b.execGen
	a.yaml = b.yaml
	a.podEnvPod = b.podEnvPod
	a.podEnvContainer = b.podEnvContainer
	a.podEnvInit = b.podEnvInit
	a.podEnvName = b.podEnvName
	a.podEnvValue = b.podEnvValue
	a.podEnvEditing = b.podEnvEditing
	a.podEnvBusy = b.podEnvBusy
	a.podEnvErr = b.podEnvErr
	a.podEnvGen = b.podEnvGen
	a.podEnvBusyGen = b.podEnvBusyGen
	a.podEnvContext = b.podEnvContext
	a.scaleTo = b.scaleTo
	a.forwardLocal = b.forwardLocal
	a.forwardRemote = b.forwardRemote
	a.rollbackRev = b.rollbackRev
	a.helmRelease = b.helmRelease
	a.helmChart = b.helmChart
	a.helmNamespace = b.helmNamespace
	a.helmValues = b.helmValues
	a.helmDiff = b.helmDiff
	a.helmBusy = b.helmBusy
	a.helmDry = b.helmDry
	a.helmUpgrade = b.helmUpgrade
	a.helmErr = b.helmErr
	a.syncRev = b.syncRev
	a.cascadeMode = b.cascadeMode
	a.pruneSync = b.pruneSync
	a.listGen = b.listGen
	a.listID = b.listID
	a.listLoading = b.listLoading
	a.listErr = b.listErr
	a.listNotice = b.listNotice
	a.listCols = b.listCols
	a.listRows = b.listRows
	a.listQuery = b.listQuery
	a.listFilter = b.listFilter
	a.listSort = b.listSort
	a.listColumns = cloneLayout(b.listColumns)
	a.listKey = b.listKey
	a.listState = ui.ListState{}
	a.argoApps = b.argoApps
	a.argoSets = b.argoSets
	a.argoProjects = b.argoProjects
	a.argoRepos = b.argoRepos
	a.argoClusters = b.argoClusters
	a.argoNotice = b.argoNotice
	a.argoErr = b.argoErr
	a.argoRepoErr = b.argoRepoErr
	a.argoClusterErr = b.argoClusterErr
	a.argoAppsReady = b.argoAppsReady
	a.argoSetsReady = b.argoSetsReady
	a.argoProjectsReady = b.argoProjectsReady
	a.argoReposReady = b.argoReposReady
	a.argoClustersReady = b.argoClustersReady
	a.nsFilter = cloneNamespaces(b.nsFilter)
	a.nsOpen = b.nsOpen
	a.nsQuery = b.nsQuery
	a.nav = slices.Clone(b.nav)
	a.logNamespace = b.logNamespace
	a.logContainer = b.logContainer
	a.logSelector = b.logSelector
	a.logPrevious = b.logPrevious
	a.logTimestamps = b.logTimestamps
	a.logSince = b.logSince
	// Revealed secret values never follow a tab switch.
	a.secretValues = nil
	a.detailKey = b.detailKey
	a.detailConfig = b.detailConfig
	a.detailSecret = b.detailSecret
	a.detailObject = b.detailObject
	a.detailErr = b.detailErr
	a.detailLoading = b.detailLoading
	a.helmVersion = b.helmVersion
	a.helmHistory = b.helmHistory
	a.helmDetail = b.helmDetail
	a.helmDetailKey = b.helmDetailKey
	a.helmDetailErr = b.helmDetailErr
	a.helmDetailLoading = b.helmDetailLoading
	a.helmChartQuery = b.helmChartQuery
	a.helmCharts = b.helmCharts
	a.helmChartsErr = b.helmChartsErr
	a.helmChartsLoading = b.helmChartsLoading
}

func (a *App) projectListLocked(b *tabBody) {
	a.listGen = b.listGen
	a.listID = b.listID
	a.listLoading = b.listLoading
	a.listErr = b.listErr
	a.listNotice = b.listNotice
	a.listCols = b.listCols
	a.listRows = b.listRows
	a.argoApps = b.argoApps
	a.argoSets = b.argoSets
	a.argoProjects = b.argoProjects
	a.argoRepos = b.argoRepos
	a.argoClusters = b.argoClusters
	a.argoNotice = b.argoNotice
	a.argoErr = b.argoErr
	a.argoRepoErr = b.argoRepoErr
	a.argoClusterErr = b.argoClusterErr
	a.argoAppsReady = b.argoAppsReady
	a.argoSetsReady = b.argoSetsReady
	a.argoProjectsReady = b.argoProjectsReady
	a.argoReposReady = b.argoReposReady
	a.argoClustersReady = b.argoClustersReady
}

func releaseBody(b *tabBody) {
	if b == nil {
		return
	}
	if b.logCancel != nil {
		b.logCancel()
		b.logCancel = nil
	}
	if b.execTerm != nil {
		b.execTerm.Close()
		b.execTerm = nil
	}
	if b.execConn != nil {
		_ = b.execConn.Close()
		b.execConn = nil
	}
}
