package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/views/logs"
)

// TestLogErrorStaysInItsTab pins that a log stream's failure belongs to its
// logs tab: it never reaches the window's error line or another screen,
// comes back with its tab, and a failure of a stream a restart replaced is
// dropped.
func TestLogErrorStaysInItsTab(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	msg := waitErr(t, a)
	logsTab := a.activeTab()
	a.mu.Lock()
	global := a.errText
	a.mu.Unlock()
	if global != "" {
		t.Fatalf("stream failure reached the window's error line: %q", global)
	}
	tt := ui.NewTester(a.view, 1280, 800)
	if !tt.HasText(msg) {
		t.Fatalf("logs tab does not show its failure %q: %v", msg, tt.Texts())
	}

	a.openPage("pods")
	tt.Frame()
	if tt.HasText(msg) {
		t.Fatalf("the logs failure shows on Pods: %v", tt.Texts())
	}

	a.activate(logsTab)
	tt.Frame()
	if !tt.HasText(msg) {
		t.Fatalf("the failure did not come back with its tab: %v", tt.Texts())
	}

	a.mu.Lock()
	oldGen := a.logGen
	a.mu.Unlock()
	a.setLogOption(func() { a.logTimestamps = true })
	a.failLog(logsTab, oldGen, "stale failure")
	a.mu.Lock()
	got := a.logErr
	a.mu.Unlock()
	if got == "stale failure" {
		t.Fatal("a replaced stream's failure was shown")
	}
}

// TestRestartClearsLogError pins that a restarted stream (a new container
// or option) starts without the failure of the stream it replaced.
func TestRestartClearsLogError(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	waitErr(t, a)
	a.failLog(a.activeTab(), 0, "previous terminated container not found")
	a.setLogOption(func() { a.logContainer = "sidecar" })
	if got := waitErr(t, a); got == "previous terminated container not found" {
		t.Fatalf("restart kept the old failure %q", got)
	}
}

// TestCopyAllCopiesFilteredLines pins Copy all: it copies the lines the
// filter shows and says how many in the tab.
func TestCopyAllCopiesFilteredLines(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	waitErr(t, a)
	a.mu.Lock()
	owner, gen := a.active, a.logGen
	a.mu.Unlock()
	a.appendLogs(owner, gen, []LogLine{{Pod: "web-0", Text: "GET /a"}, {Pod: "web-0", Text: "POST /b"}, {Pod: "web-0", Text: "GET /c"}})
	a.mu.Lock()
	a.logFilter = "GET"
	a.mu.Unlock()
	tt := logsTester(a)
	if err := tt.Click("Copy all"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "GET /a\nGET /c\n" {
		t.Fatalf("clipboard = %q", got)
	}
	tt.Frame()
	if !tt.HasText("Copied 2 lines") {
		t.Fatalf("no copy notice: %v", tt.Texts())
	}
	tt.Advance(logNoticeFor + time.Second)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Copied 2 lines") {
		t.Fatalf("copy notice did not pass: %v", tt.Texts())
	}
}

// TestFanoutColumnsAndContainers pins a fan-out's view: a pod column that
// tells two pods of one ReplicaSet apart, a container chooser listing the
// containers the stream delivered that filters without a new request, the
// time column with timestamps on, and copied text tagged with the source.
func TestFanoutColumnsAndContainers(t *testing.T) {
	a := isolatedApp(t)
	a.OpenFanoutLogs("default", "app=demo-web", "Deployment demo-web")
	waitErr(t, a)
	a.mu.Lock()
	owner, gen := a.active, a.logGen
	a.mu.Unlock()
	at := time.Date(2026, 12, 1, 9, 26, 54, 0, time.UTC)
	a.appendLogs(owner, gen, []LogLine{
		{Pod: "demo-web-5d46484d7c-hmhcm", Container: "web", Time: at, Text: "nginx ready"},
		{Pod: "demo-web-5d46484d7c-mdqt7", Container: "logger", Time: at, Text: "demo-request-1 ok"},
	})
	a.mu.Lock()
	a.logTimestamps = true
	a.mu.Unlock()
	tt := logsTester(a)
	texts := tt.Texts()
	hm := logs.SourceLabel("demo-web-5d46484d7c-hmhcm/web")
	md := logs.SourceLabel("demo-web-5d46484d7c-mdqt7/logger")
	for _, want := range []string{"Pod", "Time", hm, md, at.Local().Format("15:04:05"), logs.AllContainers, "web", "logger"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("missing %q in %v", want, texts)
		}
	}
	if err := tt.Click("logger"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.mu.Lock()
	sameGen, container := a.logGen == gen, a.logContainer
	a.mu.Unlock()
	if !sameGen || container != "logger" {
		t.Fatalf("container choice restarted the stream (%v) or did not stick (%q)", !sameGen, container)
	}
	if tt.HasText("nginx ready") || !tt.HasText("demo-request-1 ok") {
		t.Fatalf("container filter: %v", tt.Texts())
	}
	if err := tt.Click("Copy all"); err != nil {
		t.Fatal(err)
	}
	want := at.Format(time.RFC3339Nano) + " [demo-web-5d46484d7c-mdqt7/logger] demo-request-1 ok\n"
	if got := tt.Clipboard(); got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
}

func TestSplitTimestamp(t *testing.T) {
	at, text := splitTimestamp("2026-12-01T09:26:54.367539926Z /docker-entrypoint.sh: ready")
	if at.IsZero() || text != "/docker-entrypoint.sh: ready" || at.UTC().Format("15:04:05.000") != "09:26:54.367" {
		t.Fatalf("at=%v text=%q", at, text)
	}
	if at, text := splitTimestamp("plain line"); !at.IsZero() || text != "plain line" {
		t.Fatalf("plain line split: %v %q", at, text)
	}
}
