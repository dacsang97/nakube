package cluster

import (
	"context"
	"errors"
	"fmt"
	"sync"

	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
)

const accessWorkers = 8

// AccessCheck is one "can I" question. Namespace "" asks cluster-wide.
type AccessCheck struct {
	Verb        string
	GVR         schema.GroupVersionResource
	Namespace   string
	Subresource string
}

type accessKey struct {
	context string
	check   AccessCheck
}

// CanI asks the API server, through a SelfSubjectAccessReview, whether the
// open context's user may perform the check. Answers are cached per context
// and the cache is cleared when the context changes. Errors are never
// cached, and an error means "unknown", not "denied". It does not write
// cluster state; the review object is not persisted.
func (s *Session) CanI(ctx context.Context, c AccessCheck) (bool, error) {
	if c.Verb == "" || c.GVR.Resource == "" {
		return false, errors.New("access check needs a verb and a resource")
	}
	s.mu.Lock()
	cs, name := s.cs, s.name
	if allowed, ok := s.access[accessKey{name, c}]; ok {
		s.mu.Unlock()
		return allowed, nil
	}
	s.mu.Unlock()
	if cs == nil {
		return false, ErrNoContext
	}
	review := &authv1.SelfSubjectAccessReview{
		Spec: authv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authv1.ResourceAttributes{
				Namespace:   c.Namespace,
				Verb:        c.Verb,
				Group:       c.GVR.Group,
				Version:     c.GVR.Version,
				Resource:    c.GVR.Resource,
				Subresource: c.Subresource,
			},
		},
	}
	out, err := cs.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
	if err != nil {
		return false, err
	}
	allowed := out.Status.Allowed
	s.mu.Lock()
	if s.name == name && s.cs == cs {
		if s.access == nil {
			s.access = map[accessKey]bool{}
		}
		s.access[accessKey{name, c}] = allowed
	}
	s.mu.Unlock()
	return allowed, nil
}

// CanIAll answers checks in order with at most eight requests in flight.
// Partial failure: every answered check is filled in; a check that failed
// stays false and the returned error names each failed index, so a non-nil
// error means some false entries are "unknown", not "denied". It does not
// write cluster state.
func (s *Session) CanIAll(ctx context.Context, checks []AccessCheck) ([]bool, error) {
	out := make([]bool, len(checks))
	errs := make([]error, len(checks))
	sem := make(chan struct{}, accessWorkers)
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, c AccessCheck) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i], errs[i] = s.CanI(ctx, c)
		}(i, c)
	}
	wg.Wait()
	var failed []error
	for i, err := range errs {
		if err != nil {
			failed = append(failed, fmt.Errorf("check %d: %w", i, err))
		}
	}
	return out, errors.Join(failed...)
}

// impersonated returns a Session on the same context whose requests act as
// user (for example "system:serviceaccount:ns:viewer"). It exists for live
// RBAC tests. It never writes the state file and starts no watches; the
// original Session is unchanged.
func (s *Session) impersonated(user string) (*Session, error) {
	if user == "" {
		return nil, errors.New("impersonation needs a user")
	}
	s.mu.Lock()
	if s.cfg == nil {
		s.mu.Unlock()
		return nil, ErrNoContext
	}
	cfg := rest.CopyConfig(s.cfg)
	name, ns := s.name, s.namespace
	s.mu.Unlock()
	cfg.Impersonate = rest.ImpersonationConfig{UserName: user}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dc, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Session{
		name:      name,
		namespace: ns,
		cfg:       cfg,
		cs:        cs,
		dyn:       dyn,
		mapper:    restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(dc)),
	}, nil
}
