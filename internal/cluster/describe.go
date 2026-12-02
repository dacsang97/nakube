package cluster

import (
	"context"
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kubectl/pkg/describe"
)

const lastAppliedAnnotation = "kubectl.kubernetes.io/last-applied-configuration"

// Describe returns kubectl-describe text for the captured object, events
// included. Secrets: the kubectl Secret describer prints byte counts, never
// values. The describer takes no context, so a cancelled ctx returns
// ctx.Err() at once and the request finishes in the background. It does not
// write.
func (s *Session) Describe(ctx context.Context, id Identity) (string, error) {
	if id.Name == "" {
		return "", errors.New("describe requires a name")
	}
	mapping, err := s.mappingFor(id)
	if err != nil {
		return "", err
	}
	cfg, err := s.RESTConfig()
	if err != nil {
		return "", err
	}
	d, ok := describe.DescriberFor(mapping.GroupVersionKind.GroupKind(), cfg)
	if !ok {
		d, ok = describe.GenericDescriberFor(mapping, cfg)
		if !ok {
			return "", fmt.Errorf("no describer for kind %q", mapping.GroupVersionKind.Kind)
		}
	}
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := d.Describe(id.Namespace, id.Name, describe.DescriberSettings{ShowEvents: true, ChunkSize: 500})
		done <- result{text, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-done:
		return r.text, r.err
	}
}

// GetObject returns the captured object for structured detail panels.
// managedFields and the last-applied-configuration annotation are removed,
// and a Secret's data and stringData are removed, so no secret value is
// returned. Status is kept. It does not write.
func (s *Session) GetObject(ctx context.Context, id Identity) (*unstructured.Unstructured, error) {
	if id.Name == "" {
		return nil, errors.New("get requires a name")
	}
	gvr, err := s.gvrForIdentity(id)
	if err != nil {
		return nil, err
	}
	dyn, err := s.dynamicClient()
	if err != nil {
		return nil, err
	}
	obj, err := resourceFor(dyn, gvr, id.Namespace).Get(ctx, id.Name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return redactObject(obj, gvr), nil
}

func redactObject(obj *unstructured.Unstructured, gvr schema.GroupVersionResource) *unstructured.Unstructured {
	clone := obj.DeepCopy()
	unstructured.RemoveNestedField(clone.Object, "metadata", "managedFields")
	if ann := clone.GetAnnotations(); ann != nil {
		if _, ok := ann[lastAppliedAnnotation]; ok {
			delete(ann, lastAppliedAnnotation)
			clone.SetAnnotations(ann)
		}
	}
	if clone.GetKind() == "Secret" || (gvr.Group == "" && gvr.Resource == "secrets") {
		unstructured.RemoveNestedField(clone.Object, "data")
		unstructured.RemoveNestedField(clone.Object, "stringData")
	}
	return clone
}

// mappingFor resolves the REST mapping for an identity. A GVR wins over a
// kind. A bare built-in kind gets its group from builtinKindGVR.
func (s *Session) mappingFor(id Identity) (*meta.RESTMapping, error) {
	s.mu.Lock()
	mapper := s.mapper
	s.mu.Unlock()
	if mapper == nil {
		return nil, ErrNoContext
	}
	if id.GVR.Resource != "" {
		gvk, err := mapper.KindFor(id.GVR)
		if err != nil {
			return nil, err
		}
		return mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	}
	if id.Kind == "" {
		return nil, errors.New("resource kind is required")
	}
	gk := schema.GroupKind{Kind: id.Kind}
	if b, ok := builtinKindGVR[id.Kind]; ok {
		gk.Group = b.Group
	}
	return mapper.RESTMapping(gk)
}
