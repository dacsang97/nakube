package desktop

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

func event(ns, name, kind, objNS, objName string, uid types.UID, seen time.Time) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Namespace: ns, Name: name},
		InvolvedObject: corev1.ObjectReference{Kind: kind, Namespace: objNS, Name: objName, UID: uid},
		Reason:         "R-" + name, Message: "msg-" + name, Type: "Warning",
		LastTimestamp: metav1.NewTime(seen),
	}
}

func eventNames(evs []*corev1.Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Name
	}
	return out
}

func TestEventsForMatchesKindNamespaceNameAndUID(t *testing.T) {
	now := time.Now()
	items := map[string]*corev1.Event{
		"web/old":       event("web", "old", "Pod", "web", "p", "u1", now.Add(-time.Hour)),
		"web/new":       event("web", "new", "Pod", "web", "p", "u1", now),
		"web/otherns":   event("web", "otherns", "Pod", "db", "p", "", now),
		"web/otherkin":  event("web", "otherkin", "Node", "web", "p", "", now),
		"web/othername": event("web", "othername", "Pod", "web", "q", "", now),
		"web/byuid":     event("web", "byuid", "Pod", "web", "renamed", "u1", now.Add(-time.Minute)),
		"web/stale":     event("web", "stale", "Pod", "web", "p", "other-incarnation", now),
	}
	got := eventsFor(items, "Pod", "web", "p", "u1")
	if want := []string{"new", "byuid", "old"}; !slices.Equal(eventNames(got), want) {
		t.Fatalf("with uid = %v, want %v", eventNames(got), want)
	}
	// Without a UID only kind, namespace and name match.
	got = eventsFor(items, "Pod", "web", "p", "")
	if want := []string{"new", "stale", "old"}; !slices.Equal(eventNames(got), want) {
		t.Fatalf("without uid = %v, want %v", eventNames(got), want)
	}
	for _, name := range eventNames(got) {
		if name == "otherns" || name == "otherkin" || name == "othername" || name == "byuid" {
			t.Fatalf("%s matched the wrong object", name)
		}
	}
}

func TestEventsForIsBounded(t *testing.T) {
	items := map[string]*corev1.Event{}
	for i := range 40 {
		n := string(rune('a'+i%26)) + string(rune('a'+i/26))
		items[n] = event("web", n, "Pod", "web", "p", "", time.Unix(int64(1000+i), 0))
	}
	got := eventsFor(items, "Pod", "web", "p", "")
	if len(got) != maxObjectEvents || got[0].LastTimestamp.Unix() != 1039 {
		t.Fatalf("len=%d first=%d", len(got), got[0].LastTimestamp.Unix())
	}
}

func fixturePod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "p", UID: "pod-uid"},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name: "app", Image: "nginx",
				Env: []corev1.EnvVar{
					{Name: "MODE", Value: "prod"},
					{Name: "DB_PASS", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db"}, Key: "password"}}},
					{Name: "NODE", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "spec.nodeName"}}},
				},
				VolumeMounts:   []corev1.VolumeMount{{Name: "data", MountPath: "/data", ReadOnly: true}},
				ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/ready", Port: intstr.FromInt32(8080)}}, PeriodSeconds: 10},
				LivenessProbe:  &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"cat", "/tmp/ok"}}}},
			}, {Name: "side", Image: "busybox"}},
			Tolerations: []corev1.Toleration{{Key: "node.kubernetes.io/not-ready", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoExecute, TolerationSeconds: ptr.To(int64(300))}},
		},
		Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
}

func groupLines(groups []string) string { return strings.Join(groups, "\n") }

func TestPodDetailGroupsShowReferencesNeverValues(t *testing.T) {
	groups := podDetailGroups(fixturePod())
	titles := map[string][]string{}
	for _, g := range groups {
		lines := append([]string(nil), g.Lines...)
		for _, f := range g.Facts {
			lines = append(lines, f.Label+"="+f.Value)
		}
		titles[g.Title] = lines
	}
	env := groupLines(titles["Env · app"])
	for _, want := range []string{"MODE=prod", "DB_PASS ← secret db/password", "NODE ← field spec.nodeName"} {
		if !strings.Contains(env, want) {
			t.Fatalf("env missing %q:\n%s", want, env)
		}
	}
	if got := groupLines(titles["Mounts · app"]); got != "data → /data · read-only" {
		t.Fatalf("mounts = %q", got)
	}
	probes := groupLines(titles["Probes · app"])
	if !strings.Contains(probes, "readiness: GET http://:8080/ready · every 10s") || !strings.Contains(probes, "liveness: exec cat /tmp/ok") {
		t.Fatalf("probes = %q", probes)
	}
	if got := groupLines(titles["Tolerations"]); got != "node.kubernetes.io/not-ready:NoExecute for 300s" {
		t.Fatalf("tolerations = %q", got)
	}
	if got := groupLines(titles["Conditions"]); got != "Ready=True" {
		t.Fatalf("conditions = %q", got)
	}
	if _, ok := titles["Env · side"]; ok {
		t.Fatal("a container without env got an empty section")
	}
}

func TestPodPanelShowsContainerUsageAndEvents(t *testing.T) {
	a := isolatedApp(t)
	pod := fixturePod()
	a.pods["web/p"] = pod
	a.usage = cluster.Usage{Available: true, Pods: []cluster.PodUsage{{
		Namespace: "web", Name: "p",
		Containers: []cluster.ContainerUsage{{Name: "app", CPUMilli: 12, MemoryBytes: 64 << 20}},
	}}}
	a.events["web/e1"] = event("web", "e1", "Pod", "web", "p", "pod-uid", time.Now())
	tt := ui.NewTester(func(c *ui.Context) {
		a.drawPodContainers(c, c.Theme(), "web", "p")
		a.drawObjectEvents(c, c.Theme(), cluster.Identity{Kind: "Pod", Namespace: "web", Name: "p"})
	}, 900, 1600)
	// The environment is a disclosure: its count shows, the values once open.
	for _, want := range []string{"CPU 12m", "3 Environmental Variables", "Events", "R-e1"} {
		if !tt.HasText(want) {
			t.Fatalf("pod panel missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("DB_PASS") {
		t.Fatal("environment shows before it is opened")
	}
	if err := tt.Click("Toggle Environment"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("DB_PASS ← secret db/password") {
		t.Fatalf("open environment: %v", tt.Texts())
	}
	// The sidecar has no sample: em dashes, not zeros.
	if !tt.HasText("CPU —") || !tt.HasText("Memory —") {
		t.Fatalf("missing-sample container is not an em dash pair: %v", tt.Texts())
	}
}

func ownerRef(kind, name string, uid types.UID) []metav1.OwnerReference {
	return []metav1.OwnerReference{{Kind: kind, Name: name, UID: uid}}
}

func chainObjects() map[string]runtime.Object {
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api", UID: "d1"},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"tier": "api", "app": "api"}},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "api:1"}}}},
		},
		Status: appsv1.DeploymentStatus{Conditions: []appsv1.DeploymentCondition{{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionTrue}}},
	}
	rsNew := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-2", UID: "r2", OwnerReferences: ownerRef("Deployment", "api", "d1"), Annotations: map[string]string{"deployment.kubernetes.io/revision": "2"}}, Spec: appsv1.ReplicaSetSpec{Replicas: ptr.To(int32(2))}, Status: appsv1.ReplicaSetStatus{ReadyReplicas: 1}}
	rsOld := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-1", UID: "r1", OwnerReferences: ownerRef("Deployment", "api", "d1"), Annotations: map[string]string{"deployment.kubernetes.io/revision": "1"}}}
	otherRS := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "other-1", UID: "r9", OwnerReferences: ownerRef("Deployment", "other", "d9")}}
	pods := []*corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-2-b", OwnerReferences: ownerRef("ReplicaSet", "api-2", "r2")}, Status: corev1.PodStatus{Phase: corev1.PodRunning}},
		{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-2-a", OwnerReferences: ownerRef("ReplicaSet", "api-2", "r2")}, Status: corev1.PodStatus{Phase: corev1.PodPending}},
		{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "other-1-x", OwnerReferences: ownerRef("ReplicaSet", "other-1", "r9")}},
		{ObjectMeta: metav1.ObjectMeta{Namespace: "db", Name: "api-2-c", OwnerReferences: ownerRef("ReplicaSet", "api-2", "r2")}},
	}
	objs := map[string]runtime.Object{
		"Deployment/web/api": dep, "ReplicaSet/web/api-2": rsNew, "ReplicaSet/web/api-1": rsOld, "ReplicaSet/web/other-1": otherRS,
	}
	for _, p := range pods {
		objs["Pod/"+p.Namespace+"/"+p.Name] = p
	}
	return objs
}

func TestWorkloadDetailWalksDeploymentReplicaSetPod(t *testing.T) {
	got := workloadDetail(chainObjects(), "Deployment", "web", "api")
	names := make([]string, len(got.Pods))
	for i, p := range got.Pods {
		names[i] = p.Name
	}
	if !slices.Equal(names, []string{"api-2-a", "api-2-b"}) {
		t.Fatalf("owned pods = %v (an unrelated or other-namespace pod leaked, or the RS hop failed)", names)
	}
	if len(got.ReplicaSets) != 2 || got.ReplicaSets[0].Label != "api-2" || got.ReplicaSets[0].Value != "1/2 · revision 2" || got.ReplicaSets[1].Label != "api-1" {
		t.Fatalf("replica sets = %+v", got.ReplicaSets)
	}
	if got.Spec.Selector != "app=api,tier=api" || !slices.Equal(got.Spec.Images, []string{"api:1"}) || !slices.Equal(got.Spec.Conditions, []string{"Available=True"}) {
		t.Fatalf("spec = %+v", got.Spec)
	}
	if got.UID != "d1" {
		t.Fatalf("uid = %q", got.UID)
	}
	if empty := workloadDetail(chainObjects(), "Deployment", "web", "missing"); len(empty.Pods) != 0 || empty.UID != "" {
		t.Fatalf("unknown workload = %+v", empty)
	}
}

func TestWorkloadPageDrawsSpecPodsAndEvents(t *testing.T) {
	a := isolatedApp(t)
	a.workloadObjects = chainObjects()
	a.events["web/e"] = event("web", "e", "Deployment", "web", "api", "d1", time.Now())
	id := cluster.Identity{Kind: "Deployment", Namespace: "web", Name: "api"}
	tt := ui.NewTester(func(c *ui.Context) {
		kit.Props(c, c.Theme(), a.workloadProps(id), kit.DensityMedium)
		a.drawWorkloadDetail(c, c.Theme(), id.Kind, id.Namespace, id.Name)
		a.drawPodsSection(c, c.Theme(), id)
		a.drawObjectEvents(c, c.Theme(), id)
	}, 900, 1200)
	// Owned pods are links in the Pods section; the other namespace's
	// api-2-c is not the Deployment's.
	for _, want := range []string{"api-2-a", "api-2-b", "ReplicaSets", "api-2", "R-e", "Code app=api", "Code tier=api", "Scale…"} {
		if !tt.HasText(want) {
			t.Fatalf("workload page missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("api-2-c") {
		t.Fatalf("a pod of another namespace is related: %v", tt.Texts())
	}
}

func TestNodePodsFilterBySpecNodeName(t *testing.T) {
	pods := map[string]*corev1.Pod{
		"b/p2": {ObjectMeta: metav1.ObjectMeta{Namespace: "b", Name: "p2"}, Spec: corev1.PodSpec{NodeName: "n1"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}},
		"a/p1": {ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "p1"}, Spec: corev1.PodSpec{NodeName: "n1"}},
		"a/p3": {ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "p3"}, Spec: corev1.PodSpec{NodeName: "n2"}},
		"a/p4": {ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "p4"}},
	}
	got := podsOnNode(pods, "n1")
	if len(got) != 2 || got[0].Name != "p1" || got[1].Name != "p2" || got[1].Phase != "Running" {
		t.Fatalf("pods on n1 = %+v", got)
	}
	if len(podsOnNode(pods, "none")) != 0 {
		t.Fatal("pods listed for an unknown node")
	}
}

func configApp(t *testing.T) (*App, cluster.Identity) {
	a := isolatedApp(t)
	a.ensureTabs()
	id := cluster.Identity{Kind: "ConfigMap", Namespace: "web", Name: "cfg"}
	a.detailKey = detailKeyOf(id)
	a.detailConfig = &cluster.ConfigData{Data: map[string]string{"B_KEY": "two", "A_KEY": "one"}, Binary: map[string]int{"blob": 12}}
	return a, id
}

// detailTester draws what the drawer shows of id's data: the Data section,
// then the Events.
func detailTester(a *App, id cluster.Identity) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.ensureDetail(id)
		switch id.Kind {
		case "Secret":
			a.drawSecretSection(c, c.Theme(), id)
		case "ConfigMap":
			a.drawConfigSection(c, c.Theme(), id)
		}
		a.drawObjectEvents(c, c.Theme(), id)
	}, 900, 1200)
}

func TestConfigMapDetailRendersKeysAndCopies(t *testing.T) {
	a, id := configApp(t)
	tt := detailTester(a, id)
	for _, want := range []string{"A_KEY", "B_KEY", "one", "two", "blob", "12 bytes (binary)"} {
		if !tt.HasText(want) {
			t.Fatalf("config panel missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Copy B_KEY"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "two" {
		t.Fatalf("clipboard = %q", got)
	}
}

func secretApp(t *testing.T) (*App, cluster.Identity) {
	a := isolatedApp(t)
	a.ensureTabs()
	id := cluster.Identity{Kind: "Secret", Namespace: "web", Name: "db"}
	a.detailKey = detailKeyOf(id)
	a.detailSecret = &cluster.SecretInfo{Type: "Opaque", Keys: []cluster.SecretKey{{Name: "password", Size: 7}}}
	return a, id
}

func TestSecretDetailMasksUntilRevealedAndHidesOnTabSwitch(t *testing.T) {
	a, id := secretApp(t)
	tt := detailTester(a, id)
	if !tt.HasText("password") || !tt.HasText("7 bytes") || tt.HasText("hunter2") {
		t.Fatalf("masked view = %v", tt.Texts())
	}

	// A fetched value lands in secretValues only, and shows.
	a.mu.Lock()
	owner, key := a.active, a.detailKey
	a.mu.Unlock()
	a.storeSecret(owner, key, id, "password", "hunter2", nil)
	a.mu.Lock()
	got := a.secretValues["web/db/password"]
	yaml := a.yaml
	a.mu.Unlock()
	if got != "hunter2" || yaml != nil {
		t.Fatalf("secretValues=%q yaml=%v", got, yaml)
	}
	tt.Frame()
	if !tt.HasText("hunter2") {
		t.Fatalf("revealed value not shown: %v", tt.Texts())
	}
	a.mu.Lock()
	for _, b := range a.bodies {
		if b.detailSecret != nil && len(b.detailSecret.Keys) != 1 {
			t.Fatal("tab body changed")
		}
	}
	a.mu.Unlock()

	// Hide button.
	if err := tt.Click("Hide password"); err != nil {
		t.Fatal(err)
	}
	if tt.Frame(); tt.HasText("hunter2") {
		t.Fatal("value still shown after Hide")
	}

	// A tab round trip drops a revealed value (loadFrom).
	a.storeSecret(owner, key, id, "password", "hunter2", nil)
	a.stash()
	a.restore()
	a.mu.Lock()
	n := len(a.secretValues)
	a.mu.Unlock()
	if n != 0 {
		t.Fatalf("tab switch kept %d revealed values", n)
	}
}

func TestSecretRevealDropsLateAndFailedValues(t *testing.T) {
	a, id := secretApp(t)
	a.mu.Lock()
	owner, key := a.active, a.detailKey
	a.mu.Unlock()
	a.storeSecret(owner, "Secret/web/other", id, "password", "late", nil) // selection moved on
	a.storeSecret("other-tab", key, id, "password", "late", nil)          // tab moved on
	a.mu.Lock()
	n := len(a.secretValues)
	a.mu.Unlock()
	if n != 0 {
		t.Fatal("a late value was kept")
	}
	a.storeSecret(owner, key, id, "password", "", errReveal)
	tt := detailTester(a, id)
	if !tt.HasText("reveal password: boom") {
		t.Fatalf("reveal error not shown: %v", tt.Texts())
	}
	if !tt.HasText("password") {
		t.Fatal("a failed reveal blanked the key list")
	}
}

func TestDetailSectionsKeepIndependentErrors(t *testing.T) {
	a, id := configApp(t)
	a.detailConfig = nil
	a.detailErr = "forbidden"
	a.events["web/e"] = event("web", "e", "ConfigMap", "web", "cfg", "", time.Now())
	tt := detailTester(a, id)
	if !tt.HasText("forbidden") {
		t.Fatalf("section error not shown: %v", tt.Texts())
	}
	if !tt.HasText("R-e") {
		t.Fatalf("a failing data section blanked the events: %v", tt.Texts())
	}
	// And the other way round: data renders while there are no events.
	a2, id2 := configApp(t)
	tt2 := detailTester(a2, id2)
	if !tt2.HasText("A_KEY") || !tt2.HasText("No events found") {
		t.Fatalf("data section: %v", tt2.Texts())
	}
}

func TestEnsureDetailLoadsOnceAndSurfacesFetchError(t *testing.T) {
	a := isolatedApp(t)
	id := cluster.Identity{Kind: "ConfigMap", Namespace: "web", Name: "cfg"}
	detailTester(a, id) // the session has no context: the fetch fails fast
	var errText string
	for range 300 {
		a.mu.Lock()
		errText = a.detailErr
		loading := a.detailLoading
		a.mu.Unlock()
		if !loading && errText != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if errText == "" {
		t.Fatal("fetch error never surfaced")
	}
	a.mu.Lock()
	key := a.detailKey
	a.mu.Unlock()
	if key != "ConfigMap/web/cfg" {
		t.Fatalf("detailKey = %q", key)
	}
	// Another object takes the tab's one cached read, so going back to the
	// first reads it fresh.
	detailTester(a, cluster.Identity{Kind: "Role", Namespace: "web", Name: "r"})
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.detailKey != "Role/web/r" {
		t.Fatalf("detail cache kept the earlier object: %q", a.detailKey)
	}
}

func TestObjectGroupsForServiceIngressAndClaim(t *testing.T) {
	svc := &unstructured.Unstructured{Object: map[string]any{
		"kind": "Service",
		"spec": map[string]any{
			"type": "ClusterIP", "clusterIP": "10.0.0.5",
			"selector": map[string]any{"app": "web"},
			"ports":    []any{map[string]any{"name": "http", "port": int64(80), "targetPort": int64(8080), "protocol": "TCP"}},
		},
	}}
	flat := flatten(objectGroups(svc))
	for _, want := range []string{"Cluster IP=10.0.0.5", "Selector=app=web", "http: 80/TCP → 8080"} {
		if !strings.Contains(flat, want) {
			t.Fatalf("service groups missing %q:\n%s", want, flat)
		}
	}
	ing := &unstructured.Unstructured{Object: map[string]any{
		"kind": "Ingress",
		"spec": map[string]any{
			"ingressClassName": "traefik",
			"rules": []any{map[string]any{"host": "a.example.com", "http": map[string]any{"paths": []any{
				map[string]any{"path": "/api", "backend": map[string]any{"service": map[string]any{"name": "web", "port": map[string]any{"number": int64(80)}}}},
			}}}},
		},
	}}
	if flat := flatten(objectGroups(ing)); !strings.Contains(flat, "a.example.com/api → web:80") || !strings.Contains(flat, "Class=traefik") {
		t.Fatalf("ingress groups:\n%s", flat)
	}
	pvc := &unstructured.Unstructured{Object: map[string]any{
		"kind":   "PersistentVolumeClaim",
		"spec":   map[string]any{"volumeName": "pv-1", "storageClassName": "local-path", "accessModes": []any{"ReadWriteOnce"}},
		"status": map[string]any{"phase": "Bound", "capacity": map[string]any{"storage": "1Gi"}},
	}}
	if flat := flatten(objectGroups(pvc)); !strings.Contains(flat, "Status=Bound") || !strings.Contains(flat, "Capacity=1Gi") || !strings.Contains(flat, "Volume=pv-1") {
		t.Fatalf("pvc groups:\n%s", flat)
	}
}

func flatten(groups []kit.Group) string {
	var b strings.Builder
	for _, g := range groups {
		for _, f := range g.Facts {
			b.WriteString(f.Label + "=" + f.Value + "\n")
		}
		for _, l := range g.Lines {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

func TestSelectedReleaseFollowsNamespaceFilter(t *testing.T) {
	a := isolatedApp(t)
	a.ensureTabs()
	a.current = "dev"
	a.catalogNamespaces = map[string][]string{"dev": {"prod"}}
	a.listID = "helm"
	a.listRows = []listRow{
		{Namespace: "dev", Name: "alpha", Cells: []string{"dev", "alpha", "c-1", "4", "deployed"}},
		{Namespace: "prod", Name: "beta", Cells: []string{"prod", "beta", "c-1", "7", "deployed"}},
	}
	a.row = 0 // first row shown, which is beta once dev is filtered out
	ns, name, rev, ok := a.selectedRelease()
	if !ok || ns != "prod" || name != "beta" || rev != 7 {
		t.Fatalf("selected = %q/%q rev %d ok=%v, want prod/beta 7", ns, name, rev, ok)
	}
	a.row = 1
	if _, _, _, ok := a.selectedRelease(); ok {
		t.Fatal("a position past the shown rows selected a release")
	}
}

var errReveal = errors.New("boom")
