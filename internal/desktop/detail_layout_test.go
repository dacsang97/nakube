package desktop

import (
	"context"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/resource"
)

const longContainer = "istio-proxy-sidecar-with-a-very-long-container-name-v2"

// podActionLabels are a Pod's header actions, in order.
var podActionLabels = []string{"Logs", "Exec", "Forward", "Evict", "Edit", "Delete"}

// stubServices replaces the drawer's Services read for one test.
func stubServices(t *testing.T, services []serviceRef) {
	t.Helper()
	prev := listServices
	listServices = func(context.Context, *cluster.Session, string) ([]serviceRef, error) { return services, nil }
	t.Cleanup(func() { listServices = prev })
}

// podDetailApp is the whole window on the Pods screen with pod web-abc-1
// clicked: it is owned by ReplicaSet web-abc, owned in turn by Deployment
// web, and the Service web selects it. width, when not 0, is the drawer's.
func podDetailApp(t *testing.T, width float32, w, h int) (*App, *ui.Tester) {
	t.Helper()
	stubServices(t, []serviceRef{
		{Name: "web", Selector: map[string]string{"app": "web"}},
		{Name: "other", Selector: map[string]string{"app": "other"}},
	})
	a := isolatedApp(t)
	a.current = "dev"
	a.detailWidth = width
	isController := true
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: "web", UID: "d1"}}
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{
		Namespace: "prod", Name: "web-abc", UID: "r1",
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "web", UID: "d1", Controller: &isController}},
	}}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "prod", Name: "web-abc-1", UID: "p1",
			Labels:          map[string]string{"app": "web", "tier": "front"},
			Annotations:     map[string]string{"kubectl.kubernetes.io/restartedAt": "2026-12-01T16:02:57+07:00"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-abc", UID: "r1", Controller: &isController}},
		},
		Spec: corev1.PodSpec{
			NodeName: "node-1",
			Containers: []corev1.Container{
				{
					Name: "app", Image: "nginx:1",
					Env:          []corev1.EnvVar{{Name: "MODE", Value: "prod"}},
					Ports:        []corev1.ContainerPort{{Name: "http", ContainerPort: 8080, Protocol: corev1.ProtocolTCP}},
					VolumeMounts: []corev1.VolumeMount{{Name: "kube-api-access", MountPath: "/var/run/secrets/kubernetes.io/serviceaccount", ReadOnly: true}},
				},
				{Name: longContainer, Image: "istio/proxyv2"},
			},
			Tolerations: []corev1.Toleration{{Key: "a", Operator: corev1.TolerationOpExists, TolerationSeconds: ptr.To(int64(30))}, {Key: "b"}, {Key: "c"}, {Key: "d"}},
		},
		Status: corev1.PodStatus{
			Phase:      corev1.PodRunning,
			QOSClass:   corev1.PodQOSBurstable,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}, {Type: corev1.PodScheduled, Status: corev1.ConditionTrue}},
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
				{Name: longContainer, Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
			},
		},
	}
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Deployment", Object: dep})
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "ReplicaSet", Object: rs})
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: pod})
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: "db-0"}}})
	a.events["prod/e1"] = event("prod", "e1", "Pod", "prod", "web-abc-1", "p1", time.Now())
	a.podUsage = map[string]cluster.PodUsage{"prod/web-abc-1": {
		Namespace: "prod", Name: "web-abc-1", CPUMilli: 9, MemoryBytes: 50 << 20,
		Containers: []cluster.ContainerUsage{{Name: "app", CPUMilli: 6, MemoryBytes: 30 << 20}, {Name: longContainer, CPUMilli: 3, MemoryBytes: 20 << 20}},
	}}
	a.router.Push("/pods")
	tt := ui.NewTester(a.view, w, h)
	if err := tt.Click("web-abc-1"); err != nil {
		t.Fatal(err)
	}
	return a, tt
}

func mustFind(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %v", s, tt.Texts())
	}
	return r
}

// selectScrollEdge is how near the top or bottom of a scroll container a
// press dragging a text selection scrolls it, a step each frame (mygo's
// scrollTextSelection).
const selectScrollEdge = 32

// findClearOfDrawerEdges scrolls the drawer until the element labelled s
// sits midway down it, clear of the edges where a drag selecting text
// scrolls the drawer under the pointer, and returns where it is then. Where
// a row lands depends on the platform's font metrics, so no window height
// keeps one clear of the edges everywhere.
func findClearOfDrawerEdges(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	content := mustFind(t, tt, "Detail content")
	r := mustFind(t, tt, s)
	mid := content.Y + content.H/2
	tt.Scroll(content.X+content.W/2, mid, 0, r.Y+r.H/2-mid)
	r = mustFind(t, tt, s)
	if r.Y < content.Y+selectScrollEdge || r.Y+r.H > content.Y+content.H-selectScrollEdge {
		t.Fatalf("%q at %v is within %dpx of the edges of the drawer %v", s, r, selectScrollEdge, content)
	}
	return r
}

func navIDs(a *App) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.nav))
	for i, id := range a.nav {
		out[i] = navTitle(id)
	}
	return out
}

// drawerTexts are the texts the drawer's page shows, in order.
func drawerTexts(t *testing.T, tt *ui.Tester) []string {
	t.Helper()
	texts := tt.Texts()
	i := slices.Index(texts, "Detail content")
	if i < 0 {
		t.Fatalf("no drawer page in %v", texts)
	}
	return texts[i:]
}

func TestDetailWidthPicksDensity(t *testing.T) {
	for _, tc := range []struct {
		w    float32
		want kit.Density
	}{{300, kit.DensityNarrow}, {419, kit.DensityNarrow}, {420, kit.DensityMedium}, {719, kit.DensityMedium}, {720, kit.DensityWide}} {
		if got := detailDensity(tc.w); got != tc.want {
			t.Errorf("detailDensity(%v) = %v, want %v", tc.w, got, tc.want)
		}
	}
}

func TestRowClickOpensDrawerBesideList(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	mustFind(t, tt, "+ Create") // the list's header is still drawn
	mustFind(t, tt, "db-0")     // and its rows
	main, drawer := mustFind(t, tt, "Main content panel"), mustFind(t, tt, "Resource details")
	if drawer.X < main.X+main.W || drawer.Y != main.Y || drawer.W != defaultDetailMax {
		t.Fatalf("drawer %v is not a %v card right of the list %v", drawer, defaultDetailMax, main)
	}
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("history = %v", got)
	}
	// The tab keeps the screen's name; only the drawer names the pod.
	if countText(tt, "Pod: web-abc-1") != 1 || !tt.HasText("Pods") {
		t.Fatalf("tab title changed: %v", tt.Texts())
	}
	for _, absent := range []string{"Back", "Detail tabs", "Overview tab", "YAML tab"} {
		if _, ok := tt.Find(absent); ok {
			t.Fatalf("drawer shows %q", absent)
		}
	}
	mustFind(t, tt, "Close details")
}

func TestCloseXKeepsSelectionAndRowReopens(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	if err := tt.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Resource details"); ok {
		t.Fatal("X left the drawer open")
	}
	mustFind(t, tt, "+ Create")
	if a.listKey != "prod/web-abc-1" {
		t.Fatalf("selection after close = %q", a.listKey)
	}
	// A plain click on the row still chosen opens it again.
	if err := tt.Click("web-abc-1"); err != nil {
		t.Fatal(err)
	}
	mustFind(t, tt, "Resource details")
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("click on the chosen row: history = %v", got)
	}
	// Escape closes it; Enter on the focused list opens it again.
	tt.Key(0, ui.KeyEscape)
	if _, ok := tt.Find("Resource details"); ok {
		t.Fatal("Escape left the drawer open")
	}
	tt.Key(0, ui.KeyEnter)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("Enter on the chosen row: history = %v", got)
	}
}

func TestRelationLinkMovesDrawerAndBackReturns(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	// The Services read lands off the UI thread.
	for range 200 {
		a.mu.Lock()
		set := a.services[a.servicesKeyLocked("prod")]
		done := set != nil && set.done
		a.mu.Unlock()
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	page := drawerTexts(t, tt)
	for _, want := range []string{"Related", "ReplicaSet web-abc", "Deployment web", "web"} {
		if !slices.Contains(page, want) {
			t.Fatalf("Related missing %q: %v", want, page)
		}
	}
	if slices.Contains(page, "other") {
		t.Fatal("a Service that does not select the pod is related")
	}
	// Controlled By's link, near the top of the page, opens the owner.
	if err := tt.Click("web-abc"); err != nil {
		t.Fatal(err)
	}
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1", "ReplicaSet: web-abc"}) {
		t.Fatalf("history = %v", got)
	}
	mustFind(t, tt, "+ Create") // the list stays
	if !tt.HasText("ReplicaSet: web-abc") {
		t.Fatalf("drawer did not move to the owner: %v", tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("Back: history = %v", got)
	}
	if _, ok := tt.Find("Back"); ok {
		t.Fatal("the first object offers Back")
	}
	if err := tt.Click("web-abc"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("Escape: history = %v", got)
	}
}

func TestPodPageSectionsInLensOrder(t *testing.T) {
	_, tt := podDetailApp(t, 0, 1568, 4000)
	page := drawerTexts(t, tt)
	last := -1
	for _, heading := range []string{"Metrics", "Properties", "Containers", "Conditions", "Tolerations", "Events", "Related"} {
		i := slices.Index(page[last+1:], heading)
		if i < 0 {
			t.Fatalf("section %q missing or out of order after %d: %v", heading, last, page)
		}
		last += 1 + i
	}
	// Properties in Lens's order.
	last = -1
	for _, key := range []string{"Created", "Name", "Namespace", "Labels", "Annotations", "Controlled By", "Service Account", "Status", "Node", "Pod IP", "QoS Class", "Restarts"} {
		i := slices.Index(page[last+1:], key)
		if i < 0 {
			t.Fatalf("property %q missing or out of order: %v", key, page)
		}
		last += 1 + i
	}
}

func TestPropertiesLinksChipsAndDisclosures(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 4000)
	page := drawerTexts(t, tt)
	for _, want := range []string{"2 Labels", "1 Annotation", "Running", "nginx:1", "http: 8080/TCP", "1 Environmental Variable", "/var/run/secrets/kubernetes.io/serviceaccount", "from kube-api-access (ro)", "CPU 0.006", "Memory 30.0 Mi"} {
		if !slices.Contains(page, want) {
			t.Fatalf("drawer missing %q: %v", want, page)
		}
	}
	if slices.Contains(page, "app=web") {
		t.Fatal("labels show before the disclosure opens")
	}
	if err := tt.Click("Toggle Labels"); err != nil {
		t.Fatal(err)
	}
	if page := drawerTexts(t, tt); !slices.Contains(page, "app=web") || !slices.Contains(page, "tier=front") {
		t.Fatalf("open Labels: %v", page)
	}
	if err := tt.Click("Toggle Labels"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(drawerTexts(t, tt), "app=web") {
		t.Fatal("Labels did not close")
	}
	if err := tt.Click("Toggle Environment"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(drawerTexts(t, tt), "MODE=prod") {
		t.Fatal("Environment did not open")
	}
	// The port links forward; Forward… is under Port Forwards only.
	if _, ok := tt.Find("Forward app"); ok {
		t.Fatal("the Ports row repeats Forward…")
	}
	// The Namespace value is a link to the namespace: click it where the
	// value column starts, past the key column ("Created" is a key of the
	// same table), which is as wide as the platform's font needs.
	row, key := mustFind(t, tt, "Namespace row"), mustFind(t, tt, "Created")
	tt.ClickAt(key.X+key.W+8+6, row.Y+row.H/2)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1", "Namespace: prod"}) {
		t.Fatalf("namespace link: history = %v", got)
	}
}

// The drawer's properties table is the table of the drawer's own density:
// its key column is FactKeyWidth (112 narrow, 140 medium), or as wide as
// the table's widest key needs (Props), which the platform's font decides
// ("Service Account" is 99px in macOS's font, 114px in DejaVu Sans on
// Linux, so 116 there at 300). The want is the same rows laid out by Props
// alone at that density.
func TestDrawerLaysOutForItsOwnWidth(t *testing.T) {
	var keys []float32
	for _, tc := range []struct {
		width float32
		d     kit.Density
	}{{300, kit.DensityNarrow}, {560, kit.DensityMedium}} {
		a, tt := podDetailApp(t, tc.width, 1568, 882)
		drawer := mustFind(t, tt, "Resource details")
		if drawer.W != tc.width {
			t.Fatalf("drawer is %v wide, want %v", drawer.W, tc.width)
		}
		props := a.podProps(a.podFor("prod", "web-abc-1"), time.Now())
		alone := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(tc.width).Children(func() { kit.Props(c, c.Theme(), props, tc.d) })
		}, int(tc.width), 882)
		want := mustFind(t, alone, "Created").W
		if want < kit.FactKeyWidth(tc.d) {
			t.Fatalf("density %v: Props' key column is %v, under FactKeyWidth %v", tc.d, want, kit.FactKeyWidth(tc.d))
		}
		if created := mustFind(t, tt, "Created"); created.W != want {
			t.Fatalf("at %v the key column is %v, want %v (density %v)", tc.width, created.W, want, tc.d)
		}
		keys = append(keys, want)
	}
	if keys[0] == keys[1] {
		t.Fatalf("the narrow and medium key columns are both %v: the widths do not tell the densities apart", keys[0])
	}
}

func TestDrawerHeaderIconsWithTooltips(t *testing.T) {
	_, tt := podDetailApp(t, 560, 1568, 900)
	drawer := mustFind(t, tt, "Resource details")
	for _, label := range podActionLabels {
		r := mustFind(t, tt, label)
		if r.W != 26 || r.H != 26 {
			t.Fatalf("%q is %v×%v, want a 26×26 icon control", label, r.W, r.H)
		}
		if r.X < drawer.X || r.X+r.W > drawer.X+drawer.W {
			t.Fatalf("%q at %v spills out of the drawer %v", label, r, drawer)
		}
	}
	for _, label := range podActionLabels {
		tt.Move(2, 2)
		tt.Advance(time.Second)
		before := countText(tt, label)
		r := mustFind(t, tt, label)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(700 * time.Millisecond)
		if got := countText(tt, label); got != before+1 {
			t.Fatalf("hovering %q shows %d texts, want its tooltip (%d): %v", label, got, before+1, tt.Texts())
		}
	}
}

func TestNarrowDrawerKeepsLongContainerName(t *testing.T) {
	_, tt := podDetailApp(t, 300, 1280, 3000)
	drawer := mustFind(t, tt, "Resource details")
	long := mustFind(t, tt, longContainer)
	short := mustFind(t, tt, "app")
	if long.X+long.W > drawer.X+drawer.W {
		t.Fatalf("container name %v runs past the drawer %v", long, drawer)
	}
	if long.H < 1.5*short.H {
		t.Fatalf("long container name is one line (%v vs %v): cut, not wrapped", long.H, short.H)
	}
	for _, text := range drawerTexts(t, tt) {
		if strings.HasSuffix(text, "…") && text != "Forward…" {
			t.Fatalf("drawer shows a cut text %q", text)
		}
	}
}

func TestShortDrawerScrollsUnderPinnedHeader(t *testing.T) {
	_, tt := podDetailApp(t, 0, 1280, 420)
	header := mustFind(t, tt, "Detail header")
	evict := mustFind(t, tt, "Evict")
	heading := mustFind(t, tt, "Properties")
	content := mustFind(t, tt, "Detail content")
	tt.Scroll(content.X+content.W/2, content.Y+content.H/2, 0, 200)
	if got := mustFind(t, tt, "Detail header"); got != header {
		t.Fatalf("header moved from %v to %v", header, got)
	}
	if got := mustFind(t, tt, "Evict"); got != evict {
		t.Fatalf("Evict moved from %v to %v", evict, got)
	}
	if got := mustFind(t, tt, "Properties"); got.Y >= heading.Y {
		t.Fatalf("page did not scroll: Properties at %v, was %v", got.Y, heading.Y)
	}
}

func TestDestructiveActionsAreTinted(t *testing.T) {
	_, tt := podDetailApp(t, 0, 1568, 882)
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1568
	for _, tc := range []struct {
		label string
		red   bool
	}{{"Evict", true}, {"Delete", true}, {"Logs", false}, {"Forward", false}, {"Edit", false}} {
		r := mustFind(t, tt, tc.label)
		if got := reddish(img, r, scale) > 0; got != tc.red {
			t.Errorf("%q tinted red = %v, want %v", tc.label, got, tc.red)
		}
	}
}

func TestPodMetricsChartOrLatestReading(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 3000)
	// Before any history the latest reading charts as a first point, its
	// values in the legends.
	texts := drawerTexts(t, tt)
	for _, want := range []string{"0.009", "50.0 Mi", "Collecting metrics — first reading"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("no %q before history: %v", want, texts)
		}
	}
	a.mu.Lock()
	a.notePodUsageLocked(a.podUsage, time.Now().Add(-time.Minute))
	a.notePodUsageLocked(a.podUsage, time.Now())
	a.mu.Unlock()
	tt.Frame()
	for _, want := range []string{"Metrics range", "CPU Usage chart", "Memory chart"} {
		mustFind(t, tt, want)
	}
}

func TestEventDetailLinksItsObject(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.events["prod/e"] = event("prod", "e", "Pod", "prod", "api", "", time.Now())
	a.pods["prod/api"] = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: "api"}}
	a.router.Push("/events")
	tt := ui.NewTester(a.view, 1568, 882)
	if err := tt.Click("Pod/api"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Pod api"); err != nil {
		t.Fatal(err)
	}
	if got := navIDs(a); !slices.Equal(got, []string{"Event: e", "Pod: api"}) {
		t.Fatalf("history = %v", got)
	}
}

func TestBoardAndWorkloadRowsReopenAfterClose(t *testing.T) {
	replicas := int32(1)
	for _, tc := range []struct {
		route, click, title string
		setup               func(*App)
	}{
		{"/nodes", "cp", "Node: cp", func(a *App) {
			a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Node", Object: &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "cp"}}})
		}},
		{"/workloads", "web", "Deployment: web", func(a *App) {
			a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Deployment", Object: &appsv1.Deployment{
				ObjectMeta: metav1.ObjectMeta{Namespace: "prod", Name: "web"},
				Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
			}})
		}},
	} {
		t.Run(tc.route, func(t *testing.T) {
			a := isolatedApp(t)
			a.current = "dev"
			tc.setup(a)
			a.router.Push(tc.route)
			tt := ui.NewTester(a.view, 1568, 882)
			for i := range 2 {
				if err := tt.Click(tc.click); err != nil {
					t.Fatal(err)
				}
				if got := navIDs(a); !slices.Equal(got, []string{tc.title}) {
					t.Fatalf("click %d: history = %v", i+1, got)
				}
				if err := tt.Click("Close details"); err != nil {
					t.Fatal(err)
				}
				if _, ok := tt.Find("Resource details"); ok {
					t.Fatalf("click %d: X left the drawer open", i+1)
				}
			}
		})
	}
}

// reddish counts the pixels in r, in DIPs, that read as the danger colour:
// red well above green and blue.
func reddish(img *image.RGBA, r ui.Rect, scale float32) int {
	n := 0
	for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
		for x := int(r.X * scale); x < int((r.X+r.W)*scale); x++ {
			p := img.RGBAAt(x, y)
			if int(p.R) > int(p.G)+60 && int(p.R) > int(p.B)+60 {
				n++
			}
		}
	}
	return n
}

// Lens offers neither Describe nor Force delete in a drawer header, for any
// kind; plain Delete and a Pod's Evict stay.
func TestDrawerHeaderHasNoDescribeOrForceDelete(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	for _, kind := range []string{"Pod", "Deployment"} {
		if kind == "Deployment" {
			a.pushResource(mustIdentity("Deployment", "prod", "web"))
			tt.Frame()
			mustFind(t, tt, "Deployment: web")
			mustFind(t, tt, "Scale")
		} else {
			mustFind(t, tt, "Evict")
		}
		mustFind(t, tt, "Delete")
		for _, gone := range []string{"Describe", "Force delete"} {
			if _, ok := tt.Find(gone); ok {
				t.Fatalf("%s drawer header still offers %q", kind, gone)
			}
		}
	}
}

// Every drawer header reads left to right: look (Logs, Exec), change in
// the cluster, Edit, the destructive actions set further apart, then Copy
// and Close at the far right, all on one line at the default width.
func TestDrawerHeaderActionOrder(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	assertOrder := func(kind string, labels []string, groupStarts map[string]float32) {
		t.Helper()
		var prev ui.Rect
		for i, label := range labels {
			r := mustFind(t, tt, label)
			if i > 0 {
				if mid := r.Y + r.H/2; mid < prev.Y+prev.H/2-0.5 || mid > prev.Y+prev.H/2+0.5 {
					t.Fatalf("%s: %q at %v is not on the line of %q at %v", kind, label, r, labels[i-1], prev)
				}
				gap := r.X - (prev.X + prev.W)
				want, starts := groupStarts[label]
				switch {
				case gap <= 0:
					t.Fatalf("%s: %q (%v) is not right of %q (%v)", kind, label, r, labels[i-1], prev)
				case starts && gap < want:
					t.Fatalf("%s: %q starts a group %vpx after %q, want ≥ %v", kind, label, gap, labels[i-1], want)
				case !starts && gap >= resource.GroupGap:
					t.Fatalf("%s: %q is %vpx from %q, set apart though in its group", kind, label, gap, labels[i-1])
				}
			}
			prev = r
		}
	}
	assertOrder("Pod",
		[]string{"Logs", "Exec", "Forward", "Edit", "Evict", "Delete", "Close details"},
		map[string]float32{"Forward": resource.GroupGap, "Edit": resource.GroupGap, "Evict": resource.WideGap, "Close details": resource.WideGap})

	a.pushResource(mustIdentity("Deployment", "prod", "web"))
	tt.Frame()
	mustFind(t, tt, "Deployment: web")
	assertOrder("Deployment",
		[]string{"Logs", "Scale", "Restart", "Edit", "Delete", "Close details"},
		map[string]float32{"Scale": resource.GroupGap, "Edit": resource.GroupGap, "Delete": resource.WideGap, "Close details": resource.WideGap})
}

func TestDrawerToolbarOverflow(t *testing.T) {
	a, tt := podDetailApp(t, 300, 800, 720)
	a.pushResource(mustIdentity("Deployment", "prod", "web"))
	a.pushResource(mustIdentity("Pod", "prod", "web-abc-1"))
	tt.Frame()

	header := mustFind(t, tt, "Detail header")
	back := mustFind(t, tt, "Back")
	if header.W > 300 {
		t.Fatalf("expected a constrained drawer, got %v", header)
	}
	title := mustFind(t, tt, "Pod: web-abc-1")
	more := mustFind(t, tt, "More actions")
	close := mustFind(t, tt, "Close details")
	for _, r := range []ui.Rect{back, title, more, close} {
		if r.Y+r.H/2 < header.Y || r.Y+r.H/2 > header.Y+header.H || r.X+r.W > header.X+header.W {
			t.Fatalf("control %v outside header %v", r, header)
		}
	}
	if back.X+back.W > title.X || title.X+title.W > more.X || more.X+more.W > close.X {
		t.Fatalf("overlapping header controls: Back=%v title=%v More=%v Close=%v", back, title, more, close)
	}
	if err := tt.Click("More actions"); err != nil {
		t.Fatal(err)
	}
	mustFind(t, tt, "Delete")
	if _, ok := tt.Find("Force Delete"); ok {
		t.Fatal("overflow exposes an action the drawer does not allow")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	mustFind(t, tt, "Pod: web-abc-1")
	if _, ok := tt.Find("Delete"); ok {
		t.Fatal("Escape did not dismiss overflow")
	}
	if err := tt.Click("More actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if _, open := a.ConfirmIdentity(); !open {
		t.Fatal("overflow Delete did not open the normal confirmation")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if _, open := a.ConfirmIdentity(); open {
		t.Fatal("confirmation remained open after Cancel")
	}

	a.detailWidth = 560
	tt.SetSize(1568, 720)
	tt.Frame()
	mustFind(t, tt, "Delete")
	if _, ok := tt.Find("More actions"); ok {
		t.Fatal("overflow remains visible with room for all actions")
	}
}

// The header has no Copy button: clicking the title copies the object's
// name, not the title, and "Copied" shows after the title.
func TestDrawerTitleCopiesName(t *testing.T) {
	_, tt := podDetailApp(t, 0, 1568, 882)
	header := mustFind(t, tt, "Detail header")
	if r, ok := tt.Find("Copy name"); ok && r.Y < header.Y+header.H {
		t.Fatalf("the header still has a Copy name button at %v", r)
	}
	if _, ok := tt.Find("Copied"); ok {
		t.Fatal("Copied shows before any click")
	}
	title := mustFind(t, tt, "Pod: web-abc-1")
	tt.Move(title.X+title.W/2, title.Y+title.H/2)
	if tt.Cursor() != ui.CursorPointer {
		t.Fatalf("cursor over the title = %v, want a pointer", tt.Cursor())
	}
	tt.Advance(700 * time.Millisecond)
	if !tt.HasText("web-abc-1 — click to copy") {
		t.Fatalf("no full-name tooltip: %v", tt.Texts())
	}
	if err := tt.Click("Pod: web-abc-1"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "web-abc-1" {
		t.Fatalf("title click copied %q, want the full name", got)
	}
	// "Copied" follows the title on its line, over the header; the title
	// keeps its place and width.
	copied := mustFind(t, tt, "Copied")
	if mid := copied.Y + copied.H/2; mid < title.Y || mid > title.Y+title.H || copied.X < title.X+title.W {
		t.Fatalf("Copied at %v is not after the title %v on its line", copied, title)
	}
	if after := mustFind(t, tt, "Pod: web-abc-1"); after != title {
		t.Fatalf("the title moved from %v to %v when Copied showed", title, after)
	}
	tt.Advance(3 * time.Second)
	if _, ok := tt.Find("Copied"); ok {
		t.Fatal("Copied stays after two seconds")
	}
}

// TestDrawerTextSelectsAndCopies pins that the drawer's read-only text is
// selectable as in Lens: a double click on a value selects its word, a
// drag over a code chip selects its text, Cmd+C copies the selection, and
// a drag from one value into the next row selects across both.
func TestDrawerTextSelectsAndCopies(t *testing.T) {
	_, tt := podDetailApp(t, 0, 1568, 882)
	// The value sits past the key column and the row's gap.
	key := findClearOfDrawerEdges(t, tt, "QoS Class")
	x, y := key.X+key.W+8+6, key.Y+key.H/2
	tt.Advance(time.Second)
	tt.ClickAt(x, y)
	tt.Advance(50 * time.Millisecond)
	tt.ClickAt(x, y)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "Burstable" {
		t.Fatalf("double click on a value copied %q, want %q", got, "Burstable")
	}

	// From the QoS value to past the end of the next row: the value, the
	// next key and its value, a line each.
	tt.Advance(time.Second)
	next := mustFind(t, tt, "Restarts row")
	ny := next.Y + next.H/2
	tt.Press(key.X+key.W+8.5, y)
	tt.Move(key.X+key.W+60, ny)
	tt.Move(key.X+480, ny)
	tt.Release(key.X+480, ny)
	tt.Key(ui.Cmd, ui.KeyC)
	if got, want := tt.Clipboard(), "Burstable\nRestarts\n0"; got != want {
		t.Fatalf("drag across two rows copied %q, want %q", got, want)
	}

	tt.Advance(time.Second)
	chip := findClearOfDrawerEdges(t, tt, "nginx:1")
	cy := chip.Y + chip.H/2
	tt.Press(chip.X+8.5, cy)
	tt.Move(chip.X+chip.W/2, cy)
	tt.Move(chip.X+chip.W-8, cy)
	tt.Release(chip.X+chip.W-8, cy)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "nginx:1" {
		t.Fatalf("drag over a code chip copied %q, want %q", got, "nginx:1")
	}
}

// TestTableCellSelectsTextAndRowStillOpens pins kit.Cell in the app's
// resource table: a plain click on a row opens its drawer and leaves the
// arrow keys moving the choice, and a drag over a cell's text selects it
// for Cmd+C while choosing its row.
func TestTableCellSelectsTextAndRowStillOpens(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("click on the row opened %v", got)
	}
	tt.Key(0, ui.KeyUp)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: db-0"}) {
		t.Fatalf("Up after the click opened %v, want the row above", got)
	}
	tt.Advance(time.Second)
	cell := mustFind(t, tt, "web-abc-1")
	y := cell.Y + cell.H/2
	tt.Press(cell.X+0.5, y)
	tt.Move(cell.X+cell.W/2, y)
	tt.Move(cell.X+cell.W+4, y)
	tt.Release(cell.X+cell.W+4, y)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "web-abc-1" {
		t.Fatalf("drag over a cell copied %q, want %q", got, "web-abc-1")
	}
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("press in a cell opened %v, want its row", got)
	}
}
