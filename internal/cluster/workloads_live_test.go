//go:build live

package cluster

import (
	"errors"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
)

func TestLiveCronJob(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 60*time.Second)

	_, err := cs.BatchV1().CronJobs(ns).Create(ctx, &batchv1.CronJob{
		ObjectMeta: liveMeta("nk-cron"),
		Spec: batchv1.CronJobSpec{
			Schedule: "*/59 * * * *",
			Suspend:  ptr.To(true),
			JobTemplate: batchv1.JobTemplateSpec{Spec: batchv1.JobSpec{
				BackoffLimit: ptr.To(int32(0)),
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{{
						Name: "c", Image: "busybox:1.36", Command: []string{"sh", "-c", "echo nakube-cron-ok"},
					}},
				}},
			}},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}

	jobName, err := s.TriggerCronJob(ctx, ns, "nk-cron")
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	job, err := cs.BatchV1().Jobs(ns).Get(ctx, jobName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	owned := false
	for _, ref := range job.OwnerReferences {
		if ref.Kind == "CronJob" && ref.Name == "nk-cron" {
			owned = true
		}
	}
	if !owned {
		t.Fatalf("job %s ownerRefs = %+v", jobName, job.OwnerReferences)
	}

	suspended := func() bool {
		cj, err := cs.BatchV1().CronJobs(ns).Get(ctx, "nk-cron", metav1.GetOptions{})
		return err == nil && cj.Spec.Suspend != nil && *cj.Spec.Suspend
	}
	if !suspended() {
		t.Fatal("trigger changed spec.suspend")
	}
	if err := s.SetCronJobSuspend(ctx, ns, "nk-cron", false); err != nil {
		t.Fatal(err)
	}
	if suspended() {
		t.Fatal("suspend=false did not stick")
	}
	if err := s.SetCronJobSuspend(ctx, ns, "nk-cron", true); err != nil {
		t.Fatal(err)
	}
	if !suspended() {
		t.Fatal("suspend=true did not stick")
	}
}

func TestLiveEvict(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 120*time.Second)

	if _, err := cs.CoreV1().Pods(ns).Create(ctx, quickPod("nk-evict", map[string]string{"app": "nk-evict"}, pauseContainer("pause")), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	minAvailable := intstr.FromInt32(1)
	if _, err := cs.PolicyV1().PodDisruptionBudgets(ns).Create(ctx, &policyv1.PodDisruptionBudget{
		ObjectMeta: liveMeta("nk-pdb"),
		Spec: policyv1.PodDisruptionBudgetSpec{
			MinAvailable: &minAvailable,
			Selector:     &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nk-evict"}},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 90*time.Second, func() bool { return podReady(ctx, cs, ns, "nk-evict") })
	waitFor(t, 60*time.Second, func() bool {
		pdb, err := cs.PolicyV1().PodDisruptionBudgets(ns).Get(ctx, "nk-pdb", metav1.GetOptions{})
		return err == nil && pdb.Status.CurrentHealthy == 1 && pdb.Status.DisruptionsAllowed == 0
	})

	err := s.EvictPod(ctx, ns, "nk-evict")
	if !errors.Is(err, ErrEvictionBlocked) {
		t.Fatalf("evict with PDB = %v, want ErrEvictionBlocked", err)
	}
	if _, err := cs.CoreV1().Pods(ns).Get(ctx, "nk-evict", metav1.GetOptions{}); err != nil {
		t.Fatalf("blocked eviction removed the pod: %v", err)
	}

	if err := cs.PolicyV1().PodDisruptionBudgets(ns).Delete(ctx, "nk-pdb", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	var last error
	waitFor(t, 30*time.Second, func() bool {
		last = s.EvictPod(ctx, ns, "nk-evict")
		return last == nil
	})
	waitFor(t, 60*time.Second, func() bool {
		_, err := cs.CoreV1().Pods(ns).Get(ctx, "nk-evict", metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	})
}

func TestLiveSecrets(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 60*time.Second)

	if _, err := cs.CoreV1().Secrets(ns).Create(ctx, &corev1.Secret{
		ObjectMeta: liveMeta("nk-keys"),
		Data:       map[string][]byte{"user": []byte("alice"), "pass": []byte("hunter2-xyz")},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	info, err := s.SecretKeys(ctx, ns, "nk-keys")
	if err != nil {
		t.Fatal(err)
	}
	if info.Type != "Opaque" || len(info.Keys) != 2 ||
		info.Keys[0] != (SecretKey{Name: "pass", Size: 11}) || info.Keys[1] != (SecretKey{Name: "user", Size: 5}) {
		t.Fatalf("SecretKeys = %+v", info)
	}
	v, err := s.SecretValue(ctx, ns, "nk-keys", "pass")
	if err != nil || v != "hunter2-xyz" {
		t.Fatalf("SecretValue = %q, %v", v, err)
	}
	if _, err := s.SecretValue(ctx, ns, "nk-keys", "missing"); err == nil {
		t.Fatal("missing key did not error")
	}

	obj, err := s.GetObject(ctx, Identity{GVR: gvrSecrets, Kind: "Secret", Namespace: ns, Name: "nk-keys"})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"data", "stringData"} {
		if _, found, _ := unstructured.NestedFieldNoCopy(obj.Object, field); found {
			t.Fatalf("GetObject returned %s", field)
		}
	}
	if obj.GetName() != "nk-keys" {
		t.Fatalf("GetObject name = %q", obj.GetName())
	}
}

func TestLiveRBAC(t *testing.T) {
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
	if _, err := cs.CoreV1().Secrets(ns).Create(ctx, &corev1.Secret{ObjectMeta: liveMeta("nk-hidden"), Data: map[string][]byte{"k": []byte("v")}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	user := "system:serviceaccount:" + ns + ":viewer"
	// Poll through a throwaway session: CanI caches a "no" for the session.
	waitFor(t, 60*time.Second, func() bool {
		probe := impersonatedSession(t, s, user)
		ok, err := probe.CanI(ctx, AccessCheck{Verb: "list", GVR: gvrConfigMaps, Namespace: ns})
		return err == nil && ok
	})

	imp := impersonatedSession(t, s, user)
	checks := []AccessCheck{
		{Verb: "list", GVR: gvrConfigMaps, Namespace: ns},
		{Verb: "delete", GVR: gvrConfigMaps, Namespace: ns},
		{Verb: "list", GVR: gvrSecrets, Namespace: ns},
	}
	got, err := imp.CanIAll(ctx, checks)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0] || got[1] || got[2] {
		t.Fatalf("CanIAll = %v, want [true false false]", got)
	}

	if _, err := imp.ListTable(ctx, gvrConfigMaps, ns); err != nil {
		t.Fatalf("allowed list failed: %v", err)
	}
	table, err := imp.ListTable(ctx, gvrSecrets, ns)
	if err == nil {
		t.Fatalf("forbidden list returned %d rows and no error", len(table.Rows))
	}
	if !apierrors.IsForbidden(err) {
		t.Fatalf("forbidden list error = %v, want Forbidden", err)
	}
	if table != nil {
		t.Fatal("forbidden list returned a partial table")
	}
}
