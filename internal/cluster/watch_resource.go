package cluster

import (
	"context"
	"errors"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/metadata/metadatainformer"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

// newMetadataClient builds WatchResource's client. Tests replace it.
var newMetadataClient = func(cfg *rest.Config) (metadata.Interface, error) {
	return metadata.NewForConfig(cfg)
}

// WatchResource calls onChange (coalescing is the caller's job) after the first
// list and on every add/update/delete of gvr in namespace ("" = all).
// It uses a metadata-only informer, so Secret data never enters memory;
// managedFields and annotations are stripped as objects arrive, because the
// last-applied-configuration annotation embeds Secret data.
// It stops on ctx done, on stop(), or when the session switches context; a
// callback from an older context is dropped. A list error (for example
// Forbidden) is retried by the informer and never calls onChange. It does
// not write.
func (s *Session) WatchResource(ctx context.Context, gvr schema.GroupVersionResource, namespace string, onChange func()) (stop func(), err error) {
	if onChange == nil {
		return nil, errors.New("watch needs an onChange callback")
	}
	if gvr.Resource == "" || gvr.Version == "" {
		return nil, errors.New("watch needs a version and a resource")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.cfg == nil {
		s.mu.Unlock()
		return nil, ErrNoContext
	}
	cfg := rest.CopyConfig(s.cfg)
	gen := s.ctxGen
	s.mu.Unlock()

	mc, err := newMetadataClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("metadata client: %w", err)
	}

	s.mu.Lock()
	if s.ctxGen != gen {
		s.mu.Unlock()
		return nil, errors.New("kube context changed while the watch was starting")
	}
	wctx, cancel := context.WithCancel(ctx)
	s.resWatchID++
	id := s.resWatchID
	if s.resWatches == nil {
		s.resWatches = map[uint64]context.CancelFunc{}
	}
	s.resWatches[id] = cancel
	s.mu.Unlock()

	stop = func() {
		cancel()
		s.mu.Lock()
		delete(s.resWatches, id)
		s.mu.Unlock()
	}
	fire := func() {
		s.mu.Lock()
		current := s.ctxGen == gen
		s.mu.Unlock()
		if current && wctx.Err() == nil {
			onChange()
		}
	}

	factory := metadatainformer.NewFilteredSharedInformerFactory(mc, 0, namespace, nil)
	inf := factory.ForResource(gvr).Informer()
	if err := inf.SetTransform(stripMetadata); err != nil {
		stop()
		return nil, err
	}
	if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(any) { fire() },
		UpdateFunc: func(any, any) { fire() },
		DeleteFunc: func(any) { fire() },
	}); err != nil {
		stop()
		return nil, err
	}
	factory.Start(wctx.Done())
	go func() {
		if cache.WaitForCacheSync(wctx.Done(), inf.HasSynced) {
			fire()
		}
	}()
	return stop, nil
}

// stopResourceWatchesLocked ends every WatchResource of the current
// context. openContext calls it with s.mu held.
func (s *Session) stopResourceWatchesLocked() {
	s.ctxGen++
	for _, cancel := range s.resWatches {
		cancel()
	}
	s.resWatches = nil
}

func stripMetadata(obj any) (any, error) {
	if acc, ok := obj.(metav1.Object); ok && acc != nil {
		acc.SetManagedFields(nil)
		acc.SetAnnotations(nil)
	}
	return obj, nil
}
