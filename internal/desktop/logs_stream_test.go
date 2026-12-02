package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/dacsang97/nakube/internal/cluster"
)

// fakePodAPI is an API server holding shop/web-0 (containers app and
// sidecar) and shop/broken, whose log request fails as a container that has
// not started does. A log stream writes "<container>-1" and "<container>-2",
// then, when it follows, every line sent on more. An exec request is
// recorded and refused, so the shell's request can be read back.
type fakePodAPI struct {
	more chan string

	mu      sync.Mutex
	queries []url.Values
	execs   []url.Values
}

func (f *fakePodAPI) logQueries() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]url.Values(nil), f.queries...)
}

func (f *fakePodAPI) execQueries() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]url.Values(nil), f.execs...)
}

func (f *fakePodAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch p := r.URL.Path; {
	case p == "/api/v1/namespaces/shop/pods/web-0/exec":
		f.mu.Lock()
		f.execs = append(f.execs, r.URL.Query())
		f.mu.Unlock()
		serveJSON(w, http.StatusForbidden, metav1.Status{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
			Status:   metav1.StatusFailure, Code: http.StatusForbidden, Reason: metav1.StatusReasonForbidden,
			Message: "exec refused by the test server",
		})
	case p == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		serveJSON(w, http.StatusCreated, map[string]any{
			"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview",
			"status": map[string]any{"allowed": true},
		})
	case p == "/api/v1/namespaces/shop/pods/web-0":
		pod := twoContainerPod("shop", "web-0")
		pod.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
		serveJSON(w, http.StatusOK, pod)
	case p == "/api/v1/namespaces/shop/pods/broken/log":
		f.record(r)
		serveJSON(w, http.StatusBadRequest, metav1.Status{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
			Status:   metav1.StatusFailure, Code: http.StatusBadRequest, Reason: metav1.StatusReasonBadRequest,
			Message: `container "app" in pod "broken" is waiting to start: ContainerCreating`,
		})
	case p == "/api/v1/namespaces/shop/pods/web-0/log":
		f.record(r)
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/plain")
		name := q.Get("container")
		fmt.Fprintf(w, "%s-1\n%s-2\n", name, name)
		w.(http.Flusher).Flush()
		if q.Get("follow") != "true" {
			return
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case line := <-f.more:
				fmt.Fprintln(w, line)
				w.(http.Flusher).Flush()
			}
		}
	default:
		http.NotFound(w, r)
	}
}

func (f *fakePodAPI) record(r *http.Request) {
	f.mu.Lock()
	f.queries = append(f.queries, r.URL.Query())
	f.mu.Unlock()
}

func serveJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// fakePodApp is an App on a session whose one context, "fake", points at a
// fakePodAPI. No kubeconfig of the user's is read.
func fakePodApp(t *testing.T) (*App, *fakePodAPI) {
	t.Helper()
	api := &fakePodAPI{more: make(chan string)}
	srv := httptest.NewServer(api)
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "kubeconfig")
	cfg := fmt.Sprintf("apiVersion: v1\nkind: Config\nclusters:\n- name: fake\n  cluster:\n    server: %s\ncontexts:\n- name: fake\n  context:\n    cluster: fake\n    user: fake\nusers:\n- name: fake\n  user: {}\ncurrent-context: fake\n", srv.URL)
	if err := os.WriteFile(kubeconfig, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("KUBECONFIG", kubeconfig)
	s := cluster.NewSessionAt(filepath.Join(dir, "context"))
	if err := s.Use(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	a := New(s)
	t.Cleanup(func() {
		a.stash()
		a.mu.Lock()
		bodies := a.bodies
		a.bodies = nil
		a.mu.Unlock()
		for _, b := range bodies {
			releaseBody(b)
		}
		srv.CloseClientConnections()
		srv.Close()
	})
	return a, api
}

// openPodDrawer shows the pods list with shop/web-0's drawer open, as a
// click on its row does, and draws one frame.
func openPodDrawer(t *testing.T, a *App, pod *corev1.Pod) *ui.Tester {
	t.Helper()
	a.mu.Lock()
	a.pods[pod.Namespace+"/"+pod.Name] = pod
	a.mu.Unlock()
	a.openPage("pods")
	a.openResource(cluster.Identity{Kind: "Pod", Namespace: pod.Namespace, Name: pod.Name})
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("Pod: " + pod.Name) {
		t.Fatalf("drawer not open: %v", tt.Texts())
	}
	return tt
}

func hasLine(a *App, text string) bool {
	for _, l := range a.logLines {
		if l.Text == text {
			return true
		}
	}
	return false
}

// TestDrawerLogsShowDefaultContainerAndFollow drives the drawer's Logs
// action on a two-container pod: it streams the first container at once
// (it used to wait for a choice and showed no line), the lines show in the
// next frame, a followed line is appended and stays in view, and the
// chooser switches the stream to another container.
func TestDrawerLogsShowDefaultContainerAndFollow(t *testing.T) {
	a, api := fakePodApp(t)
	tt := openPodDrawer(t, a, twoContainerPod("shop", "web-0"))
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, a, "app lines", func() bool { return hasLine(a, "app-2") })
	tt.Frame()
	for _, want := range []string{"app-1", "app-2", "● app", "sidecar", "Follow on"} {
		if !tt.HasText(want) {
			t.Fatalf("logs tab misses %q after one frame: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Choose a container") {
		t.Fatalf("logs tab still asks for a container: %v", tt.Texts())
	}
	q := api.logQueries()
	if len(q) != 1 || q[0].Get("container") != "app" || q[0].Get("follow") != "true" || q[0].Get("tailLines") != "200" || q[0].Has("sinceSeconds") {
		t.Fatalf("log requests = %v", q)
	}

	api.more <- "app-3"
	waitFor(t, a, "followed line", func() bool { return hasLine(a, "app-3") })
	tt.Frame()
	if !tt.HasText("app-3") {
		t.Fatalf("followed line not shown: %v", tt.Texts())
	}

	if err := tt.Click("sidecar"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, a, "sidecar lines", func() bool { return hasLine(a, "sidecar-2") })
	tt.Frame()
	if !tt.HasText("sidecar-1") || !tt.HasText("● sidecar") || tt.HasText("app-1") {
		t.Fatalf("container switch: %v", tt.Texts())
	}
	if q := api.logQueries(); len(q) != 2 || q[1].Get("container") != "sidecar" {
		t.Fatalf("log requests = %v", q)
	}
}

// TestLogsOfUnwatchedPodReadDefaultContainer opens a pod the watch has not
// folded yet: the default container comes from the API, the tab records it,
// and its lines show.
func TestLogsOfUnwatchedPodReadDefaultContainer(t *testing.T) {
	a, api := fakePodApp(t)
	a.openLogs("shop", "web-0", "")
	waitFor(t, a, "app lines", func() bool { return hasLine(a, "app-1") && a.logContainer == "app" })
	if q := api.logQueries(); len(q) != 1 || q[0].Get("container") != "app" {
		t.Fatalf("log requests = %v", q)
	}
}

// TestLogStreamErrorIsShown opens a pod whose log request fails: the
// server's reason reaches the window's message line and the logs tab stays.
func TestLogStreamErrorIsShown(t *testing.T) {
	a, _ := fakePodApp(t)
	tt := openPodDrawer(t, a, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "broken"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}}},
	})
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, a, "stream error", func() bool { return strings.Contains(a.errText, "ContainerCreating") })
	tt.Frame()
	if !tt.HasText("ContainerCreating") || !tt.HasText("No log lines") {
		t.Fatalf("error not shown in the logs tab: %v", tt.Texts())
	}
}

// shellContainers waits until the shell has sent an exec request for want
// (WebSocket first, then the SPDY fallback the refusal triggers) and returns
// the containers of every exec request so far, in order.
func shellContainers(t *testing.T, api *fakePodAPI, want string) []string {
	t.Helper()
	var got []string
	for range 500 {
		got = got[:0]
		for _, q := range api.execQueries() {
			got = append(got, q.Get("container"))
		}
		if slices.Contains(got, want) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("exec requests asked for %q, want %q", got, want)
	return nil
}

// shellSettled waits until the front tab's shell connect has finished, so no
// connect outlives the test.
func shellSettled(t *testing.T, a *App) {
	t.Helper()
	waitFor(t, a, "shell connect", func() bool { return a.execErr != "" || a.execTerm != nil })
}

// loadTerminal loads the shell terminal's native library as the app does
// under go run (from the user's cache, downloading it there once), before
// fakePodApp moves HOME. The shell must attach for its exec request to go
// out: a terminal that fails closes the connection before it dials. A
// machine with neither the library nor a network skips the shell tests.
func loadTerminal(t *testing.T) {
	t.Helper()
	if err := terminal.Load(); err != nil {
		t.Skipf("terminal library unavailable: %v", err)
	}
}

// TestShellAttachesToDefaultContainer drives the drawer's Exec action on a
// two-container pod: the shell asks for the first container (it used to
// send none, which the API refuses for such a pod), the tab marks it, and
// the chooser reattaches the shell to the other container.
func TestShellAttachesToDefaultContainer(t *testing.T) {
	loadTerminal(t)
	a, api := fakePodApp(t)
	tt := openPodDrawer(t, a, twoContainerPod("shop", "web-0"))
	if err := tt.Click("Exec"); err != nil {
		t.Fatal(err)
	}
	for _, c := range shellContainers(t, api, "app") {
		if c != "app" {
			t.Fatalf("exec asked for container %q, want app", c)
		}
	}
	shellSettled(t, a)
	tt.Frame()
	if !tt.HasText("Shell: web-0") || !tt.HasText("● app") || !tt.HasText("sidecar") {
		t.Fatalf("shell tab does not show its container: %v", tt.Texts())
	}
	if err := tt.Click("sidecar"); err != nil {
		t.Fatal(err)
	}
	got := shellContainers(t, api, "sidecar")
	if got[0] != "app" || got[len(got)-1] != "sidecar" {
		t.Fatalf("reattach requests = %v", got)
	}
	shellSettled(t, a)
	tt.Frame()
	if !tt.HasText("● sidecar") {
		t.Fatalf("chooser does not mark the new container: %v", tt.Texts())
	}
}

// TestShellHonoursDefaultContainerAnnotation: kubectl's default-container
// annotation picks the shell's container.
func TestShellHonoursDefaultContainerAnnotation(t *testing.T) {
	loadTerminal(t)
	a, api := fakePodApp(t)
	pod := twoContainerPod("shop", "web-0")
	pod.Annotations = map[string]string{cluster.DefaultContainerAnnotation: "sidecar"}
	tt := openPodDrawer(t, a, pod)
	if err := tt.Click("Exec"); err != nil {
		t.Fatal(err)
	}
	for _, c := range shellContainers(t, api, "sidecar") {
		if c != "sidecar" {
			t.Fatalf("exec asked for container %q, want sidecar", c)
		}
	}
	shellSettled(t, a)
	tt.Frame()
	if !tt.HasText("● sidecar") {
		t.Fatalf("shell tab does not mark sidecar: %v", tt.Texts())
	}
}

// TestShellOfUnwatchedPodReadsDefaultContainer: a pod the watch has not
// folded yet has its default container read from the API before the exec.
func TestShellOfUnwatchedPodReadsDefaultContainer(t *testing.T) {
	loadTerminal(t)
	a, api := fakePodApp(t)
	a.openExec("shop", "web-0", "")
	for _, c := range shellContainers(t, api, "app") {
		if c != "app" {
			t.Fatalf("exec asked for container %q, want app", c)
		}
	}
	shellSettled(t, a)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.execContainer != "app" {
		t.Fatalf("tab records container %q", a.execContainer)
	}
}
