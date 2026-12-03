package desktop

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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

// logNoticeFor is how long a logs tab's notice shows.
const logNoticeFor = 3 * time.Second

func (a *App) drawLogs(c *ui.Context, t *ui.Theme) {
	a.mu.Lock()
	all := a.logLines
	filter := a.logFilter
	title := a.logPod
	loading := a.logLoading
	list := a.logList
	tgt := a.logTargetLocked()
	streamErr := a.logErr
	notice := a.logNotice
	if notice != "" {
		now := c.Now()
		if a.logNoticeAt.IsZero() {
			a.logNoticeAt = now
			c.After(logNoticeFor)
		} else if now.Sub(a.logNoticeAt) >= logNoticeFor {
			a.logNotice, a.logNoticeAt, notice = "", time.Time{}, ""
		}
	}
	a.mu.Unlock()
	fanout := tgt.selector != ""
	var containers []string
	if fanout {
		containers = seenContainers(all)
		if tgt.container != "" {
			all = linesOf(all, tgt.container)
		}
	} else {
		containers = a.containerNames(tgt.namespace, tgt.pod)
	}
	shown, err := FilterLines(all, filter)
	lines := make([]logs.Line, len(shown))
	for i, line := range shown {
		source := lineSource(line)
		lines[i] = logs.Line{Pod: source, Label: logs.SourceLabel(source), Color: PodColor(line.Pod), Time: clockTime(line.Time), Text: line.Text}
	}
	previous, stamps := tgt.previous, tgt.timestamps
	page := logs.Page{
		Pod:      title,
		Filter:   &a.logFilter,
		Follow:   &a.logFollow,
		Invalid:  err != nil,
		Loading:  loading,
		Lines:    lines,
		List:     list,
		OnBack:   a.backFromOverlay,
		ShowPod:  fanout,
		ShowTime: stamps,
		Err:      streamErr,
		Notice:   notice,
		// Copy all copies what the filter shows, with the sources of a
		// fan-out, so the clipboard matches the view.
		OnCopyAll: func() {
			c.WriteClipboard(logText(shown, fanout))
			a.noteLog(a.activeTab(), "Copied "+lineCount(len(shown)))
		},
		OnSave:     func() { a.saveLogs(a.activeTab(), title, logText(all, fanout)) },
		Containers: containers,
		Container:  tgt.container,
		Previous:   &previous,
		Timestamps: &stamps,
		Since:      tgt.since,
		OnPrevious: func(v bool) { a.setLogOption(func() { a.logPrevious = v }) },
		OnTimestamps: func(v bool) {
			a.setLogOption(func() { a.logTimestamps = v })
		},
		OnSince: func(v int64) { a.setLogOption(func() { a.logSince = v }) },
	}
	if fanout {
		// A fan-out streams every container; choosing one filters the
		// lines it already has, without a new request.
		page.OnContainer = func(name string) {
			a.mu.Lock()
			a.logContainer = name
			a.stashLocked()
			a.mu.Unlock()
			a.invalidate()
		}
	} else {
		page.OnContainer = func(name string) { a.setLogOption(func() { a.logContainer = name }) }
	}
	logs.Draw(c, t, page)
}

// activeTab is the front tab's ID.
func (a *App) activeTab() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active
}

func lineCount(n int) string {
	if n == 1 {
		return "1 line"
	}
	return strconv.Itoa(n) + " lines"
}

// lineSource names where a line came from: its pod, and its container in
// a fan-out.
func lineSource(l LogLine) string {
	if l.Container == "" {
		return l.Pod
	}
	return l.Pod + "/" + l.Container
}

// clockTime is the time column's text for t, local time, "" for none.
func clockTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("15:04:05")
}

// seenContainers is the fan-out container chooser: every container (""),
// then each container the stream has delivered lines from, sorted.
func seenContainers(lines []LogLine) []string {
	seen := map[string]bool{}
	for _, l := range lines {
		if l.Container != "" {
			seen[l.Container] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return append([]string{""}, names...)
}

// linesOf keeps the lines of container.
func linesOf(lines []LogLine, container string) []LogLine {
	out := make([]LogLine, 0, len(lines))
	for _, l := range lines {
		if l.Container == container {
			out = append(out, l)
		}
	}
	return out
}

// logText joins lines for the clipboard or a file: each line's timestamp
// (RFC 3339, when the stream had them), then, in a fan-out, its source.
func logText(lines []LogLine, tagged bool) string {
	var b strings.Builder
	for _, l := range lines {
		if !l.Time.IsZero() {
			b.WriteString(l.Time.Format(time.RFC3339Nano) + " ")
		}
		if tagged && l.Pod != "" {
			b.WriteString("[" + lineSource(l) + "] ")
		}
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// splitTimestamp cuts the RFC 3339 timestamp the API puts before each line
// when asked for timestamps. A line without one comes back whole.
func splitTimestamp(text string) (time.Time, string) {
	stamp, rest, ok := strings.Cut(text, " ")
	if !ok {
		stamp, rest = text, ""
	}
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return time.Time{}, text
	}
	return at, rest
}

// noteLog shows notice in logs tab owner, in place of an older one.
func (a *App) noteLog(owner, notice string) {
	a.mu.Lock()
	if b := a.bodies[owner]; b != nil {
		b.logNotice, b.logNoticeAt = notice, time.Time{}
	}
	if a.active == owner {
		a.logNotice, a.logNoticeAt = notice, time.Time{}
	}
	a.mu.Unlock()
	a.invalidate()
}

// failLog shows a failure in logs tab owner. gen > 0 drops it when a newer
// stream replaced the one that failed.
func (a *App) failLog(owner string, gen int, msg string) {
	a.mu.Lock()
	b := a.bodies[owner]
	if b == nil || gen > 0 && b.logGen != gen {
		a.mu.Unlock()
		return
	}
	b.logErr = msg
	if a.active == owner {
		a.logErr = msg
	}
	a.mu.Unlock()
	a.invalidate()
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
	// A new stream starts clean: the failure of the one it replaces, and
	// any passing notice, belong to that one.
	a.logErr, a.logNotice, a.logNoticeAt = "", "", time.Time{}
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
			a.failLog(owner, gen, publicError(err))
		}
	}()
}

// streamLogs runs one stream of tab owner until it ends or ctx is
// cancelled. A pod the watch has not folded yet has its default container
// read from the API first, and the tab records it.
func (a *App) streamLogs(ctx context.Context, owner string, gen int, tgt logTarget) error {
	if tgt.selector != "" {
		opts := cluster.LogOptions{
			Follow: !tgt.previous, Previous: tgt.previous,
			Timestamps: tgt.timestamps, TailLines: logTailLines, SinceSeconds: tgt.since,
		}
		return a.session.FanoutLogs(ctx, tgt.namespace, tgt.selector, opts, func(batch []cluster.LogLine) {
			lines := make([]LogLine, len(batch))
			for i, l := range batch {
				lines[i] = LogLine{Pod: l.Pod, Container: l.Container, Text: l.Text}
				if tgt.timestamps {
					lines[i].Time, lines[i].Text = splitTimestamp(l.Text)
				}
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
			if tgt.timestamps {
				lines[i].Time, lines[i].Text = splitTimestamp(text)
			}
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
// result shows in logs tab owner: "Saved logs to …" as a notice, a failure
// as the tab's error.
func (a *App) saveLogs(owner, name, text string) {
	go func() {
		path, err := a.writeLogs(name, text)
		switch {
		case err != nil:
			a.failLog(owner, 0, publicError(err))
		case path != "":
			a.noteLog(owner, "Saved logs to "+path)
		}
	}()
}

// writeLogs writes text where saveLogs says; "" with no error is a save
// dialog the user cancelled.
func (a *App) writeLogs(name, text string) (string, error) {
	stamp := time.Now().Format("20060102-150405")
	base := strings.NewReplacer("/", "_", " ", "_").Replace(name)
	if base == "" {
		base = "logs"
	}
	file := base + "-" + stamp + ".log"
	var path string
	if a.window != nil {
		p, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.window, Title: "Save logs", DefaultPath: file})
		if err != nil || p == "" {
			return "", err
		}
		path = p
	} else {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(dir, "nakube", "logs")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		path = filepath.Join(dir, file)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "", err
	}
	return path, nil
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
