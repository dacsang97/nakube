package cluster

import (
	"context"
	"errors"

	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ErrEvictionBlocked is returned when a PodDisruptionBudget refuses an
// eviction (HTTP 429).
var ErrEvictionBlocked = errors.New("eviction blocked by a PodDisruptionBudget")

// EvictPod asks the API server to evict one pod through the policy/v1
// Eviction subresource, so PodDisruptionBudgets are honoured. A budget
// refusal returns ErrEvictionBlocked; nothing is deleted then. It is not a
// dry run.
func (s *Session) EvictPod(ctx context.Context, namespace, name string) error {
	if name == "" {
		return errors.New("evict requires a name")
	}
	cs, err := s.clientset()
	if err != nil {
		return err
	}
	err = cs.PolicyV1().Evictions(namespace).Evict(ctx, &policyv1.Eviction{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
	})
	if apierrors.IsTooManyRequests(err) {
		return ErrEvictionBlocked
	}
	return err
}
