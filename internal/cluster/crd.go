package cluster

import (
	"context"
	"sort"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var crdGVR = schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}

// CRDInfo is one CustomResourceDefinition, enough to list its instances.
// Version is the storage version, else the first served one; Versions lists
// the served versions.
type CRDInfo struct {
	Name        string
	Group       string
	Kind        string
	Plural      string
	Version     string
	Namespaced  bool
	Established bool
	Versions    []string
	Created     time.Time
}

// GVR is the resource to list instances with.
func (i CRDInfo) GVR() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: i.Group, Version: i.Version, Resource: i.Plural}
}

// ListCRDs lists CustomResourceDefinitions sorted by group, then kind. It
// reads only spec names, scope, versions, and the Established condition;
// schemas are not copied. An error returns no list. It does not write.
func (s *Session) ListCRDs(ctx context.Context) ([]CRDInfo, error) {
	dyn, err := s.dynamicClient()
	if err != nil {
		return nil, err
	}
	list, err := dyn.Resource(crdGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]CRDInfo, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, parseCRD(&list.Items[i]))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group == out[j].Group {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Group < out[j].Group
	})
	return out, nil
}

func parseCRD(obj *unstructured.Unstructured) CRDInfo {
	info := CRDInfo{
		Name:       obj.GetName(),
		Group:      nestedString(obj.Object, "spec", "group"),
		Kind:       nestedString(obj.Object, "spec", "names", "kind"),
		Plural:     nestedString(obj.Object, "spec", "names", "plural"),
		Namespaced: nestedString(obj.Object, "spec", "scope") == "Namespaced",
		Created:    obj.GetCreationTimestamp().Time,
	}
	versions, _, _ := unstructured.NestedSlice(obj.Object, "spec", "versions")
	storage := ""
	for _, raw := range versions {
		v, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _ := v["name"].(string)
		if name == "" {
			continue
		}
		if served, _ := v["served"].(bool); served {
			info.Versions = append(info.Versions, name)
		}
		if st, _ := v["storage"].(bool); st {
			storage = name
		}
	}
	switch {
	case storage != "":
		info.Version = storage
	case len(info.Versions) > 0:
		info.Version = info.Versions[0]
	}
	conds, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	for _, raw := range conds {
		c, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if c["type"] == "Established" && c["status"] == "True" {
			info.Established = true
		}
	}
	return info
}
