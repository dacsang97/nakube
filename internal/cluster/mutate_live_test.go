//go:build live

package cluster

import (
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func TestLiveApplyEditDelete(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 90*time.Second)

	manifest := func(greeting string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: nk-apply\n  namespace: " + ns + "\ndata:\n  GREETING: " + greeting + "\n"
	}

	// Server-side dry run first: it must not create anything.
	preview, err := s.DryRunApply(ctx, manifest("hello"))
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if preview.Action != "create" || preview.Identity.Namespace != ns || preview.Live != "" {
		t.Fatalf("preview = %+v", preview)
	}
	if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "nk-apply", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("dry run created the object (err=%v)", err)
	}

	requireTestNamespace(t, preview.Identity.Namespace)
	if err := s.Apply(ctx, preview.Identity, manifest("hello")); err != nil {
		t.Fatalf("apply: %v", err)
	}
	id := preview.Identity

	edit, err := s.DryRunApply(ctx, manifest("hola"))
	if err != nil {
		t.Fatal(err)
	}
	if edit.Action != "update" || !strings.Contains(edit.Live, "hello") || !strings.Contains(edit.Predicted, "hola") {
		t.Fatalf("edit preview = %+v", edit)
	}
	requireTestNamespace(t, edit.Identity.Namespace)
	if err := s.Apply(ctx, edit.Identity, manifest("hola")); err != nil {
		t.Fatalf("apply edit: %v", err)
	}
	body, err := s.GetYAML(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "hola") || strings.Contains(body, "hello") {
		t.Fatalf("GetYAML does not reflect the edit:\n%s", body)
	}

	if err := s.DeleteWith(ctx, id, DeleteOptions{Propagation: "Foreground"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	waitFor(t, 30*time.Second, func() bool {
		_, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "nk-apply", metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	})

	// Multi-document pass: dry run, then ApplyAll with the same identity.
	multi := manifest("hi") + "---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: nk-apply-2\n  namespace: " + ns + "\ndata:\n  k: v\n"
	previews, err := s.DryRunApplyAll(ctx, multi)
	if err != nil || len(previews) != 2 {
		t.Fatalf("DryRunApplyAll = %d previews, %v", len(previews), err)
	}
	ids := []Identity{previews[0].Identity, previews[1].Identity}
	for _, id := range ids {
		requireTestNamespace(t, id.Namespace)
	}
	n, err := s.ApplyAll(ctx, ids, multi)
	if err != nil || n != 2 {
		t.Fatalf("ApplyAll = %d, %v", n, err)
	}
	for _, name := range []string{"nk-apply", "nk-apply-2"} {
		if _, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{}); err != nil {
			t.Fatalf("ApplyAll did not create %s: %v", name, err)
		}
	}

	// Nothing may have leaked into default.
	list, err := cs.CoreV1().ConfigMaps("default").List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, cm := range list.Items {
		if cm.Name == "nk-apply" {
			t.Fatal("nk-apply leaked into default")
		}
	}
}

func TestLiveScaleRestart(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 150*time.Second)

	grace := int64(0)
	_, err := cs.AppsV1().Deployments(ns).Create(ctx, &appsv1.Deployment{
		ObjectMeta: liveMeta("web"),
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To(int32(1)),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					TerminationGracePeriodSeconds: &grace,
					Containers:                    []corev1.Container{pauseContainer("pause")},
				},
			},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id := Identity{GVR: gvrDeployments, Kind: "Deployment", Namespace: ns, Name: "web"}
	available := func(n int32) func() bool {
		return func() bool {
			d, err := cs.AppsV1().Deployments(ns).Get(ctx, "web", metav1.GetOptions{})
			return err == nil && d.Status.AvailableReplicas == n && d.Status.UpdatedReplicas == n && d.Status.Replicas == n
		}
	}
	waitFor(t, 90*time.Second, available(1))

	if err := s.Scale(ctx, id, 2); err != nil {
		t.Fatalf("scale: %v", err)
	}
	waitFor(t, 90*time.Second, available(2))

	annotation := func() string {
		d, err := cs.AppsV1().Deployments(ns).Get(ctx, "web", metav1.GetOptions{})
		if err != nil {
			return ""
		}
		return d.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"]
	}
	before := annotation()
	// RFC3339 has one-second resolution; make a repeat restart distinguishable.
	time.Sleep(1100 * time.Millisecond)
	if err := s.Restart(ctx, id); err != nil {
		t.Fatalf("restart: %v", err)
	}
	after := annotation()
	if after == "" || after == before {
		t.Fatalf("restartedAt before=%q after=%q", before, after)
	}

	text, err := s.Describe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Replicas:") {
		t.Fatalf("describe lacks Replicas:\n%s", text)
	}
}
