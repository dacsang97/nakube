//go:build live

package cluster

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestLiveDrainDryRun(t *testing.T) {
	s := liveSession(t)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 120*time.Second)

	nodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil || len(nodes.Items) == 0 {
		t.Fatalf("nodes: %d, %v", len(nodes.Items), err)
	}
	node := nodes.Items[0].Name
	before, err := cs.CoreV1().Pods("kube-system").List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Drain(ctx, node, DrainOptions{DryRun: true, IgnoreDaemonSets: true, Force: true, DeleteEmptyDirData: true}); err != nil {
		t.Fatalf("dry-run drain: %v", err)
	}

	got, err := cs.CoreV1().Nodes().Get(ctx, node, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Spec.Unschedulable {
		t.Fatal("dry-run drain cordoned the node")
	}
	for _, p := range before.Items {
		cur, err := cs.CoreV1().Pods("kube-system").Get(ctx, p.Name, metav1.GetOptions{})
		if err != nil || cur.UID != p.UID || cur.DeletionTimestamp != nil {
			t.Fatalf("kube-system pod %s changed by dry run: %v", p.Name, err)
		}
	}
}

func TestLiveApplyMulti(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 90*time.Second)

	body := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: multi-a\n  namespace: " + ns + "\ndata:\n  k: a\n" +
		"---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: multi-b\n  namespace: " + ns + "\ndata:\n  k: b\n" +
		"---\napiVersion: v1\nkind: Service\nmetadata:\n  name: multi-svc\n  namespace: " + ns + "\nspec:\n  selector:\n    app: none\n  ports:\n  - port: 80\n"

	previews, err := s.DryRunApplyAll(ctx, body)
	if err != nil || len(previews) != 3 {
		t.Fatalf("DryRunApplyAll = %d, %v", len(previews), err)
	}
	ids := make([]Identity, len(previews))
	for i, p := range previews {
		requireTestNamespace(t, p.Identity.Namespace)
		if p.Action != "create" {
			t.Fatalf("preview %d action = %q", i, p.Action)
		}
		ids[i] = p.Identity
	}
	for _, name := range []string{"multi-a", "multi-b"} {
		if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			t.Fatalf("dry run created %s (err=%v)", name, err)
		}
	}

	if n, err := s.ApplyAll(ctx, ids[:2], body); err == nil || n != 0 {
		t.Fatalf("ApplyAll with 2 ids for 3 docs = %d, %v; want refusal", n, err)
	}
	if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "multi-a", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("refused ApplyAll wrote multi-a (err=%v)", err)
	}

	n, err := s.ApplyAll(ctx, ids, body)
	if err != nil || n != 3 {
		t.Fatalf("ApplyAll = %d, %v", n, err)
	}
	for _, name := range []string{"multi-a", "multi-b"} {
		if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cs.CoreV1().Services(ns).Get(ctx, "multi-svc", metav1.GetOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestLiveWatchResource(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 90*time.Second)

	var fired atomic.Int64
	stop, err := s.WatchResource(ctx, gvrConfigMaps, ns, func() { fired.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	waitFor(t, 30*time.Second, func() bool { return fired.Load() >= 1 }) // initial list

	base := fired.Load()
	cms := cs.CoreV1().ConfigMaps(ns)
	cm, err := cms.Create(ctx, &corev1.ConfigMap{ObjectMeta: liveMeta("watched"), Data: map[string]string{"k": "1"}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 20*time.Second, func() bool { return fired.Load() > base })
	base = fired.Load()
	cm.Data["k"] = "2"
	if _, err := cms.Update(ctx, cm, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 20*time.Second, func() bool { return fired.Load() > base })
	base = fired.Load()
	if err := cms.Delete(ctx, "watched", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 20*time.Second, func() bool { return fired.Load() > base })
	if fired.Load() < 4 {
		t.Fatalf("onChange fired %d times, want >= 4 (list+create+update+delete)", fired.Load())
	}

	stop()
	time.Sleep(500 * time.Millisecond) // let an in-flight callback land
	after := fired.Load()
	if _, err := cms.Create(ctx, &corev1.ConfigMap{ObjectMeta: liveMeta("after-stop")}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	if got := fired.Load(); got != after {
		t.Fatalf("onChange fired %d more times after stop()", got-after)
	}
}

func TestLiveHelm(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 120*time.Second)
	const rel = "nk-demo-rel"
	const chartDir = "testdata/charts/demo"

	req := HelmRequest{Namespace: ns, Release: rel, Chart: chartDir, Values: "note: live-install\n"}
	dry := req
	dry.DryRun = true
	res, err := s.HelmInstall(ctx, dry)
	if err != nil || !strings.Contains(res.Manifest, "live-install") {
		t.Fatalf("dry-run install = %+v, %v", res, err)
	}
	if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, rel, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("dry run created the configmap (err=%v)", err)
	}

	if _, err := s.HelmInstall(ctx, req); err != nil {
		t.Fatalf("install: %v", err)
	}
	uninstalled := false
	t.Cleanup(func() {
		if !uninstalled {
			_ = s.HelmUninstall(liveCtx(t, 60*time.Second), ns, rel)
		}
	})
	if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, rel, metav1.GetOptions{}); err != nil {
		t.Fatalf("install did not create the configmap: %v", err)
	}
	vals, err := s.HelmValues(ctx, ns, rel)
	if err != nil || !strings.Contains(vals, "live-install") {
		t.Fatalf("HelmValues = %q, %v", vals, err)
	}

	if _, err := s.HelmUpgrade(ctx, HelmRequest{Namespace: ns, Release: rel, Chart: "", Values: "note: live-upgraded\n"}); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	hist, err := s.HelmHistory(ctx, ns, rel)
	if err != nil || len(hist) != 2 || hist[0].Revision != 2 || hist[1].Revision != 1 {
		t.Fatalf("history = %+v, %v", hist, err)
	}
	det, err := s.HelmGet(ctx, ns, rel, 0)
	if err != nil || det.Manifest == "" || !strings.Contains(det.Values, "live-upgraded") {
		t.Fatalf("HelmGet = %+v, %v", det, err)
	}

	if err := s.HelmRollback(ctx, ns, rel, 1); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	hist, err = s.HelmHistory(ctx, ns, rel)
	if err != nil || len(hist) != 3 || hist[0].Revision != 3 {
		t.Fatalf("history after rollback = %+v, %v", hist, err)
	}

	if err := s.HelmUninstall(ctx, ns, rel); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	uninstalled = true
	if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, rel, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("uninstall left the configmap (err=%v)", err)
	}
}

func TestLiveCanI(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 90*time.Second)

	if _, err := cs.CoreV1().ServiceAccounts(ns).Create(ctx, &corev1.ServiceAccount{ObjectMeta: liveMeta("viewer")}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.RbacV1().Roles(ns).Create(ctx, &rbacv1.Role{
		ObjectMeta: liveMeta("cm-reader"),
		Rules:      []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"configmaps"}, Verbs: []string{"get", "list"}}},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.RbacV1().RoleBindings(ns).Create(ctx, &rbacv1.RoleBinding{
		ObjectMeta: liveMeta("viewer-cm-reader"),
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: "cm-reader"},
		Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: "viewer", Namespace: ns}},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	user := "system:serviceaccount:" + ns + ":viewer"
	waitFor(t, 60*time.Second, func() bool {
		ok, err := impersonatedSession(t, s, user).CanI(ctx, AccessCheck{Verb: "list", GVR: gvrConfigMaps, Namespace: ns})
		return err == nil && ok
	})
	imp := impersonatedSession(t, s, user)
	if ok, err := imp.CanI(ctx, AccessCheck{Verb: "list", GVR: gvrConfigMaps, Namespace: ns}); err != nil || !ok {
		t.Fatalf("CanI list configmaps = %v, %v", ok, err)
	}
	if ok, err := imp.CanI(ctx, AccessCheck{Verb: "delete", GVR: gvrSecrets, Namespace: ns}); err != nil || ok {
		t.Fatalf("CanI delete secrets = %v, %v", ok, err)
	}
	crds, err := imp.ListCRDs(ctx)
	if err == nil {
		t.Fatalf("ListCRDs as viewer returned %d CRDs and no error", len(crds))
	}
	if !apierrors.IsForbidden(err) {
		t.Logf("ListCRDs error is not Forbidden: %v", err)
	}
}
