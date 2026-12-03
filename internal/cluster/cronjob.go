package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const (
	cronInstantiateAnnotation = "cronjob.kubernetes.io/instantiate"
	maxNameLen                = 63
)

// TriggerCronJob creates one Job now from the CronJob's job template, like
// `kubectl create job --from=cronjob/<name>`. The Job is owned by the
// CronJob and annotated cronjob.kubernetes.io/instantiate=manual. It returns
// the created Job's name. It is not a dry run: a Job is created.
func (s *Session) TriggerCronJob(ctx context.Context, namespace, name string) (string, error) {
	if name == "" {
		return "", errors.New("trigger requires a name")
	}
	cs, err := s.clientset()
	if err != nil {
		return "", err
	}
	cj, err := cs.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	job := jobFromCronJob(cj, time.Now())
	created, err := cs.BatchV1().Jobs(namespace).Create(ctx, job, metav1.CreateOptions{FieldManager: fieldManager})
	if err != nil {
		return "", err
	}
	return created.Name, nil
}

// SetCronJobSuspend sets spec.suspend with a merge patch. It changes only
// that field and is not a dry run.
func (s *Session) SetCronJobSuspend(ctx context.Context, namespace, name string, suspend bool) error {
	if name == "" {
		return errors.New("suspend requires a name")
	}
	cs, err := s.clientset()
	if err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"spec": map[string]any{"suspend": suspend}})
	if err != nil {
		return err
	}
	_, err = cs.BatchV1().CronJobs(namespace).Patch(ctx, name, types.MergePatchType, data, metav1.PatchOptions{FieldManager: fieldManager})
	return err
}

func jobFromCronJob(cj *batchv1.CronJob, now time.Time) *batchv1.Job {
	tmpl := cj.Spec.JobTemplate
	annotations := make(map[string]string, len(tmpl.Annotations)+1)
	for k, v := range tmpl.Annotations {
		annotations[k] = v
	}
	annotations[cronInstantiateAnnotation] = "manual"
	var labels map[string]string
	if len(tmpl.Labels) > 0 {
		labels = make(map[string]string, len(tmpl.Labels))
		for k, v := range tmpl.Labels {
			labels[k] = v
		}
	}
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:            manualJobName(cj.Name, now),
			Namespace:       cj.Namespace,
			Labels:          labels,
			Annotations:     annotations,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(cj, batchv1.SchemeGroupVersion.WithKind("CronJob"))},
		},
		Spec: *tmpl.Spec.DeepCopy(),
	}
}

// manualJobName is <cronjob>-manual-<unix>. A long CronJob name is cut so
// the suffix survives inside the 63-character limit.
func manualJobName(cronJob string, now time.Time) string {
	suffix := "-manual-" + strconv.FormatInt(now.Unix(), 10)
	prefix := cronJob
	if len(prefix)+len(suffix) > maxNameLen {
		prefix = strings.TrimRight(prefix[:maxNameLen-len(suffix)], "-.")
	}
	return prefix + suffix
}
