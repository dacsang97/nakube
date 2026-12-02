package desktop

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/logs"
	"github.com/dacsang97/nakube/internal/views/term"
)

const (
	logTailLines = 200
	// logMaxLines bounds one tab's buffer; the oldest lines drop first.
	logMaxLines = 20000
)

// logTarget is what a logs tab streams. selector != "" is a fan-out over
// the pods that match it; otherwise it is one pod.
type logTarget struct {
	namespace, pod, container, selector string
	previous, timestamps                bool
	since                               int64
}

func (a *App) drawLogs(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	all := a.logLines
	filter := a.logFilter
	title := a.logPod
	loading := a.logLoading
	list := a.logList
	tgt := a.logTargetLocked()
	a.mu.Unlock()
	var containers []string
	if tgt.selector == "" {
		containers = a.containerNames(tgt.namespace, tgt.pod)
	}

	shown, err := FilterLines(all, filter)
	lines := make([]logs.Line, len(shown))
	for i, line := range shown {
		lines[i] = logs.Line{Pod: line.Pod, Text: line.Text, Color: PodColor(line.Pod)}
	}
	previous, stamps := tgt.previous, tgt.timestamps
	page := logs.Page{
		Pod:     title,
		Filter:  &a.logFilter,
		Follow:  &a.logFollow,
		Invalid: err != nil,
		Loading: loading,
		Lines:   lines,
		List:    list,
		OnBack:  a.backFromOverlay,
		OnCopyAll: func() {
			c.WriteClipboard(logText(all, tgt.selector != ""))
		},
		OnSave: func() { a.saveLogs(title, logText(all, tgt.selector != "")) },
	}
	if tgt.selector == "" {
		// A fan-out stream takes no per-container options.
		page.Containers = containers
		page.Container = tgt.container
		page.OnContainer = func(name string) { a.setLogOption(func() { a.logContainer = name }) }
		page.Previous = &previous
		page.Timestamps = &stamps
		page.Since = tgt.since
		page.OnPrevious = func(v bool) { a.setLogOption(func() { a.logPrevious = v }) }
		page.OnTimestamps = func(v bool) { a.setLogOption(func() { a.logTimestamps = v }) }
		page.OnSince = func(v int64) { a.setLogOption(func() { a.logSince = v }) }
	}
	logs.Draw(c, t, page)
}

// logText joins lines for the clipboard or a file. Fan-out lines carry
// their pod so the source stays visible.
func logText(lines []LogLine, tagged bool) string {
	var b strings.Builder
	for _, l := range lines {
		if tagged && l.Pod != "" {
			b.WriteString("[" + l.Pod + "] ")
		}
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

func (a *App) logTargetLocked() logTarget {
	return logTarget{
		namespace: a.logNamespace, pod: a.logPod, container: a.logContainer, selector: a.logSelector,
		previous: a.logPrevious, timestamps: a.logTimestamps, since: a.logSince,
	}
}

// containerNames lists a pod's regular containers once the watch knows it.
func (a *App) containerNames(namespace, name string) []string {
	pod := a.podFor(namespace, name)
	if pod == nil {
		return nil
	}
	out := make([]string, len(pod.Spec.Containers))
	for i := range pod.Spec.Containers {
		out[i] = pod.Spec.Containers[i].Name
	}
	return out
}

// setLogOption changes one stream option on the front tab and restarts the
// stream with it.
func (a *App) setLogOption(set func()) {
	a.mu.Lock()
	set()
	a.mu.Unlock()
	a.restartLogs()
}

func (a *App) openLogs(namespace, name, container string) {
	a.openDetail("logs", "Pod", namespace, name, detailTitle("Logs", name, container))
	a.ensureTabs()
	a.mu.Lock()
	if container == "" && a.logPod == name && a.logNamespace == namespace {
		container = a.logContainer // reopening keeps the chosen container
	}
	a.logNamespace, a.logPod, a.logContainer, a.logSelector = namespace, name, container, ""
	a.mu.Unlock()
	a.restartLogs()
}

// OpenFanoutLogs opens a tab that follows every container of every pod
// matching selector in namespace. Job, CronJob, and workload rows use it.
func (a *App) OpenFanoutLogs(namespace, selector, title string) {
	a.openDetail("logs", "Selector", namespace, selector, detailTitle("Logs", title, ""))
	a.ensureTabs()
	a.mu.Lock()
	a.logNamespace, a.logPod, a.logContainer, a.logSelector = namespace, title, "", selector
	a.logPrevious, a.logTimestamps, a.logSince = false, false, 0
	a.mu.Unlock()
	a.restartLogs()
}

// restartLogs cancels the front tab's stream and starts one for its current
// target and options. Lines from the cancelled stream are dropped by the
// generation guard. A pod stream with no container chosen streams the pod's
// default container (cluster.DefaultContainer), as kubectl and Lens do, so a
// multi-container pod shows logs at once and the chooser marks the one shown.
func (a *App) restartLogs() {
	a.ensureTabs()
	a.mu.Lock()
	tgt := a.logTargetLocked()
	a.mu.Unlock()
	if tgt.selector == "" && tgt.container == "" {
		if pod := a.podFor(tgt.namespace, tgt.pod); pod != nil {
			tgt.container = cluster.DefaultContainer(pod)
		}
	}

	a.mu.Lock()
	owner := a.active
	if a.logCancel != nil {
		a.logCancel()
	}
	a.logGen++
	gen := a.logGen
	if tgt.selector == "" {
		a.logContainer = tgt.container
	}
	a.logLines = nil
	a.logLoading = true
	a.logFollow = true
	a.logList = &ui.ListState{FollowEnd: true}
	a.mode = "logs"
	ctx, cancel := context.WithCancel(context.Background())
	a.logCancel = cancel
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
	go func() {
		err := a.streamLogs(ctx, owner, gen, tgt)
		a.mu.Lock()
		if b := a.bodies[owner]; b != nil && b.logGen == gen {
			b.logLoading = false
			if a.active == owner {
				a.logLoading = false
			}
		}
		a.mu.Unlock()
		a.invalidate()
		if err != nil && ctx.Err() == nil {
			a.setErr(publicError(err))
		}
	}()
}

// streamLogs runs one stream of tab owner until it ends or ctx is
// cancelled. A pod the watch has not folded yet has its default container
// read from the API first, and the tab records it.
func (a *App) streamLogs(ctx context.Context, owner string, gen int, tgt logTarget) error {
	if tgt.selector != "" {
		return a.session.FanoutLogs(ctx, tgt.namespace, tgt.selector, true, logTailLines, func(batch []cluster.LogLine) {
			lines := make([]LogLine, len(batch))
			for i, l := range batch {
				pod := l.Pod
				if l.Container != "" {
					pod += "/" + l.Container
				}
				lines[i] = LogLine{Pod: pod, Text: l.Text}
			}
			a.appendLogs(owner, gen, lines)
		})
	}
	if tgt.container == "" {
		name, err := a.session.PodDefaultContainer(ctx, tgt.namespace, tgt.pod)
		if err != nil {
			return err
		}
		tgt.container = name
		a.mu.Lock()
		if b := a.bodies[owner]; b != nil && b.logGen == gen {
			b.logContainer = name
			if a.active == owner {
				a.logContainer = name
			}
		}
		a.mu.Unlock()
	}
	opts := cluster.LogOptions{
		Container: tgt.container, Follow: !tgt.previous, Previous: tgt.previous,
		Timestamps: tgt.timestamps, TailLines: logTailLines, SinceSeconds: tgt.since,
	}
	return a.session.StreamLogsWith(ctx, tgt.namespace, tgt.pod, opts, func(batch []string) {
		lines := make([]LogLine, len(batch))
		for i, text := range batch {
			lines[i] = LogLine{Pod: tgt.pod, Text: text}
		}
		a.appendLogs(owner, gen, lines)
	})
}

// appendLogs adds one batch to the tab that started the stream, unless a
// newer stream replaced it. An empty batch only marks the stream open.
func (a *App) appendLogs(owner string, gen int, lines []LogLine) {
	a.mu.Lock()
	b := a.bodies[owner]
	if b == nil || b.logGen != gen {
		a.mu.Unlock()
		return
	}
	b.logLoading = false
	b.logLines = append(b.logLines, lines...)
	if n := len(b.logLines) - logMaxLines; n > 0 {
		b.logLines = b.logLines[n:]
	}
	if a.active == owner {
		a.logLines = b.logLines
		a.logLoading = false
	}
	a.mu.Unlock()
	a.invalidate()
}

// saveLogs writes text to a path the user picks. Without a window (tests,
// headless) it writes to <user config>/nakube/logs/<name>-<time>.log. The
// result, success or failure, shows in the window's message line.
func (a *App) saveLogs(name, text string) {
	go func() {
		stamp := time.Now().Format("20060102-150405")
		base := strings.NewReplacer("/", "_", " ", "_").Replace(name)
		if base == "" {
			base = "logs"
		}
		file := base + "-" + stamp + ".log"
		var path string
		if a.window != nil {
			p, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.window, Title: "Save logs", DefaultPath: file})
			if err != nil {
				a.setErr(publicError(err))
				return
			}
			if p == "" {
				return
			}
			path = p
		} else {
			dir, err := os.UserConfigDir()
			if err != nil {
				a.setErr(publicError(err))
				return
			}
			dir = filepath.Join(dir, "nakube", "logs")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				a.setErr(publicError(err))
				return
			}
			path = filepath.Join(dir, file)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			a.setErr(publicError(err))
			return
		}
		a.setErr("Saved logs to " + path)
	}()
}

func (a *App) drawExec(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	page := term.Page{
		Err: a.execErr, Term: a.execTerm, OnBack: a.backFromExec,
		Pod: a.execPod, Container: a.execContainer,
	}
	namespace := a.execNamespace
	a.mu.Unlock()
	page.Containers = a.containerNames(namespace, page.Pod)
	page.OnContainer = func(name string) {
		a.mu.Lock()
		a.execContainer = name
		a.mu.Unlock()
		a.restartExec()
	}
	term.Draw(c, t, page)
}

// openExec opens a shell tab on a pod. container "" attaches to the pod's
// default container (cluster.DefaultContainer), as kubectl exec and Lens
// do; reopening the pod's tab keeps the container chosen in it.
func (a *App) openExec(namespace, name, container string) {
	a.openDetail("exec", "Pod", namespace, name, detailTitle("Shell", name, container))
	a.ensureTabs()
	a.mu.Lock()
	if container == "" && a.execPod == name && a.execNamespace == namespace {
		container = a.execContainer
	}
	a.execNamespace, a.execPod, a.execContainer = namespace, name, container
	a.mu.Unlock()
	a.restartExec()
}

// restartExec closes the front tab's shell and attaches a new one to its
// pod's container, resolving the default container when none is set: from
// the watched pod, else from the API. A connect that a newer restart
// replaced is closed and dropped by the generation guard.
func (a *App) restartExec() {
	a.closeExec()
	a.ensureTabs()
	a.mu.Lock()
	namespace, name, container := a.execNamespace, a.execPod, a.execContainer
	a.mu.Unlock()
	if container == "" {
		if pod := a.podFor(namespace, name); pod != nil {
			container = cluster.DefaultContainer(pod)
		}
	}
	a.mu.Lock()
	owner := a.active
	a.execGen++
	gen := a.execGen
	a.execContainer = container
	a.execErr = ""
	a.mode = "exec"
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
	go func() {
		if container == "" {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			resolved, err := a.session.PodDefaultContainer(ctx, namespace, name)
			cancel()
			if err != nil {
				a.noteExecErr(owner, gen, publicError(err))
				return
			}
			container = resolved
			a.mu.Lock()
			if b := a.bodies[owner]; b != nil && b.execGen == gen {
				b.execContainer = container
				if a.active == owner {
					a.execContainer = container
				}
			}
			a.mu.Unlock()
			a.invalidate()
		}
		conn, err := a.session.Exec(context.Background(), namespace, name, container, []string{"sh", "-c", "clear; (bash || ash || sh)"})
		if err != nil {
			a.noteExecErr(owner, gen, publicError(err))
			return
		}
		term, err := terminal.New(terminal.Options{Conn: conn})
		if err != nil {
			_ = conn.Close()
			a.noteExecErr(owner, gen, publicError(err))
			return
		}
		a.mu.Lock()
		b := a.bodies[owner]
		if b == nil || b.mode != "exec" || b.execGen != gen {
			a.mu.Unlock()
			term.Close()
			_ = conn.Close()
			return
		}
		b.execConn = conn
		b.execTerm = term
		if a.active == owner {
			a.execConn = conn
			a.execTerm = term
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// detailTitle names one logs or shell tab. A named container joins the
// title, so two tabs of one pod do not look the same.
func detailTitle(prefix, name, container string) string {
	if container == "" {
		return prefix + ": " + name
	}
	return prefix + ": " + name + " (" + container + ")"
}

func (a *App) noteExecErr(owner string, gen int, msg string) {
	a.mu.Lock()
	b := a.bodies[owner]
	if b == nil || b.execGen != gen {
		a.mu.Unlock()
		return
	}
	b.execErr = msg
	if a.active == owner {
		a.execErr = msg
	}
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) closeExec() {
	if a.execConn != nil {
		_ = a.execConn.Close()
		a.execConn = nil
	}
	if a.execTerm != nil {
		a.execTerm.Close()
		a.execTerm = nil
	}
	if a.mode == "exec" {
		a.mode = ""
	}
	a.stash()
}

var _ io.Closer = (*cluster.ExecConn)(nil)
