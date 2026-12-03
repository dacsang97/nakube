package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

func logsTester(a *App) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.detailPanel = nil
		a.drawLogs(c, c.Theme())
	}, 1200, 600)
}

// waitErr waits for the front logs tab's stream error (a session with no
// context fails a stream fast) and returns it.
func waitErr(t *testing.T, a *App) string {
	t.Helper()
	for range 300 {
		a.mu.Lock()
		e := a.logErr
		a.mu.Unlock()
		if e != "" {
			return e
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no error surfaced")
	return ""
}

func twoContainerPod(ns, name string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}, {Name: "sidecar"}}},
	}
}

func TestLogOptionChangeRestartsStreamAndKeepsTab(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	waitErr(t, a) // a session with no context fails the stream fast
	a.mu.Lock()
	gen := a.logGen
	a.logErr = ""
	a.mu.Unlock()

	tt := logsTester(a)
	if err := tt.Click("Timestamps off"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	stamps, newGen, container := a.logTimestamps, a.logGen, a.logContainer
	a.mu.Unlock()
	if !stamps || newGen <= gen || container != "app" {
		t.Fatalf("timestamps=%v gen %d→%d container=%q", stamps, gen, newGen, container)
	}
	if got := waitErr(t, a); got == "" {
		t.Fatal("restart error was swallowed")
	}
	if a.tabs.Detail(a.active) == nil {
		t.Fatal("a failed restart closed the logs tab")
	}

	if err := tt.Click("5m"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	since := a.logSince
	a.mu.Unlock()
	if since != 300 {
		t.Fatalf("since = %d", since)
	}
}

func TestStaleLogBatchIsDropped(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	a.mu.Lock()
	owner, old := a.active, a.logGen
	a.mu.Unlock()
	a.setLogOption(func() { a.logPrevious = true })
	a.mu.Lock()
	cur := a.logGen
	a.mu.Unlock()
	a.appendLogs(owner, old, []LogLine{{Pod: "web-0", Text: "from-cancelled-stream"}})
	a.appendLogs(owner, cur, []LogLine{{Pod: "web-0", Text: "fresh"}})
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.logLines) != 1 || a.logLines[0].Text != "fresh" {
		t.Fatalf("lines = %+v", a.logLines)
	}
}

func TestLogBufferIsBounded(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	a.mu.Lock()
	owner, gen := a.active, a.logGen
	a.mu.Unlock()
	batch := make([]LogLine, logMaxLines)
	for i := range batch {
		batch[i] = LogLine{Text: "old"}
	}
	a.appendLogs(owner, gen, batch)
	a.appendLogs(owner, gen, []LogLine{{Text: "newest"}})
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.logLines) != logMaxLines || a.logLines[len(a.logLines)-1].Text != "newest" {
		t.Fatalf("len=%d last=%q", len(a.logLines), a.logLines[len(a.logLines)-1].Text)
	}
}

// TestMultiContainerPodStreamsDefaultContainer: a pod's logs open on the
// container kubectl's default-container annotation names, the chooser
// switches it, and opening the pod again keeps the choice.
func TestMultiContainerPodStreamsDefaultContainer(t *testing.T) {
	a := isolatedApp(t)
	pod := twoContainerPod("shop", "web-0")
	pod.Annotations = map[string]string{cluster.DefaultContainerAnnotation: "sidecar"}
	a.pods["shop/web-0"] = pod
	a.openLogs("shop", "web-0", "")
	a.mu.Lock()
	container, streaming, gen := a.logContainer, a.logCancel != nil, a.logGen
	a.mu.Unlock()
	if container != "sidecar" || !streaming {
		t.Fatalf("container=%q streaming=%v", container, streaming)
	}
	waitErr(t, a) // a session with no context fails the stream fast
	tt := logsTester(a)
	if !tt.HasText("Container: sidecar") {
		t.Fatalf("chooser does not mark the default container: %v", tt.Texts())
	}
	if err := tt.Click("app"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	container, newGen := a.logContainer, a.logGen
	a.mu.Unlock()
	if container != "app" || newGen <= gen {
		t.Fatalf("container=%q gen %d→%d", container, gen, newGen)
	}

	// Opening the same pod again from the row keeps the chosen container.
	a.openLogs("shop", "web-0", "")
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logContainer != "app" {
		t.Fatalf("reopen dropped the chosen container: %q", a.logContainer)
	}
}

func TestSingleContainerPodStreamsAtOnce(t *testing.T) {
	a := isolatedApp(t)
	a.pods["shop/web-0"] = &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "web-0"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}}},
	}
	a.openLogs("shop", "web-0", "")
	waitErr(t, a) // the stream started and failed fast
}

func TestFanoutLogsPersistSelectorAndOfferOptions(t *testing.T) {
	a := isolatedApp(t)
	a.OpenFanoutLogs("shop", "app=web", "deploy/web")
	a.mu.Lock()
	selector, ns := a.logSelector, a.logNamespace
	a.mu.Unlock()
	if selector != "app=web" || ns != "shop" {
		t.Fatalf("selector=%q namespace=%q", selector, ns)
	}
	waitErr(t, a)
	tt := logsTester(a)
	// A fan-out takes the stream options too; they apply to every
	// container's request.
	for _, want := range []string{"Previous off", "Timestamps off", "Since", "Copy all"} {
		if !tt.HasText(want) {
			t.Fatalf("fan-out lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Timestamps off"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	stamps, sel := a.logTimestamps, a.logSelector
	a.mu.Unlock()
	if !stamps || sel != "app=web" {
		t.Fatalf("timestamps=%v selector=%q after the toggle", stamps, sel)
	}
	// The selector survives a tab round trip.
	a.stash()
	a.mu.Lock()
	got := a.bodies[a.active].logSelector
	a.mu.Unlock()
	if got != "app=web" {
		t.Fatalf("stashed selector = %q", got)
	}
}

func TestLogsCopyAllAndText(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	a.mu.Lock()
	owner, gen := a.active, a.logGen
	a.mu.Unlock()
	a.appendLogs(owner, gen, []LogLine{{Pod: "web-0", Text: "one"}, {Pod: "web-0", Text: "two"}})
	tt := logsTester(a)
	if err := tt.Click("Copy all"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "one\ntwo\n" {
		t.Fatalf("clipboard = %q", got)
	}
	if got := logText([]LogLine{{Pod: "p", Container: "c", Text: "x"}}, true); got != "[p/c] x\n" {
		t.Fatalf("fan-out text = %q", got)
	}
}

// TestSaveLogsNoticeIsNotAnError pins that a save's success is the logs
// tab's notice, never the window's red error line.
func TestSaveLogsNoticeIsNotAnError(t *testing.T) {
	a := isolatedApp(t)
	a.openLogs("shop", "web-0", "app")
	waitErr(t, a)
	owner := a.activeTab()
	a.saveLogs(owner, "shop/web 0", "line\n")
	msg := ""
	for range 300 {
		a.mu.Lock()
		msg = a.logNotice
		a.mu.Unlock()
		if strings.HasPrefix(msg, "Saved logs to ") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	path := strings.TrimPrefix(msg, "Saved logs to ")
	if path == msg || !strings.HasPrefix(filepath.Base(path), "shop_web_0-") || !strings.HasSuffix(path, ".log") {
		t.Fatalf("notice = %q", msg)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "line\n" {
		t.Fatalf("saved file = %q, %v", data, err)
	}
	a.mu.Lock()
	global := a.errText
	a.mu.Unlock()
	if strings.Contains(global, "Saved logs") {
		t.Fatalf("save reported through the error line: %q", global)
	}
	tt := logsTester(a)
	if !tt.HasText(msg) {
		t.Fatalf("logs tab does not show the notice: %v", tt.Texts())
	}
}
