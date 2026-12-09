package desktop

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/resource"
	"github.com/dacsang97/nakube/internal/views/workloads"
)

// listRow is one table row. Actions use Identity, captured when the row was built.
type listRow struct {
	Cells     []string
	Namespace string
	Name      string
	Identity  cluster.Identity
	Forward   *cluster.Forward
}

// panelResourceActions returns the detail header's edit and remove actions.
// A remove action the user may not perform is left out.
func (a *App) panelResourceActions(row listRow) (func(), func()) {
	editAction, removeAction := resource.HeaderActions(row.Identity.Kind)
	if removeAction != "" && !a.actionAllowed(row, removeAction) {
		removeAction = ""
	}
	action := func(name string) func() {
		if name == "" {
			return nil
		}
		return func() {
			a.runAction(row, name)
		}
	}
	return action(editAction), action(removeAction)
}

type listSnap struct {
	columns []string
	rows    []listRow
	loading bool
	err     string
	notice  string
}

func (a *App) drawMain(c *ui.Context, t *ui.Theme, id string, snap listSnap) {
	a.syncLiveWatch(id)
	if a.mode == "logs" {
		a.drawLogs(c, t)
		return
	}
	if a.mode == "exec" {
		a.drawExec(c, t)
		return
	}
	if a.mode == "yaml" {
		a.drawYAML(c, t)
		return
	}
	if id == "workloads" {
		a.drawWorkloads(c, t)
		return
	}
	if id == "overview" || id == "" {
		return
	}
	if isArgoScreen(id) {
		a.drawArgo(c, t, id)
		return
	}
	if id == "helm" {
		a.drawList(c, t, id, snap)
		a.drawHelm(c, t)
		return
	}
	a.drawList(c, t, id, snap)
}

// listTable is the data drawList shows: the columns, with placeholders
// while the first load runs, and the rows as resource rows.
func listTable(id string, snap listSnap) ([]string, []resource.Row) {
	cols := snap.columns
	if snap.loading && len(cols) == 0 {
		cols = placeholderColumns(id)
	}
	rows := make([]resource.Row, len(snap.rows))
	for i, row := range snap.rows {
		rows[i] = resource.Row{Kind: row.Identity.Kind, Name: row.Name, Cells: row.Cells}
	}
	return cols, rows
}

func indexOfString(items []string, item string) int {
	for i, v := range items {
		if v == item {
			return i
		}
	}
	return -1
}

// listRowKey is the identity a row's selection follows across re-sorts
// and refiltering. Kubernetes objects are unique by kind, namespace and
// name; a forward is not (one pod can forward several ports), so it keys
// by its endpoints.
func listRowKey(row listRow) string {
	if row.Forward != nil {
		return fmt.Sprintf("forward/%s/%s/%s/%d/%d", row.Forward.Context, row.Forward.Namespace, row.Forward.Pod, row.Forward.Local, row.Forward.Remote)
	}
	return row.Identity.Kind + "/" + row.Namespace + "/" + row.Name
}

func (a *App) drawList(c *ui.Context, t *ui.Theme, selected string, snap listSnap) {
	cols, rows := listTable(selected, snap)
	a.mu.Lock()
	filtered := a.namespaceFilteredLocked(selected)
	a.mu.Unlock()
	var tools func()
	if filtered {
		tools = a.namespaceSelector(c, t)
	}
	if a.listSort.Column == "" {
		// Name where there is one; Port Forwards have none — their rows
		// are named by the pod, so that is their natural order.
		a.listSort = ui.SortOrder{Column: "Name"}
		if indexOfString(cols, "Name") < 0 && indexOfString(cols, "Pod") >= 0 {
			a.listSort = ui.SortOrder{Column: "Pod"}
		}
	}
	// The selection keys order as the table does: the query's matches
	// sorted as the sort says, one pipeline (resource.Visible) here and
	// in Draw. The sort drawn with is captured for selectedRowLocked: a
	// header click mutates a.listSort while this pass builds, but the rows
	// it shows reorder next pass, so resolutions inside this pass must use
	// the sort they were drawn by.
	a.sortDrawn = a.listSort
	shown := resource.Visible(cols, rows, a.listQuery, a.listSort)
	keys := make([]string, len(shown))
	for i, vi := range shown {
		keys[i] = listRowKey(snap.rows[vi])
	}
	a.bindList(selected, keys)
	list := resource.List{
		Title:           labelFor(selected),
		Err:             snap.err,
		Notice:          snap.notice,
		Empty:           a.emptyListText(selected),
		Loading:         snap.loading,
		LiveUnavailable: a.liveUnavailable(),
		Columns:         cols,
		Rows:            rows,
		State:           &a.listState,
		Query:           &a.listQuery,
		Tools:           tools,
	}
	if !isLive(selected) {
		list.OnRefresh = func() {
			a.retryLiveWatch()
			a.loadList(selected)
		}
	}
	if selected != "helm" && selected != "port-forwards" {
		// Every Kubernetes object list, CRD screens included, can start a
		// new resource; Helm releases and forwards are not API objects.
		list.OnCreate = a.OpenCreate
	}
	// a.row is a position among the visible rows; Draw maps it back, so
	// selection.Index always indexes snap.rows.
	selection := resource.Draw(c, t, list)
	if selection.Valid && (selection.Changed || selection.Submitted) {
		a.openResource(snap.rows[selection.Index].Identity)
	}
	if !snap.loading || len(snap.rows) > 0 {
		// A reload empties the rows while it runs; clearing the key then
		// would drop the selection of a list that comes back unchanged.
		a.finishInspect(selected, keys)
	}
}

// selectedRowLocked is the row the list selection points at. a.row is a
// position among the rows drawList shows (after the namespace filter, the
// search query and the sort), not an index into a.listRows; this resolves
// it through the same resource.Visible pipeline Draw orders them by.
// Callers hold a.mu.
func (a *App) selectedRowLocked(id string) (listRow, bool) {
	snap := a.snapshotLocked(id)
	cols, rows := listTable(id, snap)
	shown := resource.Visible(cols, rows, a.listQuery, a.sortDrawn)
	idx := a.row
	if idx < 0 || idx >= len(shown) {
		return listRow{}, false
	}
	return snap.rows[shown[idx]], true
}

// namespaceFilteredLocked reports a screen whose rows follow the namespace
// selection and which shows the selector. Callers hold a.mu.
func (a *App) namespaceFilteredLocked(id string) bool {
	switch {
	case id == "pods", id == "workloads", id == "events", id == "helm", isControllerScreen(id), strings.HasPrefix(id, "istio-"):
		return true
	}
	kind, ok := a.kindForScreenLocked(id)
	return ok && !kind.Cluster
}

// emptyText is the empty text of a list that is not a plain Kubernetes
// list, "" for one that is (emptyListText).
func emptyText(id string) string {
	switch id {
	case "port-forwards":
		return "None in this process. Start one from a Pod or Service."
	case "helm":
		return "No releases"
	default:
		return ""
	}
}

// emptyListText is what a list with no rows says: "No services in
// default, kube-system", "No services in any namespace", or "No nodes" for
// a cluster-wide list.
func (a *App) emptyListText(id string) string {
	if text := emptyText(id); text != "" {
		return text
	}
	noun := strings.ToLower(labelFor(id))
	a.mu.Lock()
	filtered := a.namespaceFilteredLocked(id)
	sel := a.namespaceSelectionLocked()
	a.mu.Unlock()
	if !filtered {
		return "No " + noun
	}
	return "No " + noun + " in " + scopeText(sel)
}

// scopeText names the namespaces a list shows: the chosen ones, or "any
// namespace".
func scopeText(sel map[string]bool) string {
	names := make([]string, 0, len(sel))
	for name, on := range sel {
		if on {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "any namespace"
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func watchKind(id string) string {
	switch id {
	case "pods", "workloads":
		return "Pod"
	case "nodes":
		return "Node"
	case "namespaces":
		return "Namespace"
	case "events":
		return "Event"
	}
	if isControllerScreen(id) {
		return workloadKind(id).Kind
	}
	return ""
}

func placeholderColumns(id string) []string {
	switch id {
	case "helm":
		return []string{"Namespace", "Name", "Chart", "Revision", "Status"}
	case "argo-applications":
		return []string{"Namespace", "Name", "Sync", "Health"}
	case "workloads":
		return []string{"Phase", "Pods"}
	case "port-forwards":
		return []string{"Context", "Namespace", "Pod", "Local", "Remote", "Status"}
	}
	if isControllerScreen(id) {
		return append([]string{"Namespace", "Name"}, controllerColumns(workloadKind(id).Kind)...)
	}
	return genericColumns()
}

// directActions run at once; every other action opens a confirm dialog and
// runs through runConfirmed.
var directActions = map[string]func(*App, listRow){
	"logs":    func(a *App, row listRow) { a.openRowLogs(row) },
	"exec":    func(a *App, row listRow) { a.openExec(row.Namespace, row.Name, "") },
	"yaml":    func(a *App, row listRow) { a.openYAML(row.Identity) },
	"forward": func(a *App, row listRow) { a.startForward(row) },
	"stop":    func(a *App, row listRow) { a.stopForward(row.Forward) },
	"upgrade": func(a *App, row listRow) { a.openHelmUpgrade(row.Namespace, row.Name) },
}

// errUnknownAction marks an action runConfirmed has no branch for.
var errUnknownAction = errors.New("unknown action")

func (a *App) runAction(row listRow, action string) {
	if run, ok := directActions[action]; ok {
		run(a, row)
		return
	}
	a.ask(row, action)
}

// drainDefaults are the options a drain dialog opens with. Discarding
// emptyDir data is destructive, so it is never the default: the user
// opts in with the dialog's checkbox. DaemonSet pods are expected on
// most nodes; unmanaged pods still refuse the drain.
var drainDefaults = cluster.DrainOptions{IgnoreDaemonSets: true, DeleteEmptyDirData: false}

// actionKey identifies one pending operation for duplicate prevention.
func actionKey(c Confirm) string {
	if c.Action == "refresh-all" {
		return c.Action
	}
	return c.Action + "|" + c.Kind + "|" + c.Namespace + "|" + c.Name
}

// actionRef is the object the way a status line names it: "node worker-1"
// or "pod web/api".
func actionRef(c Confirm) string {
	if len(c.Targets) > 0 {
		return c.Name
	}
	kind := strings.ToLower(c.Kind)
	if c.Namespace != "" {
		return kind + " " + c.Namespace + "/" + c.Name
	}
	return kind + " " + c.Name
}

// actionVerbs are the in-progress and completed forms of one action, for
// the status line a confirmed operation leaves while it runs.
func actionVerbs(action string) (ing, ed string) {
	switch action {
	case "delete":
		return "Deleting", "deleted"
	case "restart":
		return "Restarting", "restarted"
	case "scale":
		return "Scaling", "scaled"
	case "cordon":
		return "Cordoning", "cordoned"
	case "uncordon":
		return "Uncordoning", "uncordoned"
	case "drain":
		return "Draining", "drained"
	case "evict":
		return "Evicting", "evicted"
	case "trigger":
		return "Triggering", "triggered"
	case "suspend":
		return "Suspending", "suspended"
	case "resume":
		return "Resuming", "resumed"
	case "sync", "sync-drift":
		return "Syncing", "synced"
	case "refresh", "refresh-all":
		return "Refreshing", "refreshed"
	case "hard-refresh":
		return "Hard-refreshing", "hard-refreshed"
	case "rollback":
		return "Rolling back", "rolled back"
	case "uninstall":
		return "Uninstalling", "uninstalled"
	}
	return "Applying", "applied"
}

func (a *App) ask(row listRow, action string) {
	c := Confirm{
		Open:      true,
		Kind:      row.Identity.Kind,
		Namespace: row.Namespace,
		Name:      row.Name,
		Action:    action,
		GVR:       row.Identity.GVR,
	}
	switch action {
	case "scale":
		n, err := strconv.Atoi(strings.TrimSpace(a.scaleTo))
		if err != nil || n < 0 {
			a.setErr("replicas must be a number")
			return
		}
		c.Replicas = int32(n)
	case "rollback":
		n, err := strconv.ParseInt(strings.TrimSpace(a.rollbackRev), 10, 64)
		if err != nil || n < 0 {
			a.setErr("revision must be a number")
			return
		}
		c.Revision = n
	case "drain":
		c.Drain = drainDefaults
	}
	key := actionKey(c)
	a.mu.Lock()
	if a.contextSwitching != "" {
		a.mu.Unlock()
		a.setErr("wait for the context switch to finish")
		return
	}
	if a.pendingKey == key {
		ing, _ := actionVerbs(action)
		a.mu.Unlock()
		a.setErr(ing + " " + actionRef(c) + " is already in progress")
		return
	}
	a.confirm = &c
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) applyConfirm() {
	a.mu.Lock()
	if a.confirm == nil || !a.confirm.Open {
		a.mu.Unlock()
		return
	}
	c := *a.confirm
	a.confirm.Open = false
	a.startActionLocked(c)
}

// startActionLocked takes over the lock from the dialog or a direct
// action, registers the operation, then starts it after releasing the lock.
func (a *App) startActionLocked(c Confirm) {
	if a.contextSwitching != "" {
		a.mu.Unlock()
		a.setErr("wait for the context switch to finish")
		return
	}
	key := actionKey(c)
	if a.pendingKey == key {
		a.mu.Unlock()
		return
	}
	if a.pendingKey != "" {
		a.mu.Unlock()
		a.setErr("wait for the current action to finish")
		return
	}
	ing, ed := actionVerbs(c.Action)
	a.pendingKey = key
	a.errText = ""
	a.pendingAction = ing + " " + actionRef(c) + "…"
	selected, owner := a.selected, a.active
	a.mu.Unlock()
	a.invalidate()
	go func() {
		err := a.runConfirmed(c)
		a.mu.Lock()
		if a.pendingKey == key {
			a.pendingKey = ""
			a.pendingAction = ""
		}
		a.mu.Unlock()
		if err != nil {
			a.setErr(publicError(err))
			return
		}
		switch c.Action {
		case "delete", "evict", "uninstall":
			a.dropNavFor(owner, cluster.Identity{Kind: c.Kind, Namespace: c.Namespace, Name: c.Name})
		}
		a.setErr("")
		a.setActionNotice(actionRef(c) + " " + ed)
		a.loadList(selected)
	}()
}

func (a *App) runConfirmed(c Confirm) error {
	ctx := context.Background()
	id := cluster.Identity{GVR: c.GVR, Kind: c.Kind, Namespace: c.Namespace, Name: c.Name}
	switch c.Action {
	case "delete":
		if c.Kind == "Application" {
			return a.session.DeleteArgo(ctx, c.Namespace, c.Name, c.Cascade)
		}
		return a.session.Delete(ctx, id)
	case "restart":
		return a.session.Restart(ctx, id)
	case "scale":
		return a.session.Scale(ctx, id, c.Replicas)
	case "cordon":
		return a.session.Cordon(ctx, c.Name, true)
	case "uncordon":
		return a.session.Cordon(ctx, c.Name, false)
	case "drain":
		return a.session.Drain(ctx, c.Name, c.Drain)
	case "evict":
		return a.session.EvictPod(ctx, c.Namespace, c.Name)
	case "trigger":
		_, err := a.session.TriggerCronJob(ctx, c.Namespace, c.Name)
		return err
	case "suspend":
		return a.session.SetCronJobSuspend(ctx, c.Namespace, c.Name, true)
	case "resume":
		return a.session.SetCronJobSuspend(ctx, c.Namespace, c.Name, false)
	case "sync":
		return a.session.SyncArgo(ctx, c.Namespace, c.Name, cluster.ArgoSyncOptions{Revision: c.SyncRevision, Prune: c.Prune})
	case "sync-drift":
		return applySyncTargets(ctx, a, c)
	case "refresh":
		return a.session.RefreshArgo(ctx, c.Namespace, c.Name, "normal")
	case "refresh-all":
		return applyRefreshTargets(ctx, a, c)
	case "hard-refresh":
		return a.session.RefreshArgo(ctx, c.Namespace, c.Name, "hard")
	case "rollback":
		if c.Kind == "Release" {
			return a.session.HelmRollback(ctx, c.Namespace, c.Name, int(c.Revision))
		}
		return a.session.RollbackArgo(ctx, c.Namespace, c.Name, c.Revision, false)
	case "uninstall":
		return a.session.HelmUninstall(ctx, c.Namespace, c.Name)
	default:
		return fmt.Errorf("%w %s", errUnknownAction, c.Action)
	}
}

type forwardRequest struct {
	Context   string
	Namespace string
	Pod       string
	Remote    uint16
	Local     uint16
	Key       string
	Token     uint64
	Cancel    context.CancelFunc
}

type forwardFailure struct {
	Local   uint16
	Remote  uint16
	Message string
}

func (a *App) startForward(row listRow) {
	a.startForwardFor(row, "")
}

func (a *App) startForwardFor(row listRow, key string) {
	a.mu.Lock()
	switching := a.contextSwitching != ""
	a.mu.Unlock()
	if switching {
		a.setErr("wait for the context switch to finish")
		return
	}
	local, remote, err := a.forwardPorts()
	if err != nil {
		a.setErr(err.Error())
		return
	}
	contextName := a.session.Current()
	ctx, cancel := context.WithTimeout(context.Background(), cluster.PortForwardStartupTimeout)
	request := forwardRequest{
		Context: contextName, Namespace: row.Namespace, Pod: row.Name,
		Remote: remote, Key: key, Cancel: cancel,
	}
	if err := a.reserveForward(local, &request); err != nil {
		cancel()
		a.recordForwardFailure(key, local, remote, err.Error())
		return
	}
	a.invalidate()
	go func() {
		defer cancel()
		pod := row.Name
		if row.Identity.Kind == "Service" {
			var resolveErr error
			pod, resolveErr = a.session.ReadyPodInContext(ctx, contextName, row.Namespace, row.Name)
			if resolveErr != nil {
				if !a.forwardContextValid(contextName) {
					a.clearForwardStart(local, request.Token)
				} else {
					a.failForwardStart(local, request.Token, forwardStartError(resolveErr))
				}
				return
			}
		}
		var fw *cluster.Forward
		var startErr error
		if a.portForwardRun != nil {
			fw, startErr = a.portForwardRun(ctx, contextName, row.Namespace, pod, local, remote)
		} else {
			fw, startErr = a.session.PortForwardInContext(ctx, contextName, row.Namespace, pod, local, remote)
		}
		validContext := a.forwardContextValid(contextName)
		adopted := false
		if fw != nil {
			if validContext {
				adopted = a.adoptForward(local, request.Token, fw, key)
			} else {
				fw.Stop()
				a.clearForwardStart(local, request.Token)
			}
		}
		if startErr != nil {
			if !validContext {
				a.clearForwardStart(local, request.Token)
			} else if fw != nil && adopted {
				a.recordForwardFailure(key, local, remote, forwardStartError(startErr))
			} else {
				a.failForwardStart(local, request.Token, forwardStartError(startErr))
			}
			if fw != nil {
				a.watchForward(fw, key)
			}
			return
		}
		if fw == nil {
			a.failForwardStart(local, request.Token, "port-forward stopped before becoming ready")
			return
		}
		if !adopted {
			fw.Stop()
			a.watchForward(fw, key)
			return
		}
		a.mu.Lock()
		delete(a.forwardFailed, key)
		a.mu.Unlock()
		a.setErr("")
		a.invalidate()
		a.watchForward(fw, key)
	}()
}

func (a *App) forwardContextValid(contextName string) bool {
	a.mu.Lock()
	switching := a.contextSwitching != ""
	a.mu.Unlock()
	return !switching && contextName == a.session.Current()
}

func forwardStartError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("port-forward did not become ready within %s", cluster.PortForwardStartupTimeout)
	}
	if errors.Is(err, context.Canceled) {
		return "port-forward was cancelled"
	}
	return publicError(err)
}

func (a *App) reserveForward(local uint16, request *forwardRequest) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.forwardStarting == nil {
		a.forwardStarting = map[uint16]forwardRequest{}
	}
	if _, exists := a.forwardStarting[local]; exists {
		return fmt.Errorf("local port %d is already starting a forward", local)
	}
	for _, fw := range a.forwards {
		if fw != nil && fw.Local == local && fw.Status() != "Stopped" {
			return fmt.Errorf("local port %d is already being forwarded", local)
		}
	}
	a.forwardSeq++
	request.Local = local
	request.Token = a.forwardSeq
	a.forwardStarting[local] = *request
	if request.Key != "" {
		delete(a.forwardFailed, request.Key)
	}
	return nil
}

func (a *App) clearForwardStart(local uint16, token uint64) bool {
	a.mu.Lock()
	request, matches := a.forwardStarting[local]
	if matches && request.Token == token {
		delete(a.forwardStarting, local)
	}
	a.mu.Unlock()
	if matches && request.Token == token {
		a.invalidate()
		return true
	}
	return false
}

func (a *App) failForwardStart(local uint16, token uint64, message string) bool {
	a.mu.Lock()
	request, matches := a.forwardStarting[local]
	if !matches || request.Token != token {
		a.mu.Unlock()
		return false
	}
	delete(a.forwardStarting, local)
	if request.Key != "" {
		if a.forwardFailed == nil {
			a.forwardFailed = map[string]forwardFailure{}
		}
		a.forwardFailed[request.Key] = forwardFailure{Local: local, Remote: request.Remote, Message: message}
	}
	a.errText = message
	a.mu.Unlock()
	a.invalidate()
	return true
}

func (a *App) recordForwardFailure(key string, local, remote uint16, message string) {
	a.mu.Lock()
	if key != "" {
		if a.forwardFailed == nil {
			a.forwardFailed = map[string]forwardFailure{}
		}
		a.forwardFailed[key] = forwardFailure{Local: local, Remote: remote, Message: message}
	}
	a.errText = message
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) adoptForward(local uint16, token uint64, fw *cluster.Forward, key string) bool {
	a.mu.Lock()
	request, matches := a.forwardStarting[local]
	if !matches || request.Token != token {
		a.mu.Unlock()
		return false
	}
	delete(a.forwardStarting, local)
	a.forwards = append(a.forwards, fw)
	if a.forwardKeys == nil {
		a.forwardKeys = map[*cluster.Forward]string{}
	}
	a.forwardKeys[fw] = key
	a.mu.Unlock()
	a.invalidate()
	return true
}

func (a *App) watchForward(fw *cluster.Forward, key string) {
	<-fw.Done()
	forwardErr := fw.Err()
	a.removeForward(fw)
	if forwardErr != nil {
		a.recordForwardFailure(key, fw.Local, fw.Remote, publicError(forwardErr))
	}
}

func (a *App) forwardState(key string) (*cluster.Forward, *forwardRequest, forwardFailure, bool) {
	current := a.session.Current()
	a.mu.Lock()
	defer a.mu.Unlock()
	for fw, itemKey := range a.forwardKeys {
		if itemKey == key && fw != nil && fw.Context == current {
			return fw, nil, forwardFailure{}, false
		}
	}
	for _, request := range a.forwardStarting {
		if request.Key == key && request.Context == current {
			copy := request
			return nil, &copy, forwardFailure{}, false
		}
	}
	failure, failed := a.forwardFailed[key]
	return nil, nil, failure, failed
}

func (a *App) forwardPorts() (uint16, uint16, error) {
	local, err := strconv.ParseUint(strings.TrimSpace(a.forwardLocal), 10, 16)
	if err != nil || local == 0 {
		return 0, 0, fmt.Errorf("local port must be between 1 and 65535")
	}
	remote, err := strconv.ParseUint(strings.TrimSpace(a.forwardRemote), 10, 16)
	if err != nil || remote == 0 {
		return 0, 0, fmt.Errorf("remote port must be between 1 and 65535")
	}
	return uint16(local), uint16(remote), nil
}

func (a *App) stopForward(fw *cluster.Forward) {
	if fw != nil && fw.Context == a.session.Current() {
		fw.Stop()
	}
	a.invalidate()
}

func (a *App) removeForward(fw *cluster.Forward) {
	a.mu.Lock()
	next := make([]*cluster.Forward, 0, len(a.forwards))
	for _, item := range a.forwards {
		if item != fw {
			next = append(next, item)
		}
	}
	a.forwards = next
	delete(a.forwardKeys, fw)
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) leaveOverlay() {
	if a.logCancel != nil {
		a.logCancel()
		a.logCancel = nil
	}
	a.logLoading = false
	if a.mode == "exec" {
		a.closeExec()
	}
	a.mode = ""
	a.yaml = nil
	a.stash()
}

func (a *App) backFromOverlay() {
	if a.tabs != nil && a.tabs.Detail(a.active) != nil {
		a.closeTab(a.active)
		return
	}
	a.leaveOverlay()
}

func (a *App) backFromExec() {
	if a.tabs != nil && a.tabs.Detail(a.active) != nil {
		a.closeTab(a.active)
		return
	}
	a.closeExec()
}

func (a *App) backFromYAML() {
	if a.tabs != nil && a.tabs.Detail(a.active) != nil {
		a.closeTab(a.active)
		return
	}
	a.mode = ""
	a.yaml = nil
	a.stash()
}

func (a *App) loadList(id string) {
	if isLive(id) {
		return
	}
	a.ensureTabs()
	tabID := a.active
	a.mu.Lock()
	b := a.bodies[tabID]
	if b == nil {
		b = newTabBody()
		if a.bodies == nil {
			a.bodies = map[string]*tabBody{}
		}
		a.bodies[tabID] = b
	}
	b.listGen++
	gen := b.listGen
	b.listID = id
	b.loaded = false
	b.clearList()
	if a.active == tabID {
		a.projectListLocked(b)
	}
	a.mu.Unlock()
	a.invalidate()
	if isArgoScreen(id) {
		go a.loadArgo(tabID, gen, id)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cols, rows, notice, err := a.fetchList(ctx, id)
		a.mu.Lock()
		defer a.mu.Unlock()
		b := a.bodies[tabID]
		if b == nil || gen != b.listGen {
			return
		}
		b.listLoading = false
		b.loaded = true
		b.listCols = cols
		b.listRows = rows
		b.listNotice = notice
		b.listErr = ""
		if err != nil {
			b.listErr = publicError(err)
		}
		if a.active == tabID {
			a.projectListLocked(b)
		}
		a.invalidate()
	}()
}

func isLive(id string) bool {
	switch id {
	case "", "overview", "workloads", "pods", "nodes", "namespaces", "events", "port-forwards", "settings":
		return true
	default:
		return isControllerScreen(id)
	}
}

func (a *App) snapshotLocked(id string) listSnap {
	filtered := a.namespaceFilteredLocked(id)
	if isLive(id) {
		cols, rows := a.liveRowsLocked(id)
		if filtered {
			rows = a.filterRowsLocked(rows)
		}
		return listSnap{columns: cols, rows: rows}
	}
	if a.listID != id {
		return listSnap{loading: true}
	}
	rows := append([]listRow(nil), a.listRows...)
	if filtered {
		rows = a.filterRowsLocked(rows)
	}
	return listSnap{columns: append([]string(nil), a.listCols...), rows: rows, loading: a.listLoading, err: a.listErr, notice: a.listNotice}
}

func (a *App) liveRowsLocked(id string) ([]string, []listRow) {
	switch {
	case id == "port-forwards":
		return forwardTableForContext(a.forwards, a.current)
	case isControllerScreen(id):
		return controllerTable(id, a.workloadObjects, time.Now())
	default:
		// workloads draws its own page; nodes, namespaces, and events are
		// inspect screens.
		return nil, nil
	}
}

const crdMissing = "CRD is not installed"

func (a *App) fetchList(ctx context.Context, id string) ([]string, []listRow, string, error) {
	switch {
	case id == "helm":
		rels, err := a.session.HelmList(ctx)
		if err != nil {
			return nil, nil, "", err
		}
		return helmRows(rels)
	case strings.HasPrefix(id, "istio-"):
		return a.istioRows(ctx, id)
	}
	a.mu.Lock()
	kind, ok := a.kindForScreenLocked(id)
	ready := a.crdsReady
	ns := ""
	if ok && !kind.Cluster {
		ns = a.singleNamespaceLocked()
	}
	a.mu.Unlock()
	if !ok {
		if _, _, cr := crScreenParts(id); cr {
			if !ready {
				return genericColumns(), nil, "Custom resource definitions are still loading", nil
			}
			return genericColumns(), nil, crdMissing, nil
		}
		return nil, nil, "", fmt.Errorf("unknown screen %s", id)
	}
	return a.tableRows(ctx, kind, ns)
}

// tableRows lists one kind as the server prints it. A missing API is the
// "CRD is not installed" notice, not an error.
func (a *App) tableRows(ctx context.Context, kind Kind, namespace string) ([]string, []listRow, string, error) {
	table, err := a.session.ListTable(ctx, kind.GVR, namespace)
	if err != nil {
		if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
			return genericColumns(), nil, crdMissing, nil
		}
		return nil, nil, "", err
	}
	cols, rows := tableListRows(table, kind.GVR, kind.Kind, time.Now())
	return cols, rows, "", nil
}

// tableListRows lays out a server table as Namespace, Name, the default
// (priority 0) server columns, then Age. An empty server cell is an em
// dash; a row with no server Age uses its creation time.
func tableListRows(table *cluster.ResourceTable, gvr schema.GroupVersionResource, kind string, now time.Time) ([]string, []listRow) {
	cols := []string{"Namespace", "Name"}
	var pick []int
	age := -1
	for i, col := range table.Columns {
		switch {
		case col.Name == "Age":
			age = i
		case col.Priority != 0, col.Name == "Name", col.Name == "Namespace":
		default:
			pick = append(pick, i)
			cols = append(cols, col.Name)
		}
	}
	cols = append(cols, "Age")
	out := make([]listRow, 0, len(table.Rows))
	for _, r := range table.Rows {
		cells := make([]string, 0, len(cols))
		cells = append(cells, r.Namespace, r.Name)
		for _, i := range pick {
			cell := ""
			if i < len(r.Cells) {
				cell = r.Cells[i]
			}
			cells = append(cells, orDash(cell))
		}
		ageText := ""
		if age >= 0 && age < len(r.Cells) {
			ageText = r.Cells[age]
		}
		if ageText == "" {
			ageText = kit.Age(r.Created, now)
		}
		cells = append(cells, orDash(ageText))
		out = append(out, listRow{
			Cells:     cells,
			Namespace: r.Namespace,
			Name:      r.Name,
			Identity:  cluster.Identity{GVR: gvr, Kind: kind, Namespace: r.Namespace, Name: r.Name},
		})
	}
	sortRows(out)
	return cols, out
}

func (a *App) istioRows(ctx context.Context, id string) ([]string, []listRow, string, error) {
	var group string
	for _, kind := range cluster.IstioKinds {
		if kind.ID == id {
			group = kind.Group
		}
	}
	if group == "" {
		return nil, nil, "", fmt.Errorf("unknown istio screen %s", id)
	}
	plural := strings.TrimPrefix(id, "istio-")
	a.mu.Lock()
	ns := a.singleNamespaceLocked()
	a.mu.Unlock()
	for _, ver := range []string{"v1", "v1beta1"} {
		kind := Kind{ID: id, Kind: istioKindName(id), GVR: schema.GroupVersionResource{Group: group, Version: ver, Resource: plural}}
		cols, rows, notice, err := a.tableRows(ctx, kind, ns)
		if err != nil || notice == "" {
			return cols, rows, notice, err
		}
	}
	return genericColumns(), nil, crdMissing, nil
}

type namedKind struct {
	Kind string
	GVR  schema.GroupVersionResource
}

func workloadKind(id string) namedKind {
	switch id {
	case "pods":
		return namedKind{"Pod", schema.GroupVersionResource{Version: "v1", Resource: "pods"}}
	case "deployments":
		return namedKind{"Deployment", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}}
	case "replicasets":
		return namedKind{"ReplicaSet", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}}
	case "daemonsets":
		return namedKind{"DaemonSet", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}}
	case "statefulsets":
		return namedKind{"StatefulSet", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}}
	case "jobs":
		return namedKind{"Job", schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}}
	case "cronjobs":
		return namedKind{"CronJob", schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}}
	default:
		return namedKind{}
	}
}

func genericColumns() []string {
	return []string{"Namespace", "Name", "Age"}
}

func helmRows(rels []cluster.HelmRelease) ([]string, []listRow, string, error) {
	cols := []string{"Namespace", "Name", "Chart", "Revision", "Status"}
	out := make([]listRow, 0, len(rels))
	for _, rel := range rels {
		out = append(out, listRow{
			Cells:     []string{rel.Namespace, rel.Name, rel.Chart, strconv.Itoa(rel.Revision), rel.Status},
			Namespace: rel.Namespace,
			Name:      rel.Name,
			Identity:  cluster.Identity{Kind: "Release", Namespace: rel.Namespace, Name: rel.Name},
		})
	}
	sortRows(out)
	return cols, out, "", nil
}

func (a *App) drawWorkloads(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	objects := a.filterObjectsLocked(workloadSlice(a.workloadObjects))
	loading := a.errText == "" && !a.workloadsReadyLocked() && len(objects) == 0
	contextName := a.current
	a.mu.Unlock()

	a.prepareInspect("workloads")
	page := workloads.Build(objects, a.listQuery, a.listFilter, a.listSort.Column, a.listSort.Descending)
	keys := make([]string, len(page.Rows))
	for i, row := range page.Rows {
		keys[i] = row.Key
	}
	a.bindList("workloads", keys)
	selection := workloads.Draw(c, t, page, contextName, a.namespaceSelector(c, t), &a.listQuery, &a.listFilter, &a.listState, loading, time.Now(), a.openPage)
	if item := selection.Row; selection.Valid && (selection.Changed || selection.Submitted) {
		a.openResource(cluster.Identity{
			GVR:       workloadKind(item.KindID).GVR,
			Kind:      item.Kind,
			Namespace: item.Namespace,
			Name:      item.Name,
		})
	}
	a.finishInspect("workloads", keys)
}

// filterObjectsLocked keeps watched objects inside the namespace selection.
func (a *App) filterObjectsLocked(objects []runtime.Object) []runtime.Object {
	sel := a.namespaceSelectionLocked()
	if len(sel) == 0 {
		return objects
	}
	out := objects[:0:0]
	for _, obj := range objects {
		acc, err := meta.Accessor(obj)
		if err != nil || acc.GetNamespace() == "" || sel[acc.GetNamespace()] {
			out = append(out, obj)
		}
	}
	return out
}

func (a *App) workloadsReadyLocked() bool {
	for _, kind := range []string{"Pod", "Deployment", "ReplicaSet", "DaemonSet", "StatefulSet", "Job", "CronJob"} {
		if !a.kindReady(kind) {
			return false
		}
	}
	return true
}

func workloadSlice(items map[string]runtime.Object) []runtime.Object {
	out := make([]runtime.Object, 0, len(items))
	for _, item := range items {
		if item != nil {
			out = append(out, item)
		}
	}
	return out
}

// forwardTableForContext lists the forwards this process runs in
// contextName; "" lists every context's.
func forwardTableForContext(items []*cluster.Forward, contextName string) ([]string, []listRow) {
	out := make([]listRow, 0, len(items))
	for _, fw := range items {
		if fw == nil || (contextName != "" && fw.Context != contextName) {
			continue
		}
		out = append(out, listRow{
			Cells:     []string{fw.Context, fw.Namespace, fw.Pod, strconv.Itoa(int(fw.Local)), strconv.Itoa(int(fw.Remote)), fw.Status()},
			Namespace: fw.Namespace,
			Name:      fw.Pod,
			Identity:  cluster.Identity{Kind: "Forward", Namespace: fw.Namespace, Name: fw.Pod},
			Forward:   fw,
		})
	}
	return []string{"Context", "Namespace", "Pod", "Local", "Remote", "Status"}, out
}

func istioKindName(id string) string {
	for _, kind := range cluster.IstioKinds {
		if kind.ID == id {
			return kind.Kind
		}
	}
	return id
}
