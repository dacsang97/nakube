package cluster

import (
	"context"
	"errors"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const lastAppliedAnnotation = "kubectl.kubernetes.io/last-applied-configuration"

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
