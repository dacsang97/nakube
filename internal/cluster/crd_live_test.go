//go:build live

package cluster

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestLiveCRDs(t *testing.T) {
	s := liveSession(t)
	ctx := liveCtx(t, 60*time.Second)
	crds, err := s.ListCRDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var addons *CRDInfo
	groups := 0
	for i := range crds {
		if crds[i].Group == "k3s.cattle.io" {
			groups++
			if crds[i].Plural == "addons" {
				addons = &crds[i]
			}
		}
	}
	if groups == 0 || addons == nil {
		t.Fatalf("k3s.cattle.io addons not in %d CRDs", len(crds))
	}
	table, err := s.ListTable(ctx, addons.GVR(), "")
	if err != nil {
		t.Fatalf("ListTable(%v): %v", addons.GVR(), err)
	}
	if len(table.Columns) == 0 {
		t.Fatal("addons table has no columns")
	}
}

// TestLiveCRDCreateList creates the only cluster-scoped object any live test
// may write: a CRD under nakube-test.dev, deleted again in Cleanup.
func TestLiveCRDCreateList(t *testing.T) {
	s := liveSession(t)
	dyn, err := s.dynamicClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx := liveCtx(t, 120*time.Second)
	const group = "nakube-test.dev"
	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		t.Fatal(err)
	}
	plural := "widgets-" + hex.EncodeToString(rnd[:])
	crdName := plural + "." + group
	crdRes := dyn.Resource(crdGVR)

	crd := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1",
		"kind":       "CustomResourceDefinition",
		"metadata":   map[string]any{"name": crdName, "labels": map[string]any{liveTestLabel: "true"}},
		"spec": map[string]any{
			"group": group,
			"scope": "Cluster",
			"names": map[string]any{"plural": plural, "singular": "widget", "kind": "Widget", "listKind": "WidgetList"},
			"versions": []any{map[string]any{
				"name": "v1", "served": true, "storage": true,
				"schema": map[string]any{"openAPIV3Schema": map[string]any{
					"type": "object",
					"properties": map[string]any{"spec": map[string]any{
						"type":       "object",
						"properties": map[string]any{"size": map[string]any{"type": "integer"}},
					}},
				}},
				"additionalPrinterColumns": []any{map[string]any{
					"name": "Size", "type": "integer", "jsonPath": ".spec.size",
				}},
			}},
		},
	}}
	if _, err := crdRes.Create(ctx, crd, metav1.CreateOptions{FieldManager: fieldManager}); err != nil {
		t.Fatalf("create crd: %v", err)
	}
	t.Cleanup(func() {
		cctx := liveCtx(t, 90*time.Second)
		fg := metav1.DeletePropagationForeground
		if err := crdRes.Delete(cctx, crdName, metav1.DeleteOptions{PropagationPolicy: &fg}); err != nil && !apierrors.IsNotFound(err) {
			t.Errorf("delete crd: %v", err)
			return
		}
		waitFor(t, 60*time.Second, func() bool {
			_, err := crdRes.Get(cctx, crdName, metav1.GetOptions{})
			return apierrors.IsNotFound(err)
		})
	})

	waitFor(t, 60*time.Second, func() bool {
		crds, err := s.ListCRDs(ctx)
		if err != nil {
			return false
		}
		for _, c := range crds {
			if c.Name == crdName {
				return c.Established
			}
		}
		return false
	})

	widgets := schema.GroupVersionResource{Group: group, Version: "v1", Resource: plural}
	cr := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": group + "/v1",
		"kind":       "Widget",
		"metadata":   map[string]any{"name": "w1", "labels": map[string]any{liveTestLabel: "true"}},
		"spec":       map[string]any{"size": int64(7)},
	}}
	// The API server may need a moment after Established to serve the group.
	waitFor(t, 30*time.Second, func() bool {
		_, err := dyn.Resource(widgets).Create(ctx, cr, metav1.CreateOptions{FieldManager: fieldManager})
		return err == nil || apierrors.IsAlreadyExists(err)
	})

	var table *ResourceTable
	waitFor(t, 30*time.Second, func() bool {
		var err error
		table, err = s.ListTable(ctx, widgets, "")
		return err == nil && len(table.Rows) == 1
	})
	col := -1
	for i, c := range table.Columns {
		if c.Name == "Size" {
			col = i
		}
	}
	if col < 0 {
		t.Fatalf("printer column Size missing from %+v", table.Columns)
	}
	if got := table.Rows[0].Cells[col]; got != "7" {
		t.Fatalf("Size cell = %q, want 7", got)
	}
}
