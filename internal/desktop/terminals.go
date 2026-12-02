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
// generation guard. A multi-container pod with no container chosen streams
// nothing until the user picks one.
func (a *App) restartLogs() {
	a.ensureTabs()
	a.mu.Lock()
	tgt := a.logTargetLocked()
	a.mu.Unlock()
	choose := tgt.selector == "" && tgt.container == "" && len(a.containerNames(tgt.namespace, tgt.pod)) > 1

	a.mu.Lock()
	owner := a.active
	if a.logCancel != nil {
		a.logCancel()
		a.logCancel = nil
	}
	a.logGen++
	gen := a.logGen
	a.logLines = nil
	a.logLoading = !choose
	a.logFollow = true
	a.mode = "logs"
	var ctx context.Context
	if !choose {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(context.Background())
		a.logCancel = cancel
	}
	a.stashLocked()
	a.mu.Unlock()
	a.invalidate()
	if choose {
		return
	}
	go func() {
		var err error
		if tgt.selector != "" {
			err = a.session.FanoutLogs(ctx, tgt.namespace, tgt.selector, true, logTailLines, func(batch []cluster.LogLine) {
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
		} else {
			opts := cluster.LogOptions{
				Container: tgt.container, Follow: !tgt.previous, Previous: tgt.previous,
				Timestamps: tgt.timestamps, TailLines: logTailLines, SinceSeconds: tgt.since,
			}
			err = a.session.StreamLogsWith(ctx, tgt.namespace, tgt.pod, opts, func(batch []string) {
				lines := make([]LogLine, len(batch))
				for i, text := range batch {
					lines[i] = LogLine{Pod: tgt.pod, Text: text}
				}
				a.appendLogs(owner, gen, lines)
			})
		}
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
	term.Draw(c, t, term.Page{Err: a.execErr, Term: a.execTerm, OnBack: a.backFromExec})
}

func (a *App) openExec(namespace, name, container string) {
	a.openDetail("exec", "Pod", namespace, name, detailTitle("Shell", name, container))
	a.closeExec()
	a.ensureTabs()
	owner := a.active
	a.mu.Lock()
	b := a.bodies[owner]
	if b == nil {
		b = newTabBody()
		a.bodies[owner] = b
	}
	b.mode = "exec"
	b.execErr = ""
	if a.active == owner {
		a.mode = "exec"
		a.execErr = ""
	}
	a.mu.Unlock()
	go func() {
		conn, err := a.session.Exec(context.Background(), namespace, name, container, []string{"sh", "-c", "clear; (bash || ash || sh)"})
		if err != nil {
			a.noteExecErr(owner, publicError(err))
			return
		}
		term, err := terminal.New(terminal.Options{Conn: conn})
		if err != nil {
			_ = conn.Close()
			a.noteExecErr(owner, publicError(err))
			return
		}
		a.mu.Lock()
		b := a.bodies[owner]
		if b == nil || b.mode != "exec" {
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

func (a *App) noteExecErr(owner, msg string) {
	a.mu.Lock()
	if b := a.bodies[owner]; b != nil {
		b.execErr = msg
	}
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
