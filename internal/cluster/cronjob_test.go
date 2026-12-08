package cluster

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func testCronJob() *batchv1.CronJob {
	return &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "ns", UID: types.UID("cj-uid")},
		Spec: batchv1.CronJobSpec{
			Schedule: "0 3 * * *",
			JobTemplate: batchv1.JobTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "report"}, Annotations: map[string]string{"team": "data"}},
				Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "run", Image: "busybox"}},
				}}},
			},
		},
	}
}

func TestTriggerCronJobCreatesOwnedJob(t *testing.T) {
	cs := k8sfake.NewClientset(testCronJob())
	s := &Session{cs: cs}
	name, err := s.TriggerCronJob(context.Background(), "ns", "nightly")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, "nightly-manual-") {
		t.Fatalf("job name = %q", name)
	}
	job, err := cs.BatchV1().Jobs("ns").Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ref := metav1.GetControllerOf(job)
	if ref == nil || ref.Kind != "CronJob" || ref.Name != "nightly" || ref.UID != "cj-uid" || ref.APIVersion != "batch/v1" {
		t.Fatalf("owner = %+v", ref)
	}
	if job.Annotations[cronInstantiateAnnotation] != "manual" || job.Annotations["team"] != "data" || job.Labels["app"] != "report" {
		t.Fatalf("meta = %+v / %+v", job.Annotations, job.Labels)
	}
	if len(job.Spec.Template.Spec.Containers) != 1 || job.Spec.Template.Spec.Containers[0].Image != "busybox" {
		t.Fatalf("spec = %+v", job.Spec)
	}
}

func TestManualJobNameFitsLimit(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	long := strings.Repeat("a", 44) + "-" + strings.Repeat("b", 20) // the cut lands just after the dash
	got := manualJobName(long, now)
	if len(got) > maxNameLen || !strings.HasSuffix(got, "-manual-1800000000") || strings.Contains(got, "--") {
		t.Fatalf("name = %q (%d)", got, len(got))
	}
	if short := manualJobName("x", now); short != "x-manual-1800000000" {
		t.Fatalf("short name = %q", short)
	}
}

func TestSetCronJobSuspendPatchesOnlySuspend(t *testing.T) {
	cs := k8sfake.NewClientset(testCronJob())
	var body string
	var pt types.PatchType
	cs.PrependReactor("patch", "cronjobs", func(action clienttesting.Action) (bool, runtime.Object, error) {
		p := action.(clienttesting.PatchAction)
		body, pt = string(p.GetPatch()), p.GetPatchType()
		return true, testCronJob(), nil
	})
	s := &Session{cs: cs}
	if err := s.SetCronJobSuspend(context.Background(), "ns", "nightly", true); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	spec, _ := got["spec"].(map[string]any)
	if pt != types.MergePatchType || len(got) != 1 || len(spec) != 1 || spec["suspend"] != true {
		t.Fatalf("patch %s %s", pt, body)
	}
}
