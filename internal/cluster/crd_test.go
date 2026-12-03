package cluster

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
)

func crdFixture(name, group, kind, plural, scope string, versions []any, established bool) *unstructured.Unstructured {
	status := "False"
	if established {
		status = "True"
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1",
		"kind":       "CustomResourceDefinition",
		"metadata":   map[string]any{"name": name},
		"spec": map[string]any{
			"group":    group,
			"scope":    scope,
			"names":    map[string]any{"kind": kind, "plural": plural},
			"versions": versions,
		},
		"status": map[string]any{"conditions": []any{map[string]any{"type": "Established", "status": status}}},
	}}
}

func TestListCRDs(t *testing.T) {
	widgets := crdFixture("widgets.zeta.dev", "zeta.dev", "Widget", "widgets", "Namespaced", []any{
		map[string]any{"name": "v1alpha1", "served": true, "storage": false},
		map[string]any{"name": "v1", "served": true, "storage": true},
		map[string]any{"name": "v0", "served": false, "storage": false},
	}, true)
	addons := crdFixture("addons.k3s.cattle.io", "k3s.cattle.io", "Addon", "addons", "Namespaced", []any{
		map[string]any{"name": "v1", "served": true, "storage": true},
	}, true)
	gadgets := crdFixture("gadgets.alpha.dev", "alpha.dev", "Gadget", "gadgets", "Cluster", []any{
		map[string]any{"name": "v2beta1", "served": true},
	}, false)
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{crdGVR: "CustomResourceDefinitionList"},
		widgets, addons, gadgets)
	s := &Session{dyn: dyn}
	got, err := s.ListCRDs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Group != "alpha.dev" || got[1].Group != "k3s.cattle.io" || got[2].Group != "zeta.dev" {
		t.Fatalf("order = %+v", got)
	}
	g := got[0]
	if g.Namespaced || g.Established || g.Version != "v2beta1" {
		t.Fatalf("gadget = %+v", g)
	}
	w := got[2]
	if !w.Namespaced || !w.Established || w.Version != "v1" || len(w.Versions) != 2 || w.Kind != "Widget" || w.Name != "widgets.zeta.dev" {
		t.Fatalf("widget = %+v", w)
	}
	if w.GVR() != (schema.GroupVersionResource{Group: "zeta.dev", Version: "v1", Resource: "widgets"}) {
		t.Fatalf("gvr = %v", w.GVR())
	}
}
